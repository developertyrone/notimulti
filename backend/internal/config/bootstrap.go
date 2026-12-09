package config

import "strings"

// AutoInitEnabledFromValue parses CONFIG_AUTO_INIT. First-run bootstrap is
// enabled unless the value explicitly disables it: false, 0 or no,
// case-insensitively and ignoring surrounding whitespace. An empty or
// unrecognised value keeps bootstrap enabled, matching the existing boolean-env
// convention of failing open rather than silently changing behaviour.
func AutoInitEnabledFromValue(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "false", "0", "no":
		return false
	default:
		return true
	}
}
