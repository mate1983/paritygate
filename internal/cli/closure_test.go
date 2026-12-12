package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/mate1983/paritygate/internal/runtimecheck"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestFullGateRejectsUnrelatedHTTPRuntimeBeforeRequests(t *testing.T) {
	root := t.TempDir()
	write := func(name string, data []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	var caseRequests atomic.Int32
	probe := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("identity")) }))
	defer probe.Close()
	compared := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { caseRequests.Add(1); _, _ = w.Write([]byte("same")) }))
	defer compared.Close()
	sum := sha256.Sum256([]byte("identity"))
	contract, _ := json.Marshal(runtimecheck.Contract{Version: 1, Probes: []runtimecheck.Probe{
		{ID: "old", Role: "baseline", URL: probe.URL, BaseEnv: "PARITY_HTTP_PROBE", SHA256: hex.EncodeToString(sum[:])},
		{ID: "new", Role: "candidate", URL: probe.URL, BaseEnv: "PARITY_HTTP_PROBE", SHA256: hex.EncodeToString(sum[:])},
	}})
	write("runtime.json", contract)
	t.Setenv("PARITY_HTTP_PROBE", probe.URL)
	write("parity.yaml", []byte("version: 1\nunits:\n  - id: sample\n    cases: cases.jsonl\n"))
	write("cases.jsonl", []byte(fmt.Sprintf(`{"id":"one","compare":"http","baseline":{"http":{"url":%q}},"candidate":{"http":{"url":%q}}}`+"\n", compared.URL, compared.URL)))
	code, _, stderr := run("gate", "--root", root, "--full", "--runtime-contract", filepath.Join(root, "runtime.json"), "--test-evidence", filepath.Join(root, "tests"), "--run-evidence", filepath.Join(root, "run"))
	if code != 2 || !strings.Contains(stderr, "runtime contract") {
		t.Fatalf("unbound HTTP gate returned %d: %s", code, stderr)
	}
	if got := caseRequests.Load(); got != 0 {
		t.Fatalf("unbound service was called %d times", got)
	}
}

