package unit

import (
	"bufio"
	"encoding/base64"
	"fmt"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// smtpStubConfig scripts the replies of the stub SMTP server.
//
// Every code slice is indexed by the one-based delivery attempt (the n-th
// MAIL FROM on the server); the last entry is reused once the slice is
// exhausted. A nil slice means "always accept".
type smtpStubConfig struct {
	capabilities []string
	mailCodes    []int
	rcptCodes    []int
	dataCodes    []int
	authCode     int // non-zero advertises AUTH CRAM-MD5 and rejects the response with this code
}

// smtpStubServer is a minimal scripted SMTP server. It speaks just enough of
// the protocol for go-mail to complete (or fail) a delivery and records the
// DATA payload of every successful transaction.
type smtpStubServer struct {
	listener net.Listener
	cfg      smtpStubConfig

	attempts atomic.Int32

	mu       sync.Mutex
	messages []string
}

func newSMTPStubServer(t *testing.T, cfg smtpStubConfig) *smtpStubServer {
	t.Helper()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to listen for SMTP stub: %v", err)
	}

	server := &smtpStubServer{listener: listener, cfg: cfg}
	go server.accept()
	t.Cleanup(func() {
		_ = listener.Close()
	})

	return server
}

func (s *smtpStubServer) hostPort(t *testing.T) (string, int) {
	t.Helper()

	addr, ok := s.listener.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("unexpected listener address type %T", s.listener.Addr())
	}
	return addr.IP.String(), addr.Port
}

func (s *smtpStubServer) accept() {
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return
		}
		go s.handle(conn)
	}
}

func (s *smtpStubServer) handle(conn net.Conn) {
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
			if !s.writeCapabilities(writeLine) {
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
		case strings.HasPrefix(upper, "STARTTLS"):
			_ = writeLine("454 TLS not available")
			return
		case strings.HasPrefix(upper, "AUTH "):
			if !s.handleAuth(reader, writeLine) {
				return
			}
		case strings.HasPrefix(upper, "MAIL FROM:"):
			attempt := int(s.attempts.Add(1))
			if !writeLine(smtpStubReply(s.cfg.mailCodes, attempt, "250 2.1.0 OK")) {
				return
			}
		case strings.HasPrefix(upper, "RCPT TO:"):
			if !writeLine(smtpStubReply(s.cfg.rcptCodes, int(s.attempts.Load()), "250 2.1.5 OK")) {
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
			if !writeLine(smtpStubReply(s.cfg.dataCodes, int(s.attempts.Load()), "250 2.0.0 Queued")) {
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

func (s *smtpStubServer) writeCapabilities(writeLine func(string) bool) bool {
	caps := s.cfg.capabilities
	if s.cfg.authCode != 0 {
		caps = append(append([]string(nil), caps...), "AUTH CRAM-MD5")
	}
	if len(caps) == 0 {
		return writeLine("250 stub")
	}
	if !writeLine("250-stub") {
		return false
	}
	for i, capability := range caps {
		separator := "-"
		if i == len(caps)-1 {
			separator = " "
		}
		if !writeLine("250" + separator + capability) {
			return false
		}
	}
	return true
}

func (s *smtpStubServer) handleAuth(reader *bufio.Reader, writeLine func(string) bool) bool {
	if s.cfg.authCode == 0 {
		return writeLine("504 5.5.4 Unrecognized authentication type")
	}
	challenge := base64.StdEncoding.EncodeToString([]byte("<challenge@stub>"))
	if !writeLine("334 " + challenge) {
		return false
	}
	if _, err := reader.ReadString('\n'); err != nil {
		return false
	}
	return writeLine(fmt.Sprintf("%d 5.7.8 authentication failed", s.cfg.authCode))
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

func smtpStubReply(codes []int, attempt int, success string) string {
	if len(codes) == 0 {
		return success
	}
	index := attempt - 1
	if index < 0 {
		index = 0
	}
	if index >= len(codes) {
		index = len(codes) - 1
	}
	if codes[index] == 0 {
		return success
	}
	return fmt.Sprintf("%d 4.0.0 scripted reply", codes[index])
}

func (s *smtpStubServer) attemptCount() int32 {
	return s.attempts.Load()
}

func (s *smtpStubServer) messageAt(t *testing.T, index int) string {
	t.Helper()

	s.mu.Lock()
	defer s.mu.Unlock()

	if index >= len(s.messages) {
		t.Fatalf("message %d not captured (have %d)", index+1, len(s.messages))
	}
	return s.messages[index]
}
