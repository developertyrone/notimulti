package integration

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

type providerTestResponse struct {
	Result       string `json:"result"`
	Message      string `json:"message"`
	ErrorDetails string `json:"error_details"`
	TestedAt     string `json:"tested_at"`
}

func TestProviderTestSendDeliversThroughRealProvider(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	stub := newSMTPAuthStub(t)
	stub.setPassword("test-send-password")
	host, port := stub.hostPort(t)

	h := newUpdateHarness(t)
	createTestSendProvider(t, h, "test-send-success", host, port, "test-send-password")

	// A send-only key may trigger a test: it sends a notification, it does not
	// modify configuration.
	status, body, _ := h.do(t, http.MethodPost, "/api/v1/providers/test-send-success/test", createSendOnlyKey, nil)
	if status != http.StatusOK {
		t.Fatalf("test send status = %d, want 200; body: %s", status, string(body))
	}

	result := decodeProviderTestResponse(t, body)
	if result.Result != "success" {
		t.Fatalf("test result = %q, want success; body: %s", result.Result, string(body))
	}
	if result.TestedAt == "" {
		t.Fatal("test response has no tested_at timestamp")
	}
	if _, err := time.Parse(time.RFC3339, result.TestedAt); err != nil {
		t.Errorf("tested_at = %q, want RFC 3339: %v", result.TestedAt, err)
	}
	if result.ErrorDetails != "" {
		t.Errorf("successful test has error_details = %q", result.ErrorDetails)
	}
	if got := stub.messageCount(); got != 1 {
		t.Errorf("SMTP stub saw %d messages, want 1 delivery through the real provider", got)
	}

	// The row carries the last test result and its time for the UI, both in the
	// detail payload and in the list the provider table renders.
	detail := h.detail(t, "test-send-success")
	if detail["last_test_status"] != "success" {
		t.Errorf("last_test_status = %v, want success", detail["last_test_status"])
	}
	if detail["last_test_at"] != result.TestedAt {
		t.Errorf("last_test_at = %v, want the test response time %q", detail["last_test_at"], result.TestedAt)
	}

	status, listBody, _ := h.do(t, http.MethodGet, "/api/v1/providers", createSendOnlyKey, nil)
	if status != http.StatusOK {
		t.Fatalf("list status = %d, want 200; body: %s", status, string(listBody))
	}
	var list struct {
		Providers []map[string]interface{} `json:"providers"`
	}
	if err := json.Unmarshal(listBody, &list); err != nil {
		t.Fatalf("decode provider list: %v", err)
	}
	var row map[string]interface{}
	for _, provider := range list.Providers {
		if provider["id"] == "test-send-success" {
			row = provider
			break
		}
	}
	if row == nil {
		t.Fatalf("GET /providers does not list test-send-success: %s", string(listBody))
	}
	if row["last_test_status"] != "success" {
		t.Errorf("row last_test_status = %v, want success", row["last_test_status"])
	}
	if row["last_test_at"] != result.TestedAt {
		t.Errorf("row last_test_at = %v, want the test response time %q", row["last_test_at"], result.TestedAt)
	}

	rows := providerHistoryRows(t, h, "test-send-success")
	if len(rows) != 1 {
		t.Fatalf("history rows = %d, want 1 test entry", len(rows))
	}
	if isTest, _ := rows[0]["is_test"].(bool); !isTest {
		t.Error("test-send history row is not marked is_test")
	}
	if got := rows[0]["status"]; got != "sent" {
		t.Errorf("test-send history status = %v, want sent", got)
	}

	// A second immediate test is refused rather than starting a concurrent send.
	status, body, header := h.do(t, http.MethodPost, "/api/v1/providers/test-send-success/test", createSendOnlyKey, nil)
	if status != http.StatusTooManyRequests {
		t.Fatalf("immediate second test status = %d, want 429; body: %s", status, string(body))
	}
	if got := header.Get("Retry-After"); got == "" {
		t.Error("429 response has no Retry-After header")
	}
	if got := stub.messageCount(); got != 1 {
		t.Errorf("SMTP stub saw %d messages, want the rate-limited request not to send", got)
	}
}

