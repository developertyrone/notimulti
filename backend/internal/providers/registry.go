package providers

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

const (
	// DefaultStatusTTL is how long a cached provider status is considered
	// fresh. The background refresh loop derives its interval from the same
	// setting.
	DefaultStatusTTL = 30 * time.Second

	// MaxStatusProbeTimeout caps a single background status probe. Providers
	// still apply their own configured timeout inside this bound.
	MaxStatusProbeTimeout = 10 * time.Second
)

// cacheEntry is a provider status snapshot captured by a probe.
type cacheEntry struct {
	status     *ProviderStatus
	checkedAt  time.Time
	generation uint64
}

// contextStatusProber is implemented by providers that can bound a status
// probe with a caller context. GetStatus remains the context-free probe.
type contextStatusProber interface {
	GetStatusWithContext(ctx context.Context) *ProviderStatus
}

// refreshTarget is a provider snapshot taken before a refresh pass.
type refreshTarget struct {
	id         string
	provider   Provider
	generation uint64
}

// refreshResult is the outcome of one provider probe.
type refreshResult struct {
	target    refreshTarget
	status    *ProviderStatus
	checkedAt time.Time
}

// CachedProviderStatus is a non-probing view of a provider and its last
// recorded status. Fresh reports whether the snapshot is within the registry's
// status TTL.
type CachedProviderStatus struct {
	ID        string
	Type      string
	Status    *ProviderStatus
	CheckedAt time.Time
	Fresh     bool
}

// Registry manages a thread-safe collection of notification providers
type Registry struct {
	mu         sync.RWMutex
	providers  map[string]Provider
	cache      map[string]cacheEntry
	statusTTL  time.Duration
	generation uint64
	logger     *slog.Logger

	// reloadErrors records why the last change to a config file could not be
	// loaded. The detail endpoint surfaces the server's text so the UI can
	// report a failed reload instead of claiming success.
	reloadErrors map[string]string

	// inactiveChecksums records the applied checksum of a disabled provider,
	// which has no registry entry to carry it. It lets the write timeline wait
	// for the watcher to process a disable, exactly like an enable.
	inactiveChecksums map[string]string
}

// NewRegistry creates a new provider registry
func NewRegistry() *Registry {
	return &Registry{
		providers:         make(map[string]Provider),
		cache:             make(map[string]cacheEntry),
		statusTTL:         DefaultStatusTTL,
		reloadErrors:      make(map[string]string),
		inactiveChecksums: make(map[string]string),
	}
}

// RecordConfigReloadError stores the loader error for a config change that
// could not be applied. It is keyed by the config file id, which is the same
// id the detail endpoint serves.
func (r *Registry) RecordConfigReloadError(id, message string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reloadErrors[id] = message
}

// ClearConfigReloadError forgets a previous reload error after a successful
// load.
func (r *Registry) ClearConfigReloadError(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.reloadErrors, id)
}

// ConfigReloadError returns the last reload error for id, if any.
func (r *Registry) ConfigReloadError(id string) string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.reloadErrors[id]
}

// SetInactiveConfigChecksum records the checksum the watcher applied for a
// disabled provider. Disabled providers are not registered, so this is the
// only observable proof that their latest file was processed.
func (r *Registry) SetInactiveConfigChecksum(id, checksum string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.inactiveChecksums[id] = checksum
}

// ClearInactiveConfigChecksum removes the record for a provider that is now
// active or gone.
func (r *Registry) ClearInactiveConfigChecksum(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.inactiveChecksums, id)
}

// InactiveConfigChecksum returns the applied checksum for a disabled provider.
func (r *Registry) InactiveConfigChecksum(id string) (string, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	checksum, ok := r.inactiveChecksums[id]
	return checksum, ok
}

