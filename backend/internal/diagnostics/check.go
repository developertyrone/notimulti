package diagnostics

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/developertyrone/notimulti/internal/auth"
	"github.com/developertyrone/notimulti/internal/config"
	"github.com/developertyrone/notimulti/internal/ratelimit"
)

// Options controls one configuration check. Check never writes to disk, opens
// no database, binds no port, and starts no watcher.
type Options struct {
	// ConfigDir is the directory to inspect.
	ConfigDir string
	// BootstrapEnabled reports whether a missing essential file would be
	// created on a real start. When false, a missing key file is fatal.
	BootstrapEnabled bool
	// Bootstrap records what first-run bootstrap did before this check. Check
	// itself still never writes; the zero value means bootstrap was not
	// attempted (check mode, or CONFIG_AUTO_INIT=false).
	Bootstrap BootstrapState
	// AuthDisabled reports whether AUTH_DISABLED is set. It downgrades the
	// zero-enabled-keys fatal to a warning.
	AuthDisabled bool
}

// BootstrapState describes the first-run bootstrap outcome for the report.
type BootstrapState struct {
	// Attempted reports that startup ran bootstrap before this check, so a
	// still-missing key file means the write failed rather than "will be
	// created".
	Attempted bool
	// CreatedKeys and CreatedLimits report files this startup generated. They
	// are shown in the area summaries as created and are not problems.
	CreatedKeys   bool
	CreatedLimits bool
}

// Result is the report plus everything the startup path needs to proceed
// without re-parsing the directory.
type Result struct {
	// Report is the aggregated configuration report.
	Report Report
	// Providers are the valid provider configurations, in filename order.
	// Duplicate ids are excluded after the first occurrence.
	Providers []*config.ProviderConfig
	// Limits are the limits to apply. They are the built-in defaults when no
	// valid limits file exists.
	Limits ratelimit.Config
}

// Check validates the configuration directory and returns the aggregated
// report. It collects every problem before deciding the verdict; it never
// stops at the first error.
func Check(opts Options) Result {
	checker := &checker{opts: opts}

	keys := checker.checkKeys()
	limits := checker.checkLimits()
	providers := checker.checkProviders()
	checker.checkOverrides(limits, keys, providers)

	return Result{
		Report:    newReport(opts.ConfigDir, checker.problems, checker.areas(keys, limits, providers)),
		Providers: providers.configs,
		Limits:    limits.cfg,
	}
}

type checker struct {
	opts     Options
	problems []Problem
}

type keyState struct {
	valid      bool
	enabledIDs map[string]struct{}
	detail     string
}

type limitsState struct {
	cfg    ratelimit.Config
	file   string
	detail string
}

type providersState struct {
	configs    []*config.ProviderConfig
	enabledIDs map[string]struct{}
	loaded     int
	disabled   int
	skipped    int
	known      bool
	detail     string
}

func (c *checker) add(problem Problem) {
	c.problems = append(c.problems, problem)
}

func (c *checker) fatal(area Area, file, field, message, effect string) {
	c.add(Problem{
		Severity: SeverityFatal,
		Area:     area,
		File:     file,
		Field:    field,
		Message:  message,
		Effect:   effect,
	})
}

func (c *checker) warn(area Area, file, field, message, effect string) {
	c.add(Problem{
		Severity: SeverityWarn,
		Area:     area,
		File:     file,
		Field:    field,
		Message:  message,
		Effect:   effect,
	})
}

