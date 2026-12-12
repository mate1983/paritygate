package gate

import (
	"errors"
	"github.com/mate1983/paritygate/internal/casefile"
	"os"
	"path/filepath"
	"testing"
)

func TestRuntimePreflightAndPostflightInvalidatePass(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "parity.yaml"), "version: 1\nunits:\n  - id: u\n    cases: cases/u.jsonl\n")
	writeCase(t, root, "u", casefile.Case{ID: "c", Baseline: casefile.Side{Argv: []string{"sh", "-c", "touch ran; printf ok"}}, Candidate: casefile.Side{Argv: []string{"printf", "ok"}}})
	units := selectedUnits(t, root)
	bad := func() error { return errors.New("wrong service") }
	s := Run(root, units, Options{VerifyRuntime: bad, WriteReport: true})
	if s.Exit != 2 || s.Units[0].Status() != "ERROR" || s.RuntimeStatus != "FAILED" {
		t.Fatalf("bad preflight accepted: %+v", s)
	}
	if _, err := os.Stat(filepath.Join(root, "ran")); !os.IsNotExist(err) {
		t.Fatal("case ran despite failed preflight")
	}
	calls := 0
	changing := func() error {
		calls++
		if calls == 2 {
			return errors.New("changed")
		}
		return nil
	}
	s = Run(root, units, Options{VerifyRuntime: changing})
	if s.Exit != 2 || s.Units[0].Status() != "ERROR" || s.RuntimeStatus != "FAILED" {
		t.Fatalf("changed runtime accepted: %+v", s)
	}
	calls = 0
	stable := func() error { calls++; return nil }
	s = Run(root, units, Options{VerifyRuntime: stable})
	if s.Exit != 0 || s.RuntimeStatus != "VERIFIED" || calls != 2 {
		t.Fatalf("stable runtime rejected: %+v", s)
	}
}
func TestFullGateRejectsExcludedUnit(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "parity.yaml"), "version: 1\nunits:\n  - id: u\n    cases: cases/u.jsonl\n  - id: ignored\n    scope: excluded\n    reason: outside scope\n")
	writeFile(t, filepath.Join(root, "old.txt"), "old")
	writeFile(t, filepath.Join(root, "new.txt"), "new")
	writeCase(t, root, "u", casefile.Case{ID: "c", RequireExitZero: true, Inputs: []string{"old.txt"}, CandidateInputs: []string{"new.txt"}, Baseline: casefile.Side{Argv: []string{"printf", "ok"}}, Candidate: casefile.Side{Argv: []string{"printf", "ok"}}})
	units := selectedUnits(t, root)
	if got := Run(root, units, Options{}); got.Exit != 0 {
		t.Fatal("ordinary gate compatibility changed")
	}
	if got := Run(root, units, Options{Full: true}); got.Exit != 2 {
		t.Fatal("full gate accepted excluded unit")
	}
}

func TestFullGateRequiresInputsAndExplicitExitPolicy(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "parity.yaml"), "version: 1\nunits:\n  - id: u\n    cases: cases/u.jsonl\n")
	writeFile(t, filepath.Join(root, "old.txt"), "old")
	writeFile(t, filepath.Join(root, "new.txt"), "new")
	c := casefile.Case{ID: "c", Baseline: casefile.Side{Argv: []string{"sh", "-c", "exit 7"}}, Candidate: casefile.Side{Argv: []string{"sh", "-c", "exit 7"}}}
	writeCase(t, root, "u", c)
	units := selectedUnits(t, root)
	if got := Run(root, units, Options{Full: true}); got.Exit != 2 {
		t.Fatal("undeclared inputs accepted")
	}
	c.Inputs = []string{"old.txt"}
	c.CandidateInputs = []string{"new.txt"}
	writeCase(t, root, "u", c)
	if got := Run(root, units, Options{Full: true}); got.Exit != 2 {
		t.Fatal("implicit failing adapter accepted")
	}
	c.AllowNonzeroReason = "legacy error exit is the behavior under comparison"
	writeCase(t, root, "u", c)
	if got := Run(root, units, Options{Full: true}); got.Exit != 0 {
		t.Fatalf("explicit negative behavior rejected: %+v", got)
	}
}
