package unit

import (
	"context"
	"errors"
	"io"
	"net"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/developertyrone/notimulti/internal/providers"
)

// smtpBlackholeServer accepts TCP connections and then never speaks SMTP.
// The client must rely on its context/deadline to return.
type smtpBlackholeServer struct {
	listener net.Listener
}

func newSMTPBlackholeServer(t *testing.T) *smtpBlackholeServer {
	t.Helper()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to listen on blackhole port: %v", err)
	}

	server := &smtpBlackholeServer{listener: listener}
	go server.accept()
	t.Cleanup(func() {
		_ = listener.Close()
	})

	return server
}

func (s *smtpBlackholeServer) hostPort(t *testing.T) (string, int) {
	t.Helper()

	addr, ok := s.listener.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("unexpected listener address type %T", s.listener.Addr())
	}
	return addr.IP.String(), addr.Port
}

func (s *smtpBlackholeServer) accept() {
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return
		}
		go s.handle(conn)
	}
}

func (s *smtpBlackholeServer) handle(conn net.Conn) {
	// Hold the connection open without ever writing a reply, so the client's
	// deadline is the only way out. Reading until the client closes keeps the
	// server goroutine from leaking after the test.
	defer func() {
		_ = conn.Close()
	}()
	_, _ = io.Copy(io.Discard, conn)
}

func newEmailBlackholeProvider(t *testing.T, server *smtpBlackholeServer, timeoutSeconds int) *providers.EmailProvider {
	t.Helper()

	host, port := server.hostPort(t)
	provider, err := providers.NewEmailProvider("email-blackhole", &providers.EmailConfig{
		Host:           host,
		Port:           port,
		From:           "sender@example.com",
		UseTLS:         false,
		TimeoutSeconds: timeoutSeconds,
	})
	if err != nil {
		t.Fatalf("failed to create email provider: %v", err)
	}
	t.Cleanup(func() {
		_ = provider.Close()
	})

	return provider
}

func TestEmailSendBoundsBlackHoledUpstream(t *testing.T) {
	const timeoutSeconds = 1
	maxDuration := time.Duration(timeoutSeconds)*time.Second + time.Second

	server := newSMTPBlackholeServer(t)
	provider := newEmailBlackholeProvider(t, server, timeoutSeconds)

	done := make(chan error, 1)
	start := time.Now()
	go func() {
		done <- provider.Send(context.Background(), &providers.Notification{
			ID:        "notif-blackhole",
			Recipient: "user@example.com",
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

func TestEmailGetStatusBoundsBlackHoledUpstream(t *testing.T) {
	const timeoutSeconds = 1
	maxDuration := time.Duration(timeoutSeconds)*time.Second + time.Second

	server := newSMTPBlackholeServer(t)
	provider := newEmailBlackholeProvider(t, server, timeoutSeconds)

	done := make(chan *providers.ProviderStatus, 1)
	start := time.Now()
	go func() {
		done <- provider.GetStatus()
	}()

	select {
	case status := <-done:
		elapsed := time.Since(start)
		if status == nil {
			t.Fatal("expected a status, got nil")
		}
		if status.Status != providers.StatusError {
			t.Fatalf("expected status %q, got %q", providers.StatusError, status.Status)
		}
		if elapsed > maxDuration {
			t.Fatalf("status check took %s, want <= %s (configured timeout + 1s)", elapsed, maxDuration)
		}
	case <-time.After(maxDuration):
		t.Fatalf("status check blocked longer than %s despite configured %ds timeout", maxDuration, timeoutSeconds)
	}
}

func TestEmailSendDoesNotLeakGoroutinesOnTimeout(t *testing.T) {
	server := newSMTPBlackholeServer(t)
	provider := newEmailBlackholeProvider(t, server, 1)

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
				Recipient: "user@example.com",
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
