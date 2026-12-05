package unit

import (
	"context"
	"errors"
	"fmt"
	"io"
	"testing"

	"github.com/developertyrone/notimulti/internal/providers"
)

func TestProviderIsRetryableClassifiesSendErrors(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{name: "nil is not retryable", err: nil, want: false},
		{name: "generic send error defaults to retryable", err: errors.New("smtp is down"), want: true},
		{name: "explicit non-retryable sentinel", err: providers.ErrNonRetryable, want: false},
		{
			name: "wrapped non-retryable error",
			err:  fmt.Errorf("%w: bad token", providers.ErrNonRetryable),
			want: false,
		},
		{
			name: "non-retryable wrapper keeps the underlying error",
			err:  fmt.Errorf("%w: %w", providers.ErrNonRetryable, context.DeadlineExceeded),
			want: false,
		},
		{
			name: "provider-owned timeout without the sentinel stays retryable",
			err:  fmt.Errorf("send timed out: %w", context.DeadlineExceeded),
			want: true,
		},
		{
			name: "unrelated wrapped error stays retryable",
			err:  fmt.Errorf("dial: %w", io.ErrUnexpectedEOF),
			want: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := providers.IsRetryable(tt.err); got != tt.want {
				t.Fatalf("IsRetryable(%v) = %v, want %v", tt.err, got, tt.want)
			}
		})
	}
}
