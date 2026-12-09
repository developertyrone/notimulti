package config

import (
	"fmt"
	"net/mail"
	"regexp"
	"strconv"
)

// ValidationError represents a configuration validation error
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("%s: %s", e.Field, e.Message)
}

var idPattern = regexp.MustCompile(`^[a-z0-9-]+$`)

// ValidateConfig validates a provider configuration
func ValidateConfig(config *ProviderConfig) error {
	// Validate required fields
	if config.ID == "" {
		return &ValidationError{Field: "id", Message: "expected a non-empty id, got empty"}
	}

	if config.Type == "" {
		return &ValidationError{Field: "type", Message: `expected "telegram" or "email", got empty`}
	}

	// Validate ID pattern
	if !idPattern.MatchString(config.ID) {
		return &ValidationError{
			Field:   "id",
			Message: fmt.Sprintf("expected lowercase letters, numbers, and hyphens, got %q", config.ID),
		}
	}

	// Validate type-specific configuration
	switch config.Type {
	case "telegram":
		return validateTelegramConfig(config.Config)
	case "email":
		return validateEmailConfig(config.Config)
	default:
		return &ValidationError{
			Field:   "type",
			Message: fmt.Sprintf(`expected "telegram" or "email", got %q`, config.Type),
		}
	}
}

// jsonTypeName names the JSON type of a decoded value for error messages.
func jsonTypeName(value interface{}) string {
	switch value.(type) {
	case nil:
		return "null"
	case string:
		return "string"
	case float64:
		return "number"
	case bool:
		return "boolean"
	case []interface{}:
		return "array"
	case map[string]interface{}:
		return "object"
	default:
		return fmt.Sprintf("%T", value)
	}
}

// ValidateConfigs validates multiple configurations and checks for duplicates
func ValidateConfigs(configs []*ProviderConfig) error {
	ids := make(map[string]bool)

	for _, config := range configs {
		// Check for duplicate IDs
		if ids[config.ID] {
			return &ValidationError{
				Field:   "id",
				Message: fmt.Sprintf("duplicate provider ID: %s", config.ID),
			}
		}
		ids[config.ID] = true

		// Validate individual config
		if err := ValidateConfig(config); err != nil {
			return fmt.Errorf("provider %s: %w", config.ID, err)
		}
	}

	return nil
}

func validateTelegramConfig(config map[string]interface{}) error {
	// Validate bot_token. The received value is deliberately never echoed: it
	// is a credential.
	rawToken, ok := config["bot_token"]
	if !ok {
		return &ValidationError{Field: "bot_token", Message: "expected non-empty string, got missing"}
	}
	token, ok := rawToken.(string)
	if !ok {
		return &ValidationError{
			Field:   "bot_token",
			Message: fmt.Sprintf("expected non-empty string, got %s", jsonTypeName(rawToken)),
		}
	}
	if token == "" {
		return &ValidationError{Field: "bot_token", Message: "expected non-empty string, got empty string"}
	}

	// Validate default_chat_id
	chatID, ok := config["default_chat_id"]
	if !ok {
		return &ValidationError{Field: "default_chat_id", Message: "expected integer, got missing"}
	}

	// Check if chat_id is a valid number or string
	switch v := chatID.(type) {
	case string:
		if v == "" {
			return &ValidationError{Field: "default_chat_id", Message: "expected integer, got empty string"}
		}
		if _, err := strconv.ParseInt(v, 10, 64); err != nil {
			return &ValidationError{
				Field:   "default_chat_id",
				Message: fmt.Sprintf("expected integer, got %q", v),
			}
		}
	case float64:
		// JSON numbers are float64 by default
		if v == 0 {
			return &ValidationError{Field: "default_chat_id", Message: "expected non-zero integer, got 0"}
		}
	default:
		return &ValidationError{
			Field:   "default_chat_id",
			Message: fmt.Sprintf("expected integer, got %s", jsonTypeName(chatID)),
		}
	}

	return nil
}

func validateEmailConfig(config map[string]interface{}) error {
	// Host can be provided as host or smtp_host.
	host, err := firstNonEmptyString(config, "host", "smtp_host")
	if err != nil {
		return err
	}
	if host == "" {
		return &ValidationError{Field: "host", Message: "expected non-empty string, got missing or empty"}
	}

	// Port can be provided as port or smtp_port.
	portVal, hasPort := config["port"]
	if !hasPort {
		portVal, hasPort = config["smtp_port"]
	}
	if !hasPort {
		return &ValidationError{Field: "port", Message: "expected integer between 1 and 65535, got missing"}
	}

	// Check if port is a valid number.
	switch v := portVal.(type) {
	case float64:
		if v <= 0 || v > 65535 {
			return &ValidationError{
				Field:   "port",
				Message: fmt.Sprintf("expected integer between 1 and 65535, got %v", v),
			}
		}
	case string:
		p, parseErr := strconv.Atoi(v)
		if parseErr != nil || p <= 0 || p > 65535 {
			return &ValidationError{
				Field:   "port",
				Message: fmt.Sprintf("expected integer between 1 and 65535, got %q", v),
			}
		}
	default:
		return &ValidationError{
			Field:   "port",
			Message: fmt.Sprintf("expected integer between 1 and 65535, got %s", jsonTypeName(portVal)),
		}
	}

	// Validate username. The received value is safe to omit; absence is the
	// actionable part.
	if err := requireNonEmptyString(config, "username"); err != nil {
		return err
	}

	// Validate password. The received value is a credential and is never
	// echoed.
	if err := requireNonEmptyString(config, "password"); err != nil {
		return err
	}

	// from/from_address
	from, err := firstNonEmptyString(config, "from", "from_address")
	if err != nil {
		return err
	}
	if from == "" {
		return &ValidationError{Field: "from", Message: "expected non-empty string, got missing or empty"}
	}

	// Validate email format
	if _, err := mail.ParseAddress(from); err != nil {
		return &ValidationError{
			Field:   "from",
			Message: fmt.Sprintf("expected a valid email address, got %q", from),
		}
	}

	return nil
}

// firstNonEmptyString returns the first non-empty string among keys. A present
// value of the wrong type is reported with its JSON type rather than silently
// ignored; an empty string defers to the next alias.
func firstNonEmptyString(config map[string]interface{}, keys ...string) (string, error) {
	for _, key := range keys {
		raw, ok := config[key]
		if !ok {
			continue
		}
		value, ok := raw.(string)
		if !ok {
			return "", &ValidationError{
				Field:   key,
				Message: fmt.Sprintf("expected non-empty string, got %s", jsonTypeName(raw)),
			}
		}
		if value != "" {
			return value, nil
		}
	}
	return "", nil
}

// requireNonEmptyString validates a required string field without echoing its
// value, which may be a credential.
func requireNonEmptyString(config map[string]interface{}, key string) error {
	raw, ok := config[key]
	if !ok {
		return &ValidationError{Field: key, Message: "expected non-empty string, got missing"}
	}
	value, ok := raw.(string)
	if !ok {
		return &ValidationError{
			Field:   key,
			Message: fmt.Sprintf("expected non-empty string, got %s", jsonTypeName(raw)),
		}
	}
	if value == "" {
		return &ValidationError{Field: key, Message: "expected non-empty string, got empty string"}
	}
	return nil
}
