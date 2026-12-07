package integration

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/developertyrone/notimulti/internal/api"
	"github.com/developertyrone/notimulti/internal/auth"
	"github.com/developertyrone/notimulti/internal/config"
	"github.com/developertyrone/notimulti/internal/providers"
)

const (
	createAdminKey    = "nm_create_admin_key_0123456789abcdef"
	createSendOnlyKey = "nm_create_send_only_0123456789abcdef"
)

type createHarness struct {
	dir      string
	server   *httptest.Server
	registry *providers.Registry
}

type fieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

type createResponse struct {
	ID             string `json:"id"`
	Type           string `json:"type"`
	Enabled        bool   `json:"enabled"`
	ConfigChecksum string `json:"config_checksum"`
}

type errorEnvelope struct {
	Error   string       `json:"error"`
	Details []fieldError `json:"details"`
}

func newCreateHarness(t *testing.T) *createHarness {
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

	registry := providers.NewRegistry()
	registry.SetLogger(logger)

	watcher, err := config.NewWatcher(dir, registry, logger)
	if err != nil {
		t.Fatalf("create watcher: %v", err)
	}
	watcher.Start()
	t.Cleanup(func() { stopWatcher(t, watcher) })

	router := api.SetupRouter(registry, nil, nil, "dev", store, false, api.WithProviderWriter(config.NewWriter(dir)))
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)

	return &createHarness{dir: dir, server: server, registry: registry}
}

func (h *createHarness) do(t *testing.T, method, path, apiKey string, payload any) (int, []byte, http.Header) {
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

func (h *createHarness) providerFiles(t *testing.T) []string {
	t.Helper()

	files, err := filepath.Glob(filepath.Join(h.dir, "*.json"))
	if err != nil {
		t.Fatalf("list config files: %v", err)
	}

	providerFiles := make([]string, 0, len(files))
	for _, file := range files {
		if filepath.Base(file) == auth.KeyFileName {
			continue
		}
		providerFiles = append(providerFiles, file)
	}
	return providerFiles
}

func decodeErrorEnvelope(t *testing.T, body []byte) errorEnvelope {
	t.Helper()

	var envelope errorEnvelope
	if err := json.Unmarshal(body, &envelope); err != nil {
		t.Fatalf("decode error envelope from %q: %v", string(body), err)
	}
	return envelope
}

func decodeCreateResponse(t *testing.T, body []byte) createResponse {
	t.Helper()

	var created createResponse
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatalf("decode create response from %q: %v", string(body), err)
	}
	return created
}

func telegramPayload(id string) map[string]interface{} {
	return map[string]interface{}{
		"id":      id,
		"type":    "telegram",
		"enabled": true,
		"config": map[string]interface{}{
			"bot_token":       "123456:test-bot-token",
			"default_chat_id": "987654321",
			"parse_mode":      "HTML",
			"timeout_seconds": 5,
		},
	}
}

func emailPayload(id string) map[string]interface{} {
	return map[string]interface{}{
		"id":      id,
		"type":    "email",
		"enabled": true,
		"config": map[string]interface{}{
			"host":            "smtp.example.com",
			"port":            587,
			"username":        "ops@example.com",
			"password":        "smtp-secret-password",
			"from":            "ops@example.com",
			"use_tls":         true,
			"timeout_seconds": 10,
		},
	}
}

func TestProviderCreateTelegramEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	h := newCreateHarness(t)
	status, body, _ := h.do(t, http.MethodPost, "/api/v1/providers", createAdminKey, telegramPayload("ops-telegram"))
	if status != http.StatusCreated {
		t.Fatalf("create status = %d, want 201; body: %s", status, string(body))
	}

	created := decodeCreateResponse(t, body)
	if created.ID != "ops-telegram" || created.Type != "telegram" || !created.Enabled {
		t.Fatalf("create response = %+v", created)
	}
	if created.ConfigChecksum == "" {
		t.Fatal("create response has no config_checksum")
	}
	if strings.Contains(string(body), "123456:test-bot-token") {
		t.Fatal("create response leaked the bot token")
	}

	path := filepath.Join(h.dir, "ops-telegram.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read written config: %v", err)
	}
	var onDisk config.ProviderConfig
	if err := json.Unmarshal(data, &onDisk); err != nil {
		t.Fatalf("written config is not valid JSON: %v", err)
	}
	if onDisk.Config["bot_token"] != "123456:test-bot-token" {
		t.Errorf("written bot_token = %v", onDisk.Config["bot_token"])
	}
	if onDisk.Config["default_chat_id"] != "987654321" {
		t.Errorf("written default_chat_id = %v", onDisk.Config["default_chat_id"])
	}

	// The watcher is the only thing that makes the write effective: wait for it
	// to reload the file into the registry before asking the read endpoint.
	waitForCondition(t, 10*time.Second, "telegram provider to be reloaded by the watcher", func() bool {
		cached, err := h.registry.CachedStatus("ops-telegram")
		return err == nil && cached.Status.ConfigChecksum == created.ConfigChecksum
	})

	status, listBody, _ := h.do(t, http.MethodGet, "/api/v1/providers", createAdminKey, nil)
	if status != http.StatusOK {
		t.Fatalf("list status = %d, want 200; body: %s", status, string(listBody))
	}
	var list struct {
		Providers []map[string]interface{} `json:"providers"`
	}
	if err := json.Unmarshal(listBody, &list); err != nil {
		t.Fatalf("decode provider list: %v", err)
	}
	found := false
	for _, provider := range list.Providers {
		if provider["id"] == "ops-telegram" {
			found = true
		}
	}
	if !found {
		t.Fatalf("GET /providers does not list ops-telegram: %s", string(listBody))
	}
	if strings.Contains(string(listBody), "123456:test-bot-token") {
		t.Fatal("GET /providers leaked the bot token")
	}

	status, detailBody, _ := h.do(t, http.MethodGet, "/api/v1/providers/ops-telegram", createAdminKey, nil)
	if status != http.StatusOK {
		t.Fatalf("detail status = %d, want 200; body: %s", status, string(detailBody))
	}
	var detail map[string]interface{}
	if err := json.Unmarshal(detailBody, &detail); err != nil {
		t.Fatalf("decode provider detail: %v", err)
	}
	if detail["config_checksum"] != created.ConfigChecksum {
		t.Errorf("detail checksum = %v, want %q", detail["config_checksum"], created.ConfigChecksum)
	}
}

func TestProviderCreateEmailEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	h := newCreateHarness(t)
	status, body, _ := h.do(t, http.MethodPost, "/api/v1/providers", createAdminKey, emailPayload("ops-email"))
	if status != http.StatusCreated {
		t.Fatalf("create status = %d, want 201; body: %s", status, string(body))
	}

	created := decodeCreateResponse(t, body)
	if created.ID != "ops-email" || created.Type != "email" || !created.Enabled {
		t.Fatalf("create response = %+v", created)
	}
	if strings.Contains(string(body), "smtp-secret-password") {
		t.Fatal("create response leaked the SMTP password")
	}

	path := filepath.Join(h.dir, "ops-email.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read written config: %v", err)
	}
	var onDisk config.ProviderConfig
	if err := json.Unmarshal(data, &onDisk); err != nil {
		t.Fatalf("written config is not valid JSON: %v", err)
	}
	wantFields := map[string]interface{}{
		"host":            "smtp.example.com",
		"port":            float64(587),
		"username":        "ops@example.com",
		"password":        "smtp-secret-password",
		"from":            "ops@example.com",
		"use_tls":         true,
		"timeout_seconds": float64(10),
	}
	for field, want := range wantFields {
		if onDisk.Config[field] != want {
			t.Errorf("written %s = %v, want %v", field, onDisk.Config[field], want)
		}
	}

	waitForCondition(t, 10*time.Second, "email provider to be reloaded by the watcher", func() bool {
		cached, err := h.registry.CachedStatus("ops-email")
		return err == nil && cached.Status.ConfigChecksum == created.ConfigChecksum
	})

	status, listBody, _ := h.do(t, http.MethodGet, "/api/v1/providers", createAdminKey, nil)
	if status != http.StatusOK {
		t.Fatalf("list status = %d, want 200; body: %s", status, string(listBody))
	}
	if !strings.Contains(string(listBody), `"ops-email"`) {
		t.Fatalf("GET /providers does not list ops-email: %s", string(listBody))
	}
	if strings.Contains(string(listBody), "smtp-secret-password") {
		t.Fatal("GET /providers leaked the SMTP password")
	}
}

