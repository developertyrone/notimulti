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

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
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
