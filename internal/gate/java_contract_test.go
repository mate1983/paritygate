package gate

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/mate1983/paritygate/internal/capture"
	"github.com/mate1983/paritygate/internal/casefile"
	"github.com/mate1983/paritygate/internal/runtimecheck"
)

func TestJavaOracleContractRejectsInvalidAdaptersAndKeepsDifferences(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "parity.yaml"), "version: 1\nunits:\n  - id: java\n    cases: cases/java.jsonl\n")
	valid := `{"outcome":"return","value":{"type":"int","value":"1"},"arguments":[],"receiverState":"NONE","stdout":"","stderr":""}`
	different := `{"outcome":"return","value":{"type":"int","value":"2"},"arguments":[],"receiverState":"NONE","stdout":"","stderr":""}`
	write := func(old, candidate string) {
		t.Helper()
		c := map[string]any{
			"id": "c", "compare": "json", "adapter_contract": "java-oracle-v1", "require_exit_zero": true,
			"baseline":  map[string]any{"argv": []string{"printf", "%s", old}},
			"candidate": map[string]any{"argv": []string{"printf", "%s", candidate}},
		}
		b, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(root, "cases", "java.jsonl"), string(b)+"\n")
	}
	write(valid, valid)
	units := selectedUnits(t, root)
	if got := Run(root, units, Options{NoEvidenceWrite: true}); got.Exit != ExitPass {
		t.Fatalf("valid adapter: %+v", got)
	}
	write(valid, different)
	if got := Run(root, units, Options{NoEvidenceWrite: true}); got.Exit != ExitMismatch {
		t.Fatalf("real difference hidden: %+v", got)
	}
	write(valid, `{}`)
	if got := Run(root, units, Options{NoEvidenceWrite: true}); got.Exit != ExitBroken || got.Units[0].Status() != "ERROR" {
		t.Fatalf("invalid candidate not an error: %+v", got)
	}
	write(`{}`, valid)
	if got := capture.Run(root, units); got.Exit != ExitBroken {
		t.Fatalf("invalid baseline capture accepted: %+v", got)
	}
	if got := Run(root, units, Options{NoEvidenceWrite: true}); got.Exit != ExitBroken || got.Units[0].Status() != "ERROR" {
		t.Fatalf("invalid baseline not an error: %+v", got)
	}
}

func TestChangingJavaAdapterContractInvalidatesCapture(t *testing.T) {
	valid := `{"outcome":"return","value":{"type":"int","value":"1"},"arguments":[],"receiverState":"NONE","stdout":"","stderr":""}`
	c := casefile.Case{ID: "c", Compare: "json", RequireExitZero: true, Baseline: casefile.Side{Argv: []string{"printf", "%s", valid}}, Candidate: casefile.Side{Argv: []string{"printf", "%s", valid}}}
	root, units := captureFixture(t, c)
	c.AdapterContract = "java-oracle-v1"
	writeCase(t, root, "u", c)
	if got := Run(root, units, Options{Offline: true}); got.Exit != ExitBroken {
		t.Fatalf("old capture accepted after contract change: %+v", got)
	}
}

func TestProcessBindingRecheckedAtExecution(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "parity.yaml"), "version: 1\nunits:\n  - id: u\n    cases: cases/u.jsonl\n")
	writeCase(t, root, "u", casefile.Case{ID: "c", Baseline: casefile.Side{Argv: []string{"sh", "-c", "touch should-not-run"}}, Candidate: casefile.Side{Argv: []string{"printf", "ok"}}})
	units := selectedUnits(t, root)
	got := Run(root, units, Options{
		NoEvidenceWrite: true,
		ProcessBindings: []runtimecheck.Binding{{Role: "baseline", Argv: []string{"printf", "ok"}}, {Role: "candidate", Argv: []string{"printf", "ok"}}},
	})
	if got.Exit != ExitBroken {
		t.Fatalf("changed process command accepted: %+v", got)
	}
	if _, err := os.Stat(filepath.Join(root, "should-not-run")); !os.IsNotExist(err) {
		t.Fatal("unbound command ran")
	}
}
