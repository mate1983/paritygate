// Package gate runs every selected unit and decides whether the port matches
// the original.
package gate

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/mate1983/paritygate/internal/casefile"
	"github.com/mate1983/paritygate/internal/compare"
	"github.com/mate1983/paritygate/internal/evidence"
	"github.com/mate1983/paritygate/internal/fetch"
	"github.com/mate1983/paritygate/internal/javaadapter"
	"github.com/mate1983/paritygate/internal/manifest"
	"github.com/mate1983/paritygate/internal/record"
	"github.com/mate1983/paritygate/internal/run"
	"github.com/mate1983/paritygate/internal/runtimecheck"
)

// Exit codes shared by every command that gates work.
const (
	ExitPass     = 0
	ExitMismatch = 1
	ExitBroken   = 2 // invalid input, missing evidence, stale evidence, execution failure
)

// Options controls one gate run.
type Options struct {
	// Full rejects excluded units as well as pending, blocked and missing cases.
	Full bool
	// VerifyRuntime checks declared runtime identities before and after execution.
	VerifyRuntime func() error
	RuntimeDigest string
	// ProcessBindings binds exact process commands to clean environments.
	ProcessBindings []runtimecheck.Binding
	// ValidatedCaseDigests binds execution to the exact case bytes checked
	// against the runtime contract. Nil denotes an unbound run.
	ValidatedCaseDigests map[string]string
	RefreshEvidence      bool
	WriteReport          bool
	// RequireProvenance requires explicit source and target repositories,
	// revisions and paths. Declarations still need independent verification.
	RequireProvenance bool
	// AllUnits adds unselected units to a report as NOT_RUN, without changing
	// the selected run's exit status.
	AllUnits []manifest.Unit
	// Offline compares the candidate against captured baselines instead of
	// executing the baseline side.
	Offline bool
	// NoEvidenceWrite disables the gate's evidence writes. Configured commands
	// and HTTP requests may still have side effects.
	NoEvidenceWrite bool
	// CaseUnit and CaseID restrict only that unit; prerequisites still run all
	// their cases. Intended for interactive comparison without evidence writes.
	CaseUnit string
	CaseID   string
}

// CaseResult is the outcome of one case.
type CaseResult struct {
	Case    casefile.Case
	Diffs   []compare.Diff
	Err     error
	Blocked bool
}

