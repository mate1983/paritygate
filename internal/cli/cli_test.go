package cli

import (
	"bytes"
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
	if code, _, _ := run("init", "--root", dir); code != 2 {
		t.Fatalf("second init = %d, want 2", code)
	}
	code, out, _ := run("gate", "--root", dir)
	if code != 0 {
		t.Fatalf("gate on empty manifest = %d, want 0: %s", code, out)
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
