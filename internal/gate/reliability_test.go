package gate

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mate1983/paritygate/internal/capture"
	"github.com/mate1983/paritygate/internal/casefile"
	"github.com/mate1983/paritygate/internal/evidence"
	"github.com/mate1983/paritygate/internal/manifest"
)

func writeCase(t *testing.T, root, name string, c casefile.Case) {
	t.Helper()
	data, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, "cases", name+".jsonl"), string(data)+"\n")
}

func selectedUnits(t *testing.T, root string, ids ...string) []manifest.Unit {
	t.Helper()
	m, _, err := manifest.Load(root, "parity.yaml")
	if err != nil {
		t.Fatal(err)
	}
	selected, err := m.Select(ids)
	if err != nil {
		t.Fatal(err)
	}
	return selected
}

func TestFailedPrerequisiteBlocksDependentUnit(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "parity.yaml"), "version: 1\nunits:\n  - id: a\n    cases: cases/a.jsonl\n  - id: b\n    deps: [a]\n    cases: cases/b.jsonl\n")
	writeCase(t, root, "a", casefile.Case{ID: "a", Baseline: casefile.Side{Argv: []string{"printf", "old"}}, Candidate: casefile.Side{Argv: []string{"printf", "new"}}})
	writeCase(t, root, "b", casefile.Case{ID: "b", Baseline: casefile.Side{Argv: []string{"sh", "-c", "touch ran-b; printf ok"}}, Candidate: casefile.Side{Argv: []string{"printf", "ok"}}})
	sum := Run(root, selectedUnits(t, root, "b"), Options{})
	if len(sum.Units) != 2 || sum.Units[0].Status() != "DIFF" || sum.Units[1].Status() != "BLOCKED" || sum.Exit != ExitBroken {
		t.Fatalf("dependency gate = %+v", sum)
	}
	if _, err := os.Stat(filepath.Join(root, "ran-b")); !os.IsNotExist(err) {
		t.Fatalf("dependent command ran despite failed prerequisite: %v", err)
	}
}

func TestRequireZeroExitRejectsFailedAdapters(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "parity.yaml"), "version: 1\nunits:\n  - id: u\n    cases: cases/u.jsonl\n")
	c := casefile.Case{ID: "c", RequireExitZero: true, Baseline: casefile.Side{Argv: []string{"sh", "-c", "exit 7"}}, Candidate: casefile.Side{Argv: []string{"sh", "-c", "exit 7"}}}
	writeCase(t, root, "u", c)
	units := selectedUnits(t, root)
	if sum := Run(root, units, Options{}); sum.Exit != ExitBroken {
		t.Fatalf("two failed adapters were accepted: %+v", sum)
	}
	if sum := capture.Run(root, units); sum.Exit != ExitBroken {
		t.Fatalf("failed adapter was captured: %+v", sum)
	}
	c.Baseline.Argv = []string{"printf", "ok"}
	writeCase(t, root, "u", c)
	if sum := Run(root, units, Options{RefreshEvidence: true}); sum.Exit != ExitBroken {
		t.Fatalf("failed candidate adapter was accepted: %+v", sum)
	}
	c.Baseline.Argv = []string{"sh", "-c", "exit 7"}
	c.RequireExitZero = false
	writeCase(t, root, "u", c)
	if sum := Run(root, units, Options{RefreshEvidence: true}); sum.Exit != ExitPass {
		t.Fatalf("default comparison of nonzero exit codes changed: %+v", sum)
	}
}

func captureFixture(t *testing.T, c casefile.Case) (string, []manifest.Unit) {
	t.Helper()
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "parity.yaml"), "version: 1\nunits:\n  - id: u\n    cases: cases/u.jsonl\n")
	writeCase(t, root, "u", c)
	selected := selectedUnits(t, root)
	if sum := capture.Run(root, selected); sum.Exit != 0 {
		t.Fatalf("capture failed: %+v", sum)
	}
	return root, selected
}

