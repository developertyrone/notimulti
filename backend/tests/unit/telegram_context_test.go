package unit

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/developertyrone/notimulti/internal/providers"
)

// telegramBlackholeServer is a raw TCP listener that speaks just enough HTTP
// to pass the NewBot token check (getMe) and then never responds to sends.
// The client must rely on its context/HTTP timeout to return.
type telegramBlackholeServer struct {
	listener       net.Listener
	blackholeGetMe atomic.Bool
}

func newTelegramBlackholeServer(t *testing.T) *telegramBlackholeServer {
	t.Helper()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to listen on blackhole port: %v", err)
	}

	server := &telegramBlackholeServer{listener: listener}
	go server.accept()
	t.Cleanup(func() {
		_ = listener.Close()
	})

	return server
}

func (s *telegramBlackholeServer) legacyEndpoint() string {
	return "http://" + s.listener.Addr().String() + "/bot%s/%s"
}

func (s *telegramBlackholeServer) accept() {
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return
		}
		go s.handle(conn)
	}
}

func (s *telegramBlackholeServer) handle(conn net.Conn) {
	defer func() {
		_ = conn.Close()
	}()

	request, err := http.ReadRequest(bufio.NewReader(conn))
	if err != nil {
		return
	}
	defer func() {
		_ = request.Body.Close()
	}()

	// Drain the request body so the client is not blocked writing it.
	if _, err := io.Copy(io.Discard, request.Body); err != nil {
		return
	}

	if strings.Contains(request.URL.Path, "/getMe") && !s.blackholeGetMe.Load() {
		body := `{"ok":true,"result":{"id":1,"is_bot":true,"first_name":"Unit","username":"unit_bot"}}`
		_, _ = fmt.Fprintf(conn,
			"HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s",
			len(body), body)
		return
	}

	// Black hole: keep the connection open without ever writing a response.
	buf := make([]byte, 32)
	for {
		if _, err := conn.Read(buf); err != nil {
			return
		}
	}
}

func newTelegramBlackholeProvider(t *testing.T, server *telegramBlackholeServer, timeoutSeconds int) *providers.TelegramProvider {
	t.Helper()

	provider, err := providers.NewTelegramProvider("telegram-blackhole", &providers.TelegramConfig{
		BotToken:       "123:blackhole-token",
		DefaultChatID:  "12345678",
		TimeoutSeconds: timeoutSeconds,
		APIEndpoint:    server.legacyEndpoint(),
	})
	if err != nil {
		t.Fatalf("failed to create telegram provider: %v", err)
	}
	t.Cleanup(func() {
		_ = provider.Close()
	})

	return provider
}

func TestTelegramSendBoundsBlackHoledUpstream(t *testing.T) {
	const timeoutSeconds = 1
	maxDuration := time.Duration(timeoutSeconds)*time.Second + time.Second

	server := newTelegramBlackholeServer(t)
	provider := newTelegramBlackholeProvider(t, server, timeoutSeconds)

	done := make(chan error, 1)
	start := time.Now()
	go func() {
		done <- provider.Send(context.Background(), &providers.Notification{
			ID:        "notif-blackhole",
			Recipient: "12345678",
			Message:   "hello",
		})
	}()

	select {
	case err := <-done:
		elapsed := time.Since(start)
		if err == nil {
			t.Fatal("expected send against black-holed upstream to fail")
		}
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected error to wrap context.DeadlineExceeded, got %v", err)
		}
		if elapsed > maxDuration {
			t.Fatalf("send took %s, want <= %s (configured timeout + 1s)", elapsed, maxDuration)
		}
	case <-time.After(maxDuration):
		t.Fatalf("send blocked longer than %s despite configured %ds timeout", maxDuration, timeoutSeconds)
	}
}