// checkKeys validates api-keys.json, its near-miss spellings, and the
// zero-enabled-keys rule.
func (c *checker) checkKeys() keyState {
	state := keyState{enabledIDs: map[string]struct{}{}}
	path := filepath.Join(c.opts.ConfigDir, auth.KeyFileName)

	data, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			c.fatal(AreaKeys, auth.KeyFileName, "keys",
				fmt.Sprintf("expected a readable key file, got %v", err),
				"server refuses to start")
			state.detail = "unreadable"
			return state
		}

		nearMisses := nearMissKeyFiles(c.opts.ConfigDir)
		if len(nearMisses) > 0 {
			for _, near := range nearMisses {
				c.fatal(AreaKeys, filepath.Base(near), "",
					fmt.Sprintf("found %s but the key file must be named %s; rename it (mv %s %s) and restart",
						near, path, near, path),
					"server refuses to start")
			}
			state.detail = "missing (near-miss filename)"
			return state
		}

		if c.opts.BootstrapEnabled {
			if c.opts.Bootstrap.Attempted {
				c.warn(AreaKeys, auth.KeyFileName, "keys",
					"first-run bootstrap could not create the key file",
					"gated endpoints return 503 until a key file is provisioned")
				state.detail = "missing (bootstrap failed)"
				return state
			}
			state.detail = "missing (will be created on startup)"
			return state
		}

		c.fatal(AreaKeys, auth.KeyFileName, "keys",
			"expected a key file, got missing and bootstrap is disabled",
			"server refuses to start")
		state.detail = "missing"
		return state
	}

	// A correctly named key file makes any near-miss spelling a stray file.
	for _, stray := range nearMissKeyFiles(c.opts.ConfigDir) {
		c.warn(AreaFiles, filepath.Base(stray), "",
			fmt.Sprintf("unused file; the API key file is %s", path),
			"file ignored")
	}

	entries, err := auth.ParseKeyFile(data)
	if err != nil {
		c.fatal(AreaKeys, auth.KeyFileName, "keys",
			fmt.Sprintf("expected valid JSON object with a \"keys\" array, got %v", err),
			"server refuses to start")
		state.detail = "invalid"
		return state
	}

	for _, key := range entries {
		switch {
		case !key.Enabled:
			c.warn(AreaKeys, auth.KeyFileName, "",
				fmt.Sprintf("key entry %q is disabled; entry skipped", key.ID),
				"key skipped; it cannot authenticate")
		case key.Key == "":
			c.warn(AreaKeys, auth.KeyFileName, "",
				fmt.Sprintf("key entry %q has an empty key; entry skipped", key.ID),
				"key skipped; it cannot authenticate")
		}
	}

	enabled := auth.EnabledKeys(entries)
	adminCount := 0
	for _, key := range enabled {
		state.enabledIDs[key.ID] = struct{}{}
		if key.Admin {
			adminCount++
		}
	}

	if len(enabled) == 0 {
		if c.opts.AuthDisabled {
			c.warn(AreaKeys, auth.KeyFileName, "keys",
				"no enabled API keys; authentication is disabled, so requests are accepted without a key",
				"all requests are accepted without a key; intended for local development only")
		} else {
			c.fatal(AreaKeys, auth.KeyFileName, "keys",
				"no enabled API keys; expected at least one enabled key, got 0",
				"server refuses to start; every gated request would be refused with 503")
		}
	}

	state.valid = true
	state.detail = fmt.Sprintf("%d enabled (%d admin)", len(enabled), adminCount)
	if c.opts.Bootstrap.CreatedKeys {
		state.detail += "; created on first start"
	}
	return state
}

// nearMissKeyFiles returns every near-miss spelling of the key filename in
// the directory, in name order. A missing or unreadable directory yields no
// matches; the caller reports the directory separately.
func nearMissKeyFiles(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}

	var matches []string
	for _, entry := range entries {
		if entry.IsDir() || !auth.IsNearMissKeyFile(entry.Name()) {
			continue
		}
		matches = append(matches, filepath.Join(dir, entry.Name()))
	}
	sort.Strings(matches)
	return matches
}

