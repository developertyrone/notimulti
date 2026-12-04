package unit

import (
	"bytes"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/developertyrone/notimulti/tests/testhelpers"
)

const mwOfferedKey = "nm_offered_key_0123456789abcdefghijklmn"

func TestAuthRejectionLogsMaskedKey(t *testing.T) {
	server := newAuthTestServer(t, testhelpers.NewTestAuthStore(t), false)

	var logs bytes.Buffer
	original := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	defer slog.SetDefault(original)

	result := performRequest(t, http.MethodGet, server.URL+"/api/v1/providers", mwOfferedKey, nil)
	if result.status != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", result.status)
	}

	output := logs.String()
	for _, want := range []string{
		`"level":"WARN"`,
		`"msg":"API request rejected"`,
		`"reason":"invalid"`,
		`"api_key":"nm_offer..."`,
		`"client_ip":`,
		`"method":"GET"`,
		`"path":"/api/v1/providers"`,
	} {
		if !strings.Contains(output, want) {
			t.Fatalf("log output missing %s:\n%s", want, output)
		}
	}

	if strings.Contains(output, mwOfferedKey) {
		t.Fatalf("log output contains the full offered key:\n%s", output)
	}
	if strings.Contains(output, testhelpers.TestAPIKey) {
		t.Fatalf("log output contains the configured key:\n%s", output)
	}
}

func TestAuthMissingKeyIsLoggedAsMissing(t *testing.T) {
	server := newAuthTestServer(t, testhelpers.NewTestAuthStore(t), false)

	var logs bytes.Buffer
	original := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	defer slog.SetDefault(original)

	result := performRequest(t, http.MethodGet, server.URL+"/api/v1/providers", "", nil)
	if result.status != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", result.status)
	}

	output := logs.String()
	for _, want := range []string{
		`"reason":"missing"`,
		`"api_key":"(missing)"`,
	} {
		if !strings.Contains(output, want) {
			t.Fatalf("log output missing %s:\n%s", want, output)
		}
	}
}
