package integration

import (
	"bufio"
	"bytes"
	"crypto/hmac"
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/developertyrone/notimulti/internal/api"
	"github.com/developertyrone/notimulti/internal/auth"
	"github.com/developertyrone/notimulti/internal/config"
	"github.com/developertyrone/notimulti/internal/providers"
	"github.com/developertyrone/notimulti/internal/storage"
)

type updateHarness struct {
	dir      string
	server   *httptest.Server
	registry *providers.Registry
	repo     *storage.Repository
}

func newUpdateHarness(t *testing.T, watcherOpts ...config.WatcherOption) *updateHarness {
	t.Helper()

	dir := t.TempDir()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	keyData, err := json.Marshal(map[string][]auth.Key{"keys": {
		{ID: "admin", Key: createAdminKey, Enabled: true, Admin: true},
		{ID: "send-only", Key: createSendOnlyKey, Enabled: true},
	}})
	if err != nil {
		t.Fatalf("marshal test key file: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, auth.KeyFileName), keyData, 0o600); err != nil {
		t.Fatalf("write test key file: %v", err)
	}

	store := auth.NewStore(filepath.Join(dir, auth.KeyFileName), logger)
	if err := store.Reload(); err != nil {
		t.Fatalf("load test keys: %v", err)
	}

	db, err := storage.InitDB(filepath.Join(dir, "notifications.db"))
	if err != nil {
		t.Fatalf("init test database: %v", err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Logf("close test database: %v", err)
		}
	})
	repo := storage.NewRepository(db.GetConn())

	registry := providers.NewRegistry()
	registry.SetLogger(logger)

	watcher, err := config.NewWatcher(dir, registry, logger, watcherOpts...)
	if err != nil {
		t.Fatalf("create watcher: %v", err)
	}
	watcher.Start()
	t.Cleanup(func() { stopWatcher(t, watcher) })

	router := api.SetupRouter(registry, repo, nil, "dev", store, false, api.WithProviderWriter(config.NewWriter(dir)))
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)

	return &updateHarness{dir: dir, server: server, registry: registry, repo: repo}
}

func (h *updateHarness) do(t *testing.T, method, path, apiKey string, payload any) (int, []byte, http.Header) {
	t.Helper()

	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal request body: %v", err)
		}
		body = bytes.NewReader(data)
	}

	req, err := http.NewRequest(method, h.server.URL+path, body)
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	if apiKey != "" {
		req.Header.Set("X-API-Key", apiKey)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("perform request: %v", err)
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			t.Fatalf("close response body: %v", err)
		}
	}()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	return resp.StatusCode, data, resp.Header
}

func (h *updateHarness) detail(t *testing.T, id string) map[string]interface{} {
	t.Helper()

	status, body, _ := h.do(t, http.MethodGet, "/api/v1/providers/"+id, createAdminKey, nil)
	if status != http.StatusOK {
		t.Fatalf("detail status = %d, want 200; body: %s", status, string(body))
	}

	var detail map[string]interface{}
	if err := json.Unmarshal(body, &detail); err != nil {
		t.Fatalf("decode provider detail from %q: %v", string(body), err)
	}
	return detail
}

func updateTelegramPayload(id, chatID, parseMode string, timeout float64) map[string]interface{} {
	return map[string]interface{}{
		"id":      id,
		"type":    "telegram",
		"enabled": true,
		"config": map[string]interface{}{
			"bot_token":       "",
			"default_chat_id": chatID,
			"parse_mode":      parseMode,
			"timeout_seconds": timeout,
		},
	}
}

func updateEmailPayload(id, host string, port int, password string) map[string]interface{} {
	return map[string]interface{}{
		"id":      id,
		"type":    "email",
		"enabled": true,
		"config": map[string]interface{}{
			"host":            host,
			"port":            port,
			"username":        "ops@example.com",
			"password":        password,
			"from":            "ops@example.com",
			"use_tls":         false,
			"timeout_seconds": 5,
		},
	}
}

func TestProviderUpdateEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	h := newUpdateHarness(t)

	status, body, _ := h.do(t, http.MethodPost, "/api/v1/providers", createAdminKey, telegramPayload("edit-telegram"))
	if status != http.StatusCreated {
		t.Fatalf("create status = %d, want 201; body: %s", status, string(body))
	}
	created := decodeCreateResponse(t, body)

	// The edit form omits the secret by sending an empty string.
	status, body, _ = h.do(t, http.MethodPut, "/api/v1/providers/edit-telegram", createAdminKey,
		updateTelegramPayload("edit-telegram", "555000111", "MarkdownV2", 7))
	if status != http.StatusOK {
		t.Fatalf("update status = %d, want 200; body: %s", status, string(body))
	}
	updated := decodeCreateResponse(t, body)
	if updated.ConfigChecksum == created.ConfigChecksum {
		t.Fatal("update checksum did not change")
	}
	if updated.Enabled != true || updated.Type != "telegram" {
		t.Fatalf("update response = %+v", updated)
	}

	path := filepath.Join(h.dir, "edit-telegram.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read updated config: %v", err)
	}
	var onDisk config.ProviderConfig
	if err := json.Unmarshal(data, &onDisk); err != nil {
		t.Fatalf("updated config is not valid JSON: %v", err)
	}
	if got := onDisk.Config["bot_token"]; got != "123456:test-bot-token" {
		t.Errorf("blank secret replaced the stored token: %v", got)
	}
	if got := onDisk.Config["default_chat_id"]; got != "555000111" {
		t.Errorf("default_chat_id = %v, want 555000111", got)
	}
	if got := onDisk.Config["parse_mode"]; got != "MarkdownV2" {
		t.Errorf("parse_mode = %v, want MarkdownV2", got)
	}

	// Applied means the watcher reloaded this exact checksum, not that the file
	// write returned.
	waitForCondition(t, 10*time.Second, "updated provider to be reloaded", func() bool {
		cached, err := h.registry.CachedStatus("edit-telegram")
		return err == nil && cached.Status.ConfigChecksum == updated.ConfigChecksum
	})

	detail := h.detail(t, "edit-telegram")
	if detail["config_checksum"] != updated.ConfigChecksum {
		t.Errorf("detail checksum = %v, want %q", detail["config_checksum"], updated.ConfigChecksum)
	}
	if detail["enabled"] != true {
		t.Errorf("detail enabled = %v, want true", detail["enabled"])
	}

	configValue, ok := detail["config"].(map[string]interface{})
	if !ok {
		t.Fatalf("detail config = %v, want an object", detail["config"])
	}
	if configValue["default_chat_id"] != "555000111" {
		t.Errorf("detail default_chat_id = %v, want 555000111", configValue["default_chat_id"])
	}
	if token, ok := configValue["bot_token"].(string); !ok || token == "123456:test-bot-token" {
		t.Errorf("detail bot_token = %v, want a masked placeholder", configValue["bot_token"])
	}
	if strings.Contains(string(body), "123456:test-bot-token") {
		t.Error("update response leaked the bot token")
	}
}

