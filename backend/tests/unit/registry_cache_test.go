package unit

import (
	"sync"
	"testing"
	"time"

	"github.com/developertyrone/notimulti/internal/providers"
	"github.com/developertyrone/notimulti/tests/testhelpers"
)

func TestRegistryCachedStatusFreshness(t *testing.T) {
	now := time.Now()

	tests := []struct {
		name       string
		checkedAt  time.Time
		wantFresh  bool
		wantStatus string
	}{
		{
			name:       "fresh entry",
			checkedAt:  now.Add(-time.Second),
			wantFresh:  true,
			wantStatus: providers.StatusActive,
		},
		{
			name:       "stale entry",
			checkedAt:  now.Add(-providers.DefaultStatusTTL - time.Second),
			wantFresh:  false,
			wantStatus: providers.StatusActive,
		},
		{
			name:       "expired never checked",
			checkedAt:  time.Time{},
			wantFresh:  false,
			wantStatus: providers.StatusInitializing,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			registry := providers.NewRegistry()
			mock := &testhelpers.MockProvider{
				IDFunc:   func() string { return "provider-1" },
				TypeFunc: func() string { return "email" },
			}
			mustRegisterProvider(t, registry, mock)

			if !tt.checkedAt.IsZero() {
				status := &providers.ProviderStatus{
					Status:      providers.StatusActive,
					LastUpdated: tt.checkedAt,
				}
				if err := registry.UpdateCachedStatus("provider-1", status, tt.checkedAt); err != nil {
					t.Fatalf("UpdateCachedStatus() failed: %v", err)
				}
			}

			cached, err := registry.CachedStatus("provider-1")
			if err != nil {
				t.Fatalf("CachedStatus() failed: %v", err)
			}

			if cached.ID != "provider-1" || cached.Type != "email" {
				t.Fatalf("CachedStatus() identity = %q/%q, want provider-1/email", cached.ID, cached.Type)
			}
			if cached.Fresh != tt.wantFresh {
				t.Fatalf("Fresh = %v, want %v (checked at %v)", cached.Fresh, tt.wantFresh, cached.CheckedAt)
			}
			if cached.Status == nil || cached.Status.Status != tt.wantStatus {
				t.Fatalf("Status = %+v, want %q", cached.Status, tt.wantStatus)
			}
			if tt.checkedAt.IsZero() && !cached.CheckedAt.IsZero() {
				t.Fatalf("CheckedAt = %v, want zero for an unchecked entry", cached.CheckedAt)
			}
			if !tt.checkedAt.IsZero() && !cached.CheckedAt.Equal(tt.checkedAt) {
				t.Fatalf("CheckedAt = %v, want %v", cached.CheckedAt, tt.checkedAt)
			}
		})
	}
}

func TestRegistryCacheReadsDoNotProbe(t *testing.T) {
	registry := providers.NewRegistry()

	probeCalls := 0
	mock := &testhelpers.MockProvider{
		IDFunc:   func() string { return "provider-1" },
		TypeFunc: func() string { return "email" },
		StatusFunc: func() *providers.ProviderStatus {
			probeCalls++
			return &providers.ProviderStatus{Status: providers.StatusActive}
		},
	}
	mustRegisterProvider(t, registry, mock)
	if probeCalls != 0 {
		t.Fatalf("Register() performed %d live probes, want 0", probeCalls)
	}

	if err := registry.UpdateCachedStatus("provider-1", &providers.ProviderStatus{
		Status: providers.StatusError,
	}, time.Now()); err != nil {
		t.Fatalf("UpdateCachedStatus() failed: %v", err)
	}

	if _, err := registry.CachedStatus("provider-1"); err != nil {
		t.Fatalf("CachedStatus() failed: %v", err)
	}
	if got := len(registry.ListCached()); got != 1 {
		t.Fatalf("ListCached() returned %d entries, want 1", got)
	}

	if probeCalls != 0 {
		t.Fatalf("cache reads performed %d live probes, want 0", probeCalls)
	}
}

