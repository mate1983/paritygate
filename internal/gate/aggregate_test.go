package gate

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mate1983/paritygate/internal/capture"
	"github.com/mate1983/paritygate/internal/casefile"
)

func TestAggregateRunsAndReportsOnlyItsRealPrerequisites(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "parity.yaml"), "version: 1\nunits:\n  - id: leaf\n    cases: cases/leaf.jsonl\n  - id: group\n    kind: aggregate\n    deps: [leaf]\n  - id: future\n    scope: pending\n    reason: not scoped\n")
	c := casefile.Case{ID: "c", Baseline: casefile.Side{Argv: []string{"printf", "ok"}}, Candidate: casefile.Side{Argv: []string{"printf", "ok"}}}
	writeCase(t, root, "leaf", c)
	units := selectedUnits(t, root, "group")
	if got := capture.Run(root, units); got.Exit != 0 || got.Units[1].State != "AGGREGATE_CAPTURED" {
		t.Fatalf("capture did not follow aggregate dependencies: %+v", got)
	}
	got := Run(root, units, Options{Offline: true})
	if got.Exit != 0 || got.Units[0].Status() != "PASS" || got.Units[1].Status() != "AGGREGATE_PASS" {
		t.Fatalf("selected aggregate: %+v", got)
	}
	cases, matched, passed := got.Totals()
	if cases != 1 || matched != 1 || passed != 1 || len(got.Units[1].Cases) != 0 {
		t.Fatalf("aggregate manufactured a case or passed unit: %+v", got)
	}
	if _, err := os.Stat(filepath.Join(root, ".parity", "captured", "group.json")); !os.IsNotExist(err) {
		t.Fatalf("aggregate created a baseline capture: %v", err)
	}
	if got := Run(root, units, Options{CaseUnit: "group", CaseID: "missing", NoEvidenceWrite: true}); got.Exit != ExitBroken {
		t.Fatalf("aggregate accepted a case selection: %+v", got)
	}
}

func TestAggregateCannotPassFailedOrUnrunChildren(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "parity.yaml"), "version: 1\nunits:\n  - id: leaf\n    cases: cases/leaf.jsonl\n  - id: group\n    kind: aggregate\n    deps: [leaf]\n")
	writeCase(t, root, "leaf", casefile.Case{ID: "c", Baseline: casefile.Side{Argv: []string{"printf", "old"}}, Candidate: casefile.Side{Argv: []string{"printf", "new"}}})
	units := selectedUnits(t, root, "group")
	got := Run(root, units, Options{NoEvidenceWrite: true})
	if got.Exit != ExitBroken || got.Units[0].Status() != "DIFF" || got.Units[1].Status() != "BLOCKED" {
		t.Fatalf("aggregate hid a mismatch: %+v", got)
	}
	if err := os.Remove(filepath.Join(root, "cases", "leaf.jsonl")); err != nil {
		t.Fatal(err)
	}
	got = Run(root, units, Options{NoEvidenceWrite: true})
	if got.Exit != ExitBroken || got.Units[0].Status() != "ERROR" || got.Units[1].Status() != "BLOCKED" {
		t.Fatalf("aggregate hid missing evidence: %+v", got)
	}
}
