// Package diagnostics validates a configuration directory and renders one
// aggregated report of everything wrong with it. The same report drives
// startup refusal and the read-only --check-config mode, so the two can never
// disagree about what is valid.
package diagnostics

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
)

// Severity classifies a problem's effect on the service.
type Severity string

const (
	// SeverityFatal problems stop the process: serving would be dishonest.
	SeverityFatal Severity = "fatal"
	// SeverityError problems cause a part of the configuration to be skipped
	// while the server still starts.
	SeverityError Severity = "error"
	// SeverityWarn problems are usable-but-not-as-written and never stop the
	// server.
	SeverityWarn Severity = "warn"
)

// Area groups a problem by the part of the configuration it belongs to.
type Area string

const (
	AreaKeys      Area = "keys"
	AreaLimits    Area = "limits"
	AreaProviders Area = "providers"
	AreaFiles     Area = "files"
)

// Verdict is the report's single outcome.
type Verdict string

const (
	// VerdictOK means the configuration is clean.
	VerdictOK Verdict = "ok"
	// VerdictDegraded means the configuration is usable but not as written.
	VerdictDegraded Verdict = "degraded"
	// VerdictRefuse means at least one fatal problem makes serving dishonest.
	VerdictRefuse Verdict = "refuse"
)

// Problem is one configuration problem. Human and JSON output both render from
// this struct; neither formats from raw strings.
type Problem struct {
	Severity Severity `json:"severity"`
	Area     Area     `json:"area"`
	File     string   `json:"file"`
	Field    string   `json:"field"`
	Message  string   `json:"message"`
	Effect   string   `json:"effect"`
}

// AreaReport is the per-area summary line.
type AreaReport struct {
	Status string `json:"status"`
	Detail string `json:"detail"`
}

// Counts is the number of problems at each severity.
type Counts struct {
	Fatal int `json:"fatal"`
	Error int `json:"error"`
	Warn  int `json:"warn"`
}

// Report is the aggregated configuration report.
type Report struct {
	ConfigDir string              `json:"config_dir"`
	Verdict   Verdict             `json:"verdict"`
	Counts    Counts              `json:"counts"`
	Areas     map[Area]AreaReport `json:"areas"`
	Problems  []Problem           `json:"problems"`
}

// ExitCode maps the report to the documented check-mode exit codes: 0 clean,
// 1 fatal problems, 2 non-fatal problems only.
func (r Report) ExitCode() int {
	if r.Counts.Fatal > 0 {
		return 1
	}
	if r.Counts.Error > 0 || r.Counts.Warn > 0 {
		return 2
	}
	return 0
}

// HasProblems reports whether any problem was collected.
func (r Report) HasProblems() bool {
	return len(r.Problems) > 0
}

// WriteHuman renders the report for a person: per-area summary, problems
// grouped by severity, verdict last.
func (r Report) WriteHuman(w io.Writer) error {
	if _, err := fmt.Fprintf(w, "notimulti configuration\n"); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "  dir        %s\n", r.ConfigDir); err != nil {
		return err
	}

	for _, area := range []Area{AreaKeys, AreaLimits, AreaProviders} {
		report := r.Areas[area]
		if _, err := fmt.Fprintf(w, "  %-10s %-8s %s\n", area, report.Status, report.Detail); err != nil {
			return err
		}
	}
	if files, ok := r.Areas[AreaFiles]; ok && files.Status != string(VerdictOK) {
		if _, err := fmt.Fprintf(w, "  %-10s %-8s %s\n", AreaFiles, files.Status, files.Detail); err != nil {
			return err
		}
	}

	if _, err := fmt.Fprintf(w, "\nproblems\n"); err != nil {
		return err
	}
	if len(r.Problems) == 0 {
		if _, err := fmt.Fprintf(w, "  none\n"); err != nil {
			return err
		}
	}
	for _, problem := range r.Problems {
		location := string(problem.Area)
		if problem.File != "" {
			location = string(problem.Area) + ": " + problem.File
		}
		description := problem.Message
		if problem.Field != "" {
			description = problem.Field + ": " + description
		}
		if _, err := fmt.Fprintf(w, "  [%s] %s — %s\n", problem.Severity, location, description); err != nil {
			return err
		}
		if problem.Effect != "" {
			if _, err := fmt.Fprintf(w, "          effect: %s\n", problem.Effect); err != nil {
				return err
			}
		}
	}

	_, err := fmt.Fprintf(w, "\nverdict: %s (%d fatal, %s, %s)\n",
		r.Verdict,
		r.Counts.Fatal,
		plural(r.Counts.Error, "error"),
		plural(r.Counts.Warn, "warning"),
	)
	return err
}

// WriteJSON writes the report as one line of JSON matching the documented
// schema.
func (r Report) WriteJSON(w io.Writer) error {
	report := r
	if report.Problems == nil {
		report.Problems = []Problem{}
	}
	if report.Areas == nil {
		report.Areas = map[Area]AreaReport{}
	}

	data, err := json.Marshal(report)
	if err != nil {
		return fmt.Errorf("encode configuration report: %w", err)
	}
	if _, err := w.Write(append(data, '\n')); err != nil {
		return fmt.Errorf("write configuration report: %w", err)
	}
	return nil
}

// newReport sorts the problems, derives the counts and verdict, and ensures
// every area has a summary entry.
func newReport(configDir string, problems []Problem, areas map[Area]AreaReport) Report {
	if problems == nil {
		problems = []Problem{}
	}
	sortProblems(problems)

	if areas == nil {
		areas = map[Area]AreaReport{}
	}
	for _, area := range []Area{AreaKeys, AreaLimits, AreaProviders, AreaFiles} {
		if _, ok := areas[area]; !ok {
			areas[area] = AreaReport{Status: string(VerdictOK)}
		}
	}

	counts := Counts{}
	for _, problem := range problems {
		switch problem.Severity {
		case SeverityFatal:
			counts.Fatal++
		case SeverityError:
			counts.Error++
		case SeverityWarn:
			counts.Warn++
		}
	}

	verdict := VerdictOK
	switch {
	case counts.Fatal > 0:
		verdict = VerdictRefuse
	case counts.Error > 0 || counts.Warn > 0:
		verdict = VerdictDegraded
	}

	return Report{
		ConfigDir: configDir,
		Verdict:   verdict,
		Counts:    counts,
		Areas:     areas,
		Problems:  problems,
	}
}

// sortProblems groups problems by severity (fatal first), then area, file and
// field so the human output is deterministic. Collection order is never
// significant.
func sortProblems(problems []Problem) {
	rank := func(severity Severity) int {
		switch severity {
		case SeverityFatal:
			return 0
		case SeverityError:
			return 1
		case SeverityWarn:
			return 2
		default:
			return 3
		}
	}
	areaRank := func(area Area) int {
		switch area {
		case AreaKeys:
			return 0
		case AreaFiles:
			return 1
		case AreaLimits:
			return 2
		case AreaProviders:
			return 3
		default:
			return 4
		}
	}

	sort.SliceStable(problems, func(i, j int) bool {
		left, right := problems[i], problems[j]
		if rank(left.Severity) != rank(right.Severity) {
			return rank(left.Severity) < rank(right.Severity)
		}
		if areaRank(left.Area) != areaRank(right.Area) {
			return areaRank(left.Area) < areaRank(right.Area)
		}
		if left.File != right.File {
			return left.File < right.File
		}
		return left.Field < right.Field
	})
}

func plural(count int, noun string) string {
	if count == 1 {
		return fmt.Sprintf("%d %s", count, noun)
	}
	return fmt.Sprintf("%d %ss", count, noun)
}
