// Package gate runs every selected unit and decides whether the port matches
// the original.
package gate

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/mate1983/paritygate/internal/casefile"
	"github.com/mate1983/paritygate/internal/compare"
	"github.com/mate1983/paritygate/internal/evidence"
	"github.com/mate1983/paritygate/internal/fetch"
	"github.com/mate1983/paritygate/internal/manifest"
	"github.com/mate1983/paritygate/internal/record"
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
	// Offline compares the candidate against captured baselines instead of
	// executing the baseline side.
	Offline bool
	// NoEvidenceWrite keeps the run free of project writes. The MCP server
	// uses it so tools never mutate the workspace.
	NoEvidenceWrite bool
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

	current, err := evidence.Fingerprints(root, cases)
	if err != nil {
		res.Cases = []CaseResult{{Case: casefile.Case{ID: "<inputs>"}, Err: err}}
		return res
	}
	stored, err := evidence.Load(root, u.ID)
	if err != nil {
		res.Cases = []CaseResult{{Case: casefile.Case{ID: "<evidence>"}, Err: err}}
		return res
	}

	stale := map[string]string{}
	if !opts.RefreshEvidence {
		for caseID, input := range evidence.Stale(stored, current) {
			stale[caseID] = "input " + input + " changed"
		}
	}

	var captured *record.Capture
	if opts.Offline {
		captured, err = record.Load(root, u.ID)
		if err != nil {
			res.Cases = []CaseResult{{Case: casefile.Case{ID: "<capture>"}, Err: fmt.Errorf("offline: %w (run parity capture)", err)}}
			return res
		}
	}

	for _, c := range cases {
		if detail, ok := stale[c.ID]; ok {
			res.Cases = append(res.Cases, CaseResult{Case: c, Err: fmt.Errorf("stale evidence: %s (rerun with --refresh-evidence or parity capture)", detail)})
			continue
		}
		res.Cases = append(res.Cases, runCase(root, c, captured, opts.Offline))
	}

	// Keep blocking on stale evidence until the user explicitly refreshes it.
	if len(current) > 0 && !opts.NoEvidenceWrite && (len(stale) == 0 || opts.RefreshEvidence) {
		if err := evidence.Save(root, u.ID, current); err != nil {
			res.Cases = append(res.Cases, CaseResult{Case: casefile.Case{ID: "<evidence>"}, Err: err})
		}
	}
	return res
}

func runCase(root string, c casefile.Case, captured *record.Capture, offline bool) CaseResult {
	if c.Mode() == casefile.ModeHTTP {
		return runHTTPCase(root, c, captured, offline)
	}

	stdin, err := c.StdinBytes(root)
	if err != nil {
		return CaseResult{Case: c, Err: err}
	}
	timeout := run.Timeout(c)

	var baseline run.Result
	if offline {
		cc, err := capturedCase(captured, c)
		if err != nil {
			return CaseResult{Case: c, Err: err}
		}
		baseline, err = cc.ExecResult()
		if err != nil {
			return CaseResult{Case: c, Err: fmt.Errorf("captured baseline: %w", err)}
		}
	} else {
		baseline = run.Execute(root, c.Baseline, stdin, timeout)
	}
	if baseline.Err != nil {
		return CaseResult{Case: c, Err: fmt.Errorf("baseline: %w", baseline.Err)}
	}

	candidate := run.Execute(root, c.Candidate, stdin, timeout)
	if candidate.Err != nil {
		return CaseResult{Case: c, Err: fmt.Errorf("candidate: %w", candidate.Err)}
	}

	var out compare.Outcome
	switch c.Mode() {
	case casefile.ModeJSON:
		out = compare.JSONWith(baseline, candidate, jsonOptions(c))
	case casefile.ModeFrame:
		out = compare.Frame(baseline, candidate)
	default:
		out = compare.Exec(baseline, candidate)
	}
	return CaseResult{Case: c, Diffs: out.Diffs}
}

func runHTTPCase(root string, c casefile.Case, captured *record.Capture, offline bool) CaseResult {
	timeout := run.Timeout(c)

	var baseline fetch.Response
	if offline {
		cc, err := capturedCase(captured, c)
		if err != nil {
			return CaseResult{Case: c, Err: err}
		}
		baseline, err = cc.HTTPResult()
		if err != nil {
			return CaseResult{Case: c, Err: fmt.Errorf("captured baseline: %w", err)}
		}
	} else {
		baseline = fetch.Do(*c.Baseline.HTTP, timeout)
	}
	if baseline.Err != nil {
		return CaseResult{Case: c, Err: fmt.Errorf("baseline: %w", baseline.Err)}
	}

	candidate := fetch.Do(*c.Candidate.HTTP, timeout)
	if candidate.Err != nil {
		return CaseResult{Case: c, Err: fmt.Errorf("candidate: %w", candidate.Err)}
	}

	out := compare.HTTP(baseline, candidate, compare.HTTPOptions{
		CompareHeaders: c.CompareHeaders,
		JSONOptions:    jsonOptions(c),
	})
	return CaseResult{Case: c, Diffs: out.Diffs}
}

func capturedCase(captured *record.Capture, c casefile.Case) (record.CaseCapture, error) {
	if captured == nil {
		return record.CaseCapture{}, fmt.Errorf("offline: no capture loaded")
	}
	cc, ok := captured.Cases[c.ID]
	if !ok {
		return record.CaseCapture{}, fmt.Errorf("offline: case %q is not captured (run parity capture)", c.ID)
	}
	return cc, nil
}

func jsonOptions(c casefile.Case) compare.JSONOptions {
	return compare.JSONOptions{IgnorePaths: c.IgnorePaths, SortArrays: c.SortArrays}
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