func TestProviderUpdateSecretReplacementViaTestSend(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	stub := newSMTPAuthStub(t)
	host, port := stub.hostPort(t)
	stub.setPassword("old-smtp-secret")

	h := newUpdateHarness(t)
	create := emailPayload("edit-email")
	createConfig := create["config"].(map[string]interface{})
	createConfig["host"] = host
	createConfig["port"] = port
	createConfig["password"] = "old-smtp-secret"
	createConfig["use_tls"] = false

	status, body, _ := h.do(t, http.MethodPost, "/api/v1/providers", createAdminKey, create)
	if status != http.StatusCreated {
		t.Fatalf("create status = %d, want 201; body: %s", status, string(body))
	}
	created := decodeCreateResponse(t, body)
	waitForCondition(t, 10*time.Second, "email provider to be reloaded", func() bool {
		cached, err := h.registry.CachedStatus("edit-email")
		return err == nil && cached.Status.ConfigChecksum == created.ConfigChecksum
	})

	// Blank password keeps the stored value.
	status, body, _ = h.do(t, http.MethodPut, "/api/v1/providers/edit-email", createAdminKey,
		updateEmailPayload("edit-email", host, port, ""))
	if status != http.StatusOK {
		t.Fatalf("blank-secret update status = %d, want 200; body: %s", status, string(body))
	}
	kept := decodeCreateResponse(t, body)
	waitForCondition(t, 10*time.Second, "blank-secret update to be reloaded", func() bool {
		cached, err := h.registry.CachedStatus("edit-email")
		return err == nil && cached.Status.ConfigChecksum == kept.ConfigChecksum
	})

	data, err := os.ReadFile(filepath.Join(h.dir, "edit-email.json"))
	if err != nil {
		t.Fatalf("read config after blank-secret update: %v", err)
	}
	var onDisk config.ProviderConfig
	if err := json.Unmarshal(data, &onDisk); err != nil {
		t.Fatalf("config is not valid JSON: %v", err)
	}
	if got := onDisk.Config["password"]; got != "old-smtp-secret" {
		t.Fatalf("blank password did not keep the stored value: %v", got)
	}

	// A typed secret replaces it; the subsequent test send only succeeds when
	// the reloaded provider authenticates with the new password.
	status, body, _ = h.do(t, http.MethodPut, "/api/v1/providers/edit-email", createAdminKey,
		updateEmailPayload("edit-email", host, port, "new-smtp-secret"))
	if status != http.StatusOK {
		t.Fatalf("secret update status = %d, want 200; body: %s", status, string(body))
	}
	replaced := decodeCreateResponse(t, body)
	waitForCondition(t, 10*time.Second, "secret replacement to be reloaded", func() bool {
		cached, err := h.registry.CachedStatus("edit-email")
		return err == nil && cached.Status.ConfigChecksum == replaced.ConfigChecksum
	})

	if got := stub.messageCount(); got != 0 {
		t.Fatalf("test send ran before the provider was reloaded; stub saw %d messages", got)
	}
	stub.setPassword("new-smtp-secret")

	status, body, _ = h.do(t, http.MethodPost, "/api/v1/providers/edit-email/test", createAdminKey, nil)
	if status != http.StatusOK {
		t.Fatalf("test send status = %d, want 200; body: %s", status, string(body))
	}
	var testResult map[string]interface{}
	if err := json.Unmarshal(body, &testResult); err != nil {
		t.Fatalf("decode test result: %v", err)
	}
	if testResult["result"] != "success" {
		t.Fatalf("test send result = %v, want success; body: %s", testResult["result"], string(body))
	}
	if got := stub.messageCount(); got != 1 {
		t.Errorf("SMTP stub saw %d messages, want 1", got)
	}

	detailBody, _ := json.Marshal(h.detail(t, "edit-email"))
	if strings.Contains(string(detailBody), "new-smtp-secret") || strings.Contains(string(detailBody), "old-smtp-secret") {
		t.Error("provider detail leaked an SMTP password")
	}
}

