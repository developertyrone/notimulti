package unit

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/developertyrone/notimulti/internal/providers"
)

// telegramStubResponse is one scripted Telegram API response. The last
// response is reused once the script is exhausted.
type telegramStubResponse struct {
	statusCode int
	body       string
}

// telegramStubServer is a scripted Telegram Bot API stub. It answers getMe
// immediately and records the multipart form of every sendMessage request.
type telegramStubServer struct {
	responses    []telegramStubResponse
	delay        time.Duration
	sendAttempts atomic.Int32

	mu    sync.Mutex
	forms []map[string][]string
}

func newTelegramStubServer(t *testing.T, responses []telegramStubResponse) (*telegramStubServer, *httptest.Server) {
	t.Helper()

	stub := &telegramStubServer{responses: responses}
	server := httptest.NewServer(http.HandlerFunc(stub.handle))
	t.Cleanup(server.Close)

	return stub, server
}

func (s *telegramStubServer) handle(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	switch {
	case strings.Contains(r.URL.Path, "/getMe"):
		_, _ = w.Write([]byte(`{"ok":true,"result":{"id":1,"is_bot":true,"first_name":"Unit","username":"unit_bot"}}`))
	case strings.Contains(r.URL.Path, "/sendMessage"):
		attempt := int(s.sendAttempts.Add(1))

		// gotgbot sends multipart/form-data; the legacy library used
		// application/x-www-form-urlencoded. Accept both so the stub works
		// while the implementation is swapped.
		if err := r.ParseMultipartForm(1 << 20); err != nil && !errors.Is(err, http.ErrNotMultipart) {
			http.Error(w, "invalid form body", http.StatusBadRequest)
			return
		}
		values := r.PostForm
		if r.MultipartForm != nil {
			values = r.MultipartForm.Value
		}
		form := make(map[string][]string, len(values))
		for key, fieldValues := range values {
			form[key] = fieldValues
		}
		s.mu.Lock()
		s.forms = append(s.forms, form)
		s.mu.Unlock()

		if s.delay > 0 {
			select {
			case <-time.After(s.delay):
			case <-r.Context().Done():
				return
			}
		}

		response := s.responses[min(attempt-1, len(s.responses)-1)]
		w.WriteHeader(response.statusCode)
		_, _ = w.Write([]byte(response.body))
	default:
		http.NotFound(w, r)
	}
}

func (s *telegramStubServer) formAt(t *testing.T, index int) map[string][]string {
	t.Helper()

	s.mu.Lock()
	defer s.mu.Unlock()

	if index >= len(s.forms) {
		t.Fatalf("send attempt %d not recorded (have %d)", index+1, len(s.forms))
	}
	return s.forms[index]
}

func newTelegramStubProvider(t *testing.T, server *httptest.Server, timeoutSeconds int, parseMode string) *providers.TelegramProvider {
	t.Helper()

	provider, err := providers.NewTelegramProvider("telegram-stub", &providers.TelegramConfig{
		BotToken:       "123:stub-token",
		DefaultChatID:  "12345678",
		ParseMode:      parseMode,
		TimeoutSeconds: timeoutSeconds,
		// Legacy go-telegram-bot-api endpoint template: configs use this shape.
		APIEndpoint: server.URL + "/bot%s/%s",
	})
	if err != nil {
		t.Fatalf("failed to create telegram provider: %v", err)
	}
	t.Cleanup(func() {
		_ = provider.Close()
	})

	return provider
}

