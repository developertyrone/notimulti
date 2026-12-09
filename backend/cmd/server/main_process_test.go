package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// serverBinary is built once per test run so every test drives the real
// process, not a reimplementation of main.
var serverBinary string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "notimulti-server-bin")
	if err != nil {
		fmt.Fprintf(os.Stderr, "create build directory: %v\n", err)
		os.Exit(1)
	}
	serverBinary = filepath.Join(dir, "notimulti-server")

	build := exec.Command("go", "build", "-o", serverBinary, ".")
	build.Stdout = os.Stderr
	build.Stderr = os.Stderr
	if err := build.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "build server binary: %v\n", err)
		_ = os.RemoveAll(dir)
		os.Exit(1)
	}

	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

const (
	procValidKeys     = `{"keys":[{"id":"cron","key":"nm_proc_key_0123456789abcdef","enabled":true}]}`
	procValidTelegram = `{
		"id": "telegram-main",
		"type": "telegram",
		"enabled": true,
		"config": {"bot_token": "123:token", "default_chat_id": "42"}
	}`
	procValidEmail = `{
		"id": "email-main",
		"type": "email",
		"enabled": true,
		"config": {
			"host": "127.0.0.1",
			"port": 1,
			"username": "ops@example.com",
			"password": "secret",
			"from": "ops@example.com",
			"timeout_seconds": 1
		}
	}`
	procLegacyLimits = `{
		"api": {"default": {"requests_per_minute": 1, "burst": 1}},
		"providers": {"default": {"sends_per_minute": 30, "burst": 10}}
	}`
	procCanonicalLimits = `{
		"api": {"default": {"requests_per_minute": 60, "burst": 10}},
		"providers": {"default": {"sends_per_minute": 30, "burst": 10}}
	}`
)

func writeProcFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

func freePort(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve port: %v", err)
	}
	port := strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
	if err := listener.Close(); err != nil {
		t.Fatalf("release port: %v", err)
	}
	return port
}

func testEnv(dir string, extra map[string]string) []string {
	values := map[string]string{
		"PATH":       os.Getenv("PATH"),
		"HOME":       os.Getenv("HOME"),
		"TMPDIR":     os.Getenv("TMPDIR"),
		"CONFIG_DIR": dir,
		"LOG_LEVEL":  "error",
		"LOG_FORMAT": "text",
		"DB_PATH":    filepath.Join(dir, "..", "notimulti-test.db"),
	}
	for key, value := range extra {
		values[key] = value
	}

	env := make([]string, 0, len(values))
	for key, value := range values {
		env = append(env, key+"="+value)
	}
	return env
}

func exitCodeOf(err error) int {
	if err == nil {
		return 0
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode()
	}
	return -1
}

type commandResult struct {
	exitCode int
	stdout   string
	stderr   string
}

func runCheckConfig(t *testing.T, dir string, extraEnv map[string]string, args ...string) commandResult {
	t.Helper()

	cmd := exec.Command(serverBinary, append([]string{"--check-config"}, args...)...)
	cmd.Env = testEnv(dir, extraEnv)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	return commandResult{
		exitCode: exitCodeOf(err),
		stdout:   stdout.String(),
		stderr:   stderr.String(),
	}
}

type serverProcess struct {
	cmd     *exec.Cmd
	done    chan struct{}
	mu      sync.Mutex
	waitErr error
	stdout  *bytes.Buffer
	stderr  *bytes.Buffer
	port    string
}