func TestProviderToggleStopsAndResumesDelivery(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	h := newUpdateHarness(t)

	status, body, _ := h.do(t, http.MethodPost, "/api/v1/providers", createAdminKey, telegramPayload("toggle-telegram"))
	if status != http.StatusCreated {
		t.Fatalf("create status = %d, want 201; body: %s", status, string(body))
	}
	created := decodeCreateResponse(t, body)
	waitForCondition(t, 10*time.Second, "provider to be reloaded", func() bool {
		cached, err := h.registry.CachedStatus("toggle-telegram")
		return err == nil && cached.Status.ConfigChecksum == created.ConfigChecksum
	})

	status, body, _ = h.do(t, http.MethodPatch, "/api/v1/providers/toggle-telegram", createAdminKey,
		map[string]interface{}{"enabled": false})
	if status != http.StatusOK {
		t.Fatalf("disable status = %d, want 200; body: %s", status, string(body))
	}
	disabled := decodeCreateResponse(t, body)
	if disabled.Enabled {
		t.Fatal("disable response says enabled")
	}
	if disabled.ConfigChecksum == created.ConfigChecksum {
		t.Fatal("disable checksum did not change")
	}

	waitForCondition(t, 10*time.Second, "disabled provider to be applied by the watcher", func() bool {
		detail := h.detail(t, "toggle-telegram")
		return detail["status"] == providers.StatusDisabled &&
			detail["config_checksum"] == disabled.ConfigChecksum
	})

	// Delivery is stopped: the disabled provider is not registered, so the send
	// endpoint refuses it.
	status, body, _ = h.do(t, http.MethodPost, "/api/v1/notifications", createAdminKey, map[string]interface{}{
		"provider_id": "toggle-telegram",
		"recipient":   "123456",
		"message":     "must not be accepted while disabled",
	})
	if status != http.StatusNotFound {
		t.Fatalf("send while disabled status = %d, want 404; body: %s", status, string(body))
	}

	status, body, _ = h.do(t, http.MethodPatch, "/api/v1/providers/toggle-telegram", createAdminKey,
		map[string]interface{}{"enabled": true})
	if status != http.StatusOK {
		t.Fatalf("enable status = %d, want 200; body: %s", status, string(body))
	}
	enabled := decodeCreateResponse(t, body)
	if !enabled.Enabled {
		t.Fatal("enable response says disabled")
	}

	waitForCondition(t, 10*time.Second, "re-enabled provider to be reloaded", func() bool {
		cached, err := h.registry.CachedStatus("toggle-telegram")
		return err == nil && cached.Status.ConfigChecksum == enabled.ConfigChecksum
	})

	// Delivery resumes: the send endpoint accepts work for the provider again.
	status, body, _ = h.do(t, http.MethodPost, "/api/v1/notifications", createAdminKey, map[string]interface{}{
		"provider_id": "toggle-telegram",
		"recipient":   "123456",
		"message":     "accepted after re-enable",
	})
	if status != http.StatusCreated {
		t.Fatalf("send after re-enable status = %d, want 201; body: %s", status, string(body))
	}
}

func TestProviderUpdateRejectsImmutableFields(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	h := newUpdateHarness(t)
	status, body, _ := h.do(t, http.MethodPost, "/api/v1/providers", createAdminKey, telegramPayload("immutable-fields"))
	if status != http.StatusCreated {
		t.Fatalf("create status = %d, want 201; body: %s", status, string(body))
	}

	path := filepath.Join(h.dir, "immutable-fields.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read original config: %v", err)
	}

	tests := []struct {
		name       string
		method     string
		path       string
		payload    map[string]interface{}
		wantStatus int
		wantField  string
	}{
		{
			name:   "changed id",
			method: http.MethodPut,
			path:   "/api/v1/providers/immutable-fields",
			payload: map[string]interface{}{
				"id":      "renamed-provider",
				"type":    "telegram",
				"enabled": true,
				"config":  telegramPayload("ignored")["config"],
			},
			wantStatus: http.StatusBadRequest,
			wantField:  "id",
		},
		{
			name:   "changed type",
			method: http.MethodPut,
			path:   "/api/v1/providers/immutable-fields",
			payload: map[string]interface{}{
				"id":      "immutable-fields",
				"type":    "email",
				"enabled": true,
				"config":  emailPayload("ignored")["config"],
			},
			wantStatus: http.StatusBadRequest,
			wantField:  "type",
		},
		{
			name:   "missing config",
			method: http.MethodPut,
			path:   "/api/v1/providers/immutable-fields",
			payload: map[string]interface{}{
				"id":      "immutable-fields",
				"type":    "telegram",
				"enabled": true,
			},
			wantStatus: http.StatusBadRequest,
			wantField:  "config",
		},
		{
			name:       "patch without enabled",
			method:     http.MethodPatch,
			path:       "/api/v1/providers/immutable-fields",
			payload:    map[string]interface{}{},
			wantStatus: http.StatusBadRequest,
			wantField:  "enabled",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, body, _ := h.do(t, tt.method, tt.path, createAdminKey, tt.payload)
			if status != tt.wantStatus {
				t.Fatalf("status = %d, want %d; body: %s", status, tt.wantStatus, string(body))
			}

			envelope := decodeErrorEnvelope(t, body)
			if envelope.Error != "validation failed" {
				t.Errorf("error = %q, want validation failed", envelope.Error)
			}
			if len(envelope.Details) == 0 || envelope.Details[0].Field != tt.wantField {
				t.Errorf("details = %+v, want field %q", envelope.Details, tt.wantField)
			}
		})
	}

	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config after rejected updates: %v", err)
	}
	if string(before) != string(after) {
		t.Error("a rejected update modified the config file")
	}

	status, body, _ = h.do(t, http.MethodPut, "/api/v1/providers/unknown-provider", createAdminKey,
		updateTelegramPayload("unknown-provider", "123", "HTML", 5))
	if status != http.StatusNotFound {
		t.Fatalf("unknown provider status = %d, want 404; body: %s", status, string(body))
	}
}

