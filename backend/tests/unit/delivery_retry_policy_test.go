package unit

import (
	"reflect"
	"testing"
	"time"

	"github.com/developertyrone/notimulti/internal/delivery"
)

func TestDefaultRetryPolicyMatchesSpec(t *testing.T) {
	policy := delivery.DefaultRetryPolicy()

	if policy.MaxAttempts != 3 {
		t.Errorf("MaxAttempts = %d, want 3", policy.MaxAttempts)
	}
	if policy.MaxAge != time.Hour {
		t.Errorf("MaxAge = %s, want 1h", policy.MaxAge)
	}
	wantDelays := []time.Duration{time.Second, 10 * time.Second, time.Minute}
	if !reflect.DeepEqual(policy.Delays, wantDelays) {
		t.Errorf("Delays = %v, want %v", policy.Delays, wantDelays)
	}
	if policy.JitterFraction != 0.2 {
		t.Errorf("JitterFraction = %v, want 0.2", policy.JitterFraction)
	}
}

func TestRetryPolicyDelayAppliesJitterWithinTwentyPercent(t *testing.T) {
	policy := delivery.DefaultRetryPolicy()

	tests := []struct {
		failedAttempt int
		nominal       time.Duration
	}{
		{failedAttempt: 1, nominal: time.Second},
		{failedAttempt: 2, nominal: 10 * time.Second},
		{failedAttempt: 3, nominal: time.Minute},
	}

	for _, tt := range tests {
		low := time.Duration(float64(tt.nominal) * 0.8)
		high := time.Duration(float64(tt.nominal) * 1.2)

		seen := make(map[time.Duration]bool)
		for i := 0; i < 100; i++ {
			delay := policy.Delay(tt.failedAttempt)
			if delay < low || delay > high {
				t.Fatalf("Delay(%d) = %s, want within [%s, %s] (+/-20%% jitter)",
					tt.failedAttempt, delay, low, high)
			}
			seen[delay] = true
		}
		if len(seen) < 2 {
			t.Fatalf("Delay(%d) produced the same value 100 times (%s); jitter is not applied",
				tt.failedAttempt, low)
		}
	}
}

func TestRetryPolicyDelayClampsToAvailableSchedule(t *testing.T) {
	policy := delivery.RetryPolicy{Delays: []time.Duration{time.Second, 2 * time.Second}}

	if got := policy.Delay(0); got != time.Second {
		t.Errorf("Delay(0) = %s, want the first delay %s", got, time.Second)
	}
	if got := policy.Delay(2); got != 2*time.Second {
		t.Errorf("Delay(2) = %s, want %s", got, 2*time.Second)
	}
	if got := policy.Delay(99); got != 2*time.Second {
		t.Errorf("Delay(99) = %s, want the last delay %s", got, 2*time.Second)
	}
}

func TestRetryPolicyNormalizedFillsPartialConfiguration(t *testing.T) {
	defaults := delivery.DefaultRetryPolicy()

	tests := []struct {
		name string
		in   delivery.RetryPolicy
		want delivery.RetryPolicy
	}{
		{name: "zero value selects defaults", in: delivery.RetryPolicy{}, want: defaults},
		{
			name: "custom attempts and age keep default schedule",
			in:   delivery.RetryPolicy{MaxAttempts: 5, MaxAge: 2 * time.Hour},
			want: delivery.RetryPolicy{
				MaxAttempts:    5,
				MaxAge:         2 * time.Hour,
				Delays:         defaults.Delays,
				JitterFraction: defaults.JitterFraction,
			},
		},
		{
			name: "invalid attempts and age fall back",
			in:   delivery.RetryPolicy{MaxAttempts: -1, MaxAge: -time.Hour},
			want: defaults,
		},
		{
			name: "custom schedule is preserved",
			in:   delivery.RetryPolicy{Delays: []time.Duration{500 * time.Millisecond}},
			want: delivery.RetryPolicy{
				MaxAttempts:    defaults.MaxAttempts,
				MaxAge:         defaults.MaxAge,
				Delays:         []time.Duration{500 * time.Millisecond},
				JitterFraction: defaults.JitterFraction,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.in.Normalized()
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("Normalized() = %+v, want %+v", got, tt.want)
			}
		})
	}
}
