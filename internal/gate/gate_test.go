package gate

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/mate1983/paritygate/internal/capture"
	"github.com/mate1983/paritygate/internal/manifest"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func newProject(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "parity.yaml"), `version: 1
units:
  - id: pass
    cases: cases/pass.jsonl
  - id: diff
    deps: [pass]
    cases: cases/diff.jsonl
  - id: broken
    cases: cases/broken.jsonl
`)
	writeFile(t, filepath.Join(dir, "cases/pass.jsonl"),
		`{"id":"ok","baseline":{"argv":["sh","-c","printf ok"]},"candidate":{"argv":["sh","-c","printf ok"]}}`)
	writeFile(t, filepath.Join(dir, "cases/diff.jsonl"),
		`{"id":"no","baseline":{"argv":["sh","-c","printf ok"]},"candidate":{"argv":["sh","-c","printf no"]}}`)
	writeFile(t, filepath.Join(dir, "cases/broken.jsonl"),
		`{"id":"missing","baseline":{"argv":["/nonexistent/paritygate"]},"candidate":{"argv":["/nonexistent/paritygate"]}}`)
	return dir
}

func copyExample(t *testing.T, name string) string {
	t.Helper()
	src := filepath.Join("..", "..", "examples", name)
	dst := t.TempDir()
	err := filepath.WalkDir(src, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() && entry.Name() == ".parity" {
			return filepath.SkipDir
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if entry.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, info.Mode().Perm())
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

func TestExitCodes(t *testing.T) {
	dir := newProject(t)
	m, _, err := manifest.Load(dir, "parity.yaml")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		units []string
		want  int
	}{
		{[]string{"pass"}, ExitPass},
		{[]string{"pass", "diff"}, ExitMismatch},
		{[]string{"broken"}, ExitBroken},
		{nil, ExitBroken},
	}
	for _, tc := range tests {
		selected, err := m.Select(tc.units)
		if err != nil {
			t.Fatal(err)
		}
		if got := Run(dir, selected, Options{}).Exit; got != tc.want {
			t.Fatalf("units %v: exit = %d, want %d", tc.units, got, tc.want)
		}
	}
}

func TestStaleEvidenceBlocksUntilRefreshed(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "parity.yaml"), `version: 1
units:
  - id: one
    cases: cases/one.jsonl
`)
	writeFile(t, filepath.Join(dir, "cases/one.jsonl"),
		`{"id":"c","inputs":["input.txt"],"baseline":{"argv":["sh","-c","printf ok"]},"candidate":{"argv":["sh","-c","printf ok"]}}`)
	input := filepath.Join(dir, "input.txt")
	writeFile(t, input, "one")

	m, _, err := manifest.Load(dir, "parity.yaml")
	if err != nil {
		t.Fatal(err)
	}
	selected, err := m.Select(nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := Run(dir, selected, Options{}).Exit; got != ExitPass {
		t.Fatalf("first run = %d, want pass", got)
	}

	writeFile(t, input, "two")
	if got := Run(dir, selected, Options{}).Exit; got != ExitBroken {
		t.Fatalf("after input change = %d, want broken", got)
	}
	if got := Run(dir, selected, Options{RefreshEvidence: true}).Exit; got != ExitPass {
		t.Fatalf("after refresh = %d, want pass", got)
	}
}

func TestExamples(t *testing.T) {
	root := copyExample(t, "exec-demo")
	m, _, err := manifest.Load(root, "parity.yaml")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		unit string
		want int
	}{
		{"demo-echo", ExitPass},
		{"demo-json", ExitPass},
		{"demo-mismatch", ExitMismatch},
	}
	for _, tc := range tests {
		selected, err := m.Select([]string{tc.unit})
		if err != nil {
			t.Fatal(err)
		}
		if got := Run(root, selected, Options{}).Exit; got != tc.want {
			t.Fatalf("unit %s: exit = %d, want %d", tc.unit, got, tc.want)
		}
	}
}

func TestFrameExample(t *testing.T) {
	root := copyExample(t, "frame-demo")
	m, _, err := manifest.Load(root, "parity.yaml")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		unit string
		want int
	}{
		{"demo-frame-json", ExitPass},
		{"demo-frame-raw", ExitPass},
		{"demo-frame-mismatch", ExitMismatch},
	}
	for _, tc := range tests {
		selected, err := m.Select([]string{tc.unit})
		if err != nil {
			t.Fatal(err)
		}
		if got := Run(root, selected, Options{}).Exit; got != tc.want {
			t.Fatalf("unit %s: exit = %d, want %d", tc.unit, got, tc.want)
		}
	}
}

func TestLedgerExamplePreservesUnresolvedScope(t *testing.T) {
	root := copyExample(t, "ledger-demo")
	m, _, err := manifest.Load(root, "parity.yaml")
	if err != nil {
		t.Fatal(err)
	}
	selected, err := m.Select([]string{"telemetry-value"})
	if err != nil {
		t.Fatal(err)
	}
	all, err := m.Select(nil)
	if err != nil {
		t.Fatal(err)
	}
	got := Run(root, selected, Options{RequireProvenance: true, AllUnits: all})
	if got.Exit != ExitPass || len(got.Units) != 3 || got.Units[0].Status() != "PASS" || got.Units[1].Status() != "PENDING_SCOPE" || got.Units[2].Status() != "EXCLUDED" {
		t.Fatalf("ledger example = %+v", got)
	}
}

