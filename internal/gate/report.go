package gate

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/mate1983/paritygate/internal/compare"
)

func writeReport(root string, s Summary) error {
	if err := writeMarkdown(filepath.Join(root, "parity-report.md"), s); err != nil {
		return err
	}
	return writeMismatches(filepath.Join(root, "mismatches.jsonl"), s)
}

func writeMarkdown(path string, s Summary) error {
	var b strings.Builder
	b.WriteString("# Parity report\n\n")
	cases, matched, unitsPassed := s.Totals()
	fmt.Fprintf(&b, "- units passed: %d/%d\n", unitsPassed, len(s.Units))
	fmt.Fprintf(&b, "- cases matched: %d/%d\n", matched, cases)
	fmt.Fprintf(&b, "- exit: %d\n\n", s.Exit)
	b.WriteString("| unit | case | status | detail |\n|---|---|---|---|\n")
	for _, u := range s.Units {
		for _, c := range u.Cases {
			detail := ""
			if c.Err != nil {
				detail = c.Err.Error()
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
				if err := enc.Encode(mismatch{Unit: u.Unit.ID, Case: c.Case.ID, Kind: "error", Detail: "case did not run", Error: c.Err.Error()}); err != nil {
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