func TestProviderCreateValidation(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	tests := []struct {
		name      string
		payload   map[string]interface{}
		wantField string
	}{
		{
			name: "email port out of range",
			payload: func() map[string]interface{} {
				p := emailPayload("bad-port")
				p["config"].(map[string]interface{})["port"] = 70000
				return p
			}(),
			wantField: "port",
		},
		{
			name: "malformed telegram chat id",
			payload: func() map[string]interface{} {
				p := telegramPayload("bad-chat")
				p["config"].(map[string]interface{})["default_chat_id"] = "not-a-number"
				return p
			}(),
			wantField: "default_chat_id",
		},
		{
			name: "missing required telegram token",
			payload: func() map[string]interface{} {
				p := telegramPayload("missing-token")
				delete(p["config"].(map[string]interface{}), "bot_token")
				return p
			}(),
			wantField: "bot_token",
		},
		{
			name: "missing required email username",
			payload: func() map[string]interface{} {
				p := emailPayload("missing-username")
				delete(p["config"].(map[string]interface{}), "username")
				return p
			}(),
			wantField: "username",
		},
		{
			name:      "invalid id",
			payload:   telegramPayload("Bad_ID"),
			wantField: "id",
		},
		{
			name: "unsupported type",
			payload: map[string]interface{}{
				"id":      "sms-provider",
				"type":    "sms",
				"enabled": true,
				"config":  map[string]interface{}{},
			},
			wantField: "type",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newCreateHarness(t)

			status, body, _ := h.do(t, http.MethodPost, "/api/v1/providers", createAdminKey, tt.payload)
			if status != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400; body: %s", status, string(body))
			}

			envelope := decodeErrorEnvelope(t, body)
			if envelope.Error != "validation failed" {
				t.Errorf("error = %q, want validation failed", envelope.Error)
			}
			if len(envelope.Details) == 0 {
				t.Fatalf("400 response has no field details: %s", string(body))
			}
			if envelope.Details[0].Field != tt.wantField {
				t.Errorf("field = %q, want %q (%s)", envelope.Details[0].Field, tt.wantField, string(body))
			}

			if files := h.providerFiles(t); len(files) != 0 {
				t.Errorf("invalid create left files behind: %v", files)
			}
			tempFiles, err := filepath.Glob(filepath.Join(h.dir, ".*.tmp-*"))
			if err != nil {
				t.Fatalf("list temp files: %v", err)
			}
			if len(tempFiles) != 0 {
				t.Errorf("invalid create left temp files behind: %v", tempFiles)
			}
		})
	}
}