func startServerProcess(t *testing.T, dir string, extraEnv map[string]string, args ...string) *serverProcess {
	t.Helper()

	port := freePort(t)
	cmd := exec.Command(serverBinary, args...)
	cmd.Env = testEnv(dir, mergeEnv(extraEnv, map[string]string{"PORT": port}))

	proc := &serverProcess{
		cmd:    cmd,
		done:   make(chan struct{}),
		stdout: &bytes.Buffer{},
		stderr: &bytes.Buffer{},
		port:   port,
	}
	cmd.Stdout = proc.stdout
	cmd.Stderr = proc.stderr

	if err := cmd.Start(); err != nil {
		t.Fatalf("start server: %v", err)
	}
	go func() {
		err := cmd.Wait()
		proc.mu.Lock()
		proc.waitErr = err
		proc.mu.Unlock()
		close(proc.done)
	}()

	t.Cleanup(func() {
		select {
		case <-proc.done:
			return
		default:
		}
		_ = cmd.Process.Kill()
		<-proc.done
	})

	return proc
}

func (p *serverProcess) err() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.waitErr
}

func mergeEnv(base, override map[string]string) map[string]string {
	merged := make(map[string]string, len(base)+len(override))
	for key, value := range base {
		merged[key] = value
	}
	for key, value := range override {
		merged[key] = value
	}
	return merged
}

func (p *serverProcess) waitForHealth(t *testing.T) {
	t.Helper()

	url := "http://127.0.0.1:" + p.port + "/api/v1/health"
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-p.done:
			t.Fatalf("server exited before becoming healthy: %v\nstdout:\n%s\nstderr:\n%s",
				p.err(), p.stdout.String(), p.stderr.String())
		default:
		}

		resp, err := http.Get(url)
		if err == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		time.Sleep(25 * time.Millisecond)
	}

	t.Fatalf("server did not become healthy on port %s\nstdout:\n%s\nstderr:\n%s",
		p.port, p.stdout.String(), p.stderr.String())
}

func (p *serverProcess) stop(t *testing.T) int {
	t.Helper()

	if err := p.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatalf("signal server: %v", err)
	}
	select {
	case <-p.done:
		return exitCodeOf(p.err())
	case <-time.After(10 * time.Second):
		_ = p.cmd.Process.Kill()
		<-p.done
		t.Fatalf("server did not stop after SIGTERM\nstdout:\n%s\nstderr:\n%s", p.stdout.String(), p.stderr.String())
		return -1
	}
}

func assertPortFree(t *testing.T, port string) {
	t.Helper()
	conn, err := net.DialTimeout("tcp", "127.0.0.1:"+port, 200*time.Millisecond)
	if err == nil {
		_ = conn.Close()
		t.Fatalf("port %s is still bound", port)
	}
}

func directoryContents(t *testing.T, dir string) string {
	t.Helper()

	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return ""
		}
		t.Fatalf("read dir %s: %v", dir, err)
	}

	var builder strings.Builder
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			t.Fatalf("read %s: %v", entry.Name(), err)
		}
		builder.WriteString(entry.Name())
		builder.WriteByte('=')
		builder.Write(data)
		builder.WriteByte('\n')
	}
	return builder.String()
}

func decodeJSONReport(t *testing.T, stdout string) map[string]interface{} {
	t.Helper()

	var report map[string]interface{}
	if err := json.Unmarshal([]byte(stdout), &report); err != nil {
		t.Fatalf("stdout is not a JSON report: %v\n%s", err, stdout)
	}
	return report
}

