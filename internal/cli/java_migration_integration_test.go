package cli

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mate1983/paritygate/internal/casefile"
	"github.com/mate1983/paritygate/internal/runtimecheck"
)

func hashFixture(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func TestJavaToGoStrictProcessGateAndStaleEvidence(t *testing.T) {
	requireJDK(t)
	root := t.TempDir()
	repo, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	java, err := exec.LookPath("java")
	if err != nil {
		t.Fatal(err)
	}
	java, err = filepath.EvalSymlinks(java)
	if err != nil {
		t.Fatal(err)
	}
	javac, err := exec.LookPath("javac")
	if err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(repo, "examples", "java-demo", "LegacyProbe.java")
	oracle := filepath.Join(repo, "adapters", "java", "ParityOracle.java")
	goSource := filepath.Join(repo, "examples", "java-demo", "candidate", "main.go")
	classes := filepath.Join(root, "classes")
	if err := os.Mkdir(classes, 0700); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(javac, "-encoding", "UTF-8", "-d", classes, oracle, legacy).CombinedOutput(); err != nil {
		t.Fatalf("compile Java baseline: %v: %s", err, out)
	}
	candidate := filepath.Join(root, "candidate")
	if out, err := exec.Command("go", "build", "-o", candidate, goSource).CombinedOutput(); err != nil {
		t.Fatalf("build Go candidate: %v: %s", err, out)
	}
	javaArgs := []string{java, "-cp", classes, "ParityOracle", "LegacyProbe", "add", "static", "int", "int"}
	javaSubtract := []string{java, "-cp", classes, "ParityOracle", "LegacyProbe", "subtract", "static", "int", "int"}
	classFiles := []string{filepath.Join(classes, "ParityOracle.class"), filepath.Join(classes, "ParityOracle$BoundedOutput.class"), filepath.Join(classes, "LegacyProbe.class")}
	kind, treeHash, err := runtimecheck.DigestPath(classes)
	if err != nil {
		t.Fatal(err)
	}
	artifacts := []runtimecheck.Artifact{{Path: classes, Kind: kind, SHA256: treeHash}}
	contract := runtimecheck.Contract{Version: 2, Processes: []runtimecheck.Process{
		{Role: "baseline", Argv: javaArgs, SHA256: hashFixture(t, java), Artifacts: artifacts},
		{Role: "candidate", Argv: []string{candidate, "add"}, SHA256: hashFixture(t, candidate), Artifacts: []runtimecheck.Artifact{{Path: candidate, SHA256: hashFixture(t, candidate)}}},
		{Role: "baseline", Argv: javaSubtract, SHA256: hashFixture(t, java), Artifacts: artifacts},
		{Role: "candidate", Argv: []string{candidate, "subtract"}, SHA256: hashFixture(t, candidate), Artifacts: []runtimecheck.Artifact{{Path: candidate, SHA256: hashFixture(t, candidate)}}},
	}}
	contractPath := filepath.Join(root, "runtime.json")
	writeContract := func() {
		t.Helper()
		b, err := json.Marshal(contract)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(contractPath, b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	writeContract()
	casesPath := filepath.Join(root, "cases.jsonl")
	inputs := append([]string{legacy, oracle}, classFiles...)
	encode := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) + "\n" }
	cases := []casefile.Case{
		{ID: "ordinary", Compare: "json", AdapterContract: "java-oracle-v1", RequireExitZero: true, Stdin: encode("2") + encode("5"), Inputs: inputs, CandidateInputs: []string{goSource, candidate}, Baseline: casefile.Side{Argv: javaArgs}, Candidate: casefile.Side{Argv: []string{candidate, "add"}}},
		{ID: "overflow", Compare: "json", AdapterContract: "java-oracle-v1", RequireExitZero: true, Stdin: encode("2147483647") + encode("1"), Inputs: inputs, CandidateInputs: []string{goSource, candidate}, Baseline: casefile.Side{Argv: javaArgs}, Candidate: casefile.Side{Argv: []string{candidate, "add"}}},
		{ID: "subtract", Compare: "json", AdapterContract: "java-oracle-v1", RequireExitZero: true, Stdin: encode("2") + encode("5"), Inputs: inputs, CandidateInputs: []string{goSource, candidate}, Baseline: casefile.Side{Argv: javaSubtract}, Candidate: casefile.Side{Argv: []string{candidate, "subtract"}}},
	}
	writeCases := func() {
		t.Helper()
		var lines strings.Builder
		for _, c := range cases {
			b, err := json.Marshal(c)
			if err != nil {
				t.Fatal(err)
			}
			lines.Write(b)
			lines.WriteByte('\n')
		}
		if err := os.WriteFile(casesPath, []byte(lines.String()), 0600); err != nil {
			t.Fatal(err)
		}
	}
	writeCases()
	manifest := `version: 1
units:
  - id: add
    sources: [{repository: old, revision: fixture, paths: [LegacyProbe.java]}]
    targets: [{repository: new, revision: fixture, paths: [main.go]}]
    cases: cases.jsonl
  - id: group
    kind: aggregate
    deps: [add]
    sources: [{repository: old, revision: fixture, paths: [LegacyProbe.java]}]
    targets: [{repository: new, revision: fixture, paths: [main.go]}]
`
	if err := os.WriteFile(filepath.Join(root, "parity.yaml"), []byte(manifest), 0600); err != nil {
		t.Fatal(err)
	}
	if code, out, stderr := run("ledger", "--root", root); code != 0 || !strings.Contains(out, "| aggregate |") || !strings.Contains(out, "NOT_RUN") {
		t.Fatalf("static ledger did not identify unrun aggregate (%d): %s %s", code, out, stderr)
	}
	testScript := filepath.Join(root, "executed-test.sh")
	script := `set -eu
old=$(printf 'Mg==\nNQ==\n' | "$1" -cp "$2" ParityOracle LegacyProbe add static int int)
new=$(printf 'Mg==\nNQ==\n' | "$3" add)
[ "$old" = "$new" ]
printf '%s' '<testsuite tests="1" failures="0" errors="0" skipped="0"><testcase name="java.go.add"/></testsuite>' > "$4"
`
	if err := os.WriteFile(testScript, []byte(script), 0600); err != nil {
		t.Fatal(err)
	}
	testEvidence := filepath.Join(root, "test-evidence")
	code, output, stderr := run("tests", "--root", root, "--config", "parity.yaml", "--runtime-contract", contractPath, "--test-input", "executed-test.sh", "--evidence-dir", testEvidence, "--", "/bin/sh", testScript, java, classes, candidate, "{report}")
	if code != 0 {
		t.Fatalf("actual Java/Go test evidence failed (%d): %s %s", code, output, stderr)
	}
	runEvidence := filepath.Join(root, "run-evidence")
	code, output, stderr = run("gate", "--root", root, "--full", "--runtime-contract", contractPath, "--test-evidence", testEvidence, "--run-evidence", runEvidence)
	if code != 0 || !strings.Contains(output, "AGGREGATE_PASS") || !strings.Contains(output, "3/3 cases matched") {
		t.Fatalf("full Java/Go gate failed (%d): %s %s", code, output, stderr)
	}
	if code, _, stderr = run("verify-run", "--dir", runEvidence, "--root", root, "--runtime-contract", contractPath); code != 0 {
		t.Fatalf("fresh evidence rejected (%d): %s", code, stderr)
	}
	if code, _, _ = run("gate", "--root", root, "--unit", "add", "--offline", "--runtime-contract", contractPath); code != 2 {
		t.Fatal("process contract accepted an unbound offline capture")
	}
	legacyClass := classFiles[2]
	original, err := os.ReadFile(legacyClass)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacyClass, append(original, 0), 0600); err != nil {
		t.Fatal(err)
	}
	if code, _, _ = run("verify-run", "--dir", runEvidence, "--root", root, "--runtime-contract", contractPath); code != 2 {
		t.Fatal("stale Java class was accepted")
	}
	if err := os.WriteFile(legacyClass, original, 0600); err != nil {
		t.Fatal(err)
	}
	cases[0].Candidate.Argv = []string{candidate, "unbound-argument"}
	writeCases()
	if code, _, _ = run("gate", "--root", root, "--unit", "add", "--runtime-contract", contractPath, "--no-evidence-write"); code != 2 {
		t.Fatal("unbound candidate command was accepted")
	}
	// A real but deliberately wrong Go implementation must be DIFF, and an
	// aggregate depending on it must remain blocked.
	source, err := os.ReadFile(goSource)
	if err != nil {
		t.Fatal(err)
	}
	badSource := strings.Replace(string(source), "result := numbers[0] + numbers[1]", "result := numbers[0] + numbers[1] + 1", 1)
	if badSource == string(source) {
		t.Fatal("could not create the negative fixture")
	}
	badPath, badBinary := filepath.Join(root, "bad.go"), filepath.Join(root, "bad-candidate")
	if err := os.WriteFile(badPath, []byte(badSource), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("go", "build", "-o", badBinary, badPath).CombinedOutput(); err != nil {
		t.Fatalf("build negative candidate: %v: %s", err, out)
	}
	contract.Processes[1].Argv = []string{badBinary, "add"}
	contract.Processes[1].SHA256 = hashFixture(t, badBinary)
	contract.Processes[1].Artifacts = []runtimecheck.Artifact{{Path: badBinary, SHA256: hashFixture(t, badBinary)}}
	writeContract()
	for i := range cases {
		if cases[i].ID == "subtract" {
			continue
		}
		cases[i].Candidate.Argv = []string{badBinary, "add"}
		cases[i].CandidateInputs = []string{badPath, badBinary}
	}
	writeCases()
	code, output, stderr = run("gate", "--root", root, "--unit", "add", "--runtime-contract", contractPath, "--no-evidence-write")
	if code != 1 || !strings.Contains(output, "DIFF") {
		t.Fatalf("wrong Go implementation not reported as DIFF (%d): %s %s", code, output, stderr)
	}
	code, output, stderr = run("gate", "--root", root, "--unit", "group", "--runtime-contract", contractPath, "--no-evidence-write")
	if code != 2 || !strings.Contains(output, "BLOCKED") {
		t.Fatalf("aggregate hid a Java/Go mismatch (%d): %s %s", code, output, stderr)
	}
}