func TestOfflineCaptureRejectsChangedBaselineDefinition(t *testing.T) {
	c := casefile.Case{ID: "c", Baseline: casefile.Side{Argv: []string{"printf", "old"}}, Candidate: casefile.Side{Argv: []string{"printf", "old"}}}
	root, selected := captureFixture(t, c)
	c.Baseline.Argv = []string{"printf", "new"}
	writeCase(t, root, "u", c)
	if got := Run(root, selected, Options{Offline: true}); got.Exit != ExitBroken {
		t.Fatalf("changed baseline accepted by offline gate: %+v", got)
	}
}

func TestOfflineCaptureDetectsChangedInputWithoutSeparateEvidence(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "parity.yaml"), "version: 1\nunits:\n  - id: u\n    cases: cases/u.jsonl\n")
	writeFile(t, filepath.Join(root, "input.txt"), "old")
	c := casefile.Case{ID: "c", Inputs: []string{"input.txt"}, Baseline: casefile.Side{Argv: []string{"cat", "input.txt"}}, Candidate: casefile.Side{Argv: []string{"printf", "old"}}}
	writeCase(t, root, "u", c)
	selected := selectedUnits(t, root)
	if got := capture.Run(root, selected); got.Exit != 0 {
		t.Fatalf("capture: %+v", got)
	}
	writeFile(t, filepath.Join(root, "input.txt"), "new")
	if err := os.Remove(evidence.Path(root, "u")); err != nil {
		t.Fatal(err)
	}
	if got := Run(root, selected, Options{Offline: true}); got.Exit != ExitBroken {
		t.Fatalf("changed input accepted without separate evidence: %+v", got)
	}
	if got := Run(root, selected, Options{Offline: true, RefreshEvidence: true}); got.Exit != ExitBroken {
		t.Fatalf("refresh accepted stale offline baseline: %+v", got)
	}
}

func TestOfflineCaptureFingerprintsStdinFile(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "parity.yaml"), "version: 1\nunits:\n  - id: u\n    cases: cases/u.jsonl\n")
	writeFile(t, filepath.Join(root, "frame.bin"), "old")
	c := casefile.Case{ID: "c", StdinFile: "frame.bin", Baseline: casefile.Side{Argv: []string{"cat"}}, Candidate: casefile.Side{Argv: []string{"cat"}}}
	writeCase(t, root, "u", c)
	selected := selectedUnits(t, root)
	if got := capture.Run(root, selected); got.Exit != 0 {
		t.Fatalf("capture: %+v", got)
	}
	writeFile(t, filepath.Join(root, "frame.bin"), "new")
	if got := Run(root, selected, Options{Offline: true}); got.Exit != ExitBroken {
		t.Fatalf("changed stdin file accepted: %+v", got)
	}
}

func TestReportDoesNotPersistErrorValues(t *testing.T) {
	root := t.TempDir()
	sum := Summary{Exit: ExitBroken, Units: []UnitResult{{Unit: manifest.Unit{ID: "u"}, Cases: []CaseResult{{Case: casefile.Case{ID: "c"}, Err: fmt.Errorf("private-canary")}}}}}
	if err := writeReport(root, sum); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"parity-report.md", "mismatches.jsonl"} {
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), "private-canary") {
			t.Fatalf("%s included the raw error", name)
		}
	}
}

func TestScopeAndPlannedUnitsDoNotBecomePassingCases(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "parity.yaml"), `version: 1
units:
  - id: ready
    cases: cases/ready.jsonl
  - id: pending
    scope: pending
    reason: deployment version unknown
  - id: excluded
    scope: excluded
    reason: outside current requirement
`)
	writeCase(t, root, "ready", casefile.Case{ID: "c", Baseline: casefile.Side{Argv: []string{"printf", "ok"}}, Candidate: casefile.Side{Argv: []string{"printf", "ok"}}})
	sum := Run(root, selectedUnits(t, root), Options{})
	if sum.Exit != ExitBroken || len(sum.Units) != 3 || sum.Units[0].Status() != "PASS" || sum.Units[1].Status() != "PENDING_SCOPE" || sum.Units[2].Status() != "EXCLUDED" {
		t.Fatalf("scope result = %+v", sum)
	}
	if got := Run(root, selectedUnits(t, root, "excluded"), Options{}); got.Exit != ExitBroken {
		t.Fatalf("gate with no executed units passed: %+v", got)
	}
}

