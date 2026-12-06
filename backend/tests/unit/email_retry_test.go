package unit

import (
	"context"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/developertyrone/notimulti/internal/providers"
)

func newStubEmailProvider(t *testing.T, server *smtpStubServer, mutate func(*providers.EmailConfig)) *providers.EmailProvider {
	t.Helper()

	host, port := server.hostPort(t)
	config := &providers.EmailConfig{
		Host:           host,
		Port:           port,
		From:           "alerts@example.com",
		TimeoutSeconds: 10,
	}
	if mutate != nil {
		mutate(config)
	}

	provider, err := providers.NewEmailProvider("email-stub", config)
	if err != nil {
		t.Fatalf("failed to create email provider: %v", err)
	}
	t.Cleanup(func() {
		_ = provider.Close()
	})

	return provider
}

func TestEmailTLSPolicyMapping(t *testing.T) {
	tests := []struct {
		name         string
		useTLS       bool
		wantErr      string
		wantAttempts int32
	}{
		{
			name:         "use_tls true requires STARTTLS",
			useTLS:       true,
			wantErr:      "STARTTLS",
			wantAttempts: 0,
		},
		{
			name:         "use_tls false falls back to plaintext when STARTTLS is absent",
			useTLS:       false,
			wantAttempts: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := newSMTPStubServer(t, smtpStubConfig{})
			provider := newStubEmailProvider(t, server, func(config *providers.EmailConfig) {
				config.UseTLS = tt.useTLS
			})

			err := provider.Send(context.Background(), &providers.Notification{
				ID:        "notif-tls",
				Recipient: "ops@example.com",
				Message:   "hello",
			})

			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("expected send to fail with %q", tt.wantErr)
				}
				if !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("error = %v, want it to mention %q", err, tt.wantErr)
				}
			} else if err != nil {
				t.Fatalf("expected send to succeed, got %v", err)
			}

			if got := server.attemptCount(); got != tt.wantAttempts {
				t.Fatalf("delivery attempts = %d, want %d", got, tt.wantAttempts)
			}
		})
	}
}

// TestEmailSendMakesOneAttemptAndClassifiesFailure pins the durable-queue
// contract: Send performs exactly one delivery attempt and only classifies the
// failure for the caller. Scheduling the retry belongs to the delivery
// pipeline, not to the provider.
func TestEmailSendMakesOneAttemptAndClassifiesFailure(t *testing.T) {
	tests := []struct {
		name           string
		config         smtpStubConfig
		mutate         func(*providers.EmailConfig)
		wantAttempts   int32
		wantErr        bool
		wantRetryable  bool
		wantErrContain string
	}{
		{
			name:         "succeeds on first attempt",
			wantAttempts: 1,
		},
		{
			name:          "temporary SMTP 4xx is retryable and not retried in-process",
			config:        smtpStubConfig{rcptCodes: []int{451, 250}},
			wantAttempts:  1,
			wantErr:       true,
			wantRetryable: true,
		},
		{
			name:          "permanent SMTP 5xx is not retryable",
			config:        smtpStubConfig{rcptCodes: []int{550}},
			wantAttempts:  1,
			wantErr:       true,
			wantRetryable: false,
		},
		{
			name:   "auth failure is not retryable",
			config: smtpStubConfig{authCode: 535},
			mutate: func(config *providers.EmailConfig) {
				config.Username = "user@example.com"
				config.Password = "secret"
			},
			wantAttempts:   0,
			wantErr:        true,
			wantRetryable:  false,
			wantErrContain: "auth",
		},
		{
			name:          "persistent 4xx is retryable after one attempt",
			config:        smtpStubConfig{rcptCodes: []int{451}},
			wantAttempts:  1,
			wantErr:       true,
			wantRetryable: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := newSMTPStubServer(t, tt.config)
			provider := newStubEmailProvider(t, server, tt.mutate)

			err := provider.Send(context.Background(), &providers.Notification{
				ID:        "notif-retry",
				Recipient: "ops@example.com",
				Message:   "hello",
			})

			if tt.wantErr && err == nil {
				t.Fatal("expected send to fail")
			}
			if !tt.wantErr && err != nil {
				t.Fatalf("expected send to succeed, got %v", err)
			}
			if tt.wantErrContain != "" && !strings.Contains(strings.ToLower(err.Error()), tt.wantErrContain) {
				t.Fatalf("error = %v, want it to contain %q", err, tt.wantErrContain)
			}
			if got := server.attemptCount(); got != tt.wantAttempts {
				t.Fatalf("delivery attempts = %d, want %d", got, tt.wantAttempts)
			}
			if tt.wantErr && providers.IsRetryable(err) != tt.wantRetryable {
				t.Fatalf("IsRetryable(%v) = %v, want %v", err, providers.IsRetryable(err), tt.wantRetryable)
			}
		})
	}
}

func TestEmailNetworkFailureIsRetryableAfterOneAttempt(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to reserve a port: %v", err)
	}
	addr := listener.Addr().(*net.TCPAddr)
	host, port := addr.IP.String(), addr.Port
	if err := listener.Close(); err != nil {
		t.Fatalf("failed to close reserved listener: %v", err)
	}

	provider, err := providers.NewEmailProvider("email-refused", &providers.EmailConfig{
		Host:           host,
		Port:           port,
		From:           "alerts@example.com",
		TimeoutSeconds: 10,
	})
	if err != nil {
		t.Fatalf("failed to create email provider: %v", err)
	}
	t.Cleanup(func() {
		_ = provider.Close()
	})

	sendErr := provider.Send(context.Background(), &providers.Notification{
		ID:        "notif-network",
		Recipient: "ops@example.com",
		Message:   "hello",
	})

	if sendErr == nil {
		t.Fatal("expected send to fail when the SMTP endpoint is closed")
	}
	if !strings.Contains(sendErr.Error(), strconv.Itoa(port)) {
		t.Fatalf("error = %v, want it to mention the endpoint port %d", sendErr, port)
	}
	if !providers.IsRetryable(sendErr) {
		t.Fatalf("network failure = %v, want it classified as retryable", sendErr)
	}
}

func TestEmailSendPreservesMessageShape(t *testing.T) {
	tests := []struct {
		name        string
		subject     string
		wantSubject string
	}{
		{name: "explicit subject", subject: "Deploy finished", wantSubject: "Deploy finished"},
		{name: "default subject", wantSubject: "Notification"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := newSMTPStubServer(t, smtpStubConfig{})
			provider := newStubEmailProvider(t, server, nil)

			err := provider.Send(context.Background(), &providers.Notification{
				ID:        "notif-shape",
				Recipient: "ops@example.com",
				Subject:   tt.subject,
				Message:   "deploy finished",
				Timestamp: time.Now(),
			})
			if err != nil {
				t.Fatalf("expected send to succeed, got %v", err)
			}

			message := server.messageAt(t, 0)
			assertMailHeader(t, message, "From", "alerts@example.com")
			assertMailHeader(t, message, "To", "ops@example.com")
			assertMailHeader(t, message, "Subject", tt.wantSubject)
			for _, want := range []string{
				"Content-Type: text/plain",
				"deploy finished",
			} {
				if !strings.Contains(message, want) {
					t.Fatalf("message does not contain %q:\n%s", want, message)
				}
			}
		})
	}
}

func assertMailHeader(t *testing.T, message, header, wantValue string) {
	t.Helper()

	for _, line := range strings.Split(message, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.HasPrefix(line, header+":") && strings.Contains(line, wantValue) {
			return
		}
	}
	t.Fatalf("message has no %s header containing %q:\n%s", header, wantValue, message)
}
