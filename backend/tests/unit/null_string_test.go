package unit

import (
	"database/sql"
	"encoding/json"
	"testing"

	"github.com/developertyrone/notimulti/internal/storage"
	_ "github.com/mattn/go-sqlite3"
)

func TestNullStringMarshalJSON(t *testing.T) {
	tests := []struct {
		name  string
		value storage.NullString
		want  string
	}{
		{
			name:  "valid string",
			value: storage.NullString{String: "notimulti deployed", Valid: true},
			want:  `"notimulti deployed"`,
		},
		{
			name:  "valid empty string stays empty",
			value: storage.NullString{String: "", Valid: true},
			want:  `""`,
		},
		{
			name:  "invalid string marshals as null",
			value: storage.NullString{String: "", Valid: false},
			want:  `null`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := json.Marshal(tt.value)
			if err != nil {
				t.Fatalf("Marshal failed: %v", err)
			}
			if string(got) != tt.want {
				t.Fatalf("Marshal(%+v) = %s, want %s", tt.value, got, tt.want)
			}
		})
	}
}

func TestNullStringUnmarshalJSON(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  storage.NullString
	}{
		{
			name:  "string",
			input: `"notimulti deployed"`,
			want:  storage.NullString{String: "notimulti deployed", Valid: true},
		},
		{
			name:  "empty string",
			input: `""`,
			want:  storage.NullString{String: "", Valid: true},
		},
		{
			name:  "null",
			input: `null`,
			want:  storage.NullString{String: "", Valid: false},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Seed with a stale value to prove null resets the receiver.
			got := storage.NullString{String: "stale", Valid: true}
			if err := json.Unmarshal([]byte(tt.input), &got); err != nil {
				t.Fatalf("Unmarshal failed: %v", err)
			}
			if got != tt.want {
				t.Fatalf("Unmarshal(%s) = %+v, want %+v", tt.input, got, tt.want)
			}
		})
	}
}

func TestNullStringScan(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatalf("failed to open sqlite db: %v", err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Fatalf("failed to close db: %v", err)
		}
	}()

	tests := []struct {
		name  string
		query string
		want  storage.NullString
	}{
		{
			name:  "null column",
			query: "SELECT NULL",
			want:  storage.NullString{String: "", Valid: false},
		},
		{
			name:  "non-null column",
			query: "SELECT 'notimulti deployed'",
			want:  storage.NullString{String: "notimulti deployed", Valid: true},
		},
		{
			name:  "empty string column",
			query: "SELECT ''",
			want:  storage.NullString{String: "", Valid: true},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got storage.NullString
			if err := db.QueryRow(tt.query).Scan(&got); err != nil {
				t.Fatalf("Scan failed: %v", err)
			}
			if got != tt.want {
				t.Fatalf("Scan(%s) = %+v, want %+v", tt.query, got, tt.want)
			}
		})
	}
}
