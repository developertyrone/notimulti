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

func TestEmailSendRetryPolicy(t *testing.T) {
	tests := []struct {
		name           string
		config         smtpStubConfig
		mutate         func(*providers.EmailConfig)
		wantAttempts   int32
		wantErr        bool
		minElapsed     time.Duration
		maxElapsed     time.Duration
		wantErrContain string
	}{
		{
			name:         "succeeds on first attempt",
			wantAttempts: 1,
			maxElapsed:   800 * time.Millisecond,
		},
		{
			name:         "retries temporary SMTP 4xx",
			config:       smtpStubConfig{rcptCodes: []int{451, 250}},
			wantAttempts: 2,
			minElapsed:   900 * time.Millisecond,
			maxElapsed:   3 * time.Second,
		},
		{
			name:         "does not retry permanent SMTP 5xx",
			config:       smtpStubConfig{rcptCodes: []int{550}},
			wantAttempts: 1,
			wantErr:      true,
			maxElapsed:   800 * time.Millisecond,
		},
		{
			name:   "does not retry auth failure",
			config: smtpStubConfig{authCode: 535},
			mutate: func(config *providers.EmailConfig) {
				config.Username = "user@example.com"
				config.Password = "secret"
			},
			wantAttempts:   0,
			wantErr:        true,
			maxElapsed:     800 * time.Millisecond,
			wantErrContain: "auth",
		},
		{
			name:         "exhausts three attempts on persistent 4xx",
			config:       smtpStubConfig{rcptCodes: []int{451}},
			wantAttempts: 3,
			wantErr:      true,
			minElapsed:   2900 * time.Millisecond,
			maxElapsed:   6 * time.Second,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := newSMTPStubServer(t, tt.config)
			provider := newStubEmailProvider(t, server, tt.mutate)

			start := time.Now()
			err := provider.Send(context.Background(), &providers.Notification{
				ID:        "notif-retry",
				Recipient: "ops@example.com",
				Message:   "hello",
			})
			elapsed := time.Since(start)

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
			if elapsed < tt.minElapsed {
				t.Fatalf("send returned after %s, want at least %s (backoff)", elapsed, tt.minElapsed)
			}
			if tt.maxElapsed > 0 && elapsed > tt.maxElapsed {
				t.Fatalf("send took %s, want at most %s", elapsed, tt.maxElapsed)
			}
		})
	}
}

func TestEmailSendRetriesNetworkFailure(t *testing.T) {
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

	start := time.Now()
	sendErr := provider.Send(context.Background(), &providers.Notification{
		ID:        "notif-network",
		Recipient: "ops@example.com",
		Message:   "hello",
	})
	elapsed := time.Since(start)

	if sendErr == nil {
		t.Fatal("expected send to fail when the SMTP endpoint is closed")
	}
	if !strings.Contains(sendErr.Error(), strconv.Itoa(port)) {
		t.Fatalf("error = %v, want it to mention the endpoint port %d", sendErr, port)
	}
	if elapsed < 2900*time.Millisecond {
		t.Fatalf("send returned after %s, want at least 2.9s (three attempts with 1s/2s backoff)", elapsed)
	}
	if elapsed > 6*time.Second {
		t.Fatalf("send took %s, want at most 6s", elapsed)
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
