//go:build aix || darwin || dragonfly || freebsd || linux || netbsd || openbsd || solaris

package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/mate1983/paritygate/internal/manifest"
	"github.com/mate1983/paritygate/internal/runbundle"
	"github.com/mate1983/paritygate/internal/runtimecheck"
)

// Hold the original case file open while atomically replacing its path. This
// forces the validation and later snapshot/execution to see different files.
func runWithSwappedFile(t *testing.T, root, name, oldCase, newCase string, args ...string) (int, string, string) {
	t.Helper()
	casePath := filepath.Join(root, name)
	replacement := filepath.Join(root, name+".replacement")
	if err := syscall.Mkfifo(casePath, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(replacement, []byte(newCase+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	type result struct {
		code        int
		out, stderr string
	}
	done := make(chan result, 1)
	go func() { code, out, stderr := run(args...); done <- result{code, out, stderr} }()
	deadline := time.Now().Add(10 * time.Second)
	var fd int
	for {
		var err error
		fd, err = syscall.Open(casePath, syscall.O_WRONLY|syscall.O_NONBLOCK, 0)
		if err == nil {
			break
		}
		if !errors.Is(err, syscall.ENXIO) {
			t.Fatal(err)
		}
		select {
		case got := <-done:
			t.Fatalf("command ended before opening the file: %d %s %s", got.code, got.out, got.stderr)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("case validation never opened the FIFO")
		}
		time.Sleep(time.Millisecond)
	}
	if _, err := syscall.Write(fd, []byte(oldCase+"\n")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacement, casePath); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Close(fd); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-done:
		return got.code, got.out, got.stderr
	case <-time.After(15 * time.Second):
		t.Fatal("gate did not finish after swapping the case file")
	}
	return 2, "", ""
}

func TestRuntimeBindingRejectsCasesSwappedAfterValidation(t *testing.T) {
	for _, operation := range []string{"tests", "gate", "gate-no-evidence", "full-gate"} {
		t.Run(operation, func(t *testing.T) {
			root := t.TempDir()
			var unboundCalls atomic.Int32
			bound := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("identity")) }))
			defer bound.Close()
			unbound := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { unboundCalls.Add(1); _, _ = w.Write([]byte("same")) }))
			defer unbound.Close()
			write := func(name, body string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0600); err != nil {
					t.Fatal(err)
				}
			}
			write("parity.yaml", "version: 1\nunits:\n  - id: sample\n    sources: [{repository: old, revision: oldrev, paths: [old.txt]}]\n    targets: [{repository: new, revision: newrev, paths: [new.txt]}]\n    cases: cases.jsonl\n")
			write("old.txt", "old")
			write("new.txt", "new")
			sum := sha256.Sum256([]byte("identity"))
			contract, _ := json.Marshal(runtimecheck.Contract{Version: 1, Probes: []runtimecheck.Probe{
				{ID: "baseline", Role: "baseline", URL: bound.URL, BaseEnv: "PARITY_RACE_URL", SHA256: hex.EncodeToString(sum[:])},
				{ID: "candidate", Role: "candidate", URL: bound.URL, BaseEnv: "PARITY_RACE_URL", SHA256: hex.EncodeToString(sum[:])},
			}})
			write("runtime.json", string(contract))
			t.Setenv("PARITY_RACE_URL", bound.URL)
			caseAt := func(url string) string {
				return fmt.Sprintf(`{"id":"one","compare":"http","inputs":["old.txt"],"candidate_inputs":["new.txt"],"baseline":{"http":{"url":%q}},"candidate":{"http":{"url":%q}}}`, url, url)
			}
			common := []string{"--root", root, "--config", "parity.yaml", "--runtime-contract", filepath.Join(root, "runtime.json")}
			var args []string
			marker := filepath.Join(root, "test-command-ran")
			if operation == "full-gate" {
				// Create an adversarial historical test bundle for the replacement
				// case, modeling evidence the old race could have produced. The
				// shell assertion really runs; only its snapshot is manipulated.
				write("cases.jsonl", caseAt(unbound.URL)+"\n")
				testDir := filepath.Join(root, "historical-tests")
				code, out, stderr := run("tests", "--root", root, "--runtime-contract", filepath.Join(root, "runtime.json"), "--test-input", "old.txt", "--evidence-dir", testDir, "--", "/bin/sh", "-c", `[ "$2" = expected ] || exit 1; printf '%s' '<testsuite tests="1"><testcase name="assertion"/></testsuite>' > "$1"`, "_", "{report}", "expected")
				if code != 0 {
					t.Fatalf("fixture assertion failed: %d %s %s", code, out, stderr)
				}
				checker, err := runtimecheck.Load(filepath.Join(root, "runtime.json"))
				if err != nil {
					t.Fatal(err)
				}
				m, _, err := manifest.Load(root, "parity.yaml")
				if err != nil {
					t.Fatal(err)
				}
				units, err := m.Select(nil)
				if err != nil {
					t.Fatal(err)
				}
				engine, err := os.Executable()
				if err != nil {
					t.Fatal(err)
				}
				snapshot, err := runbundle.Take(root, "parity.yaml", engine, checker.Digest(), units)
				if err != nil {
					t.Fatal(err)
				}
				resultPath := filepath.Join(testDir, "result.json")
				data, err := os.ReadFile(resultPath)
				if err != nil {
					t.Fatal(err)
				}
				var evidence testEvidence
				if err := json.Unmarshal(data, &evidence); err != nil {
					t.Fatal(err)
				}
				evidence.Before, evidence.After = &snapshot, &snapshot
				data, err = json.Marshal(evidence)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(resultPath, data, 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(filepath.Join(root, "cases.jsonl")); err != nil {
					t.Fatal(err)
				}
			}
			if operation == "tests" {
				args = append([]string{"tests"}, common...)
				args = append(args, "--test-input", "old.txt", "--evidence-dir", filepath.Join(root, "test-evidence"), "--", "/bin/sh", "-c", `touch "$2"; : > "$1"`, "_", "{report}", marker)
			} else if operation == "full-gate" {
				args = append([]string{"gate"}, common...)
				args = append(args, "--full", "--test-evidence", filepath.Join(root, "historical-tests"), "--run-evidence", filepath.Join(root, "run"), "--no-evidence-write")
			} else {
				args = append([]string{"gate"}, common...)
				args = append(args, "--unit", "sample", "--no-evidence-write")
				if operation == "gate" {
					args = append(args, "--run-evidence", filepath.Join(root, "run"))
				}
			}
			code, out, stderr := runWithSwappedFile(t, root, "cases.jsonl", caseAt(bound.URL), caseAt(unbound.URL), args...)
			if code != 2 {
				t.Fatalf("swapped runtime case returned %d: %s %s", code, out, stderr)
			}
			want := "cannot snapshot declared inputs"
			if operation == "tests" {
				want = "cannot snapshot test inputs"
			}
			if operation == "gate-no-evidence" {
				want = "case definitions changed after runtime validation"
			}
			if !strings.Contains(out+stderr, want) {
				t.Fatalf("case swap failed for an unrelated reason: %s %s", out, stderr)
			}
			if unboundCalls.Load() != 0 {
				t.Fatal("unbound runtime was contacted")
			}
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				t.Fatal("external tests ran after the case swap")
			}
		})
	}
}

