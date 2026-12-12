package runtimecheck

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mate1983/paritygate/internal/casefile"
	"github.com/mate1983/paritygate/internal/manifest"
)

func TestHTTPContractBindsBothComparisonOrigins(t *testing.T) {
	root := t.TempDir()
	contractPath := filepath.Join(root, "runtime.json")
	casePath := filepath.Join(root, "cases.jsonl")
	units := []manifest.Unit{{ID: "case", Cases: "cases.jsonl"}}
	probes := []map[string]string{
		{"id": "old", "role": "baseline", "url": "http://127.0.0.1:10001/identity", "base_env": "PARITY_OLD", "sha256": strings.Repeat("a", 64)},
		{"id": "new", "role": "candidate", "url": "http://127.0.0.1:10002/identity", "base_env": "PARITY_NEW", "sha256": strings.Repeat("b", 64)},
	}
	writeContract := func(probes []map[string]string) *Checker {
		t.Helper()
		data, err := json.Marshal(map[string]any{"version": 1, "probes": probes})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(contractPath, data, 0600); err != nil {
			t.Fatal(err)
		}
		checker, err := Load(contractPath)
		if err != nil {
			t.Fatalf("load HTTP contract: %v", err)
		}
		return checker
	}
	writeCase := func(item casefile.Case) {
		t.Helper()
		data, err := json.Marshal(item)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(casePath, append(data, '\n'), 0600); err != nil {
			t.Fatal(err)
		}
	}
	item := casefile.Case{ID: "one", Compare: "http", Baseline: casefile.Side{HTTP: &casefile.HTTPRequest{URL: "http://127.0.0.1:10001/old"}}, Candidate: casefile.Side{HTTP: &casefile.HTTPRequest{URL: "http://127.0.0.1:10002/new"}}}
	writeCase(item)
	checker := writeContract(probes)
	if !checker.HasBinding() || checker.ValidateUnits(root, units) != nil {
		t.Fatal("explicitly bound HTTP sides rejected")
	}
	item.Baseline.HTTP.URL = "http://127.0.0.1:10003/unrelated"
	writeCase(item)
	if checker.ValidateUnits(root, units) == nil {
		t.Fatal("unrelated baseline origin accepted")
	}
	item.Baseline.HTTP.URL = "http://127.0.0.1:10002/swapped"
	item.Candidate.HTTP.URL = "http://127.0.0.1:10001/swapped"
	writeCase(item)
	if checker.ValidateUnits(root, units) == nil {
		t.Fatal("role-swapped origins accepted")
	}
	writeCase(casefile.Case{ID: "one", Baseline: casefile.Side{Argv: []string{"/bin/echo"}}, Candidate: casefile.Side{Argv: []string{"/bin/echo"}}})
	if checker.ValidateUnits(root, units) == nil {
		t.Fatal("HTTP probes accepted for process commands")
	}
	writeCase(casefile.Case{ID: "one", Compare: "http", Baseline: casefile.Side{HTTP: &casefile.HTTPRequest{URL: "http://127.0.0.1:10001/a"}}, Candidate: casefile.Side{HTTP: &casefile.HTTPRequest{URL: "http://127.0.0.1:10002/b"}}})
	checker = writeContract(probes[:1])
	if checker.HasBinding() || checker.ValidateUnits(root, units) == nil {
		t.Fatal("missing candidate probe accepted")
	}
}