func TestProviderUpdateAuthorization(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	h := newUpdateHarness(t)
	status, body, _ := h.do(t, http.MethodPost, "/api/v1/providers", createAdminKey, telegramPayload("auth-update"))
	if status != http.StatusCreated {
		t.Fatalf("create status = %d, want 201; body: %s", status, string(body))
	}

	path := filepath.Join(h.dir, "auth-update.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read original config: %v", err)
	}

	t.Run("send-only key is forbidden on update", func(t *testing.T) {
		status, body, header := h.do(t, http.MethodPut, "/api/v1/providers/auth-update", createSendOnlyKey,
			updateTelegramPayload("auth-update", "999", "HTML", 5))
		if status != http.StatusForbidden {
			t.Fatalf("status = %d, want 403; body: %s", status, string(body))
		}
		if got := decodeErrorEnvelope(t, body).Error; got != "admin key required" {
			t.Errorf("error = %q, want admin key required", got)
		}
		if got := header.Get("WWW-Authenticate"); got != "" {
			t.Errorf("WWW-Authenticate = %q on 403, want empty", got)
		}
	})

	t.Run("send-only key is forbidden on toggle", func(t *testing.T) {
		status, body, _ := h.do(t, http.MethodPatch, "/api/v1/providers/auth-update", createSendOnlyKey,
			map[string]interface{}{"enabled": false})
		if status != http.StatusForbidden {
			t.Fatalf("status = %d, want 403; body: %s", status, string(body))
		}
		if got := decodeErrorEnvelope(t, body).Error; got != "admin key required" {
			t.Errorf("error = %q, want admin key required", got)
		}
	})

	t.Run("missing key is unauthorized", func(t *testing.T) {
		status, body, _ := h.do(t, http.MethodPut, "/api/v1/providers/auth-update", "",
			updateTelegramPayload("auth-update", "999", "HTML", 5))
		if status != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401; body: %s", status, string(body))
		}
		if got := decodeErrorEnvelope(t, body).Error; got != "invalid or missing API key" {
			t.Errorf("error = %q, want invalid or missing API key", got)
		}
	})

	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config after forbidden updates: %v", err)
	}
	if string(before) != string(after) {
		t.Error("a forbidden update modified the config file")
	}
}

