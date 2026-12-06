package providers

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/PaulSonOfLars/gotgbot/v2"
)

const (
	telegramDefaultTimeout = 5 * time.Second
)

// TelegramProvider implements the Provider interface for Telegram Bot API
type TelegramProvider struct {
	id             string
	bot            *gotgbot.Bot
	client         *http.Client
	config         *TelegramConfig
	timeout        time.Duration
	lastTestMu     sync.RWMutex
	lastTestAt     *time.Time
	lastTestStatus string
}

// NewTelegramProvider creates a new Telegram provider instance
func NewTelegramProvider(id string, config *TelegramConfig) (*TelegramProvider, error) {
	if config == nil {
		return nil, fmt.Errorf("config cannot be nil")
	}

	if config.BotToken == "" {
		return nil, fmt.Errorf("bot_token is required")
	}

	timeout := telegramRequestTimeout(config)
	client := &http.Client{Timeout: timeout}

	bot, err := gotgbot.NewBot(config.BotToken, &gotgbot.BotOpts{
		BotClient: &gotgbot.BaseBotClient{
			Client: *client,
			DefaultRequestOpts: &gotgbot.RequestOpts{
				APIURL:  telegramAPIURL(config.APIEndpoint),
				Timeout: timeout,
			},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create bot API: %w", err)
	}

	return &TelegramProvider{
		id:      id,
		bot:     bot,
		client:  client,
		config:  config,
		timeout: timeout,
	}, nil
}

// Send sends a notification via Telegram. It performs exactly one delivery
// attempt; the durable delivery queue owns the retry schedule.
func (tp *TelegramProvider) Send(ctx context.Context, notification *Notification) error {
	if notification == nil {
		return fmt.Errorf("%w: notification cannot be nil", ErrNonRetryable)
	}

	if notification.Recipient == "" {
		return fmt.Errorf("%w: recipient (chat_id) cannot be empty", ErrNonRetryable)
	}

	chatID, err := parseChatID(notification.Recipient)
	if err != nil {
		return fmt.Errorf("%w: invalid chat_id: %w", ErrNonRetryable, err)
	}

	// Prepare message with optional parse mode
	parseMode := tp.config.ParseMode
	if parseMode == "" {
		parseMode = "HTML"
	}

	text := notification.Message
	if notification.Subject != "" {
		text = fmt.Sprintf("<b>%s</b>\n\n%s", notification.Subject, notification.Message)
	}

	// Bound this single attempt by the configured timeout. Retrying is owned by
	// the durable delivery queue, which stores the next attempt time.
	sendCtx, cancel := context.WithTimeout(ctx, tp.timeout)
	defer cancel()

	_, err = tp.bot.SendMessageWithContext(sendCtx, chatID, text, &gotgbot.SendMessageOpts{
		ParseMode: parseMode,
	})
	if err == nil {
		return nil
	}

	// The caller cancelled (for example during shutdown): surface its context
	// error so the pipeline can leave the row resumable.
	if ctxErr := ctx.Err(); ctxErr != nil {
		return fmt.Errorf("context cancelled: %w", ctxErr)
	}

	// The provider's own deadline is transient; the durable retry policy owns
	// the next attempt.
	if ctxErr := sendCtx.Err(); ctxErr != nil {
		return fmt.Errorf("send timed out: %w", ctxErr)
	}

	if !isRetryableError(err) {
		return fmt.Errorf("%w: %w", ErrNonRetryable, err)
	}
	return err
}

// GetStatus returns the current status of the provider.
func (tp *TelegramProvider) GetStatus() *ProviderStatus {
	return tp.GetStatusWithContext(context.Background())
}

// GetStatusWithContext probes the provider within the caller's context,
// further bounded by the provider's configured timeout.
func (tp *TelegramProvider) GetStatusWithContext(ctx context.Context) *ProviderStatus {
	ctx, cancel := context.WithTimeout(ctx, tp.timeout)
	defer cancel()

	lastTestAt, lastTestStatus := tp.testMetadata()

	// Try to get bot info to verify connectivity
	user, err := tp.bot.GetMeWithContext(ctx, nil)
	if err != nil {
		return &ProviderStatus{
			Status:         StatusError,
			LastUpdated:    time.Now(),
			ErrorMessage:   fmt.Sprintf("bot connectivity check failed: %v", err),
			LastTestAt:     lastTestAt,     // T049
			LastTestStatus: lastTestStatus, // T049
		}
	}

	return &ProviderStatus{
		Status:         StatusActive,
		LastUpdated:    time.Now(),
		ErrorMessage:   fmt.Sprintf("Bot: @%s (%s)", user.Username, user.FirstName),
		LastTestAt:     lastTestAt,     // T049
		LastTestStatus: lastTestStatus, // T049
	}
}

// GetID returns the provider ID
func (tp *TelegramProvider) GetID() string {
	return tp.id
}

// GetType returns the provider type
func (tp *TelegramProvider) GetType() string {
	return "telegram"
}

// GetTestRecipient returns the default_chat_id for test notifications (T050)
func (tp *TelegramProvider) GetTestRecipient() (string, error) {
	if tp.config.DefaultChatID == "" {
		return "", fmt.Errorf("default_chat_id not configured for Telegram provider %s", tp.id)
	}
	return tp.config.DefaultChatID, nil
}

// Test sends a test notification and updates last test metadata (T051)
func (tp *TelegramProvider) Test(ctx context.Context) error {
	// Get test recipient
	recipient, err := tp.GetTestRecipient()
	if err != nil {
		return fmt.Errorf("failed to get test recipient: %w", err)
	}

	// Create test notification with timestamp (T052)
	timestamp := time.Now().UTC().Format("2006-01-02 15:04:05 MST")
	testNotification := &Notification{
		ID:         fmt.Sprintf("test-%s-%d", tp.id, time.Now().Unix()),
		ProviderID: tp.id,
		Recipient:  recipient,
		Message:    fmt.Sprintf("Test notification from notimulti server - %s", timestamp),
		Priority:   PriorityNormal,
		Timestamp:  time.Now(),
	}

	// Send test notification
	err = tp.Send(ctx, testNotification)

	// Update last test metadata (T051)
	if err != nil {
		tp.setTestResult(time.Now(), "failed")
		return fmt.Errorf("test notification failed: %w", err)
	}

	tp.setTestResult(time.Now(), "success")
	return nil
}

func (tp *TelegramProvider) testMetadata() (*time.Time, string) {
	tp.lastTestMu.RLock()
	defer tp.lastTestMu.RUnlock()

	if tp.lastTestAt == nil {
		return nil, tp.lastTestStatus
	}

	lastTestAt := *tp.lastTestAt
	return &lastTestAt, tp.lastTestStatus
}

func (tp *TelegramProvider) setTestResult(at time.Time, status string) {
	tp.lastTestMu.Lock()
	defer tp.lastTestMu.Unlock()

	tp.lastTestAt = &at
	tp.lastTestStatus = status
}

// Close performs cleanup by closing idle HTTP connections.
func (tp *TelegramProvider) Close() error {
	if tp.client != nil {
		tp.client.CloseIdleConnections()
	}
	return nil
}

// Helper function to parse chat ID from string
func parseChatID(chatIDStr string) (int64, error) {
	var chatID int64
	_, err := fmt.Sscanf(chatIDStr, "%d", &chatID)
	if err != nil {
		return 0, fmt.Errorf("invalid chat_id format: %s", chatIDStr)
	}
	return chatID, nil
}

// Helper function to determine if error is retryable
func isRetryableError(err error) bool {
	if err == nil {
		return false
	}

	// A cancelled or expired caller context is terminal; retrying cannot help.
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}

	var telegramErr *gotgbot.TelegramError
	if errors.As(err, &telegramErr) {
		// Rate limiting (429) is retryable; RetryAfter is Telegram's hint for it.
		if telegramErr.Code == http.StatusTooManyRequests {
			return true
		}
		if telegramErr.ResponseParams != nil && telegramErr.ResponseParams.RetryAfter > 0 {
			return true
		}
		// Transient server-side failures are retryable, client errors are not.
		return telegramErr.Code >= http.StatusInternalServerError
	}

	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}

	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ECONNRESET) ||
		errors.Is(err, syscall.EPIPE) {
		return true
	}

	// Fall back to text matching for errors that escape the typed checks.
	errText := strings.ToLower(err.Error())
	for _, fragment := range []string{"timeout", "connection refused", "connection reset", "eof", "temporary failure"} {
		if strings.Contains(errText, fragment) {
			return true
		}
	}

	return false
}

// telegramRequestTimeout returns the configured timeout, defaulting to 5s.
func telegramRequestTimeout(config *TelegramConfig) time.Duration {
	if config.TimeoutSeconds > 0 {
		return time.Duration(config.TimeoutSeconds) * time.Second
	}
	return telegramDefaultTimeout
}

// telegramAPIURL converts a legacy go-telegram-bot-api endpoint template
// (https://host/bot%s/%s) into the base URL expected by gotgbot/v2. A plain
// base URL is returned unchanged so both config shapes keep working.
func telegramAPIURL(endpoint string) string {
	endpoint = strings.TrimSpace(endpoint)
	endpoint = strings.TrimSuffix(endpoint, "/")

	const legacySuffix = "/bot%s/%s"
	if strings.HasSuffix(endpoint, legacySuffix) {
		return strings.TrimSuffix(endpoint, legacySuffix)
	}

	return endpoint
}