// Status reports PASS, DIFF, ERROR or BLOCKED.
func (r CaseResult) Status() string {
	switch {
	case r.Blocked:
		return "BLOCKED"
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
	State string // NOT_RUN, PENDING_SCOPE or EXCLUDED when no cases ran
}

// Status reports the worst case status in the unit.
func (r UnitResult) Status() string {
	if r.State != "" {
		return r.State
	}
	worst := "PASS"
	for _, c := range r.Cases {
		switch c.Status() {
		case "BLOCKED":
			return "BLOCKED"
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
	RuntimeStatus string
	RuntimeDigest string
	Units         []UnitResult
	Exit          int
	StartedAt     time.Time
	CompareMode   string
}

// Totals returns case counts and how many units passed.
func (s Summary) Totals() (cases, matched, unitsPassed int) {
	for _, u := range s.Units {
		if u.Status() == "PASS" {
			unitsPassed++
		}
		for _, c := range u.Cases {
			if strings.HasPrefix(c.Case.ID, "<") {
				continue // synthetic unit-level error, not an attempted case
			}
			cases++
			if c.Status() == "PASS" {
				matched++
			}
		}
	}
	return cases, matched, unitsPassed
}

// UnitCounts separates aggregate rollups from behavior units with cases.
func (s Summary) UnitCounts() (behaviorUnits, aggregatePassed, aggregateUnits int) {
	for _, u := range s.Units {
		if u.Unit.Kind == "aggregate" {
			aggregateUnits++
			if u.Status() == "AGGREGATE_PASS" {
				aggregatePassed++
			}
		} else {
			behaviorUnits++
		}
	}
	return
}

// Run gates units in the given order.
func Run(root string, units []manifest.Unit, opts Options) Summary {
	sum := Summary{StartedAt: time.Now().UTC(), CompareMode: "live", RuntimeStatus: "NOT_CHECKED", RuntimeDigest: opts.RuntimeDigest}
	if opts.Offline {
		sum.CompareMode = "offline"
	}
	if len(units) == 0 {
		sum.Exit = ExitBroken
		return sum
	}
	if (opts.CaseUnit == "") != (opts.CaseID == "") || (opts.CaseID != "" && !opts.NoEvidenceWrite) {
		sum.Exit = ExitBroken
		sum.Units = []UnitResult{{Unit: units[0], Cases: []CaseResult{{Case: casefile.Case{ID: "<selection>"}, Err: fmt.Errorf("single-case selection requires evidence writes disabled and a unit id")}}}}
		return sum
	}
	if opts.VerifyRuntime != nil {
		sum.RuntimeStatus = "FAILED"
		if err := opts.VerifyRuntime(); err != nil {
			sum.Exit = ExitBroken
			for _, u := range units {
				state := "ERROR"
				if u.EffectiveScope() == "pending" {
					state = "PENDING_SCOPE"
				}
				if u.EffectiveScope() == "excluded" {
					state = "EXCLUDED"
				}
				sum.Units = append(sum.Units, UnitResult{Unit: u, State: state})
			}
			if opts.WriteReport {
				if err := writeReport(root, sum); err != nil {
					fmt.Fprintf(os.Stderr, "parity: write report: %v\n", err)
				}
			}
			return sum
		}
	}
	status := make(map[string]string, len(units))
	for _, u := range units {
		if u.EffectiveScope() != "included" {
			state := "PENDING_SCOPE"
			if u.EffectiveScope() == "excluded" {
				state = "EXCLUDED"
			}
			result := UnitResult{Unit: u, State: state}
			sum.Units = append(sum.Units, result)
			status[u.ID] = result.Status()
			continue
		}
		var blocked []string
		for _, dep := range u.Deps {
			if status[dep] != "PASS" && status[dep] != "AGGREGATE_PASS" {
				blocked = append(blocked, dep)
			}
		}
		var result UnitResult
		if len(blocked) > 0 {
			result = UnitResult{Unit: u, Cases: []CaseResult{{
				Case: casefile.Case{ID: "<dependency>"}, Blocked: true,
				Err: fmt.Errorf("prerequisites did not pass: %s", strings.Join(blocked, ", ")),
			}}}
		} else {
			result = runUnit(root, u, opts)
		}
		sum.Units = append(sum.Units, result)
		status[u.ID] = result.Status()
	}

	broken, mismatch, executed := false, false, false
	for _, u := range sum.Units {
		switch u.Status() {
		case "PASS":
			executed = true
		case "AGGREGATE_PASS":
			// The dependencies ran; the aggregate does not count as a case.
		case "DIFF":
			executed, mismatch = true, true
		case "ERROR", "BLOCKED", "NOT_RUN", "PENDING_SCOPE":
			broken = true
		case "EXCLUDED":
			if opts.Full {
				broken = true
			}
		}
	}
	if !executed && !broken {
		broken = true
	}
	switch {
	case broken:
		sum.Exit = ExitBroken
	case mismatch:
		sum.Exit = ExitMismatch
	default:
		sum.Exit = ExitPass
	}

	if opts.AllUnits != nil {
		byID := make(map[string]UnitResult, len(sum.Units))
		for _, result := range sum.Units {
			byID[result.Unit.ID] = result
		}
		all := make([]UnitResult, 0, len(opts.AllUnits))
		for _, u := range opts.AllUnits {
			if result, ok := byID[u.ID]; ok {
				all = append(all, result)
				continue
			}
			state := "NOT_RUN"
			if u.EffectiveScope() == "pending" {
				state = "PENDING_SCOPE"
			} else if u.EffectiveScope() == "excluded" {
				state = "EXCLUDED"
			}
			all = append(all, UnitResult{Unit: u, State: state})
		}
		sum.Units = all
	}

	if opts.VerifyRuntime != nil {
		if err := opts.VerifyRuntime(); err != nil {
			sum.RuntimeStatus = "FAILED"
			sum.Exit = ExitBroken
			for i := range sum.Units {
				if sum.Units[i].Unit.EffectiveScope() == "included" && sum.Units[i].State != "NOT_RUN" {
					sum.Units[i].State = "ERROR"
				}
			}
		} else {
			sum.RuntimeStatus = "VERIFIED"
		}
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
	if u.Kind == "aggregate" {
		if len(u.Deps) == 0 || u.Cases != "" || opts.CaseUnit == u.ID {
			res.Cases = []CaseResult{{Case: casefile.Case{ID: "<aggregate>"}, Err: fmt.Errorf("aggregate needs dependencies and cannot select cases")}}
			return res
		}
		if opts.RequireProvenance {
			if err := validateProvenance(u); err != nil {
				res.Cases = []CaseResult{{Case: casefile.Case{ID: "<provenance>"}, Err: err}}
				return res
			}
		}
		res.State = "AGGREGATE_PASS"
		return res
	}
	if u.Cases == "" {
		res.State = "NOT_RUN"
		return res
	}
	if opts.RequireProvenance {
		if err := validateProvenance(u); err != nil {
			res.Cases = []CaseResult{{Case: casefile.Case{ID: "<provenance>"}, Err: err}}
			return res
		}
	}
	if opts.Offline && opts.RefreshEvidence {
		res.Cases = []CaseResult{{Case: casefile.Case{ID: "<capture>"}, Err: fmt.Errorf("offline evidence cannot be refreshed; capture the baseline again")}}
		return res
	}

	cases, caseDigest, err := casefile.LoadWithDigest(root, u.Cases)
	if err != nil {
		res.Cases = []CaseResult{{Case: casefile.Case{ID: "<cases>"}, Err: err}}
		return res
	}
	if opts.ValidatedCaseDigests != nil {
		want, ok := opts.ValidatedCaseDigests[u.ID]
		if !ok || caseDigest != want {
			res.Cases = []CaseResult{{Case: casefile.Case{ID: "<cases>"}, Err: fmt.Errorf("case definitions changed after runtime validation")}}
			return res
		}
	}
	if opts.Full {
		for _, c := range cases {
			if len(c.Inputs) == 0 || len(c.CandidateInputs) == 0 {
				res.Cases = []CaseResult{{Case: casefile.Case{ID: "<inputs>"}, Err: fmt.Errorf("full gate requires declared baseline and candidate inputs")}}
				return res
			}
			if c.Mode() != casefile.ModeHTTP && !c.RequireExitZero && strings.TrimSpace(c.AllowNonzeroReason) == "" {
				res.Cases = []CaseResult{{Case: casefile.Case{ID: "<exit-policy>"}, Err: fmt.Errorf("full gate requires an explicit adapter exit policy")}}
				return res
			}
		}
	}
	filtered := opts.CaseID != "" && opts.CaseUnit == u.ID
	if filtered {
		var selected []casefile.Case
		for _, c := range cases {
			if c.ID == opts.CaseID {
				selected = append(selected, c)
			}
		}
		if len(selected) == 0 {
			res.Cases = []CaseResult{{Case: casefile.Case{ID: "<cases>"}, Err: fmt.Errorf("selected case was not found")}}
			return res
		}
		cases = selected
	}

	current, err := evidence.Fingerprints(root, u, cases)
	if err != nil {
		res.Cases = []CaseResult{{Case: casefile.Case{ID: "<inputs>"}, Err: err}}
		return res
	}
	candidateInputs, err := evidence.CandidateFingerprints(root, cases)
	if err != nil {
		res.Cases = []CaseResult{{Case: casefile.Case{ID: "<candidate-inputs>"}, Err: err}}
		return res
	}
	stale := map[string]string{}
	var captured *record.Capture
	if opts.Offline {
		captured, err = record.Load(root, u.ID)
		if err != nil {
			res.Cases = []CaseResult{{Case: casefile.Case{ID: "<capture>"}, Err: fmt.Errorf("offline: %w (run parity capture)", err)}}
			return res
		}
		// Compare against the fingerprints inside the capture itself. A missing
		// or refreshed separate evidence file must never validate an old capture.
		captureInputs := captured.Inputs
		if filtered {
			captureInputs = make(map[string]string)
			prefix := opts.CaseID + "|"
			for key, value := range captured.Inputs {
				if strings.HasPrefix(key, prefix) {
					captureInputs[key] = value
				}
			}
		}
		for caseID, input := range evidence.StaleCapture(captureInputs, current) {
			stale[caseID] = "captured baseline definition or input " + input + " changed"
		}
		if !filtered && len(captured.Cases) != len(cases) {
			res.Cases = []CaseResult{{Case: casefile.Case{ID: "<capture>"}, Err: fmt.Errorf("captured case set changed; capture the baseline again")}}
			return res
		}
		for _, c := range cases {
			if _, ok := captured.Cases[c.ID]; !ok {
				res.Cases = []CaseResult{{Case: casefile.Case{ID: "<capture>"}, Err: fmt.Errorf("captured case set changed; capture the baseline again")}}
				return res
			}
		}
	} else {
		stored, loadErr := evidence.Load(root, u.ID)
		if loadErr != nil {
			res.Cases = []CaseResult{{Case: casefile.Case{ID: "<evidence>"}, Err: loadErr}}
			return res
		}
		if !opts.RefreshEvidence {
			for caseID, input := range evidence.Stale(stored, current) {
				stale[caseID] = "baseline definition or input " + input + " changed"
			}
		}
	}

	for _, c := range cases {
		if detail, ok := stale[c.ID]; ok {
			res.Cases = append(res.Cases, CaseResult{Case: c, Err: fmt.Errorf("stale evidence: %s; rerun the live baseline or capture it again", detail)})
			continue
		}
		res.Cases = append(res.Cases, runCase(root, c, captured, opts.Offline, opts.ProcessBindings))
	}

	// A passing comparison cannot be attached to inputs or case definitions
	// that changed while the two sides were running.
	_, afterCaseDigest, readErr := casefile.LoadWithDigest(root, u.Cases)
	afterBaseline, baseErr := evidence.Fingerprints(root, u, cases)
	afterCandidate, candidateErr := evidence.CandidateFingerprints(root, cases)
	if readErr != nil || caseDigest != afterCaseDigest || baseErr != nil || candidateErr != nil || len(evidence.StaleCapture(current, afterBaseline)) != 0 || len(evidence.StaleCapture(candidateInputs, afterCandidate)) != 0 {
		res.Cases = append(res.Cases, CaseResult{Case: casefile.Case{ID: "<inputs>"}, Err: fmt.Errorf("case definitions or declared inputs changed during the run")})
		return res
	}

	// Keep blocking on stale evidence until the user explicitly refreshes it.
	if !opts.Offline && len(current) > 0 && !opts.NoEvidenceWrite && (len(stale) == 0 || opts.RefreshEvidence) {
		if err := evidence.Save(root, u.ID, current); err != nil {
			res.Cases = append(res.Cases, CaseResult{Case: casefile.Case{ID: "<evidence>"}, Err: err})
		}
	}
	return res
}

func validateProvenance(u manifest.Unit) error {
	for _, group := range []struct {
		name string
		refs []manifest.Reference
	}{{"source", u.Sources}, {"target", u.Targets}} {
		if len(group.refs) == 0 {
			return fmt.Errorf("%s provenance is required", group.name)
		}
		for _, ref := range group.refs {
			if strings.TrimSpace(ref.Repository) == "" || strings.TrimSpace(ref.Revision) == "" || len(ref.Paths) == 0 {
				return fmt.Errorf("each %s needs a repository, revision and path", group.name)
			}
			for _, path := range ref.Paths {
				if strings.TrimSpace(path) == "" {
					return fmt.Errorf("%s paths must not be empty", group.name)
				}
			}
		}
	}
	return nil
}

func runCase(root string, c casefile.Case, captured *record.Capture, offline bool, bindings []runtimecheck.Binding) CaseResult {
	var baselineEnv, candidateEnv []string
	if bindings != nil {
		var baselineOK, candidateOK bool
		baselineEnv, baselineOK = runtimecheck.MatchBinding(bindings, "baseline", c.Baseline.Argv)
		candidateEnv, candidateOK = runtimecheck.MatchBinding(bindings, "candidate", c.Candidate.Argv)
		if offline || !baselineOK || !candidateOK {
			return CaseResult{Case: c, Err: fmt.Errorf("case commands do not match the process contract")}
		}
	}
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
		if bindings != nil {
			baseline = run.ExecuteIsolated(root, c.Baseline, stdin, timeout, baselineEnv)
		} else {
			baseline = run.Execute(root, c.Baseline, stdin, timeout)
		}
	}
	if baseline.Err != nil {
		return CaseResult{Case: c, Err: fmt.Errorf("baseline: %w", baseline.Err)}
	}
	if c.RequireExitZero && baseline.ExitCode != 0 {
		return CaseResult{Case: c, Err: fmt.Errorf("baseline command exited %d", baseline.ExitCode)}
	}
	if c.AdapterContract == javaadapter.Contract && javaadapter.Validate(baseline.Stdout) != nil {
		return CaseResult{Case: c, Err: fmt.Errorf("baseline Java adapter output invalid")}
	}

	var candidate run.Result
	if bindings != nil {
		candidate = run.ExecuteIsolated(root, c.Candidate, stdin, timeout, candidateEnv)
	} else {
		candidate = run.Execute(root, c.Candidate, stdin, timeout)
	}
	if candidate.Err != nil {
		return CaseResult{Case: c, Err: fmt.Errorf("candidate: %w", candidate.Err)}
	}
	if c.RequireExitZero && candidate.ExitCode != 0 {
		return CaseResult{Case: c, Err: fmt.Errorf("candidate command exited %d", candidate.ExitCode)}
	}
	if c.AdapterContract == javaadapter.Contract && javaadapter.Validate(candidate.Stdout) != nil {
		return CaseResult{Case: c, Err: fmt.Errorf("candidate Java adapter output invalid")}
	}

	var out compare.Outcome
	switch c.Mode() {
	case casefile.ModeJSON:
		out = compare.JSONWith(baseline, candidate, jsonOptions(c))
	case casefile.ModeFrame:
		out = compare.Frame(baseline, candidate)
	case casefile.ModeImage:
		var err error
		out, err = compare.Image(baseline, candidate)
		if err != nil {
			return CaseResult{Case: c, Err: err}
		}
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
	return compare.JSONOptions{IgnorePaths: c.IgnorePaths, SortArrays: c.SortArrays, SortPaths: c.SortPaths}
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
	behaviorUnits, aggregatePassed, aggregateUnits := s.UnitCounts()
	fmt.Fprintf(w, "\n%d/%d units passed, %d/%d cases matched (exit %d)\n",
		unitsPassed, behaviorUnits, matched, cases, s.Exit)
	if aggregateUnits > 0 {
		fmt.Fprintf(w, "%d/%d aggregate rollups passed (no cases of their own)\n", aggregatePassed, aggregateUnits)
	}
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
