// Package gate runs every selected unit and decides whether the port matches
// the original.
package gate

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/mate1983/paritygate/internal/casefile"
	"github.com/mate1983/paritygate/internal/compare"
	"github.com/mate1983/paritygate/internal/manifest"
	"github.com/mate1983/paritygate/internal/run"
)

// Exit codes shared by every command that gates work.
const (
	ExitPass     = 0
	ExitMismatch = 1
	ExitBroken   = 2 // invalid input, missing evidence, stale evidence, execution failure
)

// Options controls one gate run.
type Options struct {
	RefreshEvidence bool
	WriteReport     bool
}

// CaseResult is the outcome of one case.
type CaseResult struct {
	Case  casefile.Case
	Diffs []compare.Diff
	Err   error
}

// Status reports PASS, DIFF or ERROR.
func (r CaseResult) Status() string {
	switch {
	case r.Err != nil:
		return "ERROR"
	case len(r.Diffs) > 0:
		return "DIFF"
	default:
		return "PASS"
	}
}

// UnitResult is the outcome of one unit.
type UnitResult struct {
	Unit  manifest.Unit
	Cases []CaseResult
}

// Status reports the worst case status in the unit.
func (r UnitResult) Status() string {
	worst := "PASS"
	for _, c := range r.Cases {
		switch c.Status() {
		case "ERROR":
			return "ERROR"
		case "DIFF":
			worst = "DIFF"
		}
	}
	return worst
}

// Summary is the outcome of a whole run.
type Summary struct {
	Units []UnitResult
	Exit  int
}

// Totals returns case counts and how many units passed.
func (s Summary) Totals() (cases, matched, unitsPassed int) {
	for _, u := range s.Units {
		if u.Status() == "PASS" {
			unitsPassed++
		}
		for _, c := range u.Cases {
			cases++
			if c.Status() == "PASS" {
				matched++
			}
		}
	}
	return cases, matched, unitsPassed
}

// Run gates units in the given order.
func Run(root string, units []manifest.Unit, opts Options) Summary {
	var sum Summary
	for _, u := range units {
		sum.Units = append(sum.Units, runUnit(root, u, opts))
	}

	broken, mismatch := false, false
	for _, u := range sum.Units {
		for _, c := range u.Cases {
			switch c.Status() {
			case "ERROR":
				broken = true
			case "DIFF":
				mismatch = true
			}
		}
	}
	switch {
	case broken:
		sum.Exit = ExitBroken
	case mismatch:
		sum.Exit = ExitMismatch
	default:
		sum.Exit = ExitPass
	}

	if opts.WriteReport {
		if err := writeReport(root, sum); err != nil {
			fmt.Fprintf(os.Stderr, "parity: write report: %v\n", err)
			sum.Exit = ExitBroken
		}
	}
	return sum
}

func runUnit(root string, u manifest.Unit, opts Options) UnitResult {
	res := UnitResult{Unit: u}

	cases, err := casefile.Load(root, u.Cases)
	if err != nil {
		res.Cases = []CaseResult{{Case: casefile.Case{ID: "<cases>"}, Err: err}}
		return res
	}

	current, err := fingerprintInputs(root, cases)
	if err != nil {
		res.Cases = []CaseResult{{Case: casefile.Case{ID: "<inputs>"}, Err: err}}
		return res
	}
	stored, err := loadFingerprints(root)
	if err != nil {
		res.Cases = []CaseResult{{Case: casefile.Case{ID: "<evidence>"}, Err: err}}
		return res
	}

	stale := map[string]string{}
	if !opts.RefreshEvidence {
		for key, hash := range current {
			if old, ok := stored[key]; ok && old != hash {
				caseID, input, _ := strings.Cut(key, "|")
				if _, seen := stale[caseID]; !seen {
					stale[caseID] = "input " + input + " changed"
				}
			}
		}
	}

	for _, c := range cases {
		if detail, ok := stale[c.ID]; ok {
			res.Cases = append(res.Cases, CaseResult{Case: c, Err: fmt.Errorf("stale evidence: %s (rerun with --refresh-evidence)", detail)})
			continue
		}
		res.Cases = append(res.Cases, runCase(root, c))
	}

	// Keep blocking on stale evidence until the user explicitly refreshes it.
	if len(current) > 0 && (len(stale) == 0 || opts.RefreshEvidence) {
		if err := saveFingerprints(root, current); err != nil {
			res.Cases = append(res.Cases, CaseResult{Case: casefile.Case{ID: "<evidence>"}, Err: err})
		}
	}
	return res
}