func TestCheckConfigExitCodesAndVerdicts(t *testing.T) {
	tests := []struct {
		name        string
		env         map[string]string
		setup       func(t *testing.T, dir string)
		wantExit    int
		wantVerdict string
		wantOutput  []string
	}{
		{
			name: "clean directory",
			setup: func(t *testing.T, dir string) {
				writeProcFile(t, dir, "api-keys.json", procValidKeys)
				writeProcFile(t, dir, "telegram-main.json", procValidTelegram)
			},
			wantExit:    0,
			wantVerdict: "ok",
		},
		{
			name: "invalid provider is degraded",
			setup: func(t *testing.T, dir string) {
				writeProcFile(t, dir, "api-keys.json", procValidKeys)
				writeProcFile(t, dir, "bad.json", `{"id": "bad",`)
			},
			wantExit:    2,
			wantVerdict: "degraded",
			wantOutput:  []string{"[error]", "bad.json", "provider skipped"},
		},
		{
			name: "invalid key file refuses",
			setup: func(t *testing.T, dir string) {
				writeProcFile(t, dir, "api-keys.json", `{"keys": [`)
			},
			wantExit:    1,
			wantVerdict: "refuse",
			wantOutput:  []string{"[fatal]", "api-keys.json"},
		},
		{
			name: "missing key file with bootstrap disabled refuses",
			env:  map[string]string{"CONFIG_AUTO_INIT": "false"},
			setup: func(t *testing.T, dir string) {
				writeProcFile(t, dir, "telegram-main.json", procValidTelegram)
			},
			wantExit:    1,
			wantVerdict: "refuse",
			wantOutput:  []string{"[fatal]", "api-keys.json", "missing"},
		},
		{
			name: "near-miss key filename refuses and names both paths",
			setup: func(t *testing.T, dir string) {
				writeProcFile(t, dir, "api_keys.json", procValidKeys)
			},
			wantExit:    1,
			wantVerdict: "refuse",
			wantOutput:  []string{"api_keys.json", "api-keys.json", "rename"},
		},
		{
			name: "legacy limits warn and degrade",
			setup: func(t *testing.T, dir string) {
				writeProcFile(t, dir, "api-keys.json", procValidKeys)
				writeProcFile(t, dir, "rate_limits.json", procLegacyLimits)
			},
			wantExit:    2,
			wantVerdict: "degraded",
			wantOutput:  []string{"[warn]", "rate_limits.json", "rate-limits.json"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if tt.setup != nil {
				tt.setup(t, dir)
			}

			before := directoryContents(t, dir)
			dbPath := filepath.Join(dir, "..", "notimulti-test.db")
			_ = os.Remove(dbPath)

			result := runCheckConfig(t, dir, tt.env)

			if result.exitCode != tt.wantExit {
				t.Fatalf("exit code = %d, want %d\nstdout:\n%s\nstderr:\n%s",
					result.exitCode, tt.wantExit, result.stdout, result.stderr)
			}
			if !strings.Contains(result.stdout, "verdict: "+tt.wantVerdict) {
				t.Fatalf("stdout does not contain verdict %q:\n%s", tt.wantVerdict, result.stdout)
			}
			for _, want := range tt.wantOutput {
				if !strings.Contains(result.stdout, want) {
					t.Fatalf("stdout does not contain %q:\n%s", want, result.stdout)
				}
			}

			after := directoryContents(t, dir)
			if before != after {
				t.Fatalf("check mode modified the config directory:\nbefore: %s\nafter:  %s", before, after)
			}
			if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
				t.Fatalf("check mode created a database file at %s", dbPath)
			}
		})
	}
}

func TestCheckConfigJSONMatchesHumanVerdict(t *testing.T) {
	dir := t.TempDir()
	writeProcFile(t, dir, "api-keys.json", procValidKeys)
	writeProcFile(t, dir, "rate_limits.json", procLegacyLimits)

	human := runCheckConfig(t, dir, nil)
	if human.exitCode != 2 {
		t.Fatalf("human exit code = %d, want 2\n%s", human.exitCode, human.stdout)
	}

	jsonResult := runCheckConfig(t, dir, nil, "--json")
	if jsonResult.exitCode != human.exitCode {
		t.Fatalf("JSON exit code = %d, human exit code = %d", jsonResult.exitCode, human.exitCode)
	}

	report := decodeJSONReport(t, jsonResult.stdout)
	verdict, _ := report["verdict"].(string)
	if verdict != "degraded" {
		t.Fatalf("JSON verdict = %q, want degraded\n%s", verdict, jsonResult.stdout)
	}
	if !strings.Contains(human.stdout, "verdict: "+verdict) {
		t.Fatalf("human verdict does not match JSON verdict %q:\n%s", verdict, human.stdout)
	}

	counts, ok := report["counts"].(map[string]interface{})
	if !ok {
		t.Fatalf("JSON report has no counts object: %s", jsonResult.stdout)
	}
	if counts["warn"].(float64) != 1 {
		t.Fatalf("JSON warn count = %v, want 1: %s", counts["warn"], jsonResult.stdout)
	}
	if _, ok := report["areas"].(map[string]interface{}); !ok {
		t.Fatalf("JSON report has no areas object: %s", jsonResult.stdout)
	}
}

