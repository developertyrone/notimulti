package providers

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/textproto"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/wneessen/go-mail"
)

const (
	// emailDefaultTimeout matches gomail's historical 10s dial timeout; it now
	// bounds the whole send (dial, TLS, AUTH and DATA).
	emailDefaultTimeout = 10 * time.Second
	emailMaxAttempts    = 3
	emailTLSPort        = 465
)

// EmailProvider implements the Provider interface for SMTP email
type EmailProvider struct {
	id             string
	config         *EmailConfig
	client         *mail.Client
	timeout        time.Duration
	lastTestMu     sync.RWMutex
	lastTestAt     *time.Time
	lastTestStatus string
}

// NewEmailProvider creates a new Email provider instance
func NewEmailProvider(id string, config *EmailConfig) (*EmailProvider, error) {
	if config == nil {
		return nil, fmt.Errorf("config cannot be nil")
	}

	if config.Host == "" {
		return nil, fmt.Errorf("host is required")
	}

	if config.Port == 0 {
		return nil, fmt.Errorf("port is required")
	}

	if config.From == "" {
		return nil, fmt.Errorf("from address is required")
	}

	timeout := emailRequestTimeout(config)
	client, err := newEmailClient(config, timeout)
	if err != nil {
		return nil, fmt.Errorf("failed to create SMTP client: %w", err)
	}

	return &EmailProvider{
		id:      id,
		config:  config,
		client:  client,
		timeout: timeout,
	}, nil
}

// Send sends a notification via SMTP email with retry logic
func (ep *EmailProvider) Send(ctx context.Context, notification *Notification) error {
	if notification == nil {
		return fmt.Errorf("notification cannot be nil")
	}

	if notification.Recipient == "" {
		return fmt.Errorf("recipient email cannot be empty")
	}

	// Validate email format
	if !isValidEmail(notification.Recipient) {
		return fmt.Errorf("invalid email format: %s", notification.Recipient)
	}

	message := mail.NewMsg()
	if err := message.From(ep.config.From); err != nil {
		return fmt.Errorf("invalid from address: %w", err)
	}
	if err := message.To(notification.Recipient); err != nil {
		return fmt.Errorf("invalid recipient address: %w", err)
	}

	if notification.Subject != "" {
		message.Subject(notification.Subject)
	} else {
		message.Subject("Notification")
	}

	message.SetBodyString(mail.TypeTextPlain, notification.Message)

	// Bound the whole send (attempts and backoff) by the configured timeout.
	// DialAndSendWithContext uses this deadline for the dial/TLS/AUTH phases;
	// the client's connection timeout (the same value) bounds DATA.
	sendCtx, cancel := context.WithTimeout(ctx, ep.timeout)
	defer cancel()

	// Retry logic with exponential backoff: 1s, 2s (the 4s slot is kept for
	// the documented 1s/2s/4s schedule but is not reached with three attempts).
	backoff := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second}
	var lastErr error

	for attempt := 0; attempt < emailMaxAttempts; attempt++ {
		if err := sendCtx.Err(); err != nil {
			return fmt.Errorf("context cancelled: %w", err)
		}

		err := ep.client.DialAndSendWithContext(sendCtx, message)
		if err == nil {
			return nil
		}

		// When the bounded send hits its deadline, surface the context error
		// (rather than go-mail's generic i/o timeout) so callers can detect it.
		if ctxErr := sendCtx.Err(); ctxErr != nil {
			return fmt.Errorf("send timed out: %w", ctxErr)
		}

		lastErr = err

		// Check if error is retryable
		if !isRetryableEmailError(err) {
			return fmt.Errorf("non-retryable error: %w", err)
		}

		// Sleep with exponential backoff if not the last attempt
		if attempt < emailMaxAttempts-1 {
			timer := time.NewTimer(backoff[attempt])
			select {
			case <-timer.C:
			case <-sendCtx.Done():
				timer.Stop()
				return fmt.Errorf("context cancelled during retry: %w", sendCtx.Err())
			}
		}
	}

	return fmt.Errorf("failed after 3 retries: %w", lastErr)
}

