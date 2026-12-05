package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestVersionDefaultsToDev(t *testing.T) {
	if Version != "dev" {
		t.Fatalf("Version = %q, want %q", Version, "dev")
	}
}

func TestRetentionDaysFromEnv(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  int
	}{
		{name: "unset defaults to 90", value: "", want: 90},
		{name: "explicit value is used", value: "30", want: 30},
		{name: "zero disables cleanup", value: "0", want: 0},
		{name: "negative disables cleanup", value: "-5", want: -5},
		{name: "invalid value falls back to default", value: "not-a-number", want: 90},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("LOG_RETENTION_DAYS", tt.value)
			if got := retentionDaysFromEnv(testLogger()); got != tt.want {
				t.Fatalf("retentionDaysFromEnv() = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestStartRetentionDisabled(t *testing.T) {
	for _, days := range []int{0, -3} {
		t.Run(fmt.Sprintf("%d_days", days), func(t *testing.T) {
			var buf bytes.Buffer
			logger := slog.New(slog.NewTextHandler(&buf, nil))
			cleaner := &fakeLogCleaner{}

			runner := startRetention(cleaner, days, logger)
			if runner != nil {
				t.Fatalf("startRetention(%d) returned a runner, want nil", days)
			}

			time.Sleep(20 * time.Millisecond)
			if got := cleaner.callCount(); got != 0 {
				t.Fatalf("cleanup calls = %d, want 0 when disabled", got)
			}

			logged := buf.String()
			if !strings.Contains(logged, "disabled") {
				t.Fatalf("startup log does not mention disabled policy: %q", logged)
			}
			if !strings.Contains(logged, fmt.Sprintf("log_retention_days=%d", days)) {
				t.Fatalf("startup log does not include the configured days: %q", logged)
			}
		})
	}
}

func TestStartRetentionEnabled(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, nil))
	cleaner := &fakeLogCleaner{}

	runner := startRetention(cleaner, 30, logger)
	if runner == nil {
		t.Fatal("startRetention(30) returned nil, want a runner")
	}
	t.Cleanup(runner.Stop)

	waitForCleanupCalls(t, cleaner, 1, 2*time.Second)
	runner.Stop() // wait for the run loop to finish writing before reading the log

	if got := cleaner.lastDays(); got != 30 {
		t.Fatalf("cleanup called with %d days, want 30", got)
	}
	logged := buf.String()
	if !strings.Contains(logged, "enabled") {
		t.Fatalf("startup log does not mention enabled policy: %q", logged)
	}
	if !strings.Contains(logged, "rows_deleted=0") {
		t.Fatalf("cleanup result not logged at INFO with rows_deleted: %q", logged)
	}
}

func TestRetentionRunnerRunsAtStartupAndOnInterval(t *testing.T) {
	cleaner := &fakeLogCleaner{}
	runner := newRetentionRunner(cleaner, 45, 10*time.Millisecond, testLogger())
	runner.Start()
	defer runner.Stop()

	waitForCleanupCalls(t, cleaner, 3, 2*time.Second)

	for _, days := range cleaner.recordedDays() {
		if days != 45 {
			t.Fatalf("cleanup called with %d days, want 45", days)
		}
	}
}

func TestRetentionRunnerStopsCleanly(t *testing.T) {
	baseline := runtime.NumGoroutine()

	cleaner := &fakeLogCleaner{
		block:   true,
		started: make(chan struct{}),
		sawDone: make(chan struct{}),
	}
	runner := newRetentionRunner(cleaner, 30, time.Hour, testLogger())
	runner.Start()

	select {
	case <-cleaner.started:
	case <-time.After(2 * time.Second):
		t.Fatal("startup cleanup did not start")
	}

	stopped := make(chan struct{})
	go func() {
		runner.Stop()
		close(stopped)
	}()

	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("Stop did not return after shutdown")
	}

	select {
	case <-cleaner.sawDone:
	default:
		t.Fatal("in-flight cleanup did not observe context cancellation")
	}

	waitForGoroutines(t, baseline, 2*time.Second)
}

