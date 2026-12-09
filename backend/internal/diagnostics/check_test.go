package diagnostics_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/developertyrone/notimulti/internal/diagnostics"
	"github.com/developertyrone/notimulti/internal/ratelimit"
)

const (
	validKeysJSON = `{
		"keys": [
			{"id": "cron", "key": "nm_cron_key_0123456789abcdef", "enabled": true, "admin": true}
		]
	}`
	validTelegramJSON = `{
		"id": "telegram-main",
		"type": "telegram",
		"enabled": true,
		"config": {"bot_token": "123:token", "default_chat_id": "42"}
	}`
	disabledKeyJSON = `{
		"keys": [
			{"id": "off", "key": "nm_off_key_0123456789abcdef", "enabled": false}
		]
	}`
	canonicalLimits = `{
		"api": {"default": {"requests_per_minute": 11, "burst": 3}},
		"providers": {"default": {"sends_per_minute": 7, "burst": 2}}
	}`
	legacyLimits = `{
		"api": {"default": {"requests_per_minute": 22, "burst": 4}},
		"providers": {"default": {"sends_per_minute": 9, "burst": 1}}
	}`
)

func writeDiagFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

type wantProblem struct {
	severity diagnostics.Severity
	area     diagnostics.Area
	file     string
	field    string
	message  []string
	effect   []string
}

func findProblem(problems []diagnostics.Problem, want wantProblem) *diagnostics.Problem {
	for i := range problems {
		problem := problems[i]
		if problem.Severity != want.severity || problem.Area != want.area {
			continue
		}
		if want.file != "" && problem.File != want.file {
			continue
		}
		if want.field != "" && problem.Field != want.field {
			continue
		}
		if !containsAll(problem.Message, want.message) || !containsAll(problem.Effect, want.effect) {
			continue
		}
		return &problems[i]
	}
	return nil
}

func containsAll(haystack string, needles []string) bool {
	for _, needle := range needles {
		if !strings.Contains(haystack, needle) {
			return false
		}
	}
	return true
}