func TestFullGateBindsTestsRuntimeInputsAndReports(t *testing.T) {
	root := t.TempDir()
	write := func(name, contents string) {
		t.Helper()
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("parity.yaml", `version: 1
feature: {id: example-feature, required_states: [normal], required_tests: [one, two]}
units:
  - id: sample
    states: [normal]
    sources: [{repository: old, revision: oldhash, paths: [old.txt]}]
    targets: [{repository: new, revision: newhash, paths: [candidate.txt]}]
    cases: cases/sample.jsonl
`)
	write("old.txt", "old")
	write("candidate.txt", "candidate")
	write("test-helper.py", "test source v1")
	body := "service identity"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(body)) }))
	defer server.Close()
	write("cases/sample.jsonl", fmt.Sprintf(`{"id":"one","compare":"http","candidate_inputs":["candidate.txt"],"inputs":["old.txt"],"baseline":{"http":{"url":%q}},"candidate":{"http":{"url":%q}}}`, server.URL, server.URL)+"\n")
	digest := sha256.Sum256([]byte(body))
	data, _ := json.Marshal(runtimecheck.Contract{Version: 1, Probes: []runtimecheck.Probe{
		{ID: "baseline", Role: "baseline", URL: server.URL, SHA256: hex.EncodeToString(digest[:]), BaseEnv: "PARITY_TEST_URL"},
		{ID: "candidate", Role: "candidate", URL: server.URL, SHA256: hex.EncodeToString(digest[:]), BaseEnv: "PARITY_TEST_URL"},
	}})
	write("runtime.json", string(data))
	runtime := filepath.Join(root, "runtime.json")
	t.Setenv("PARITY_TEST_URL", server.URL)
	if code, _, stderr := run("gate", "--root", root, "--unit", "sample", "--offline", "--runtime-contract", runtime); code != 2 || !strings.Contains(stderr, "offline captures") {
		t.Fatalf("unbound offline baseline accepted by runtime contract: code=%d stderr=%s", code, stderr)
	}
	tests := filepath.Join(root, "tests-run")
	partial := filepath.Join(root, "partial-tests")
	out := filepath.Join(root, "gate-run")
	t.Setenv("PARITY_TEST_URL", "http://127.0.0.1:1")
	if code, _, _ := run("tests", "--root", root, "--config", "parity.yaml", "--runtime-contract", runtime, "--test-input", "test-helper.py", "--evidence-dir", filepath.Join(root, "bad-tests"), "--", "sh", "-c", `touch should-not-run; printf '<testsuite><testcase/></testsuite>' > "$1"`, "_", "{report}"); code != 2 {
		t.Fatal("tests accepted a mismatched runtime address")
	}
	if _, err := os.Stat(filepath.Join(root, "should-not-run")); !os.IsNotExist(err) {
		t.Fatal("test command ran despite wrong service")
	}
	t.Setenv("PARITY_TEST_URL", server.URL)
	code, _, errOut := run("tests", "--root", root, "--config", "parity.yaml", "--runtime-contract", runtime, "--test-input", "candidate.txt", "--test-input", "test-helper.py", "--evidence-dir", partial, "--", "sh", "-c", `printf '<testsuite><testcase name="one"/></testsuite>' > "$1"`, "_", "{report}")
	if code != 0 {
		t.Fatalf("partial tests: %d %s", code, errOut)
	}
	if code, _, _ := run("gate", "--root", root, "--full", "--feature", "example-feature", "--runtime-contract", runtime, "--test-evidence", partial, "--run-evidence", filepath.Join(root, "partial-gate")); code != 2 {
		t.Fatal("partial test report accepted for full feature")
	}
	code, _, errOut = run("tests", "--root", root, "--config", "parity.yaml", "--runtime-contract", runtime, "--test-input", "candidate.txt", "--test-input", "test-helper.py", "--evidence-dir", tests, "--", "sh", "-c", `printf '<testsuite><testcase name="one"/><testcase name="two"/></testsuite>' > "$1"`, "_", "{report}")
	if code != 0 {
		t.Fatalf("test command: %d %s", code, errOut)
	}
	if code, _, _ := run("verify-tests", "--root", root, "--dir", tests, "--runtime-contract", runtime); code != 0 {
		t.Fatal("valid test evidence rejected")
	}
	write("candidate.txt", "changed")
	if code, _, _ := run("verify-tests", "--root", root, "--dir", tests, "--runtime-contract", runtime); code != 2 {
		t.Fatal("stale test evidence accepted by preflight")
	}
	if code, _, _ := run("gate", "--root", root, "--full", "--runtime-contract", runtime, "--test-evidence", tests, "--run-evidence", out); code != 2 {
		t.Fatal("stale tests accepted")
	}
	write("candidate.txt", "candidate")
	if code, _, _ := run("gate", "--root", root, "--full", "--feature", "different", "--runtime-contract", runtime, "--test-evidence", tests, "--run-evidence", out); code != 2 {
		t.Fatal("wrong feature accepted")
	}
	if code, _, _ := run("gate", "--root", root, "--feature", "example-feature"); code != 2 {
		t.Fatal("feature without full gate accepted")
	}
	code, _, errOut = run("gate", "--root", root, "--full", "--feature", "example-feature", "--runtime-contract", runtime, "--test-evidence", tests, "--run-evidence", out)
	if code != 0 {
		t.Fatalf("full gate: %d %s", code, errOut)
	}
	verify := func() int {
		code, _, _ := run("verify-run", "--root", root, "--dir", out, "--runtime-contract", runtime)
		return code
	}
	if verify() != 0 {
		t.Fatal("valid evidence rejected")
	}
	t.Setenv("PARITY_TEST_URL", "http://127.0.0.1:1")
	if verify() != 2 {
		t.Fatal("wrong test service environment accepted")
	}
	t.Setenv("PARITY_TEST_URL", server.URL)
	write("test-helper.py", "test source v2")
	if verify() != 2 {
		t.Fatal("changed test source accepted")
	}
	write("test-helper.py", "test source v1")
	write("candidate.txt", "new candidate")
	if verify() != 2 {
		t.Fatal("changed candidate accepted")
	}
	write("candidate.txt", "candidate")
	body = "different service"
	if verify() != 2 {
		t.Fatal("changed runtime accepted")
	}
	body = "service identity"
	report := filepath.Join(out, "parity-report.md")
	f, err := os.OpenFile(report, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("modified")
	f.Close()
	if verify() != 2 {
		t.Fatal("changed report accepted")
	}
}