// checkLimits resolves the canonical rate-limits.json or the legacy
// rate_limits.json, parses it, and reports naming problems.
func (c *checker) checkLimits() limitsState {
	state := limitsState{
		cfg:    ratelimit.DefaultConfig(),
		file:   ratelimit.FileName,
		detail: "defaults (rate-limits.json absent)",
	}

	canonical := filepath.Join(c.opts.ConfigDir, ratelimit.FileName)
	legacy := filepath.Join(c.opts.ConfigDir, ratelimit.LegacyFileName)

	canonicalExists, err := pathExists(canonical)
	if err != nil {
		c.fatal(AreaLimits, ratelimit.FileName, "",
			fmt.Sprintf("expected a readable limits file, got %v", err),
			"server refuses to start")
		state.detail = "unreadable"
		return state
	}
	legacyExists, err := pathExists(legacy)
	if err != nil {
		c.fatal(AreaLimits, ratelimit.LegacyFileName, "",
			fmt.Sprintf("expected a readable limits file, got %v", err),
			"server refuses to start")
		state.detail = "unreadable"
		return state
	}

	if !canonicalExists && !legacyExists {
		return state
	}

	source, legacySource := canonical, false
	if !canonicalExists {
		source, legacySource = legacy, true
	}

	data, err := os.ReadFile(source)
	if err != nil {
		c.fatal(AreaLimits, filepath.Base(source), "",
			fmt.Sprintf("expected a readable limits file, got %v", err),
			"server refuses to start")
		state.detail = "unreadable"
		return state
	}

	cfg, err := ratelimit.ParseConfig(data)
	if err != nil {
		field, message := limitProblem(err)
		c.fatal(AreaLimits, filepath.Base(source), field, message, "server refuses to start")
		state.detail = "invalid"
		return state
	}

	state.cfg = cfg
	if legacySource {
		state.file = ratelimit.LegacyFileName
		state.detail = "applied (rate_limits.json)"
		c.warn(AreaLimits, filepath.Base(legacy), "",
			"legacy filename; rename to rate-limits.json",
			"limits applied; rename to rate-limits.json")
		return state
	}

	state.detail = "applied (rate-limits.json)"
	if c.opts.Bootstrap.CreatedLimits {
		state.detail += "; created on first start"
	}
	if legacyExists {
		c.warn(AreaLimits, filepath.Base(legacy), "",
			"legacy file ignored; the canonical rate-limits.json wins",
			"limits come from rate-limits.json")
	}
	return state
}

// limitProblem turns a limits parse/validation error into a field and a
// message naming the expected range and the received value.
func limitProblem(err error) (field, message string) {
	var configErr *ratelimit.ConfigError
	if errors.As(err, &configErr) {
		reason := strings.TrimPrefix(configErr.Reason, "must ")
		return configErr.Field, fmt.Sprintf("expected %s, got %d", reason, configErr.Value)
	}
	return "", fmt.Sprintf("expected valid JSON, got %v", err)
}

