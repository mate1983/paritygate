package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestArtifactDigestReportsContentAndRejectsSymlinks(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "artifact")
	if err := os.WriteFile(file, []byte("abc"), 0600); err != nil {
		t.Fatal(err)
	}
	code, out, stderr := run("artifact-digest", "--path", file)
	var result map[string]string
	if code != 0 || json.Unmarshal([]byte(out), &result) != nil || result["kind"] != "file" || result["sha256"] != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Fatalf("file identity failed (%d): %s %s", code, out, stderr)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(file, link); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := run("artifact-digest", "--path", link); code != 2 {
		t.Fatal("symlink artifact accepted")
	}
	if code, _, _ := run("artifact-digest", "--path", root); code != 2 {
		t.Fatal("tree containing symlink accepted")
	}
}