func TestFrameStdin(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "parity.yaml"), `version: 1
units:
  - id: pass
    cases: cases/pass.jsonl
  - id: diff
    cases: cases/diff.jsonl
`)
	writeFile(t, filepath.Join(dir, "cases/pass.jsonl"),
		`{"id":"echo","compare":"frame","stdin_hex":"01 02 03","baseline":{"argv":["sh","-c","cat"]},"candidate":{"argv":["sh","-c","cat"]}}`)
	writeFile(t, filepath.Join(dir, "cases/diff.jsonl"),
		`{"id":"extra","compare":"frame","stdin_hex":"0102","baseline":{"argv":["sh","-c","cat"]},"candidate":{"argv":["sh","-c","cat; printf x"]}}`)

	m, _, err := manifest.Load(dir, "parity.yaml")
	if err != nil {
		t.Fatal(err)
	}
	selected, err := m.Select(nil)
	if err != nil {
		t.Fatal(err)
	}
	got := Run(dir, selected, Options{})
	if got.Exit != ExitMismatch {
		t.Fatalf("exit = %d, want mismatch", got.Exit)
	}
	if got.Units[0].Status() != "PASS" || got.Units[1].Status() != "DIFF" {
		t.Fatalf("units = %s/%s, want PASS/DIFF", got.Units[0].Status(), got.Units[1].Status())
	}
	if len(got.Units[1].Cases[0].Diffs) != 1 || got.Units[1].Cases[0].Diffs[0].Kind != "frame" {
		t.Fatalf("diffs = %+v", got.Units[1].Cases[0].Diffs)
	}
}

func TestHTTPUnit(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "parity.yaml"), `version: 1
units:
  - id: api
    cases: cases/api.jsonl
`)

	baseline := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"temp":25,"serverTime":"baseline","rows":[{"id":"b"},{"id":"a"}]}`)
	}))
	defer baseline.Close()

	candidateOK := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"rows":[{"id":"a"},{"id":"b"}],"serverTime":"candidate","temp":25.0}`)
	}))
	defer candidateOK.Close()

	caseLine := func(candidateURL string) string {
		return fmt.Sprintf(`{"id":"report","compare":"http","baseline":{"http":{"url":%q}},"candidate":{"http":{"url":%q}},"ignore_paths":["$.serverTime"],"sort_arrays":true,"compare_headers":["content-type"]}`,
			baseline.URL, candidateURL)
	}
	writeFile(t, filepath.Join(dir, "cases/api.jsonl"), caseLine(candidateOK.URL))

	m, _, err := manifest.Load(dir, "parity.yaml")
	if err != nil {
		t.Fatal(err)
	}
	selected, err := m.Select(nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := Run(dir, selected, Options{}).Exit; got != ExitPass {
		t.Fatalf("exit = %d, want pass", got)
	}

	candidateBad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"temp":26,"serverTime":"candidate","rows":[{"id":"a"},{"id":"b"}]}`)
	}))
	defer candidateBad.Close()
	writeFile(t, filepath.Join(dir, "cases/api.jsonl"), caseLine(candidateBad.URL))

	sum := Run(dir, selected, Options{})
	if sum.Exit != ExitMismatch {
		t.Fatalf("exit = %d, want mismatch", sum.Exit)
	}
	diffs := sum.Units[0].Cases[0].Diffs
	if len(diffs) != 1 || diffs[0].Path != "$.temp" {
		t.Fatalf("diffs = %+v, want $.temp", diffs)
	}
}

func TestCaptureOfflineReplay(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "parity.yaml"), `version: 1
units:
  - id: one
    cases: cases/one.jsonl
`)
	casesPath := filepath.Join(dir, "cases/one.jsonl")
	writeFile(t, casesPath,
		`{"id":"c","baseline":{"argv":["sh","-c","touch baseline-ran; printf ok"]},"candidate":{"argv":["sh","-c","printf ok"]}}`)

	m, _, err := manifest.Load(dir, "parity.yaml")
	if err != nil {
		t.Fatal(err)
	}
	selected, err := m.Select(nil)
	if err != nil {
		t.Fatal(err)
	}

	if got := Run(dir, selected, Options{Offline: true}).Exit; got != ExitBroken {
		t.Fatalf("offline without capture = %d, want broken", got)
	}

	if sum := capture.Run(dir, selected); sum.Exit != 0 {
		t.Fatalf("capture exit = %d", sum.Exit)
	}
	if _, err := os.Stat(filepath.Join(dir, ".parity", "captured", "one.json")); err != nil {
		t.Fatalf("capture file: %v", err)
	}

	marker := filepath.Join(dir, "baseline-ran")
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	if got := Run(dir, selected, Options{Offline: true}).Exit; got != ExitPass {
		t.Fatalf("offline replay = %d, want pass", got)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("baseline ran during offline gate: err = %v", err)
	}

	writeFile(t, casesPath,
		`{"id":"c","baseline":{"argv":["sh","-c","touch baseline-ran; printf ok"]},"candidate":{"argv":["sh","-c","printf no"]}}`)
	if got := Run(dir, selected, Options{Offline: true}).Exit; got != ExitMismatch {
		t.Fatalf("offline with changed candidate = %d, want mismatch", got)
	}
}