func pathExists(path string) (bool, error) {
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// checkProviders loads every provider file, reporting one non-fatal problem
// per invalid file and a fatal problem per duplicate id.
func (c *checker) checkProviders() providersState {
	state := providersState{
		enabledIDs: map[string]struct{}{},
		detail:     "0 loaded",
	}

	if _, err := os.Stat(c.opts.ConfigDir); err != nil {
		if os.IsNotExist(err) {
			if c.opts.BootstrapEnabled {
				state.detail = "directory missing (will be created on startup)"
			} else {
				state.detail = "directory missing"
			}
			return state
		}
		c.fatal(AreaFiles, c.opts.ConfigDir, "",
			fmt.Sprintf("expected a readable configuration directory, got %v", err),
			"server refuses to start")
		state.detail = "unreadable"
		return state
	}

	configs, loadErrors, err := config.NewLoader(c.opts.ConfigDir).LoadAllWithErrors()
	if err != nil {
		c.fatal(AreaFiles, c.opts.ConfigDir, "",
			fmt.Sprintf("expected a readable configuration directory, got %v", err),
			"server refuses to start")
		state.detail = "unreadable"
		return state
	}
	state.known = true

	for _, loadErr := range loadErrors {
		field, message := providerProblem(loadErr.Err)
		providerID := strings.TrimSuffix(loadErr.File, ".json")
		c.add(Problem{
			Severity: SeverityError,
			Area:     AreaProviders,
			File:     loadErr.File,
			Field:    field,
			Message:  message,
			Effect:   fmt.Sprintf("provider skipped; sends to %s will fail with 404", providerID),
		})
		state.skipped++
	}

	seen := make(map[string]*config.ProviderConfig, len(configs))
	for _, cfg := range configs {
		if first, ok := seen[cfg.ID]; ok {
			c.fatal(AreaProviders, cfg.SourceFile, "id",
				fmt.Sprintf("duplicate provider id %q in %s and %s", cfg.ID, first.SourceFile, cfg.SourceFile),
				"server refuses to start")
			continue
		}
		seen[cfg.ID] = cfg
		state.configs = append(state.configs, cfg)
		if cfg.Enabled {
			state.loaded++
			state.enabledIDs[cfg.ID] = struct{}{}
		} else {
			state.disabled++
		}
	}

	state.detail = providerDetail(state.loaded, state.disabled, state.skipped)
	return state
}

// providerProblem extracts the field and actionable message from a provider
// load error. Validation errors already carry a field and expected-vs-got
// wording; everything else is a parse or read failure.
func providerProblem(err error) (field, message string) {
	var validationErr *config.ValidationError
	if errors.As(err, &validationErr) {
		return providerFieldPath(validationErr.Field), validationErr.Message
	}
	return "", fmt.Sprintf("expected valid JSON provider file, got %v", err)
}

// providerFieldPath maps a validation field to its JSON path in the file.
func providerFieldPath(field string) string {
	if field == "id" || field == "type" {
		return field
	}
	return "config." + field
}

func providerDetail(loaded, disabled, skipped int) string {
	detail := fmt.Sprintf("%d loaded", loaded)
	if disabled > 0 {
		detail += fmt.Sprintf(", %d disabled", disabled)
	}
	if skipped > 0 {
		detail += fmt.Sprintf(", %d skipped", skipped)
	}
	return detail
}

// checkOverrides warns about limits overrides that name no enabled key or
// provider. The overrides stay applied; the warning makes the mismatch
// visible.
func (c *checker) checkOverrides(limits limitsState, keys keyState, providers providersState) {
	if keys.valid {
		for _, id := range sortedLimitKeys(limits.cfg.API.Keys) {
			if _, ok := keys.enabledIDs[id]; ok {
				continue
			}
			c.warn(AreaLimits, limits.file, fmt.Sprintf("api.keys.%q", id),
				"names no configured, enabled key; override ignored",
				"override ignored")
		}
	}

	if providers.known {
		for _, id := range sortedInstanceKeys(limits.cfg.Providers.Instances) {
			if _, ok := providers.enabledIDs[id]; ok {
				continue
			}
			c.warn(AreaLimits, limits.file, fmt.Sprintf("providers.instances.%q", id),
				"names no configured, enabled provider; override ignored",
				"override ignored")
		}
	}
}

func sortedLimitKeys(limits map[string]ratelimit.Limit) []string {
	names := make([]string, 0, len(limits))
	for name := range limits {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func sortedInstanceKeys(limits map[string]ratelimit.SendLimit) []string {
	names := make([]string, 0, len(limits))
	for name := range limits {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (c *checker) areas(keys keyState, limits limitsState, providers providersState) map[Area]AreaReport {
	return map[Area]AreaReport{
		AreaKeys:      {Status: c.areaStatus(AreaKeys), Detail: keys.detail},
		AreaLimits:    {Status: c.areaStatus(AreaLimits), Detail: limits.detail},
		AreaProviders: {Status: c.areaStatus(AreaProviders), Detail: providers.detail},
		AreaFiles:     {Status: c.areaStatus(AreaFiles), Detail: c.filesDetail()},
	}
}

// areaStatus reports the most severe problem in an area.
func (c *checker) areaStatus(area Area) string {
	status := string(VerdictOK)
	rank := 0
	for _, problem := range c.problems {
		if problem.Area != area {
			continue
		}
		var severityRank int
		switch problem.Severity {
		case SeverityFatal:
			severityRank = 3
		case SeverityError:
			severityRank = 2
		case SeverityWarn:
			severityRank = 1
		}
		if severityRank > rank {
			rank = severityRank
			status = string(problem.Severity)
		}
	}
	return status
}

func (c *checker) filesDetail() string {
	count := 0
	for _, problem := range c.problems {
		if problem.Area == AreaFiles && problem.Severity == SeverityWarn {
			count++
		}
	}
	if count == 0 {
		return ""
	}
	if count == 1 {
		return "1 unused file"
	}
	return fmt.Sprintf("%d unused files", count)
}
