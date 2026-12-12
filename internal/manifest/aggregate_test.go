package manifest

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAggregateValidationDoesNotTurnMissingCasesIntoCoverage(t *testing.T) {
	valid := "version: 1\nfeature:\n  id: f\n  required_states: [done]\nunits:\n  - id: leaf\n    states: [done]\n    cases: cases/leaf.jsonl\n  - id: group\n    kind: aggregate\n    deps: [leaf]\n"
	root := t.TempDir()
	writeManifest := func(body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, "parity.yaml"), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	writeManifest(valid)
	if _, _, err := Load(root, "parity.yaml"); err != nil {
		t.Fatalf("valid aggregate rejected: %v", err)
	}
	for name, body := range map[string]string{
		"empty":       "version: 1\nunits:\n  - id: group\n    kind: aggregate\n",
		"has cases":   "version: 1\nunits:\n  - id: leaf\n    cases: a.jsonl\n  - id: group\n    kind: aggregate\n    cases: b.jsonl\n    deps: [leaf]\n",
		"unknown":     "version: 1\nunits:\n  - id: group\n    kind: other\n",
		"fake states": "version: 1\nfeature:\n  id: f\n  required_states: [done]\nunits:\n  - id: leaf\n    states: [other]\n  - id: group\n    kind: aggregate\n    states: [done]\n    deps: [leaf]\n",
	} {
		t.Run(name, func(t *testing.T) {
			writeManifest(body)
			if _, _, err := Load(root, "parity.yaml"); err == nil {
				t.Fatal("invalid aggregate accepted")
			}
		})
	}
}