// GetStatus returns the current status of the provider.
func (ep *EmailProvider) GetStatus() *ProviderStatus {
	return ep.GetStatusWithContext(context.Background())
}

// GetStatusWithContext probes the provider within the caller's context,
// further bounded by the provider's configured timeout.
func (ep *EmailProvider) GetStatusWithContext(ctx context.Context) *ProviderStatus {
	ctx, cancel := context.WithTimeout(ctx, ep.timeout)
	defer cancel()

	lastTestAt, lastTestStatus := ep.testMetadata()

	// Use a dedicated client: DialWithContext keeps connection state on the
	// Client, and the shared send client must stay usable concurrently.
	client, err := newEmailClient(ep.config, ep.timeout)
	if err != nil {
		return ep.statusError(fmt.Errorf("SMTP connectivity check failed: %w", err), lastTestAt, lastTestStatus)
	}

	// Try to connect to verify configuration
	if err := client.DialWithContext(ctx); err != nil {
		return ep.statusError(fmt.Errorf("SMTP connectivity check failed: %w", err), lastTestAt, lastTestStatus)
	}
	defer func() {
		if closeErr := client.Close(); closeErr != nil {
			fmt.Printf("warning: failed to close SMTP connection for provider %s: %v\n", ep.id, closeErr)
		}
	}()

	return &ProviderStatus{
		Status:         StatusActive,
		LastUpdated:    time.Now(),
		ErrorMessage:   fmt.Sprintf("SMTP: %s:%d", ep.config.Host, ep.config.Port),
		LastTestAt:     lastTestAt,     // T049
		LastTestStatus: lastTestStatus, // T049
	}
}

func (ep *EmailProvider) statusError(err error, lastTestAt *time.Time, lastTestStatus string) *ProviderStatus {
	return &ProviderStatus{
		Status:         StatusError,
		LastUpdated:    time.Now(),
		ErrorMessage:   err.Error(),
		LastTestAt:     lastTestAt,     // T049
		LastTestStatus: lastTestStatus, // T049
	}
}

// GetID returns the provider ID
func (ep *EmailProvider) GetID() string {
	return ep.id
}

// GetType returns the provider type
func (ep *EmailProvider) GetType() string {
	return "email"
}

// GetTestRecipient returns the test_recipient or from address as fallback (T050)
func (ep *EmailProvider) GetTestRecipient() (string, error) {
	// Use test_recipient if configured
	if ep.config.TestRecipient != "" {
		return ep.config.TestRecipient, nil
	}

	// Fallback to from address
	if ep.config.From != "" {
		return ep.config.From, nil
	}

	return "", fmt.Errorf("test_recipient not configured and from address empty for Email provider %s", ep.id)
}

// Test sends a test email and updates last test metadata (T051, T052)
func (ep *EmailProvider) Test(ctx context.Context) error {
	// Get test recipient
	recipient, err := ep.GetTestRecipient()
	if err != nil {
		return fmt.Errorf("failed to get test recipient: %w", err)
	}

	// Create test notification with timestamp (T052)
	timestamp := time.Now().UTC().Format("2006-01-02 15:04:05 MST")
	testNotification := &Notification{
		ID:         fmt.Sprintf("test-%s-%d", ep.id, time.Now().Unix()),
		ProviderID: ep.id,
		Recipient:  recipient,
		Subject:    "Test from notimulti", // T052: Email subject
		Message:    fmt.Sprintf("Test notification from notimulti server - %s", timestamp),
		Priority:   PriorityNormal,
		Timestamp:  time.Now(),
	}

	// Send test notification
	err = ep.Send(ctx, testNotification)

	// Update last test metadata (T051)
	if err != nil {
		ep.setTestResult(time.Now(), "failed")
		return fmt.Errorf("test notification failed: %w", err)
	}

	ep.setTestResult(time.Now(), "success")
	return nil
}

func (ep *EmailProvider) testMetadata() (*time.Time, string) {
	ep.lastTestMu.RLock()
	defer ep.lastTestMu.RUnlock()

	if ep.lastTestAt == nil {
		return nil, ep.lastTestStatus
	}

	lastTestAt := *ep.lastTestAt
	return &lastTestAt, ep.lastTestStatus
}