func TestManifestSnapshotRejectsReplacementBeforeTesting(t *testing.T) {
	root := t.TempDir()
	bound := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("identity")) }))
	defer bound.Close()
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	sum := sha256.Sum256([]byte("identity"))
	contract, _ := json.Marshal(runtimecheck.Contract{Version: 1, Probes: []runtimecheck.Probe{
		{ID: "old", Role: "baseline", URL: bound.URL, BaseEnv: "PARITY_MANIFEST_RACE", SHA256: hex.EncodeToString(sum[:])},
		{ID: "new", Role: "candidate", URL: bound.URL, BaseEnv: "PARITY_MANIFEST_RACE", SHA256: hex.EncodeToString(sum[:])},
	}})
	write("runtime.json", string(contract))
	t.Setenv("PARITY_MANIFEST_RACE", bound.URL)
	write("cases.jsonl", fmt.Sprintf(`{"id":"one","compare":"http","baseline":{"http":{"url":%q}},"candidate":{"http":{"url":%q}}}`+"\n", bound.URL, bound.URL))
	oldManifest := "version: 1\nunits:\n  - id: sample\n    cases: cases.jsonl\n"
	newManifest := oldManifest + "  - id: omitted\n    scope: pending\n    reason: pending verification\n"
	marker := filepath.Join(root, "test-command-ran")
	args := []string{"tests", "--root", root, "--config", "parity.yaml", "--runtime-contract", filepath.Join(root, "runtime.json"), "--test-input", "cases.jsonl", "--evidence-dir", filepath.Join(root, "tests"), "--", "/bin/sh", "-c", `touch "$2"; : > "$1"`, "_", "{report}", marker}
	code, out, stderr := runWithSwappedFile(t, root, "parity.yaml", oldManifest, newManifest, args...)
	if code != 2 {
		t.Fatalf("swapped manifest returned %d: %s %s", code, out, stderr)
	}
	if !strings.Contains(stderr, "cannot snapshot test inputs") {
		t.Fatalf("manifest swap failed for an unrelated reason: %s", stderr)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("external tests ran for a different manifest")
	}
}