func TestProviderUpdateReloadFailureReportsServerText(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	// A long debounce keeps the corrupt write and the watcher's read ordered:
	// both writes land well inside one debounce window, so the watcher never
	// reads (and applies) the intermediate valid update.
	h := newUpdateHarness(t, config.WithDebounce(5*time.Second))
	status, body, _ := h.do(t, http.MethodPost, "/api/v1/providers", createAdminKey, telegramPayload("reload-failure"))
	if status != http.StatusCreated {
		t.Fatalf("create status = %d, want 201; body: %s", status, string(body))
	}
	created := decodeCreateResponse(t, body)
	waitForCondition(t, 10*time.Second, "original provider to be reloaded", func() bool {
		cached, err := h.registry.CachedStatus("reload-failure")
		return err == nil && cached.Status.ConfigChecksum == created.ConfigChecksum
	})

	status, body, _ = h.do(t, http.MethodPut, "/api/v1/providers/reload-failure", createAdminKey,
		updateTelegramPayload("reload-failure", "777000111", "HTML", 5))
	if status != http.StatusOK {
		t.Fatalf("update status = %d, want 200; body: %s", status, string(body))
	}
	updated := decodeCreateResponse(t, body)

	// Simulate validation drift between the write and the watcher's debounced
	// read: the file becomes unloadable, so the change can never be applied.
	path := filepath.Join(h.dir, "reload-failure.json")
	if err := os.WriteFile(path, []byte(`{"id":"reload-failure",`), 0o600); err != nil {
		t.Fatalf("corrupt config file: %v", err)
	}

	waitForCondition(t, 10*time.Second, "watcher to record the reload failure", func() bool {
		detail := h.detail(t, "reload-failure")
		message, _ := detail["reload_error"].(string)
		return message != ""
	})

	detail := h.detail(t, "reload-failure")
	message, _ := detail["reload_error"].(string)
	if message == "" {
		t.Fatal("detail has no reload_error after a failed reload")
	}
	if !strings.Contains(message, "parse JSON") {
		t.Errorf("reload_error = %q, want the loader's parse failure text", message)
	}
	if detail["config_checksum"] == updated.ConfigChecksum {
		t.Error("detail claims the unreloadable checksum was applied")
	}
	if detail["config_checksum"] != created.ConfigChecksum {
		t.Errorf("detail checksum = %v, want the last applied checksum %q", detail["config_checksum"], created.ConfigChecksum)
	}
}

// smtpAuthStub is a minimal SMTP server that requires AUTH PLAIN or LOGIN and
// records delivered messages. It lets the update test prove that a typed secret
// replaced the stored one by sending a test notification through it.
type smtpAuthStub struct {
	listener net.Listener

	mu       sync.Mutex
	password string
	messages []string
}

func newSMTPAuthStub(t *testing.T) *smtpAuthStub {
	t.Helper()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen for SMTP stub: %v", err)
	}

	stub := &smtpAuthStub{listener: listener}
	go stub.accept()
	t.Cleanup(func() {
		_ = listener.Close()
	})
	return stub
}

func (s *smtpAuthStub) hostPort(t *testing.T) (string, int) {
	t.Helper()

	addr, ok := s.listener.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("unexpected listener address type %T", s.listener.Addr())
	}
	return addr.IP.String(), addr.Port
}

func (s *smtpAuthStub) setPassword(password string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.password = password
}

func (s *smtpAuthStub) messageCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.messages)
}

func (s *smtpAuthStub) accepts(password string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.password == password
}

func (s *smtpAuthStub) currentPassword() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.password
}

func (s *smtpAuthStub) accept() {
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return
		}
		go s.handle(conn)
	}
}

func (s *smtpAuthStub) handle(conn net.Conn) {
	defer func() {
		_ = conn.Close()
	}()

	reader := bufio.NewReader(conn)
	writer := bufio.NewWriter(conn)
	writeLine := func(line string) bool {
		if _, err := writer.WriteString(line + "\r\n"); err != nil {
			return false
		}
		return writer.Flush() == nil
	}

	if !writeLine("220 stub ESMTP") {
		return
	}

	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		upper := strings.ToUpper(line)

		switch {
		case strings.HasPrefix(upper, "EHLO"):
			if !writeLine("250-stub") || !writeLine("250-AUTH CRAM-MD5 PLAIN LOGIN") || !writeLine("250 8BITMIME") {
				return
			}
		case strings.HasPrefix(upper, "HELO"):
			if !writeLine("250 stub") {
				return
			}
		case strings.HasPrefix(upper, "NOOP"), strings.HasPrefix(upper, "RSET"):
			if !writeLine("250 OK") {
				return
			}
		case strings.HasPrefix(upper, "QUIT"):
			_ = writeLine("221 Bye")
			return
		case strings.HasPrefix(upper, "AUTH CRAM-MD5"):
			if !s.handleCramMD5Auth(reader, writeLine) {
				return
			}
		case strings.HasPrefix(upper, "AUTH PLAIN"):
			if !s.handlePlainAuth(reader, writeLine, line) {
				return
			}
		case strings.HasPrefix(upper, "AUTH LOGIN"):
			if !s.handleLoginAuth(reader, writeLine, line) {
				return
			}
		case strings.HasPrefix(upper, "MAIL FROM:"), strings.HasPrefix(upper, "RCPT TO:"):
			if !writeLine("250 2.1.0 OK") {
				return
			}
		case upper == "DATA":
			if !writeLine("354 End data with <CR><LF>.<CR><LF>") {
				return
			}
			body, ok := readSMTPData(reader)
			if !ok {
				return
			}
			if !writeLine("250 2.0.0 Queued") {
				return
			}
			s.mu.Lock()
			s.messages = append(s.messages, body)
			s.mu.Unlock()
		default:
			if !writeLine("500 5.5.1 Unknown command") {
				return
			}
		}
	}
}

