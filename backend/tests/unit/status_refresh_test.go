package unit

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/developertyrone/notimulti/internal/providers"
	"github.com/developertyrone/notimulti/tests/testhelpers"
)

// statusProbeProvider lets a test control the context-aware probe without
// implementing the whole Provider surface each time.
type statusProbeProvider struct {
	id       string
	probe    func() *providers.ProviderStatus
	probeCtx func(context.Context) *providers.ProviderStatus
}

func (p *statusProbeProvider) Send(context.Context, *providers.Notification) error { return nil }

func (p *statusProbeProvider) GetStatus() *providers.ProviderStatus {
	if p.probe != nil {
		return p.probe()
	}
	panic("GetStatus must not be called when a context-aware probe is available")
}

func (p *statusProbeProvider) GetStatusWithContext(ctx context.Context) *providers.ProviderStatus {
	if p.probeCtx != nil {
		return p.probeCtx(ctx)
	}
	return p.GetStatus()
}

func (p *statusProbeProvider) GetID() string { return p.id }

func (p *statusProbeProvider) GetType() string { return "test" }

func (p *statusProbeProvider) Close() error { return nil }

func (p *statusProbeProvider) GetTestRecipient() (string, error) { return "test@example.com", nil }

func (p *statusProbeProvider) Test(context.Context) error { return nil }

func TestRegistryRefreshAllProbesConcurrentlyAndCaches(t *testing.T) {
	const providerCount = 12

	registry := providers.NewRegistry()
	release := make(chan struct{})
	var releaseOnce sync.Once
	var started int32

	for i := 0; i < providerCount; i++ {
		id := string(rune('a' + i))
		mock := &testhelpers.MockProvider{
			IDFunc:   func() string { return id },
			TypeFunc: func() string { return "email" },
			StatusFunc: func() *providers.ProviderStatus {
				if atomic.AddInt32(&started, 1) == providerCount {
					releaseOnce.Do(func() { close(release) })
				}
				select {
				case <-release:
				case <-time.After(2 * time.Second):
					t.Error("probes did not run concurrently")
				}
				return &providers.ProviderStatus{Status: providers.StatusActive, LastUpdated: time.Now()}
			},
		}
		mustRegisterProvider(t, registry, mock)
	}

	checked, err := registry.RefreshAll(context.Background())
	if err != nil {
		t.Fatalf("RefreshAll() failed: %v", err)
	}
	if checked != providerCount {
		t.Fatalf("RefreshAll() checked %d providers, want %d", checked, providerCount)
	}
	if got := atomic.LoadInt32(&started); got != providerCount {
		t.Fatalf("GetStatus() calls = %d, want %d", got, providerCount)
	}

	for i := 0; i < providerCount; i++ {
		id := string(rune('a' + i))
		cached, err := registry.CachedStatus(id)
		if err != nil {
			t.Fatalf("CachedStatus(%q) failed: %v", id, err)
		}
		if cached.Status == nil || cached.Status.Status != providers.StatusActive {
			t.Fatalf("cached status for %q = %+v, want active", id, cached.Status)
		}
		if cached.CheckedAt.IsZero() {
			t.Fatalf("cached status for %q was not marked as checked", id)
		}
		if !cached.Fresh {
			t.Fatalf("cached status for %q is not fresh after refresh", id)
		}
	}
}

func TestRegistryRefreshAllCapsProbeDeadline(t *testing.T) {
	registry := providers.NewRegistry()

	var (
		deadline    time.Time
		hasDeadline bool
	)
	provider := &statusProbeProvider{
		id: "provider-1",
		probeCtx: func(ctx context.Context) *providers.ProviderStatus {
			deadline, hasDeadline = ctx.Deadline()
			return &providers.ProviderStatus{Status: providers.StatusActive}
		},
	}
	mustRegisterProvider(t, registry, provider)

	if _, err := registry.RefreshAll(context.Background()); err != nil {
		t.Fatalf("RefreshAll() failed: %v", err)
	}
	if !hasDeadline {
		t.Fatal("probe context has no deadline, want a bounded probe")
	}
	if remaining := time.Until(deadline); remaining > providers.MaxStatusProbeTimeout {
		t.Fatalf("probe deadline is %v away, want at most %v", remaining, providers.MaxStatusProbeTimeout)
	}
}

func TestRegistryRefreshAllHonoursCancellation(t *testing.T) {
	registry := providers.NewRegistry()

	started := make(chan struct{})
	stopped := make(chan struct{})
	provider := &statusProbeProvider{
		id: "provider-1",
		probeCtx: func(ctx context.Context) *providers.ProviderStatus {
			close(started)
			<-ctx.Done()
			close(stopped)
			return nil
		},
	}
	mustRegisterProvider(t, registry, provider)

	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() {
		_, err := registry.RefreshAll(ctx)
		result <- err
	}()

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("refresh probe did not start")
	}

	cancel()

	select {
	case err := <-result:
		if err == nil {
			t.Fatal("RefreshAll() returned nil error after cancellation")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("RefreshAll() did not return after cancellation")
	}

	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("in-flight probe did not observe cancellation")
	}
}

func TestRegistryRefreshAllDiscardsResultAfterProviderReplacement(t *testing.T) {
	registry := providers.NewRegistry()

	started := make(chan struct{})
	release := make(chan struct{})
	oldProvider := &statusProbeProvider{
		id: "provider-1",
		probeCtx: func(context.Context) *providers.ProviderStatus {
			close(started)
			<-release
			return &providers.ProviderStatus{
				Status:       providers.StatusError,
				ErrorMessage: "result from the replaced provider",
			}
		},
	}
	mustRegisterProvider(t, registry, oldProvider)

	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = registry.RefreshAll(context.Background())
	}()

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("refresh probe did not start")
	}

	newProvider := &testhelpers.MockProvider{
		IDFunc:   func() string { return "provider-1" },
		TypeFunc: func() string { return "email" },
	}
	if err := registry.Replace("provider-1", newProvider); err != nil {
		t.Fatalf("Replace() failed: %v", err)
	}

	close(release)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("RefreshAll() did not finish")
	}

	cached, err := registry.CachedStatus("provider-1")
	if err != nil {
		t.Fatalf("CachedStatus() failed: %v", err)
	}
	if cached.Status.Status != providers.StatusInitializing {
		t.Fatalf("cached status = %q, want %q (the old probe must not overwrite the replacement)",
			cached.Status.Status, providers.StatusInitializing)
	}
	if !cached.CheckedAt.IsZero() {
		t.Fatalf("checkedAt = %v, want zero for the replacement", cached.CheckedAt)
	}
}
