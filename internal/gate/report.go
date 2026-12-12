package gate

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mate1983/paritygate/internal/compare"
	"github.com/mate1983/paritygate/internal/ledger"
	"github.com/mate1983/paritygate/internal/version"
)

// WriteReport writes a point-in-time report for an already evaluated run.
func WriteReport(root string, s Summary) error { return writeReport(root, s) }

func writeReport(root string, s Summary) error {
	if err := writeMarkdown(filepath.Join(root, "parity-report.md"), s); err != nil {
		return err
	}
	return writeMismatches(filepath.Join(root, "mismatches.jsonl"), s)
}

func writeMarkdown(path string, s Summary) error {
	var b strings.Builder
	b.WriteString("# Parity report\n\nThis is a point-in-time result for the listed cases, not proof of complete migration coverage.\n\n")
	if !s.StartedAt.IsZero() {
		fmt.Fprintf(&b, "- run started: %s\n", s.StartedAt.UTC().Format(time.RFC3339))
	}
	if s.CompareMode != "" {
		fmt.Fprintf(&b, "- comparison: %s\n", s.CompareMode)
	}
	fmt.Fprintf(&b, "- tool: %s\n", version.Number)
	fmt.Fprintf(&b, "- runtime identity: %s\n", s.RuntimeStatus)
	if s.RuntimeDigest != "" {
		fmt.Fprintf(&b, "- runtime contract sha256: %s\n", s.RuntimeDigest)
	}
	cases, matched, unitsPassed := s.Totals()
	behaviorUnits, aggregatePassed, aggregateUnits := s.UnitCounts()
	fmt.Fprintf(&b, "- units passed: %d/%d\n", unitsPassed, behaviorUnits)
	if aggregateUnits > 0 {
		fmt.Fprintf(&b, "- aggregate rollups: %d/%d (no cases of their own)\n", aggregatePassed, aggregateUnits)
	}
	fmt.Fprintf(&b, "- cases matched / listed: %d/%d (not a coverage measure)\n", matched, cases)
	fmt.Fprintf(&b, "- exit: %d\n\n", s.Exit)
	b.WriteString("| unit | kind | title | component | scope | status | sources | targets | dependencies | evidence | reason |\n|---|---|---|---|---|---|---|---|---|---|---|\n")
	for _, u := range s.Units {
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s |\n",
			ledger.Escape(u.Unit.ID), ledger.Escape(u.Unit.EffectiveKind()), ledger.Escape(u.Unit.Title), ledger.Escape(u.Unit.Component), ledger.Escape(u.Unit.EffectiveScope()), u.Status(),
			ledger.Escape(ledger.References(u.Unit.Sources)), ledger.Escape(ledger.References(u.Unit.Targets)),
			ledger.Escape(strings.Join(u.Unit.Deps, ", ")), ledger.Escape(strings.Join(u.Unit.Evidence, ", ")), ledger.Escape(u.Unit.Reason))
	}
	b.WriteString("\n")
	b.WriteString("| unit | case | status | detail |\n|---|---|---|---|\n")
	for _, u := range s.Units {
		for _, c := range u.Cases {
			detail := ""
			if c.Err != nil {
				detail = "case did not run; inspect local command output"
			} else if len(c.Diffs) > 0 {
				detail = diffsLine(c.Diffs)
			}
			fmt.Fprintf(&b, "| %s | %s | %s | %s |\n", u.Unit.ID, c.Case.ID, c.Status(), escapeTable(detail))
		}
	}
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

type mismatch struct {
	Unit   string `json:"unit"`
	Case   string `json:"case"`
	Kind   string `json:"kind"`
	Path   string `json:"path,omitempty"`
	Detail string `json:"detail"`
	Error  string `json:"error,omitempty"`
}

func writeMismatches(path string, s Summary) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	for _, u := range s.Units {
		for _, c := range u.Cases {
			if c.Err != nil {
				if err := enc.Encode(mismatch{Unit: u.Unit.ID, Case: c.Case.ID, Kind: "error", Detail: "case did not run; inspect local command output"}); err != nil {
					return err
				}
				continue
			}
			for _, d := range c.Diffs {
				if err := enc.Encode(mismatch{Unit: u.Unit.ID, Case: c.Case.ID, Kind: d.Kind, Path: d.Path, Detail: summarize(d)}); err != nil {
					return err
				}
			}
		}
	}
	return f.Close()
}

func summarize(d compare.Diff) string {
	return d.Detail
}

func escapeTable(s string) string {
	return strings.ReplaceAll(s, "|", "\\|")
}