func (s *smtpAuthStub) handleCramMD5Auth(reader *bufio.Reader, writeLine func(string) bool) bool {
	challenge := "<challenge@stub>"
	if !writeLine("334 " + base64.StdEncoding.EncodeToString([]byte(challenge))) {
		return false
	}
	response, err := reader.ReadString('\n')
	if err != nil {
		return false
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(response))
	if err != nil {
		return writeLine("535 5.7.8 malformed credentials")
	}

	parts := strings.Fields(string(decoded))
	if len(parts) != 2 {
		return writeLine("535 5.7.8 malformed credentials")
	}

	mac := hmac.New(md5.New, []byte(s.currentPassword()))
	if _, err := mac.Write([]byte(challenge)); err != nil {
		return writeLine("535 5.7.8 authentication failed")
	}
	if !hmac.Equal([]byte(parts[1]), []byte(hex.EncodeToString(mac.Sum(nil)))) {
		return writeLine("535 5.7.8 authentication failed")
	}
	return writeLine("235 2.7.0 Authentication successful")
}

func (s *smtpAuthStub) handlePlainAuth(reader *bufio.Reader, writeLine func(string) bool, line string) bool {
	fields := strings.Fields(line)
	var encoded string
	if len(fields) >= 3 {
		encoded = fields[2]
	} else {
		if !writeLine("334 ") {
			return false
		}
		response, err := reader.ReadString('\n')
		if err != nil {
			return false
		}
		encoded = strings.TrimSpace(response)
	}

	decoded, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return writeLine("535 5.7.8 malformed credentials")
	}
	parts := strings.Split(string(decoded), "\x00")
	if len(parts) != 3 || !s.accepts(parts[2]) {
		return writeLine("535 5.7.8 authentication failed")
	}
	return writeLine("235 2.7.0 Authentication successful")
}

func (s *smtpAuthStub) handleLoginAuth(reader *bufio.Reader, writeLine func(string) bool, line string) bool {
	fields := strings.Fields(line)
	var encodedPassword string
	if len(fields) >= 3 {
		// AUTH LOGIN <base64-username>: prompt only for the password.
		if !writeLine("334 UGFzc3dvcmQ6") {
			return false
		}
		response, err := reader.ReadString('\n')
		if err != nil {
			return false
		}
		encodedPassword = strings.TrimSpace(response)
	} else {
		if !writeLine("334 VXNlcm5hbWU6") {
			return false
		}
		if _, err := reader.ReadString('\n'); err != nil {
			return false
		}
		if !writeLine("334 UGFzc3dvcmQ6") {
			return false
		}
		response, err := reader.ReadString('\n')
		if err != nil {
			return false
		}
		encodedPassword = strings.TrimSpace(response)
	}

	password, err := base64.StdEncoding.DecodeString(encodedPassword)
	if err != nil || !s.accepts(string(password)) {
		return writeLine("535 5.7.8 authentication failed")
	}
	return writeLine("235 2.7.0 Authentication successful")
}

func readSMTPData(reader *bufio.Reader) (string, bool) {
	var body strings.Builder
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return "", false
		}
		if strings.TrimRight(line, "\r\n") == "." {
			return body.String(), true
		}
		body.WriteString(line)
	}
}
