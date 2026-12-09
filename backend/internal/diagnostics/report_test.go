package diagnostics_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/developertyrone/notimulti/internal/diagnostics"
)

func mixedReport(t *testing.T) diagnostics.Report {
	t.Helper()

	dir := t.TempDir()
	writeDiagFile(t, dir, "api_keys.json", validTelegramJSON)
	writeDiagFile(t, dir, "bad-chat.json", `{
		"id": "bad-chat",
		"type": "telegram",
		"enabled": true,
		"config": {"bot_token": "123:token", "default_chat_id": "abc"}
	}`)
	writeDiagFile(t, dir, "rate_limits.json", legacyLimits)

	return diagnostics.Check(diagnostics.Options{
		ConfigDir:        dir,
		BootstrapEnabled: true,
	}).Report
}

func TestWriteHumanIncludesAreasProblemsAndVerdict(t *testing.T) {
	report := mixedReport(t)
	if report.Verdict != diagnostics.VerdictRefuse {
		t.Fatalf("fixture verdict = %q, want refuse", report.Verdict)
	}

	var buf bytes.Buffer
	if err := report.WriteHuman(&buf); err != nil {
		t.Fatalf("WriteHuman() error = %v", err)
	}
	output := buf.String()

	for _, want := range []string{
		"notimulti configuration",
		"dir",
		"keys",
		"limits",
		"providers",
		"problems",
		"[fatal]",
		"[error]",
		"[warn]",
		"config.default_chat_id",
		"expected integer",
		`got "abc"`,
		"effect:",
		"verdict: refuse",
		"1 fatal",
	} {
		if !strings.Contains(output, want) {
			t.Fatalf("human report does not contain %q:\n%s", want, output)
		}
	}
}

func TestWriteJSONMatchesHumanVerdictAndSchema(t *testing.T) {
	report := mixedReport(t)

	var human bytes.Buffer
	if err := report.WriteHuman(&human); err != nil {
		t.Fatalf("WriteHuman() error = %v", err)
	}

	var encoded bytes.Buffer
	if err := report.WriteJSON(&encoded); err != nil {
		t.Fatalf("WriteJSON() error = %v", err)
	}

	var raw map[string]json.RawMessage
	if err := json.Unmarshal(encoded.Bytes(), &raw); err != nil {
		t.Fatalf("JSON report is not valid JSON: %v\n%s", err, encoded.String())
	}

	for _, key := range []string{"config_dir", "verdict", "counts", "areas", "problems"} {
		if _, ok := raw[key]; !ok {
			t.Fatalf("JSON report missing %q: %s", key, encoded.String())
		}
	}

	var decoded struct {
		ConfigDir string                       `json:"config_dir"`
		Verdict   string                       `json:"verdict"`
		Counts    map[string]int               `json:"counts"`
		Areas     map[string]json.RawMessage   `json:"areas"`
		Problems  []map[string]json.RawMessage `json:"problems"`
	}
	if err := json.Unmarshal(encoded.Bytes(), &decoded); err != nil {
		t.Fatalf("decode JSON report: %v", err)
	}

	if decoded.ConfigDir != report.ConfigDir {
		t.Fatalf("config_dir = %q, want %q", decoded.ConfigDir, report.ConfigDir)
	}
	if decoded.Verdict != string(report.Verdict) {
		t.Fatalf("JSON verdict = %q, human verdict = %q", decoded.Verdict, report.Verdict)
	}
	if !strings.Contains(human.String(), "verdict: "+decoded.Verdict) {
		t.Fatalf("human verdict does not match JSON verdict %q:\n%s", decoded.Verdict, human.String())
	}
	if decoded.Counts["fatal"] != report.Counts.Fatal ||
		decoded.Counts["error"] != report.Counts.Error ||
		decoded.Counts["warn"] != report.Counts.Warn {
		t.Fatalf("JSON counts = %+v, want %+v", decoded.Counts, report.Counts)
	}
	for _, area := range []string{"keys", "limits", "providers", "files"} {
		if _, ok := decoded.Areas[area]; !ok {
			t.Fatalf("JSON areas missing %q: %s", area, encoded.String())
		}
	}
	if len(decoded.Problems) != len(report.Problems) {
		t.Fatalf("JSON has %d problems, want %d", len(decoded.Problems), len(report.Problems))
	}
	for _, problem := range decoded.Problems {
		for _, key := range []string{"severity", "area", "file", "field", "message", "effect"} {
			if _, ok := problem[key]; !ok {
				t.Fatalf("JSON problem missing %q: %s", key, encoded.String())
			}
		}
	}
}

func TestWriteJSONCleanReportUsesEmptyProblemsArray(t *testing.T) {
	dir := t.TempDir()
	writeDiagFile(t, dir, "api-keys.json", validKeysJSON)
	writeDiagFile(t, dir, "telegram-main.json", validTelegramJSON)

	report := diagnostics.Check(diagnostics.Options{ConfigDir: dir, BootstrapEnabled: true}).Report
	if report.Verdict != diagnostics.VerdictOK {
		t.Fatalf("fixture verdict = %q, want ok (%+v)", report.Verdict, report.Problems)
	}

	var encoded bytes.Buffer
	if err := report.WriteJSON(&encoded); err != nil {
		t.Fatalf("WriteJSON() error = %v", err)
	}
	if !strings.Contains(encoded.String(), `"problems":[]`) {
		t.Fatalf("clean JSON report does not use an empty problems array: %s", encoded.String())
	}
}