// SetStatusTTL changes how long a cached status is considered fresh.
func (r *Registry) SetStatusTTL(ttl time.Duration) {
	if ttl <= 0 {
		return
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.statusTTL = ttl
}

// SetLogger sets the logger for the registry
func (r *Registry) SetLogger(logger *slog.Logger) {
	r.logger = logger
}

func (r *Registry) log(level slog.Level, msg string, args ...any) {
	if r.logger != nil {
		r.logger.Log(context.Background(), level, msg, args...)
	}
}

// Register adds a provider to the registry
// If a provider with the same ID already exists, it will be replaced
func (r *Registry) Register(provider Provider) error {
	if provider == nil {
		return fmt.Errorf("cannot register nil provider")
	}

	id := provider.GetID()
	if id == "" {
		return fmt.Errorf("provider ID cannot be empty")
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	// Close existing provider if being replaced
	if existing, exists := r.providers[id]; exists {
		if err := existing.Close(); err != nil {
			// Log error but continue with replacement
			fmt.Printf("Warning: error closing existing provider %s: %v\n", id, err)
		}
	}

	r.generation++
	r.providers[id] = provider
	// Seed the cache without probing: status is filled in by the background
	// refresh loop, the test handler, or a config reload.
	r.cache[id] = cacheEntry{
		status:     initialProviderStatus(),
		generation: r.generation,
	}
	delete(r.reloadErrors, id)
	delete(r.inactiveChecksums, id)
	return nil
}

// Get retrieves a provider by ID
func (r *Registry) Get(id string) (Provider, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	provider, exists := r.providers[id]
	if !exists {
		return nil, fmt.Errorf("provider not found: %s", id)
	}

	return provider, nil
}

// List returns all registered providers
func (r *Registry) List() []Provider {
	r.mu.RLock()
	defer r.mu.RUnlock()

	providers := make([]Provider, 0, len(r.providers))
	for _, provider := range r.providers {
		providers = append(providers, provider)
	}

	return providers
}

// Remove removes a provider from the registry and closes it
func (r *Registry) Remove(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	provider, exists := r.providers[id]
	if !exists {
		return fmt.Errorf("provider not found: %s", id)
	}

	// Close the provider
	if err := provider.Close(); err != nil {
		return fmt.Errorf("error closing provider %s: %w", id, err)
	}

	delete(r.providers, id)
	delete(r.cache, id)
	delete(r.reloadErrors, id)
	delete(r.inactiveChecksums, id)
	r.log(slog.LevelInfo, "Provider removed", "id", id, "type", provider.GetType())
	return nil
}

// Replace atomically replaces a provider with a new one
// The old provider is closed after the swap
func (r *Registry) Replace(id string, newProvider Provider) error {
	if newProvider == nil {
		return fmt.Errorf("cannot replace with nil provider")
	}

	if newProvider.GetID() != id {
		return fmt.Errorf("provider ID mismatch: expected %s, got %s", id, newProvider.GetID())
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	oldProvider, exists := r.providers[id]

	// Read the old checksum from the cache: Replace must not probe providers.
	oldChecksum := ""
	if entry, ok := r.cache[id]; ok && entry.status != nil {
		oldChecksum = entry.status.ConfigChecksum
	}

	// Atomic swap - this is the critical section
	// Once we update the map, new requests will use the new provider
	r.generation++
	r.providers[id] = newProvider
	// The new provider has not been probed yet; the refresh loop or a config
	// reload will populate its cached status.
	r.cache[id] = cacheEntry{
		status:     initialProviderStatus(),
		generation: r.generation,
	}
	delete(r.reloadErrors, id)
	delete(r.inactiveChecksums, id)

	r.log(slog.LevelInfo, "Provider replaced",
		"id", id,
		"type", newProvider.GetType(),
		"old_checksum", oldChecksum)

	// Close old provider after swap (outside critical section would be ideal,
	// but we're already in the lock, so do it here)
	if exists {
		if err := oldProvider.Close(); err != nil {
			// Log error but don't fail the replacement
			r.log(slog.LevelWarn, "Error closing old provider after replacement",
				"id", id,
				"error", err)
		}
	}

	return nil
}

// Count returns the number of registered providers
func (r *Registry) Count() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.providers)
}

// Clear removes all providers from the registry
func (r *Registry) Clear() error {
	r.mu.Lock()
	defer r.mu.Unlock()

	var errors []error
	for id, provider := range r.providers {
		if err := provider.Close(); err != nil {
			errors = append(errors, fmt.Errorf("error closing provider %s: %w", id, err))
		}
	}

	r.providers = make(map[string]Provider)
	r.cache = make(map[string]cacheEntry)
	r.reloadErrors = make(map[string]string)
	r.inactiveChecksums = make(map[string]string)

	if len(errors) > 0 {
		return fmt.Errorf("errors occurred while clearing registry: %v", errors)
	}

	return nil
}

// CachedStatus returns the cached status for a provider without probing it.
func (r *Registry) CachedStatus(id string) (CachedProviderStatus, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	provider, exists := r.providers[id]
	if !exists {
		return CachedProviderStatus{}, fmt.Errorf("provider not found: %s", id)
	}

	return r.cachedStatusLocked(id, provider, time.Now()), nil
}

// ListCached returns the cached status of every registered provider without
// probing any of them.
func (r *Registry) ListCached() []CachedProviderStatus {
	r.mu.RLock()
	defer r.mu.RUnlock()

	now := time.Now()
	cached := make([]CachedProviderStatus, 0, len(r.providers))
	for id, provider := range r.providers {
		cached = append(cached, r.cachedStatusLocked(id, provider, now))
	}

	return cached
}

// UpdateCachedStatus stores a probe result for a provider. A missing config
// checksum is carried over from the previous snapshot so periodic probes
// cannot erase the checksum recorded by a config reload.
func (r *Registry) UpdateCachedStatus(id string, status *ProviderStatus, checkedAt time.Time) error {
	if status == nil {
		return fmt.Errorf("cannot cache nil provider status")
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.providers[id]; !exists {
		return fmt.Errorf("provider not found: %s", id)
	}

	r.storeCachedStatusLocked(id, status, checkedAt)
	return nil
}

func (r *Registry) cachedStatusLocked(id string, provider Provider, now time.Time) CachedProviderStatus {
	entry, exists := r.cache[id]
	if !exists || entry.status == nil {
		entry = cacheEntry{
			status:     initialProviderStatus(),
			generation: r.generation,
		}
	}

	return CachedProviderStatus{
		ID:        id,
		Type:      provider.GetType(),
		Status:    cloneProviderStatus(entry.status),
		CheckedAt: entry.checkedAt,
		Fresh:     !entry.checkedAt.IsZero() && now.Sub(entry.checkedAt) <= r.statusTTL,
	}
}

func (r *Registry) storeCachedStatusLocked(id string, status *ProviderStatus, checkedAt time.Time) {
	snapshot := cloneProviderStatus(status)

	if snapshot.ConfigChecksum == "" {
		if previous, exists := r.cache[id]; exists && previous.status != nil {
			snapshot.ConfigChecksum = previous.status.ConfigChecksum
		}
	}

	if checkedAt.IsZero() {
		checkedAt = time.Now()
	}

	r.cache[id] = cacheEntry{
		status:     snapshot,
		checkedAt:  checkedAt,
		generation: r.generation,
	}
}

// RefreshAll probes every registered provider concurrently, bounded by the
// caller context and MaxStatusProbeTimeout, and stores the results. Providers
// replaced or removed while a probe is in flight are not overwritten.
func (r *Registry) RefreshAll(ctx context.Context) (int, error) {
	targets := r.refreshTargets()
	if len(targets) == 0 {
		return 0, ctx.Err()
	}

	results := make(chan refreshResult, len(targets))
	var wg sync.WaitGroup

	for _, target := range targets {
		wg.Add(1)
		go func(target refreshTarget) {
			defer wg.Done()

			probeCtx, cancel := context.WithTimeout(ctx, MaxStatusProbeTimeout)
			defer cancel()

			status := probeProviderStatus(probeCtx, target.provider)
			results <- refreshResult{
				target:    target,
				status:    status,
				checkedAt: time.Now(),
			}
		}(target)
	}

	wg.Wait()
	close(results)

	checked := 0
	for result := range results {
		if r.storeRefreshedStatus(result) {
			checked++
		}
	}

	if err := ctx.Err(); err != nil {
		return checked, err
	}

	return checked, nil
}

func (r *Registry) refreshTargets() []refreshTarget {
	r.mu.RLock()
	defer r.mu.RUnlock()

	targets := make([]refreshTarget, 0, len(r.providers))
	for id, provider := range r.providers {
		generation := r.cache[id].generation
		targets = append(targets, refreshTarget{
			id:         id,
			provider:   provider,
			generation: generation,
		})
	}

	return targets
}

func (r *Registry) storeRefreshedStatus(result refreshResult) bool {
	if result.status == nil {
		return false
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	entry, exists := r.cache[result.target.id]
	if !exists || entry.generation != result.target.generation {
		return false
	}

	r.storeCachedStatusLocked(result.target.id, result.status, result.checkedAt)
	return true
}

func probeProviderStatus(ctx context.Context, provider Provider) *ProviderStatus {
	if prober, ok := provider.(contextStatusProber); ok {
		return prober.GetStatusWithContext(ctx)
	}

	// Built-in providers implement the context-aware probe. This fallback
	// keeps third-party/stub providers working; they are expected to bound
	// their own probe as GetStatus did before caching.
	return provider.GetStatus()
}

func initialProviderStatus() *ProviderStatus {
	return &ProviderStatus{
		Status:      StatusInitializing,
		LastUpdated: time.Now(),
	}
}

// cloneProviderStatus returns a copy so callers cannot mutate a cached
// snapshot through a retained pointer.
func cloneProviderStatus(status *ProviderStatus) *ProviderStatus {
	if status == nil {
		return nil
	}

	snapshot := *status
	if status.LastTestAt != nil {
		lastTestAt := *status.LastTestAt
		snapshot.LastTestAt = &lastTestAt
	}

	return &snapshot
}
