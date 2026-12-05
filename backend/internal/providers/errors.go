package providers

import "errors"

// ErrNonRetryable marks a send failure that a later attempt cannot fix, such
// as an authentication rejection or a malformed recipient. Providers tag such
// errors; the delivery pipeline owns the retry schedule and decides whether to
// retry, record a retry, or fail the notification.
var ErrNonRetryable = errors.New("non-retryable error")

// IsRetryable reports whether err may succeed on a later attempt. Unmarked
// errors default to retryable so a transient failure is not dropped; only
// errors wrapping ErrNonRetryable are treated as permanent. A nil error is not
// retryable.
func IsRetryable(err error) bool {
	if err == nil {
		return false
	}
	return !errors.Is(err, ErrNonRetryable)
}