func TestTelegramSendRetryPolicy(t *testing.T) {
	const (
		okBody              = `{"ok":true,"result":{"message_id":42}}`
		tooManyRequestsBody = `{"ok":false,"error_code":429,"description":"Too Many Requests","parameters":{"retry_after":1}}`
		badRequestBody      = `{"ok":false,"error_code":400,"description":"Bad Request"}`
		serverErrorBody     = `{"ok":false,"error_code":500,"description":"Internal Server Error"}`
	)

	tests := []struct {
		name           string
		responses      []telegramStubResponse
		timeoutSeconds int
		wantAttempts   int32
		wantErr        bool
		minElapsed     time.Duration
		maxElapsed     time.Duration
	}{
		{
			name:           "succeeds on first attempt",
			responses:      []telegramStubResponse{{http.StatusOK, okBody}},
			timeoutSeconds: 5,
			wantAttempts:   1,
			maxElapsed:     800 * time.Millisecond,
		},
		{
			name: "retries rate limit with retry_after",
			responses: []telegramStubResponse{
				{http.StatusTooManyRequests, tooManyRequestsBody},
				{http.StatusOK, okBody},
			},
			timeoutSeconds: 5,
			wantAttempts:   2,
			minElapsed:     900 * time.Millisecond,
			maxElapsed:     3 * time.Second,
		},
		{
			name: "retries transient server error",
			responses: []telegramStubResponse{
				{http.StatusInternalServerError, serverErrorBody},
				{http.StatusOK, okBody},
			},
			timeoutSeconds: 5,
			wantAttempts:   2,
			minElapsed:     900 * time.Millisecond,
			maxElapsed:     3 * time.Second,
		},
		{
			name:           "does not retry client error",
			responses:      []telegramStubResponse{{http.StatusBadRequest, badRequestBody}},
			timeoutSeconds: 5,
			wantAttempts:   1,
			wantErr:        true,
			maxElapsed:     800 * time.Millisecond,
		},
		{
			name:           "exhausts three attempts on persistent rate limiting",
			responses:      []telegramStubResponse{{http.StatusTooManyRequests, tooManyRequestsBody}},
			timeoutSeconds: 10,
			wantAttempts:   3,
			wantErr:        true,
			minElapsed:     2900 * time.Millisecond,
			maxElapsed:     6 * time.Second,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stub, server := newTelegramStubServer(t, tt.responses)
			provider := newTelegramStubProvider(t, server, tt.timeoutSeconds, "")

			start := time.Now()
			err := provider.Send(context.Background(), &providers.Notification{
				ID:        "notif-retry",
				Recipient: "12345678",
				Message:   "hello",
			})
			elapsed := time.Since(start)

			if tt.wantErr && err == nil {
				t.Fatal("expected send to fail")
			}
			if !tt.wantErr && err != nil {
				t.Fatalf("expected send to succeed, got %v", err)
			}
			if got := stub.sendAttempts.Load(); got != tt.wantAttempts {
				t.Fatalf("send attempts = %d, want %d", got, tt.wantAttempts)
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

func TestTelegramSendPreservesDefaultFormat(t *testing.T) {
	const okBody = `{"ok":true,"result":{"message_id":42}}`

	stub, server := newTelegramStubServer(t, []telegramStubResponse{{http.StatusOK, okBody}})
	provider := newTelegramStubProvider(t, server, 5, "")

	err := provider.Send(context.Background(), &providers.Notification{
		ID:        "notif-format",
		Recipient: "-100987654321",
		Subject:   "Deploy finished",
		Message:   "all good",
	})
	if err != nil {
		t.Fatalf("expected send to succeed, got %v", err)
	}

	form := stub.formAt(t, 0)
	if got := firstFormValue(form, "parse_mode"); got != "HTML" {
		t.Fatalf("parse_mode = %q, want HTML (default)", got)
	}
	if got, want := firstFormValue(form, "text"), "<b>Deploy finished</b>\n\nall good"; got != want {
		t.Fatalf("text = %q, want %q", got, want)
	}
	if got := firstFormValue(form, "chat_id"); got != "-100987654321" {
		t.Fatalf("chat_id = %q, want -100987654321", got)
	}
}

func TestTelegramSendHonoursCallerContext(t *testing.T) {
	const okBody = `{"ok":true,"result":{"message_id":42}}`

	stub, server := newTelegramStubServer(t, []telegramStubResponse{{http.StatusOK, okBody}})
	stub.delay = 1500 * time.Millisecond
	provider := newTelegramStubProvider(t, server, 5, "")

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()

	start := time.Now()
	err := provider.Send(ctx, &providers.Notification{
		ID:        "notif-context",
		Recipient: "12345678",
		Message:   "hello",
	})
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("expected send to fail when caller context expires")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected error to wrap context.DeadlineExceeded, got %v", err)
	}
	if elapsed > time.Second {
		t.Fatalf("send took %s, want caller context to cancel it in under 1s", elapsed)
	}
	if got := stub.sendAttempts.Load(); got != 1 {
		t.Fatalf("send attempts = %d, want 1", got)
	}
}

func TestTelegramSendDoesNotLeakGoroutinesOnTimeout(t *testing.T) {
	server := newTelegramBlackholeServer(t)
	provider := newTelegramBlackholeProvider(t, server, 1)

	baseline := runtime.NumGoroutine()

	const sends = 100
	var wg sync.WaitGroup
	errs := make(chan error, sends)
	for i := 0; i < sends; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- provider.Send(context.Background(), &providers.Notification{
				ID:        "notif-timeout",
				Recipient: "12345678",
				Message:   "hello",
			})
		}()
	}
	wg.Wait()
	close(errs)

	for err := range errs {
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected timeout error wrapping context.DeadlineExceeded, got %v", err)
		}
	}

	deadline := time.Now().Add(3 * time.Second)
	for runtime.NumGoroutine() > baseline+10 && time.Now().Before(deadline) {
		time.Sleep(25 * time.Millisecond)
	}
	if got := runtime.NumGoroutine(); got > baseline+10 {
		t.Fatalf("goroutines after %d timed-out sends = %d, baseline %d (possible leak)", sends, got, baseline)
	}
}

func firstFormValue(form map[string][]string, key string) string {
	values := form[key]
	if len(values) == 0 {
		return ""
	}
	return values[0]
}