func TestCheckConfigDoesNotCreateMissingDirectory(t *testing.T) {
	parent := t.TempDir()
	missing := filepath.Join(parent, "configs")

	result := runCheckConfig(t, missing, nil)
	if result.exitCode != 0 {
		t.Fatalf("exit code = %d, want 0 for bootstrap-enabled missing dir\n%s\n%s",
			result.exitCode, result.stdout, result.stderr)
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("check mode created the missing config directory %s", missing)
	}

	refuse := runCheckConfig(t, missing, map[string]string{"CONFIG_AUTO_INIT": "false"})
	if refuse.exitCode != 1 {
		t.Fatalf("exit code with bootstrap disabled = %d, want 1\n%s", refuse.exitCode, refuse.stdout)
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("refusing check mode created the missing config directory %s", missing)
	}
}

func TestCheckConfigBindsNoPort(t *testing.T) {
	dir := t.TempDir()
	writeProcFile(t, dir, "api-keys.json", procValidKeys)

	port := freePort(t)
	result := runCheckConfig(t, dir, map[string]string{"PORT": port})
	if result.exitCode != 0 {
		t.Fatalf("exit code = %d, want 0\n%s", result.exitCode, result.stdout)
	}
	assertPortFree(t, port)
}

func TestServerStartupCleanServesAndStops(t *testing.T) {
	dir := t.TempDir()
	writeProcFile(t, dir, "api-keys.json", procValidKeys)
	writeProcFile(t, dir, "email-main.json", procValidEmail)

	proc := startServerProcess(t, dir, nil)
	proc.waitForHealth(t)

	request, err := http.NewRequest(http.MethodGet, "http://127.0.0.1:"+proc.port+"/api/v1/providers", nil)
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	request.Header.Set("X-API-Key", "nm_proc_key_0123456789abcdef")
	resp, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("GET providers: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET providers status = %d, want 200", resp.StatusCode)
	}

	if exit := proc.stop(t); exit != 0 {
		t.Fatalf("exit code = %d, want 0\nstdout:\n%s\nstderr:\n%s", exit, proc.stdout.String(), proc.stderr.String())
	}
	if !strings.Contains(proc.stdout.String(), "verdict: ok") {
		t.Fatalf("startup report does not say ok:\n%s", proc.stdout.String())
	}
}

func TestServerStartupInvalidProviderDegradesAndServes(t *testing.T) {
	dir := t.TempDir()
	writeProcFile(t, dir, "api-keys.json", procValidKeys)
	writeProcFile(t, dir, "bad.json", `{"id": "bad",`)

	proc := startServerProcess(t, dir, nil)
	proc.waitForHealth(t)

	if exit := proc.stop(t); exit != 0 {
		t.Fatalf("exit code = %d, want 0\nstdout:\n%s\nstderr:\n%s", exit, proc.stdout.String(), proc.stderr.String())
	}

	output := proc.stdout.String()
	for _, want := range []string{"verdict: degraded", "[error]", "bad.json", "provider skipped"} {
		if !strings.Contains(output, want) {
			t.Fatalf("startup output does not contain %q:\n%s", want, output)
		}
	}
}