func TestStatusRefreshSecondsFromEnv(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  int
	}{
		{name: "unset defaults to 30", value: "", want: 30},
		{name: "explicit value is used", value: "45", want: 45},
		{name: "lower bound is kept", value: "5", want: 5},
		{name: "upper bound is kept", value: "300", want: 300},
		{name: "below lower bound is clamped", value: "4", want: 5},
		{name: "above upper bound is clamped", value: "301", want: 300},
		{name: "zero is clamped", value: "0", want: 5},
		{name: "negative is clamped", value: "-10", want: 5},
		{name: "invalid value falls back to default", value: "not-a-number", want: 30},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("STATUS_REFRESH_SECONDS", tt.value)
			if got := statusRefreshSecondsFromEnv(testLogger()); got != tt.want {
				t.Fatalf("statusRefreshSecondsFromEnv() = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestQueueWorkersFromEnv(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  int
	}{
		{name: "unset defaults to 4", value: "", want: 4},
		{name: "explicit value is used", value: "8", want: 8},
		{name: "lower bound is kept", value: "1", want: 1},
		{name: "upper bound is kept", value: "32", want: 32},
		{name: "below lower bound is clamped", value: "0", want: 1},
		{name: "negative is clamped", value: "-10", want: 1},
		{name: "above upper bound is clamped", value: "33", want: 32},
		{name: "invalid value falls back to default", value: "many", want: 4},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("QUEUE_WORKERS", tt.value)
			if got := queueWorkersFromEnv(testLogger()); got != tt.want {
				t.Fatalf("queueWorkersFromEnv() = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestQueueMaxAttemptsFromEnv(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  int
	}{
		{name: "unset defaults to 3", value: "", want: 3},
		{name: "explicit value is used", value: "5", want: 5},
		{name: "one attempt is allowed", value: "1", want: 1},
		{name: "zero falls back to default", value: "0", want: 3},
		{name: "negative falls back to default", value: "-4", want: 3},
		{name: "invalid value falls back to default", value: "many", want: 3},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("QUEUE_MAX_ATTEMPTS", tt.value)
			if got := queueMaxAttemptsFromEnv(testLogger()); got != tt.want {
				t.Fatalf("queueMaxAttemptsFromEnv() = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestQueueMaxAgeFromEnv(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  time.Duration
	}{
		{name: "unset defaults to one hour", value: "", want: time.Hour},
		{name: "explicit duration is used", value: "30m", want: 30 * time.Minute},
		{name: "hours are accepted", value: "2h", want: 2 * time.Hour},
		{name: "zero falls back to default", value: "0s", want: time.Hour},
		{name: "negative falls back to default", value: "-1h", want: time.Hour},
		{name: "invalid value falls back to default", value: "soon", want: time.Hour},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("QUEUE_MAX_AGE", tt.value)
			if got := queueMaxAgeFromEnv(testLogger()); got != tt.want {
				t.Fatalf("queueMaxAgeFromEnv() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestStatusRefreshRunnerRunsAtStartupAndOnInterval(t *testing.T) {
	refresher := &fakeStatusRefresher{checked: 3}
	runner := newStatusRefreshRunner(refresher, 10*time.Millisecond, testLogger())
	runner.Start()
	defer runner.Stop()

	waitForStatusRefreshes(t, refresher, 3, 2*time.Second)

	if got := refresher.lastChecked(); got != 3 {
		t.Fatalf("RefreshAll() checked %d providers, want 3", got)
	}
}

func TestStatusRefreshRunnerStopsCleanly(t *testing.T) {
	baseline := runtime.NumGoroutine()

	refresher := &fakeStatusRefresher{
		block:   true,
		started: make(chan struct{}),
		sawDone: make(chan struct{}),
	}
	runner := newStatusRefreshRunner(refresher, time.Hour, testLogger())
	runner.Start()

	select {
	case <-refresher.started:
	case <-time.After(2 * time.Second):
		t.Fatal("startup refresh did not start")
	}

	stopped := make(chan struct{})
	go func() {
		runner.Stop()
		close(stopped)
	}()

	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("Stop did not return after shutdown")
	}

	select {
	case <-refresher.sawDone:
	default:
		t.Fatal("in-flight refresh did not observe context cancellation")
	}

	waitForGoroutines(t, baseline, 2*time.Second)
}

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

type fakeStatusRefresher struct {
	mu        sync.Mutex
	calls     int
	checked   int
	block     bool
	started   chan struct{}
	sawDone   chan struct{}
	startOnce sync.Once
	doneOnce  sync.Once
}

func (f *fakeStatusRefresher) RefreshAll(ctx context.Context) (int, error) {
	f.mu.Lock()
	f.calls++
	checked := f.checked
	f.mu.Unlock()

	f.startOnce.Do(func() {
		if f.started != nil {
			close(f.started)
		}
	})

	if f.block {
		<-ctx.Done()
		f.doneOnce.Do(func() {
			if f.sawDone != nil {
				close(f.sawDone)
			}
		})
		return 0, ctx.Err()
	}

	return checked, nil
}

func (f *fakeStatusRefresher) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func (f *fakeStatusRefresher) lastChecked() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.checked
}

func waitForStatusRefreshes(t *testing.T, refresher *fakeStatusRefresher, want int, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if refresher.callCount() >= want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("status refresh calls = %d, want at least %d", refresher.callCount(), want)
}

type fakeLogCleaner struct {
	mu        sync.Mutex
	calls     int
	days      []int
	block     bool
	started   chan struct{}
	sawDone   chan struct{}
	startOnce sync.Once
	doneOnce  sync.Once
}

func (f *fakeLogCleaner) CleanupOldLogs(ctx context.Context, retentionDays int) (int64, error) {
	f.mu.Lock()
	f.calls++
	f.days = append(f.days, retentionDays)
	f.mu.Unlock()

	f.startOnce.Do(func() {
		if f.started != nil {
			close(f.started)
		}
	})

	if f.block {
		<-ctx.Done()
		f.doneOnce.Do(func() {
			if f.sawDone != nil {
				close(f.sawDone)
			}
		})
		return 0, ctx.Err()
	}

	return 0, nil
}

func (f *fakeLogCleaner) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func (f *fakeLogCleaner) lastDays() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.days) == 0 {
		return 0
	}
	return f.days[len(f.days)-1]
}

func (f *fakeLogCleaner) recordedDays() []int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]int(nil), f.days...)
}

func waitForCleanupCalls(t *testing.T, cleaner *fakeLogCleaner, want int, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cleaner.callCount() >= want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("cleanup calls = %d, want at least %d", cleaner.callCount(), want)
}

func waitForGoroutines(t *testing.T, baseline int, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if runtime.NumGoroutine() <= baseline {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("goroutine leak: baseline = %d, current = %d", baseline, runtime.NumGoroutine())
}
