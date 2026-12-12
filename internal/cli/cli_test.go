package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func run(args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	code := Run(args, &out, &errb)
	return code, out.String(), errb.String()
}

func TestInitThenGate(t *testing.T) {
	dir := t.TempDir()
	if code, _, errOut := run("init", "--root", dir); code != 0 {
		t.Fatalf("init = %d: %s", code, errOut)
	}
	if _, err := os.Stat(filepath.Join(dir, "parity.yaml")); err != nil {
		t.Fatal(err)
	}
	ignore, err := os.ReadFile(filepath.Join(dir, ".gitignore"))
	if err != nil || !bytes.Contains(ignore, []byte("/.parity/")) {
		t.Fatalf("local evidence not ignored: %q %v", ignore, err)
	}
	if code, _, _ := run("init", "--root", dir); code != 2 {
		t.Fatalf("second init = %d, want 2", code)
	}
	code, out, _ := run("gate", "--root", dir)
	if code != 2 {
		t.Fatalf("gate on empty manifest = %d, want 2: %s", code, out)
	}
}

func TestInitPreservesExistingIgnoreRules(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".gitignore")
	if err := os.WriteFile(path, []byte("existing-without-newline"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := run("init", "--root", dir); code != 0 {
		t.Fatalf("init = %d: %s", code, errOut)
	}
	if code, _, errOut := run("init", "--root", dir, "--force"); code != 0 {
		t.Fatalf("force init = %d: %s", code, errOut)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "existing-without-newline\n/.parity/\n" {
		t.Fatalf("ignore rules = %q: %v", data, err)
	}
}

func TestInitOverridesAReincludedEvidenceDirectory(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".gitignore")
	if err := os.WriteFile(path, []byte("/.parity/\n!/.parity/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := run("init", "--root", dir); code != 0 {
		t.Fatalf("init = %d: %s", code, errOut)
	}
	data, err := os.ReadFile(path)
	if err != nil || !bytes.HasSuffix(data, []byte("!/.parity/\n/.parity/\n")) {
		t.Fatalf("evidence ignore rule not final: %q %v", data, err)
	}
}

func TestVersionAndUnknown(t *testing.T) {
	if code, out, _ := run("version"); code != 0 || out == "" {
		t.Fatalf("version = %d %q", code, out)
	}
	if code, _, _ := run("nope"); code != 2 {
		t.Fatalf("unknown command = %d, want 2", code)
	}
}

func TestDoctorOnExample(t *testing.T) {
	root := filepath.Join("..", "..", "examples", "exec-demo")
	if code, out, errOut := run("doctor", "--root", root); code != 0 {
		t.Fatalf("doctor = %d\nout: %s\nerr: %s", code, out, errOut)
	}
}

func TestUnitsOrder(t *testing.T) {
	root := filepath.Join("..", "..", "examples", "exec-demo")
	code, out, errOut := run("units", "--root", root)
	if code != 0 {
		t.Fatalf("units = %d: %s", code, errOut)
	}
	if first := out; len(first) == 0 || first[:2] != "1." {
		t.Fatalf("units output = %q", out)
	}
}

func TestCaptureThenOfflineGate(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, body string) {
		t.Helper()
		path := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("parity.yaml", `version: 1
units:
  - id: one
    cases: cases/one.jsonl
`)
	write("cases/one.jsonl",
		`{"id":"c","baseline":{"argv":["sh","-c","printf ok"]},"candidate":{"argv":["sh","-c","printf ok"]}}`)

	if code, _, _ := run("gate", "--root", dir, "--offline"); code != 2 {
		t.Fatalf("offline before capture = %d, want 2", code)
	}
	if code, out, errOut := run("capture", "--root", dir); code != 0 {
		t.Fatalf("capture = %d\nout: %s\nerr: %s", code, out, errOut)
	}
	code, out, errOut := run("gate", "--root", dir, "--offline")
	if code != 0 {
		t.Fatalf("offline gate = %d\nout: %s\nerr: %s", code, out, errOut)
	}
}

func TestLedgerAndSelectedReportKeepUnrunUnitsVisible(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, body string) {
		t.Helper()
		path := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("parity.yaml", `version: 1
units:
  - id: ready
    component: gateway
    sources:
      - repository: legacy
        revision: abc123
        paths: [src/decoder.java]
    targets:
      - repository: rewrite
        paths: [internal/decoder.go]
    cases: cases/ready.jsonl
  - id: unrun
  - id: planned
    scope: pending
    reason: source version unknown
  - id: excluded
    scope: excluded
    reason: outside current scope
`)
	write("cases/ready.jsonl", `{"id":"c","baseline":{"argv":["printf","ok"]},"candidate":{"argv":["printf","ok"]}}`)
	code, out, errOut := run("ledger", "--root", dir, "--json")
	if code != 0 {
		t.Fatalf("ledger = %d: %s", code, errOut)
	}
	var entries []struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal([]byte(out), &entries); err != nil || len(entries) != 4 || entries[0].Status != "NOT_RUN" || entries[1].Status != "NOT_RUN" || entries[2].Status != "PENDING_SCOPE" || entries[3].Status != "EXCLUDED" {
		t.Fatalf("ledger output = %q, error %v", out, err)
	}
	if code, out, errOut = run("gate", "--root", dir, "--unit", "ready", "--report"); code != 0 {
		t.Fatalf("selected gate = %d: %s %s", code, out, errOut)
	}
	report, err := os.ReadFile(filepath.Join(dir, "parity-report.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"ready", "PASS", "unrun", "NOT_RUN", "planned", "PENDING_SCOPE", "excluded", "EXCLUDED", "legacy", "abc123", "internal/decoder.go"} {
		if !bytes.Contains(report, []byte(want)) {
			t.Fatalf("report missing %q: %s", want, report)
		}
	}
}