func TestServerStartupInvalidKeyRefusesBeforeBinding(t *testing.T) {
	dir := t.TempDir()
	writeProcFile(t, dir, "api-keys.json", `{"keys": [`)

	port := freePort(t)
	cmd := exec.Command(serverBinary)
	cmd.Env = testEnv(dir, map[string]string{"PORT": port})
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if code := exitCodeOf(err); code != 1 {
		t.Fatalf("exit code = %d, want 1\nstdout:\n%s\nstderr:\n%s", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stdout.String(), "verdict: refuse") {
		t.Fatalf("stdout does not contain the refusal verdict:\n%s", stdout.String())
	}
	assertPortFree(t, port)

	dbPath := filepath.Join(dir, "..", "notimulti-test.db")
	if _, statErr := os.Stat(dbPath); !os.IsNotExist(statErr) {
		t.Fatalf("fatal startup opened the database at %s", dbPath)
	}
}

func TestServerStartupAppliesLegacyLimits(t *testing.T) {
	dir := t.TempDir()
	writeProcFile(t, dir, "api-keys.json", procValidKeys)
	writeProcFile(t, dir, "rate_limits.json", procLegacyLimits)

	proc := startServerProcess(t, dir, nil)
	proc.waitForHealth(t)

	first := authenticatedStatus(t, proc.port)
	second := authenticatedStatus(t, proc.port)
	if first != http.StatusOK {
		t.Fatalf("first request status = %d, want 200", first)
	}
	if second != http.StatusTooManyRequests {
		t.Fatalf("second request status = %d, want 429 from the legacy limits file", second)
	}

	if exit := proc.stop(t); exit != 0 {
		t.Fatalf("exit code = %d, want 0\nstdout:\n%s", exit, proc.stdout.String())
	}
	output := proc.stdout.String()
	if !strings.Contains(output, "rate_limits.json") || !strings.Contains(output, "rate-limits.json") {
		t.Fatalf("startup report does not warn about the legacy filename:\n%s", output)
	}
}

func TestServerStartupCanonicalLimitsWinOverLegacy(t *testing.T) {
	dir := t.TempDir()
	writeProcFile(t, dir, "api-keys.json", procValidKeys)
	writeProcFile(t, dir, "rate-limits.json", procCanonicalLimits)
	writeProcFile(t, dir, "rate_limits.json", procLegacyLimits)

	proc := startServerProcess(t, dir, nil)
	proc.waitForHealth(t)

	for i := 0; i < 2; i++ {
		if status := authenticatedStatus(t, proc.port); status != http.StatusOK {
			t.Fatalf("request %d status = %d, want 200 from the canonical 60/min limit", i+1, status)
		}
	}

	if exit := proc.stop(t); exit != 0 {
		t.Fatalf("exit code = %d, want 0", exit)
	}
	if !strings.Contains(proc.stdout.String(), "ignored") {
		t.Fatalf("startup report does not report the legacy file ignored:\n%s", proc.stdout.String())
	}
}

func authenticatedStatus(t *testing.T, port string) int {
	t.Helper()

	request, err := http.NewRequest(http.MethodGet, "http://127.0.0.1:"+port+"/api/v1/providers", nil)
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	request.Header.Set("X-API-Key", "nm_proc_key_0123456789abcdef")
	resp, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("GET providers: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	return resp.StatusCode
}

func TestServerJSONReportPrintedOnce(t *testing.T) {
	dir := t.TempDir()
	writeProcFile(t, dir, "api-keys.json", procValidKeys)
	writeProcFile(t, dir, "telegram-main.json", procValidTelegram)

	proc := startServerProcess(t, dir, nil, "--json")
	proc.waitForHealth(t)
	if exit := proc.stop(t); exit != 0 {
		t.Fatalf("exit code = %d, want 0\nstdout:\n%s", exit, proc.stdout.String())
	}

	reports := 0
	for _, line := range strings.Split(proc.stdout.String(), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var report map[string]interface{}
		if err := json.Unmarshal([]byte(line), &report); err != nil {
			continue
		}
		if _, ok := report["config_dir"]; ok {
			reports++
			if verdict, _ := report["verdict"].(string); verdict != "ok" {
				t.Fatalf("JSON report verdict = %q, want ok", verdict)
			}
		}
	}
	if reports != 1 {
		t.Fatalf("saw %d JSON reports, want exactly 1\nstdout:\n%s", reports, proc.stdout.String())
	}
}