func TestRegistryUpdateCachedStatusMergesChecksum(t *testing.T) {
	registry := providers.NewRegistry()
	mock := &testhelpers.MockProvider{
		IDFunc:   func() string { return "provider-1" },
		TypeFunc: func() string { return "telegram" },
	}
	mustRegisterProvider(t, registry, mock)

	now := time.Now()
	if err := registry.UpdateCachedStatus("provider-1", &providers.ProviderStatus{
		Status:         providers.StatusActive,
		ConfigChecksum: "checksum-1",
	}, now); err != nil {
		t.Fatalf("first UpdateCachedStatus() failed: %v", err)
	}

	// A background probe does not know the config checksum; the cache must keep it.
	if err := registry.UpdateCachedStatus("provider-1", &providers.ProviderStatus{
		Status: providers.StatusError,
	}, now.Add(time.Second)); err != nil {
		t.Fatalf("second UpdateCachedStatus() failed: %v", err)
	}

	cached, err := registry.CachedStatus("provider-1")
	if err != nil {
		t.Fatalf("CachedStatus() failed: %v", err)
	}
	if cached.Status.ConfigChecksum != "checksum-1" {
		t.Fatalf("ConfigChecksum = %q, want checksum-1", cached.Status.ConfigChecksum)
	}

	if err := registry.UpdateCachedStatus("provider-1", &providers.ProviderStatus{
		Status:         providers.StatusActive,
		ConfigChecksum: "checksum-2",
	}, now.Add(2*time.Second)); err != nil {
		t.Fatalf("third UpdateCachedStatus() failed: %v", err)
	}
	cached, err = registry.CachedStatus("provider-1")
	if err != nil {
		t.Fatalf("CachedStatus() failed: %v", err)
	}
	if cached.Status.ConfigChecksum != "checksum-2" {
		t.Fatalf("ConfigChecksum = %q, want checksum-2", cached.Status.ConfigChecksum)
	}
}

func TestRegistryRemoveDropsCachedStatus(t *testing.T) {
	registry := providers.NewRegistry()
	mock := &testhelpers.MockProvider{
		IDFunc:    func() string { return "provider-1" },
		TypeFunc:  func() string { return "email" },
		CloseFunc: func() error { return nil },
	}
	mustRegisterProvider(t, registry, mock)

	if _, err := registry.CachedStatus("provider-1"); err != nil {
		t.Fatalf("CachedStatus() failed before removal: %v", err)
	}

	if err := registry.Remove("provider-1"); err != nil {
		t.Fatalf("Remove() failed: %v", err)
	}

	if _, err := registry.CachedStatus("provider-1"); err == nil {
		t.Fatal("CachedStatus() succeeded after removal, want not-found error")
	}
	if got := len(registry.ListCached()); got != 0 {
		t.Fatalf("ListCached() returned %d entries after removal, want 0", got)
	}
}

func TestRegistryConcurrentCachedAccess(t *testing.T) {
	registry := providers.NewRegistry()
	mock := &testhelpers.MockProvider{
		IDFunc:   func() string { return "provider-1" },
		TypeFunc: func() string { return "email" },
	}
	mustRegisterProvider(t, registry, mock)

	var wg sync.WaitGroup
	for worker := 0; worker < 8; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				status := &providers.ProviderStatus{
					Status:      providers.StatusActive,
					LastUpdated: time.Now(),
				}
				if err := registry.UpdateCachedStatus("provider-1", status, time.Now()); err != nil {
					return
				}
				if _, err := registry.CachedStatus("provider-1"); err != nil {
					return
				}
				_ = registry.ListCached()
			}
		}(worker)
	}

	wg.Wait()

	cached, err := registry.CachedStatus("provider-1")
	if err != nil {
		t.Fatalf("CachedStatus() failed after concurrent access: %v", err)
	}
	if cached.Status == nil || cached.Status.Status != providers.StatusActive {
		t.Fatalf("Status = %+v, want active", cached.Status)
	}
}