func TestOfflineCaptureRejectsChangedSourceRevision(t *testing.T) {
	root := t.TempDir()
	manifestText := `version: 1
units:
  - id: u
    cases: cases/u.jsonl
    sources:
      - repository: legacy
        revision: %s
        paths: [src/decoder.java]
`
	writeFile(t, filepath.Join(root, "parity.yaml"), fmt.Sprintf(manifestText, "old-revision"))
	writeCase(t, root, "u", casefile.Case{ID: "c", Baseline: casefile.Side{Argv: []string{"printf", "ok"}}, Candidate: casefile.Side{Argv: []string{"printf", "ok"}}})
	if got := capture.Run(root, selectedUnits(t, root)); got.Exit != 0 {
		t.Fatalf("capture: %+v", got)
	}
	writeFile(t, filepath.Join(root, "parity.yaml"), fmt.Sprintf(manifestText, "new-revision"))
	if got := Run(root, selectedUnits(t, root), Options{Offline: true}); got.Exit != ExitBroken {
		t.Fatalf("changed source revision accepted: %+v", got)
	}
}

func TestGateCanRequireExplicitSourceProvenance(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "parity.yaml"), "version: 1\nunits:\n  - id: u\n    cases: cases/u.jsonl\n")
	writeCase(t, root, "u", casefile.Case{ID: "c", Baseline: casefile.Side{Argv: []string{"printf", "ok"}}, Candidate: casefile.Side{Argv: []string{"printf", "ok"}}})
	selected := selectedUnits(t, root)
	if got := Run(root, selected, Options{RequireProvenance: true}); got.Exit != ExitBroken {
		t.Fatalf("missing source provenance accepted: %+v", got)
	}
	selected[0].Sources = []manifest.Reference{{Repository: "legacy", Revision: "commit", Paths: []string{"src/decoder.java"}}}
	if got := Run(root, selected, Options{RequireProvenance: true}); got.Exit != ExitBroken {
		t.Fatalf("missing target provenance accepted: %+v", got)
	}
	selected[0].Targets = []manifest.Reference{{Repository: "rewrite", Revision: "commit", Paths: []string{"internal/decoder.go"}}}
	if got := Run(root, selected, Options{RequireProvenance: true}); got.Exit != ExitPass {
		t.Fatalf("declared source provenance rejected: %+v", got)
	}
}

func TestCandidateInputChangeDuringGateCannotPass(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "parity.yaml"), "version: 1\nunits:\n  - id: u\n    cases: cases/u.jsonl\n")
	writeFile(t, filepath.Join(root, "candidate.txt"), "old")
	writeFile(t, filepath.Join(root, "cases/u.jsonl"), `{"id":"c","candidate_inputs":["candidate.txt"],"baseline":{"argv":["printf","ok"]},"candidate":{"argv":["sh","-c","printf new > candidate.txt; printf ok"]}}`)
	got := Run(root, selectedUnits(t, root), Options{})
	changed, err := os.ReadFile(filepath.Join(root, "candidate.txt"))
	if err != nil || string(changed) != "new" {
		t.Fatalf("candidate did not run: %q %v", changed, err)
	}
	if got.Exit != ExitBroken {
		t.Fatalf("changed candidate input passed gate: %+v", got)
	}
}

