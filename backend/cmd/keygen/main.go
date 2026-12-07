// Command keygen prints one ready-to-paste entry for CONFIG_DIR/api-keys.json.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/developertyrone/notimulti/internal/auth"
)

func main() {
	id := flag.String("id", "", "stable id for the key entry (default keygen-<UTC timestamp>)")
	admin := flag.Bool("admin", false, "grant admin authority (provider configuration writes)")
	flag.Parse()

	output, err := generateEntry(*id, *admin, time.Now().UTC())
	if err != nil {
		fmt.Fprintf(os.Stderr, "keygen: %v\n", err)
		os.Exit(1)
	}
	fmt.Print(output)
}

// generateEntry builds a single enabled key entry as indented JSON with a
// trailing newline. An empty id derives one from now. Admin authority is
// omitted when false so send-only entries keep the historical file shape.
func generateEntry(id string, admin bool, now time.Time) (string, error) {
	if id == "" {
		id = "keygen-" + now.UTC().Format("20060102T150405Z")
	}

	key, err := auth.GenerateKey()
	if err != nil {
		return "", err
	}

	data, err := json.MarshalIndent(auth.Key{
		ID:      id,
		Key:     key,
		Enabled: true,
		Admin:   admin,
	}, "", "  ")
	if err != nil {
		return "", fmt.Errorf("encode key entry: %w", err)
	}
	return string(data) + "\n", nil
}
