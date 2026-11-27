// Package capture records baseline outcomes so a later gate can run offline.
package capture

import (
	"fmt"
	"io"
	"time"

	"github.com/mate1983/paritygate/internal/casefile"
	"github.com/mate1983/paritygate/internal/evidence"
	"github.com/mate1983/paritygate/internal/fetch"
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
	broken := false
	for _, u := range units {
		res := captureUnit(root, u)
		if res.Err != nil || res.Failed > 0 {
			broken = true
		}
		sum.Units = append(sum.Units, res)
	}
	if broken {
		sum.Exit = 2
	}
	return sum
}

func captureUnit(root string, u manifest.Unit) UnitResult {
	res := UnitResult{Unit: u}

	cases, err := casefile.Load(root, u.Cases)
	if err != nil {
		res.Err = err
		return res
	}
	inputs, err := evidence.Fingerprints(root, cases)
	if err != nil {
		res.Err = err
		return res
	}
	if err := evidence.Save(root, u.ID, inputs); err != nil {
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

	if err := record.Save(root, cap); err != nil {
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
			fmt.Fprintf(w, "UNIT %-48s ERROR %v\n", u.Unit.ID, u.Err)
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