func TestProviderTestSendReportsTheProvidersActualError(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	stub := newSMTPAuthStub(t)
	stub.setPassword("expected-password")
	host, port := stub.hostPort(t)

	h := newUpdateHarness(t)
	createTestSendProvider(t, h, "test-send-failure", host, port, "wrong-password")

	status, body, _ := h.do(t, http.MethodPost, "/api/v1/providers/test-send-failure/test", createSendOnlyKey, nil)
	if status != http.StatusOK {
		t.Fatalf("test send status = %d, want 200; body: %s", status, string(body))
	}

	result := decodeProviderTestResponse(t, body)
	if result.Result != "failed" {
		t.Fatalf("test result = %q, want failed; body: %s", result.Result, string(body))
	}
	if result.TestedAt == "" {
		t.Fatal("failed test response has no tested_at timestamp")
	}
	if !strings.Contains(result.ErrorDetails, "test notification failed") {
		t.Errorf("error_details = %q, want the provider's wrapped failure", result.ErrorDetails)
	}
	if !strings.Contains(strings.ToLower(result.ErrorDetails), "authentication failed") {
		t.Errorf("error_details = %q, want the SMTP server's actual authentication error", result.ErrorDetails)
	}
	if got := stub.messageCount(); got != 0 {
		t.Errorf("SMTP stub saw %d messages, want none when authentication fails", got)
	}

	// The row reports the failure and its error text, not just "failed".
	detail := h.detail(t, "test-send-failure")
	if detail["last_test_status"] != "failed" {
		t.Errorf("last_test_status = %v, want failed", detail["last_test_status"])
	}
	if detail["last_test_at"] != result.TestedAt {
		t.Errorf("last_test_at = %v, want the test response time %q", detail["last_test_at"], result.TestedAt)
	}
	if message, _ := detail["error_message"].(string); !strings.Contains(message, "authentication failed") {
		t.Errorf("provider error_message = %q, want the actual failure text", message)
	}

	rows := providerHistoryRows(t, h, "test-send-failure")
	if len(rows) != 1 {
		t.Fatalf("history rows = %d, want 1 failed test entry", len(rows))
	}
	if isTest, _ := rows[0]["is_test"].(bool); !isTest {
		t.Error("failed test-send history row is not marked is_test")
	}
	if got := rows[0]["status"]; got != "failed" {
		t.Errorf("failed test-send history status = %v, want failed", got)
	}
	if got := rows[0]["error_message"]; got != result.ErrorDetails {
		t.Errorf("history error_message = %v, want the response's error_details %q", got, result.ErrorDetails)
	}
}

func TestProviderTestSendUnknownProviderReturns404(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	h := newUpdateHarness(t)

	status, body, _ := h.do(t, http.MethodPost, "/api/v1/providers/never-existed/test", createSendOnlyKey, nil)
	if status != http.StatusNotFound {
		t.Fatalf("status = %d, want 404; body: %s", status, string(body))
	}

	var response struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		t.Fatalf("decode 404 body: %v", err)
	}
	if response.Code != "PROVIDER_NOT_FOUND" {
		t.Errorf("code = %q, want PROVIDER_NOT_FOUND", response.Code)
	}
}

func createTestSendProvider(t *testing.T, h *updateHarness, id, host string, port int, password string) createResponse {
	t.Helper()

	payload := emailPayload(id)
	config, ok := payload["config"].(map[string]interface{})
	if !ok {
		t.Fatal("email payload config is not an object")
	}
	config["host"] = host
	config["port"] = port
	config["password"] = password
	config["use_tls"] = false
	config["timeout_seconds"] = 5

	status, body, _ := h.do(t, http.MethodPost, "/api/v1/providers", createAdminKey, payload)
	if status != http.StatusCreated {
		t.Fatalf("create status = %d, want 201; body: %s", status, string(body))
	}
	created := decodeCreateResponse(t, body)

	waitForCondition(t, 10*time.Second, "provider to be reloaded before test send", func() bool {
		cached, err := h.registry.CachedStatus(id)
		return err == nil && cached.Status.ConfigChecksum == created.ConfigChecksum
	})
	return created
}

func decodeProviderTestResponse(t *testing.T, body []byte) providerTestResponse {
	t.Helper()

	var result providerTestResponse
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatalf("decode provider test response from %q: %v", string(body), err)
	}
	return result
}