func TestProviderCreateDuplicate(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	h := newCreateHarness(t)
	status, body, _ := h.do(t, http.MethodPost, "/api/v1/providers", createAdminKey, telegramPayload("duplicate-provider"))
	if status != http.StatusCreated {
		t.Fatalf("first create status = %d, want 201; body: %s", status, string(body))
	}
	first := decodeCreateResponse(t, body)

	path := filepath.Join(h.dir, "duplicate-provider.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read original config: %v", err)
	}

	status, body, _ = h.do(t, http.MethodPost, "/api/v1/providers", createAdminKey, emailPayload("duplicate-provider"))
	if status != http.StatusConflict {
		t.Fatalf("duplicate create status = %d, want 409; body: %s", status, string(body))
	}
	envelope := decodeErrorEnvelope(t, body)
	if len(envelope.Details) == 0 || envelope.Details[0].Field != "id" {
		t.Fatalf("duplicate response lacks an id field error: %s", string(body))
	}
	if !strings.Contains(strings.ToLower(envelope.Details[0].Message), "exists") {
		t.Errorf("duplicate message = %q, want it to say the id exists", envelope.Details[0].Message)
	}

	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config after duplicate create: %v", err)
	}
	if string(before) != string(after) {
		t.Error("duplicate create modified the existing config file")
	}

	waitForCondition(t, 10*time.Second, "original provider to remain loaded", func() bool {
		cached, err := h.registry.CachedStatus("duplicate-provider")
		return err == nil && cached.Status.ConfigChecksum == first.ConfigChecksum
	})
	if provider, err := h.registry.Get("duplicate-provider"); err != nil {
		t.Fatalf("lookup original provider: %v", err)
	} else if provider.GetType() != "telegram" {
		t.Errorf("provider type = %q after duplicate attempt, want telegram", provider.GetType())
	}
}

func TestProviderCreateAuthorization(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	t.Run("send-only key is forbidden", func(t *testing.T) {
		h := newCreateHarness(t)

		status, body, header := h.do(t, http.MethodPost, "/api/v1/providers", createSendOnlyKey, emailPayload("send-only-attempt"))
		if status != http.StatusForbidden {
			t.Fatalf("status = %d, want 403; body: %s", status, string(body))
		}
		if got := decodeErrorEnvelope(t, body).Error; got != "admin key required" {
			t.Errorf("error = %q, want admin key required", got)
		}
		if got := header.Get("WWW-Authenticate"); got != "" {
			t.Errorf("WWW-Authenticate = %q on 403, want empty", got)
		}
		if files := h.providerFiles(t); len(files) != 0 {
			t.Errorf("forbidden create left files behind: %v", files)
		}
	})

	t.Run("missing key is unauthorized", func(t *testing.T) {
		h := newCreateHarness(t)

		status, body, _ := h.do(t, http.MethodPost, "/api/v1/providers", "", emailPayload("missing-key"))
		if status != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401; body: %s", status, string(body))
		}
		if got := decodeErrorEnvelope(t, body).Error; got != "invalid or missing API key" {
			t.Errorf("error = %q, want invalid or missing API key", got)
		}
		if files := h.providerFiles(t); len(files) != 0 {
			t.Errorf("unauthorized create left files behind: %v", files)
		}
	})

	t.Run("admin key succeeds", func(t *testing.T) {
		h := newCreateHarness(t)

		status, body, _ := h.do(t, http.MethodPost, "/api/v1/providers", createAdminKey, emailPayload("admin-create"))
		if status != http.StatusCreated {
			t.Fatalf("status = %d, want 201; body: %s", status, string(body))
		}
		if files := h.providerFiles(t); len(files) != 1 {
			t.Errorf("admin create files = %v, want exactly one", files)
		}
	})
}

func TestProviderCreateReadOnlyConfigDir(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}
	if os.Geteuid() == 0 {
		t.Skip("root bypasses directory permissions")
	}

	h := newCreateHarness(t)
	if err := os.Chmod(h.dir, 0o555); err != nil {
		t.Fatalf("make config directory read-only: %v", err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(h.dir, 0o755); err != nil {
			t.Logf("restore directory permissions: %v", err)
		}
	})

	status, body, _ := h.do(t, http.MethodPost, "/api/v1/providers", createAdminKey, emailPayload("read-only-create"))
	if status != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503; body: %s", status, string(body))
	}
	if got := decodeErrorEnvelope(t, body).Error; got != "config directory is read-only" {
		t.Errorf("error = %q, want config directory is read-only", got)
	}
}
