package unit

import (
	"testing"

	"github.com/developertyrone/notimulti/internal/config"
)

func TestAutoInitEnabledFromValue(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want bool
	}{
		{name: "unset enables bootstrap", raw: "", want: true},
		{name: "true enables bootstrap", raw: "true", want: true},
		{name: "one enables bootstrap", raw: "1", want: true},
		{name: "arbitrary value enables bootstrap", raw: "maybe", want: true},
		{name: "false disables bootstrap", raw: "false", want: false},
		{name: "zero disables bootstrap", raw: "0", want: false},
		{name: "no disables bootstrap", raw: "no", want: false},
		{name: "mixed case no disables bootstrap", raw: "No", want: false},
		{name: "surrounding whitespace is ignored", raw: " false ", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := config.AutoInitEnabledFromValue(tt.raw); got != tt.want {
				t.Fatalf("AutoInitEnabledFromValue(%q) = %v, want %v", tt.raw, got, tt.want)
			}
		})
	}
}