func (ep *EmailProvider) setTestResult(at time.Time, status string) {
	ep.lastTestMu.Lock()
	defer ep.lastTestMu.Unlock()

	ep.lastTestAt = &at
	ep.lastTestStatus = status
}

// Close performs cleanup
func (ep *EmailProvider) Close() error {
	return nil
}

// newEmailClient builds a go-mail client with the provider's TLS policy.
//
// Decision D5: use_tls=true maps to mandatory STARTTLS, use_tls=false to
// opportunistic STARTTLS (gomail's effective behaviour). Port 465 keeps
// gomail's implicit-TLS behaviour, since a plaintext STARTTLS dial there
// would break every existing 465 config.
func newEmailClient(config *EmailConfig, timeout time.Duration) (*mail.Client, error) {
	// WithTLSPolicy rather than WithTLSPortPolicy: the latter rewrites the port
	// to 587 and adds a port-25 fallback when the client is still on the
	// default port, but we always dial the operator's configured port.
	options := []mail.Option{
		mail.WithPort(config.Port),
		mail.WithTimeout(timeout),
	}

	switch {
	case config.Port == emailTLSPort:
		options = append(options, mail.WithSSL())
	case config.UseTLS:
		options = append(options, mail.WithTLSPolicy(mail.TLSMandatory))
	default:
		options = append(options, mail.WithTLSPolicy(mail.TLSOpportunistic))
	}

	if config.Username != "" {
		options = append(options,
			mail.WithUsername(config.Username),
			mail.WithPassword(config.Password),
			mail.WithSMTPAuth(mail.SMTPAuthAutoDiscover),
		)
	}

	return mail.NewClient(config.Host, options...)
}

// emailRequestTimeout returns the configured timeout, defaulting to 10s.
func emailRequestTimeout(config *EmailConfig) time.Duration {
	if config.TimeoutSeconds > 0 {
		return time.Duration(config.TimeoutSeconds) * time.Second
	}
	return emailDefaultTimeout
}

// Helper function to validate email format
func isValidEmail(email string) bool {
	// Basic email validation
	if email == "" {
		return false
	}

	// Check for @ symbol
	atIndex := -1
	for i, r := range email {
		if r == '@' {
			if atIndex != -1 {
				return false // Multiple @ symbols
			}
			atIndex = i
		}
	}

	if atIndex == -1 || atIndex == 0 || atIndex == len(email)-1 {
		return false
	}

	// Check for valid domain
	domain := email[atIndex+1:]
	return isValidDomain(domain)
}

// Helper function to validate domain format
func isValidDomain(domain string) bool {
	if domain == "" {
		return false
	}

	// Must contain at least one dot and a TLD
	hasDot := false
	for _, r := range domain {
		if r == '.' {
			hasDot = true
			break
		}
	}

	return hasDot
}

// Helper function to determine if SMTP error is retryable
func isRetryableEmailError(err error) bool {
	if err == nil {
		return false
	}

	// A cancelled or expired context is terminal; retrying cannot help.
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}

	// SMTP command failures carry the server status code: 4xx transient
	// failures are retryable, 5xx permanent failures (including auth
	// rejections) are not.
	var sendErr *mail.SendError
	if errors.As(err, &sendErr) {
		switch code := sendErr.ErrorCode(); {
		case code >= 400 && code < 500:
			return true
		case code >= 500:
			return false
		}
	}

	var smtpErr *textproto.Error
	if errors.As(err, &smtpErr) {
		return smtpErr.Code >= 400 && smtpErr.Code < 500
	}

	// Network failures are transient.
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}

	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ECONNRESET) ||
		errors.Is(err, syscall.EPIPE) {
		return true
	}

	// Fall back to text matching for errors that escape the typed checks.
	errText := strings.ToLower(err.Error())
	for _, fragment := range []string{
		"timeout",
		"connection refused",
		"connection reset",
		"temporary failure",
		"service unavailable",
		"try again later",
		"eof",
	} {
		if strings.Contains(errText, fragment) {
			return true
		}
	}

	return false
}
