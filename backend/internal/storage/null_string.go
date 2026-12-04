package storage

import (
	"database/sql"
	"encoding/json"
	"fmt"
)

// NullString represents a string that may be NULL. Unlike sql.NullString it
// marshals as a bare JSON string when Valid and as null otherwise, so it can be
// serialized directly in API responses. Scan delegates to sql.NullString to
// keep NULL handling identical.
type NullString sql.NullString

// MarshalJSON implements json.Marshaler. A valid empty string stays "".
func (n NullString) MarshalJSON() ([]byte, error) {
	if !n.Valid {
		return []byte("null"), nil
	}

	data, err := json.Marshal(n.String)
	if err != nil {
		return nil, fmt.Errorf("marshal null string: %w", err)
	}
	return data, nil
}

// UnmarshalJSON implements json.Unmarshaler.
func (n *NullString) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		n.String = ""
		n.Valid = false
		return nil
	}

	var value string
	if err := json.Unmarshal(data, &value); err != nil {
		return fmt.Errorf("unmarshal null string: %w", err)
	}

	n.String = value
	n.Valid = true
	return nil
}

// Scan implements sql.Scanner.
func (n *NullString) Scan(value interface{}) error {
	if err := (*sql.NullString)(n).Scan(value); err != nil {
		return fmt.Errorf("scan null string: %w", err)
	}
	return nil
}
