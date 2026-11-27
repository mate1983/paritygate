package gate

import (
	"os"
	"path/filepath"
	"testing"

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
	root := filepath.Join("..", "..", "examples", "exec-demo")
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