func runCase(root string, c casefile.Case) CaseResult {
	timeout := run.Timeout(c)
	baseline := run.Execute(root, c.Baseline, c.Stdin, timeout)
	candidate := run.Execute(root, c.Candidate, c.Stdin, timeout)
	if baseline.Err != nil {
		return CaseResult{Case: c, Err: fmt.Errorf("baseline: %w", baseline.Err)}
	}
	if candidate.Err != nil {
		return CaseResult{Case: c, Err: fmt.Errorf("candidate: %w", candidate.Err)}
	}

	var out compare.Outcome
	if c.Mode() == "json" {
		out = compare.JSON(baseline, candidate)
	} else {
		out = compare.Exec(baseline, candidate)
	}
	return CaseResult{Case: c, Diffs: out.Diffs}
}

func fingerprintInputs(root string, cases []casefile.Case) (map[string]string, error) {
	out := map[string]string{}
	for _, c := range cases {
		for _, input := range c.Inputs {
			path := input
			if !filepath.IsAbs(path) {
				path = filepath.Join(root, input)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return nil, fmt.Errorf("case %q input %s: %w", c.ID, input, err)
			}
			sum := sha256.Sum256(data)
			out[c.ID+"|"+input] = hex.EncodeToString(sum[:])
		}
	}
	return out, nil
}

func evidencePath(root string) string {
	return filepath.Join(root, ".parity", "fingerprints.json")
}

func loadFingerprints(root string) (map[string]string, error) {
	data, err := os.ReadFile(evidencePath(root))
	if os.IsNotExist(err) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read evidence: %w", err)
	}
	var stored map[string]string
	if err := json.Unmarshal(data, &stored); err != nil {
		return nil, fmt.Errorf("parse evidence: %w", err)
	}
	return stored, nil
}

func saveFingerprints(root string, current map[string]string) error {
	path := evidencePath(root)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create evidence dir: %w", err)
	}
	data, err := json.MarshalIndent(current, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, append(data, '\n'), 0o644); err != nil {
		return fmt.Errorf("write evidence: %w", err)
	}
	return nil
}

// Print writes a human readable summary.
func Print(w io.Writer, s Summary) {
	for _, u := range s.Units {
		label := u.Unit.ID
		if u.Unit.Title != "" {
			label += " (" + u.Unit.Title + ")"
		}
		fmt.Fprintf(w, "UNIT %-48s %s\n", label, u.Status())
		for _, c := range u.Cases {
			fmt.Fprintf(w, "  %-30s %-6s", c.Case.ID, c.Status())
			switch {
			case c.Err != nil:
				fmt.Fprintf(w, " %v", c.Err)
			case len(c.Diffs) > 0:
				fmt.Fprintf(w, " %s", diffsLine(c.Diffs))
			}
			fmt.Fprintln(w)
		}
	}
	cases, matched, unitsPassed := s.Totals()
	fmt.Fprintf(w, "\n%d/%d units passed, %d/%d cases matched (exit %d)\n",
		unitsPassed, len(s.Units), matched, cases, s.Exit)
}

func diffsLine(diffs []compare.Diff) string {
	const limit = 2
	parts := make([]string, 0, limit)
	for i, d := range diffs {
		if i == limit {
			parts = append(parts, fmt.Sprintf("+%d more", len(diffs)-limit))
			break
		}
		where := d.Kind
		if d.Path != "" && d.Path != d.Kind {
			where += " " + d.Path
		}
		parts = append(parts, where+": "+d.Detail)
	}
	return strings.Join(parts, "; ")
}
