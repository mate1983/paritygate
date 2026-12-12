// Package capture records baseline outcomes so a later gate can run offline.
package capture

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/mate1983/paritygate/internal/casefile"
	"github.com/mate1983/paritygate/internal/evidence"
	"github.com/mate1983/paritygate/internal/fetch"
	"github.com/mate1983/paritygate/internal/javaadapter"
	"github.com/mate1983/paritygate/internal/manifest"
	"github.com/mate1983/paritygate/internal/record"
	"github.com/mate1983/paritygate/internal/run"
)

// UnitResult is the outcome of capturing one unit.
type UnitResult struct {
	Unit     manifest.Unit
	Captured int
	Failed   int
	Failures []string
	Err      error
	State    string
}

// Summary is the outcome of a capture run.
type Summary struct {
	Units []UnitResult
	Exit  int
}

// Totals returns captured and failed case counts.
func (s Summary) Totals() (captured, failed int) {
	for _, u := range s.Units {
		captured += u.Captured
		failed += u.Failed
	}
	return captured, failed
}

// Run captures the baseline side of every case in units.
func Run(root string, units []manifest.Unit) Summary {
	var sum Summary
	broken, capturedAny := false, false
	status := make(map[string]string, len(units))
	for _, u := range units {
		var res UnitResult
		switch u.EffectiveScope() {
		case "excluded":
			res = UnitResult{Unit: u, State: "EXCLUDED"}
		case "pending":
			res = UnitResult{Unit: u, State: "PENDING_SCOPE", Err: fmt.Errorf("scope is pending")}
		default:
			var blocked []string
			for _, dep := range u.Deps {
				if status[dep] != "CAPTURED" && status[dep] != "AGGREGATE_CAPTURED" {
					blocked = append(blocked, dep)
				}
			}
			if len(blocked) > 0 {
				res = UnitResult{Unit: u, State: "BLOCKED", Err: fmt.Errorf("prerequisites were not captured")}
			} else if u.Kind == "aggregate" {
				if len(u.Deps) == 0 || u.Cases != "" {
					res = UnitResult{Unit: u, State: "ERROR", Err: fmt.Errorf("aggregate needs dependencies and cannot declare cases")}
				} else {
					res = UnitResult{Unit: u, State: "AGGREGATE_CAPTURED"}
				}
			} else {
				res = captureUnit(root, u)
				if res.Err == nil && res.Failed == 0 {
					res.State = "CAPTURED"
					capturedAny = true
				} else {
					res.State = "ERROR"
				}
			}
		}
		if res.Err != nil || res.Failed > 0 {
			broken = true
		}
		status[u.ID] = res.State
		sum.Units = append(sum.Units, res)
	}
	if broken || !capturedAny {
		sum.Exit = 2
	}
	return sum
}

func captureUnit(root string, u manifest.Unit) UnitResult {
	res := UnitResult{Unit: u}
	if u.Cases == "" {
		res.Err = fmt.Errorf("unit has no cases")
		return res
	}

	casePath := u.Cases
	if !filepath.IsAbs(casePath) {
		casePath = filepath.Join(root, casePath)
	}
	caseBytes, err := os.ReadFile(casePath)
	if err != nil {
		res.Err = err
		return res
	}
	cases, err := casefile.Load(root, u.Cases)
	if err != nil {
		res.Err = err
		return res
	}
	inputs, err := evidence.Fingerprints(root, u, cases)
	if err != nil {
		res.Err = err
		return res
	}
	cap := &record.Capture{
		Version:    record.Version,
		Unit:       u.ID,
		CapturedAt: time.Now().UTC(),
		Inputs:     inputs,
		Cases:      make(map[string]record.CaseCapture, len(cases)),
	}
	for _, c := range cases {
		cc, err := captureCase(root, c)
		if err != nil {
			res.Failed++
			res.Failures = append(res.Failures, fmt.Sprintf("%s: %v", c.ID, err))
			cc = record.CaseCapture{Kind: captureKind(c), Error: err.Error()}
		} else {
			res.Captured++
		}
		cap.Cases[c.ID] = cc
	}

	// Do not replace a previous good capture with a partial or failed one.
	if res.Failed > 0 {
		return res
	}
	afterCases, readErr := os.ReadFile(casePath)
	afterInputs, inputErr := evidence.Fingerprints(root, u, cases)
	if readErr != nil || !bytes.Equal(caseBytes, afterCases) || inputErr != nil || len(evidence.StaleCapture(inputs, afterInputs)) != 0 {
		res.Err = fmt.Errorf("case definitions or declared inputs changed during capture")
		return res
	}
	if err := record.Save(root, cap); err != nil {
		res.Err = err
		return res
	}
	if err := evidence.Save(root, u.ID, inputs); err != nil {
		res.Err = err
	}
	return res
}

func captureCase(root string, c casefile.Case) (record.CaseCapture, error) {
	timeout := run.Timeout(c)
	if c.Mode() == casefile.ModeHTTP {
		res := fetch.Do(*c.Baseline.HTTP, timeout)
		if res.Err != nil {
			return record.FromHTTP(res), fmt.Errorf("baseline: %w", res.Err)
		}
		return record.FromHTTP(res), nil
	}

	stdin, err := c.StdinBytes(root)
	if err != nil {
		return record.CaseCapture{Kind: "exec", Error: err.Error()}, err
	}
	res := run.Execute(root, c.Baseline, stdin, timeout)
	if res.Err != nil {
		return record.FromExec(res), fmt.Errorf("baseline: %w", res.Err)
	}
	if c.RequireExitZero && res.ExitCode != 0 {
		return record.FromExec(res), fmt.Errorf("baseline command exited %d", res.ExitCode)
	}
	if c.AdapterContract == javaadapter.Contract && javaadapter.Validate(res.Stdout) != nil {
		return record.FromExec(res), fmt.Errorf("baseline Java adapter output invalid")
	}
	return record.FromExec(res), nil
}

func captureKind(c casefile.Case) string {
	if c.Mode() == casefile.ModeHTTP {
		return "http"
	}
	return "exec"
}

// Print writes a human readable capture summary.
func Print(w io.Writer, s Summary) {
	for _, u := range s.Units {
		if u.Err != nil {
			fmt.Fprintf(w, "UNIT %-48s %s %v\n", u.Unit.ID, u.State, u.Err)
			continue
		}
		if u.State == "EXCLUDED" {
			fmt.Fprintf(w, "UNIT %-48s EXCLUDED\n", u.Unit.ID)
			continue
		}
		if u.State == "AGGREGATE_CAPTURED" {
			fmt.Fprintf(w, "UNIT %-48s AGGREGATE_CAPTURED\n", u.Unit.ID)
			continue
		}
		fmt.Fprintf(w, "UNIT %-48s CAPTURED %d, failed %d\n", u.Unit.ID, u.Captured, u.Failed)
		for _, f := range u.Failures {
			fmt.Fprintf(w, "  %s\n", f)
		}
	}
	captured, failed := s.Totals()
	fmt.Fprintf(w, "\n%d cases captured, %d failed (exit %d)\n", captured, failed, s.Exit)
}