func TestInputChangeDuringGateAndCaptureCannotPass(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "parity.yaml"), "version: 1\nunits:\n  - id: u\n    cases: cases/u.jsonl\n")
	writeFile(t, filepath.Join(root, "input.txt"), "old")
	c := casefile.Case{ID: "c", Inputs: []string{"input.txt"}, Baseline: casefile.Side{Argv: []string{"sh", "-c", "printf new > input.txt; printf ok"}}, Candidate: casefile.Side{Argv: []string{"printf", "ok"}}}
	writeCase(t, root, "u", c)
	selected := selectedUnits(t, root)
	if got := Run(root, selected, Options{}); got.Exit != ExitBroken {
		t.Fatalf("changed input passed gate: %+v", got)
	}
	writeFile(t, filepath.Join(root, "input.txt"), "old")
	if got := capture.Run(root, selected); got.Exit != ExitBroken {
		t.Fatalf("changed input passed capture: %+v", got)
	}
	if _, err := os.Stat(filepath.Join(root, ".parity/captured/u.json")); !os.IsNotExist(err) {
		t.Fatalf("capture was stored after input changed: %v", err)
	}
}

func TestOfflineCaptureRejectsRemovedCase(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "parity.yaml"), "version: 1\nunits:\n  - id: u\n    cases: cases/u.jsonl\n")
	line := `{"id":"%s","baseline":{"argv":["printf","ok"]},"candidate":{"argv":["printf","ok"]}}`
	path := filepath.Join(root, "cases/u.jsonl")
	writeFile(t, path, fmt.Sprintf(line, "one")+"\n"+fmt.Sprintf(line, "two")+"\n")
	selected := selectedUnits(t, root)
	if got := capture.Run(root, selected); got.Exit != 0 {
		t.Fatalf("capture: %+v", got)
	}
	writeFile(t, path, fmt.Sprintf(line, "one")+"\n")
	if got := Run(root, selected, Options{Offline: true}); got.Exit != ExitBroken {
		t.Fatalf("removed case accepted by offline gate: %+v", got)
	}
}

func TestFailedCaptureDoesNotOverwriteGoodCapture(t *testing.T) {
	c := casefile.Case{ID: "c", Baseline: casefile.Side{Argv: []string{"printf", "ok"}}, Candidate: casefile.Side{Argv: []string{"printf", "ok"}}}
	root, selected := captureFixture(t, c)
	path := filepath.Join(root, ".parity/captured/u.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	c.Baseline.Argv = []string{"nonexistent-paritygate-command"}
	writeCase(t, root, "u", c)
	if got := capture.Run(root, selected); got.Exit != ExitBroken {
		t.Fatalf("failed capture passed: %+v", got)
	}
	after, err := os.ReadFile(path)
	if err != nil || string(before) != string(after) {
		t.Fatalf("failed capture replaced previous evidence: %v", err)
	}
}

func TestCaptureFailureBlocksDependentCapture(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "parity.yaml"), "version: 1\nunits:\n  - id: a\n    cases: cases/a.jsonl\n  - id: b\n    deps: [a]\n    cases: cases/b.jsonl\n")
	writeCase(t, root, "a", casefile.Case{ID: "a", Baseline: casefile.Side{Argv: []string{"nonexistent-paritygate-command"}}, Candidate: casefile.Side{Argv: []string{"printf", "ok"}}})
	writeCase(t, root, "b", casefile.Case{ID: "b", Baseline: casefile.Side{Argv: []string{"sh", "-c", "touch ran-b"}}, Candidate: casefile.Side{Argv: []string{"printf", "ok"}}})
	got := capture.Run(root, selectedUnits(t, root, "b"))
	if got.Exit != ExitBroken || len(got.Units) != 2 || got.Units[1].State != "BLOCKED" {
		t.Fatalf("capture dependencies = %+v", got)
	}
	if _, err := os.Stat(filepath.Join(root, "ran-b")); !os.IsNotExist(err) {
		t.Fatalf("dependent baseline ran: %v", err)
	}
}