func TestCheckDirectoryStates(t *testing.T) {
	tests := []struct {
		name            string
		bootstrap       bool
		bootstrapState  diagnostics.BootstrapState
		authDisabled    bool
		setup           func(t *testing.T, dir string)
		wantVerdict     diagnostics.Verdict
		wantExit        int
		wantCounts      diagnostics.Counts
		wantProblems    []wantProblem
		wantProviders   int
		wantAPILimit    int
		wantKeysDetail  []string
		wantLimitDetail []string
	}{
		{
			name:      "clean directory",
			bootstrap: true,
			setup: func(t *testing.T, dir string) {
				writeDiagFile(t, dir, "api-keys.json", validKeysJSON)
				writeDiagFile(t, dir, "telegram-main.json", validTelegramJSON)
				writeDiagFile(t, dir, "rate-limits.json", canonicalLimits)
			},
			wantVerdict:   diagnostics.VerdictOK,
			wantExit:      0,
			wantProblems:  nil,
			wantProviders: 1,
			wantAPILimit:  11,
		},
		{
			name:      "invalid provider is skipped",
			bootstrap: true,
			setup: func(t *testing.T, dir string) {
				writeDiagFile(t, dir, "api-keys.json", validKeysJSON)
				writeDiagFile(t, dir, "bad.json", `{"id": "bad",`)
			},
			wantVerdict: diagnostics.VerdictDegraded,
			wantExit:    2,
			wantCounts:  diagnostics.Counts{Error: 1},
			wantProblems: []wantProblem{{
				severity: diagnostics.SeverityError,
				area:     diagnostics.AreaProviders,
				file:     "bad.json",
				message:  []string{"valid JSON"},
				effect:   []string{"skipped"},
			}},
			wantProviders: 0,
		},
		{
			name:      "invalid key file",
			bootstrap: true,
			setup: func(t *testing.T, dir string) {
				writeDiagFile(t, dir, "api-keys.json", `{"keys": [`)
			},
			wantVerdict: diagnostics.VerdictRefuse,
			wantExit:    1,
			wantCounts:  diagnostics.Counts{Fatal: 1},
			wantProblems: []wantProblem{{
				severity: diagnostics.SeverityFatal,
				area:     diagnostics.AreaKeys,
				file:     "api-keys.json",
				message:  []string{"valid JSON"},
				effect:   []string{"refuses to start"},
			}},
		},
		{
			name:      "zero enabled keys refuses startup",
			bootstrap: true,
			setup: func(t *testing.T, dir string) {
				writeDiagFile(t, dir, "api-keys.json", disabledKeyJSON)
			},
			wantVerdict: diagnostics.VerdictRefuse,
			wantExit:    1,
			wantCounts:  diagnostics.Counts{Fatal: 1, Warn: 1},
			wantProblems: []wantProblem{
				{
					severity: diagnostics.SeverityFatal,
					area:     diagnostics.AreaKeys,
					file:     "api-keys.json",
					message:  []string{"no enabled API keys"},
					effect:   []string{"refuses to start"},
				},
				{
					severity: diagnostics.SeverityWarn,
					area:     diagnostics.AreaKeys,
					file:     "api-keys.json",
					message:  []string{"disabled"},
					effect:   []string{"skipped"},
				},
			},
		},
		{
			name:         "zero enabled keys is a warning when auth is disabled",
			bootstrap:    true,
			authDisabled: true,
			setup: func(t *testing.T, dir string) {
				writeDiagFile(t, dir, "api-keys.json", disabledKeyJSON)
			},
			wantVerdict: diagnostics.VerdictDegraded,
			wantExit:    2,
			wantCounts:  diagnostics.Counts{Warn: 2},
			wantProblems: []wantProblem{{
				severity: diagnostics.SeverityWarn,
				area:     diagnostics.AreaKeys,
				file:     "api-keys.json",
				message:  []string{"authentication is disabled"},
				effect:   []string{"without a key"},
			}},
		},
		{
			name:      "missing key file with bootstrap disabled",
			bootstrap: false,
			setup: func(t *testing.T, dir string) {
				writeDiagFile(t, dir, "telegram-main.json", validTelegramJSON)
			},
			wantVerdict: diagnostics.VerdictRefuse,
			wantExit:    1,
			wantCounts:  diagnostics.Counts{Fatal: 1},
			wantProblems: []wantProblem{{
				severity: diagnostics.SeverityFatal,
				area:     diagnostics.AreaKeys,
				file:     "api-keys.json",
				message:  []string{"missing"},
				effect:   []string{"refuses to start"},
			}},
			wantProviders: 1,
		},
		{
			name:      "missing key file with bootstrap enabled is not fatal",
			bootstrap: true,
			setup: func(t *testing.T, dir string) {
				writeDiagFile(t, dir, "telegram-main.json", validTelegramJSON)
			},
			wantVerdict:    diagnostics.VerdictOK,
			wantExit:       0,
			wantProviders:  1,
			wantKeysDetail: []string{"will be created"},
		},
		{
			name:           "bootstrap-created essentials are recorded as created",
			bootstrap:      true,
			bootstrapState: diagnostics.BootstrapState{Attempted: true, CreatedKeys: true, CreatedLimits: true},
			setup: func(t *testing.T, dir string) {
				writeDiagFile(t, dir, "api-keys.json", validKeysJSON)
				writeDiagFile(t, dir, "rate-limits.json", canonicalLimits)
			},
			wantVerdict:     diagnostics.VerdictOK,
			wantExit:        0,
			wantAPILimit:    11,
			wantKeysDetail:  []string{"1 enabled", "created"},
			wantLimitDetail: []string{"rate-limits.json", "created"},
		},
		{
			name:           "bootstrap write failure is a warning, not a fatal",
			bootstrap:      true,
			bootstrapState: diagnostics.BootstrapState{Attempted: true},
			setup: func(t *testing.T, dir string) {
				writeDiagFile(t, dir, "telegram-main.json", validTelegramJSON)
			},
			wantVerdict: diagnostics.VerdictDegraded,
			wantExit:    2,
			wantCounts:  diagnostics.Counts{Warn: 1},
			wantProblems: []wantProblem{{
				severity: diagnostics.SeverityWarn,
				area:     diagnostics.AreaKeys,
				file:     "api-keys.json",
				message:  []string{"bootstrap could not create"},
				effect:   []string{"503"},
			}},
			wantProviders:  1,
			wantKeysDetail: []string{"bootstrap failed"},
		},
		{
			name:      "near-miss key filename refuses and suppresses provider noise",
			bootstrap: true,
			setup: func(t *testing.T, dir string) {
				writeDiagFile(t, dir, "api_keys.json", validTelegramJSON)
			},
			wantVerdict: diagnostics.VerdictRefuse,
			wantExit:    1,
			wantCounts:  diagnostics.Counts{Fatal: 1},
			wantProblems: []wantProblem{{
				severity: diagnostics.SeverityFatal,
				area:     diagnostics.AreaKeys,
				file:     "api_keys.json",
				message:  []string{"api_keys.json", "api-keys.json"},
				effect:   []string{"refuses to start"},
			}},
			wantProviders: 0,
		},
		{
			name:      "stray near-miss beside canonical key file is a warning",
			bootstrap: true,
			setup: func(t *testing.T, dir string) {
				writeDiagFile(t, dir, "api-keys.json", validKeysJSON)
				writeDiagFile(t, dir, "api_keys.json", validTelegramJSON)
			},
			wantVerdict: diagnostics.VerdictDegraded,
			wantExit:    2,
			wantCounts:  diagnostics.Counts{Warn: 1},
			wantProblems: []wantProblem{{
				severity: diagnostics.SeverityWarn,
				area:     diagnostics.AreaFiles,
				file:     "api_keys.json",
				message:  []string{"unused", "api-keys.json"},
				effect:   []string{"ignored"},
			}},
		},
		{
			name:      "invalid canonical limits refuse startup",
			bootstrap: true,
			setup: func(t *testing.T, dir string) {
				writeDiagFile(t, dir, "api-keys.json", validKeysJSON)
				writeDiagFile(t, dir, "rate-limits.json", `{
					"api": {"default": {"requests_per_minute": 7000, "burst": 3}}
				}`)
			},
			wantVerdict: diagnostics.VerdictRefuse,
			wantExit:    1,
			wantCounts:  diagnostics.Counts{Fatal: 1},
			wantProblems: []wantProblem{{
				severity: diagnostics.SeverityFatal,
				area:     diagnostics.AreaLimits,
				file:     "rate-limits.json",
				field:    "api.default.requests_per_minute",
				message:  []string{"7000", "between 1 and 6000"},
				effect:   []string{"refuses to start"},
			}},
		},
		{
			name:      "legacy limits apply and warn",
			bootstrap: true,
			setup: func(t *testing.T, dir string) {
				writeDiagFile(t, dir, "api-keys.json", validKeysJSON)
				writeDiagFile(t, dir, "rate_limits.json", legacyLimits)
			},
			wantVerdict: diagnostics.VerdictDegraded,
			wantExit:    2,
			wantCounts:  diagnostics.Counts{Warn: 1},
			wantProblems: []wantProblem{{
				severity: diagnostics.SeverityWarn,
				area:     diagnostics.AreaLimits,
				file:     "rate_limits.json",
				message:  []string{"legacy", "rate-limits.json"},
			}},
			wantAPILimit: 22,
		},
		{
			name:      "canonical limits win over legacy",
			bootstrap: true,
			setup: func(t *testing.T, dir string) {
				writeDiagFile(t, dir, "api-keys.json", validKeysJSON)
				writeDiagFile(t, dir, "rate-limits.json", canonicalLimits)
				writeDiagFile(t, dir, "rate_limits.json", legacyLimits)
			},
			wantVerdict: diagnostics.VerdictDegraded,
			wantExit:    2,
			wantCounts:  diagnostics.Counts{Warn: 1},
			wantProblems: []wantProblem{{
				severity: diagnostics.SeverityWarn,
				area:     diagnostics.AreaLimits,
				file:     "rate_limits.json",
				message:  []string{"ignored", "rate-limits.json"},
			}},
			wantAPILimit: 11,
		},
		{
			name:      "duplicate provider ids refuse startup",
			bootstrap: true,
			setup: func(t *testing.T, dir string) {
				writeDiagFile(t, dir, "api-keys.json", validKeysJSON)
				writeDiagFile(t, dir, "a-provider.json", validTelegramJSON)
				writeDiagFile(t, dir, "b-provider.json", strings.ReplaceAll(validTelegramJSON, "123:token", "456:token"))
			},
			wantVerdict: diagnostics.VerdictRefuse,
			wantExit:    1,
			wantCounts:  diagnostics.Counts{Fatal: 1},
			wantProblems: []wantProblem{{
				severity: diagnostics.SeverityFatal,
				area:     diagnostics.AreaProviders,
				field:    "id",
				message:  []string{"duplicate", "telegram-main", "a-provider.json", "b-provider.json"},
				effect:   []string{"refuses to start"},
			}},
			wantProviders: 1,
		},
		{
			name:      "overrides naming unknown subjects warn but stay applied",
			bootstrap: true,
			setup: func(t *testing.T, dir string) {
				writeDiagFile(t, dir, "api-keys.json", validKeysJSON)
				writeDiagFile(t, dir, "telegram-main.json", validTelegramJSON)
				writeDiagFile(t, dir, "rate-limits.json", `{
					"api": {
						"default": {"requests_per_minute": 60, "burst": 10},
						"keys": {"ghost": {"requests_per_minute": 5, "burst": 1}}
					},
					"providers": {
						"default": {"sends_per_minute": 30, "burst": 10},
						"instances": {"ghost-provider": {"sends_per_minute": 5, "burst": 1}}
					}
				}`)
			},
			wantVerdict: diagnostics.VerdictDegraded,
			wantExit:    2,
			wantCounts:  diagnostics.Counts{Warn: 2},
			wantProblems: []wantProblem{
				{
					severity: diagnostics.SeverityWarn,
					area:     diagnostics.AreaLimits,
					file:     "rate-limits.json",
					field:    `api.keys."ghost"`,
					message:  []string{"names no configured, enabled key", "override ignored"},
				},
				{
					severity: diagnostics.SeverityWarn,
					area:     diagnostics.AreaLimits,
					file:     "rate-limits.json",
					field:    `providers.instances."ghost-provider"`,
					message:  []string{"names no configured, enabled provider", "override ignored"},
				},
			},
			wantProviders: 1,
			wantAPILimit:  60,
		},
		{
			name:      "disabled and empty key entries warn",
			bootstrap: true,
			setup: func(t *testing.T, dir string) {
				writeDiagFile(t, dir, "api-keys.json", `{
					"keys": [
						{"id": "active", "key": "nm_active_key_0123456789abcdef", "enabled": true},
						{"id": "off", "key": "nm_off_key_0123456789abcdef", "enabled": false},
						{"id": "empty", "key": "", "enabled": true}
					]
				}`)
			},
			wantVerdict: diagnostics.VerdictDegraded,
			wantExit:    2,
			wantCounts:  diagnostics.Counts{Warn: 2},
			wantProblems: []wantProblem{
				{
					severity: diagnostics.SeverityWarn,
					area:     diagnostics.AreaKeys,
					file:     "api-keys.json",
					message:  []string{"off", "disabled"},
				},
				{
					severity: diagnostics.SeverityWarn,
					area:     diagnostics.AreaKeys,
					file:     "api-keys.json",
					message:  []string{"empty", "empty key"},
				},
			},
		},
		{
			name:      "three simultaneous problems are all collected",
			bootstrap: true,
			setup: func(t *testing.T, dir string) {
				writeDiagFile(t, dir, "api-keys.json", validKeysJSON)
				writeDiagFile(t, dir, "a-provider.json", validTelegramJSON)
				writeDiagFile(t, dir, "b-provider.json", strings.ReplaceAll(validTelegramJSON, "123:token", "456:token"))
				writeDiagFile(t, dir, "bad.json", `{"id": "bad",`)
				writeDiagFile(t, dir, "rate_limits.json", `{
					"api": {
						"default": {"requests_per_minute": 60, "burst": 10},
						"keys": {"ghost": {"requests_per_minute": 5, "burst": 1}}
					}
				}`)
			},
			wantVerdict: diagnostics.VerdictRefuse,
			wantExit:    1,
			wantCounts:  diagnostics.Counts{Fatal: 1, Error: 1, Warn: 2},
			wantProblems: []wantProblem{
				{
					severity: diagnostics.SeverityFatal,
					area:     diagnostics.AreaProviders,
					field:    "id",
					message:  []string{"duplicate", "a-provider.json", "b-provider.json"},
				},
				{
					severity: diagnostics.SeverityError,
					area:     diagnostics.AreaProviders,
					file:     "bad.json",
				},
				{
					severity: diagnostics.SeverityWarn,
					area:     diagnostics.AreaLimits,
					file:     "rate_limits.json",
					message:  []string{"legacy"},
				},
				{
					severity: diagnostics.SeverityWarn,
					area:     diagnostics.AreaLimits,
					message:  []string{"override ignored"},
				},
			},
			wantProviders: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if tt.setup != nil {
				tt.setup(t, dir)
			}

			before := directorySnapshot(t, dir)

			result := diagnostics.Check(diagnostics.Options{
				ConfigDir:        dir,
				BootstrapEnabled: tt.bootstrap,
				Bootstrap:        tt.bootstrapState,
				AuthDisabled:     tt.authDisabled,
			})

			after := directorySnapshot(t, dir)
			if before != after {
				t.Fatalf("Check() modified the configuration directory:\nbefore: %s\nafter:  %s", before, after)
			}

			if result.Report.Verdict != tt.wantVerdict {
				t.Fatalf("verdict = %q, want %q (problems: %+v)", result.Report.Verdict, tt.wantVerdict, result.Report.Problems)
			}
			if got := result.Report.ExitCode(); got != tt.wantExit {
				t.Fatalf("ExitCode() = %d, want %d", got, tt.wantExit)
			}
			if result.Report.Counts != tt.wantCounts {
				t.Fatalf("counts = %+v, want %+v (problems: %+v)", result.Report.Counts, tt.wantCounts, result.Report.Problems)
			}
			for _, want := range tt.wantProblems {
				if findProblem(result.Report.Problems, want) == nil {
					t.Fatalf("missing problem %+v in %+v", want, result.Report.Problems)
				}
			}
			if len(result.Providers) != tt.wantProviders {
				t.Fatalf("Providers = %d configs, want %d (%+v)", len(result.Providers), tt.wantProviders, result.Providers)
			}
			for _, want := range tt.wantKeysDetail {
				detail := result.Report.Areas[diagnostics.AreaKeys].Detail
				if !strings.Contains(detail, want) {
					t.Fatalf("keys area detail = %q, want it to contain %q", detail, want)
				}
			}
			for _, want := range tt.wantLimitDetail {
				detail := result.Report.Areas[diagnostics.AreaLimits].Detail
				if !strings.Contains(detail, want) {
					t.Fatalf("limits area detail = %q, want it to contain %q", detail, want)
				}
			}
			if tt.wantAPILimit != 0 && result.Limits.API.Default.RequestsPerMinute != tt.wantAPILimit {
				t.Fatalf("API limit = %d, want %d", result.Limits.API.Default.RequestsPerMinute, tt.wantAPILimit)
			}
			if tt.wantAPILimit == 0 && result.Limits.API.Default.RequestsPerMinute != ratelimit.DefaultRequestsPerMinute {
				t.Fatalf("API limit = %d, want the built-in default %d", result.Limits.API.Default.RequestsPerMinute, ratelimit.DefaultRequestsPerMinute)
			}
		})
	}
}

func TestCheckMissingConfigDirDoesNotCreateIt(t *testing.T) {
	parent := t.TempDir()
	missing := filepath.Join(parent, "configs")

	result := diagnostics.Check(diagnostics.Options{ConfigDir: missing, BootstrapEnabled: true})
	if result.Report.Verdict != diagnostics.VerdictOK {
		t.Fatalf("verdict = %q, want ok (problems: %+v)", result.Report.Verdict, result.Report.Problems)
	}
	if result.Report.Areas[diagnostics.AreaKeys].Detail == "" {
		t.Fatal("keys area detail is empty; want it to say the file will be created")
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("Check() created the missing config directory (stat error: %v)", err)
	}

	refuse := diagnostics.Check(diagnostics.Options{ConfigDir: missing, BootstrapEnabled: false})
	if refuse.Report.Verdict != diagnostics.VerdictRefuse {
		t.Fatalf("verdict with bootstrap disabled = %q, want refuse", refuse.Report.Verdict)
	}
}

// directorySnapshot lists names and contents of every file so a write can be
// detected without relying on mtimes.
func directorySnapshot(t *testing.T, dir string) string {
	t.Helper()

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read dir: %v", err)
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
