package record

import (
	"bytes"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/mate1983/paritygate/internal/fetch"
	"github.com/mate1983/paritygate/internal/run"
)

func TestExecRoundTrip(t *testing.T) {
	in := run.Result{Stdout: []byte{0x00, 0xff, 'x'}, Stderr: []byte("warn"), ExitCode: 3}
	c := FromExec(in)
	out, err := c.ExecResult()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(in.Stdout, out.Stdout) || !bytes.Equal(in.Stderr, out.Stderr) || in.ExitCode != out.ExitCode {
		t.Fatalf("out = %+v, want %+v", out, in)
	}
}

func TestHTTPRoundTrip(t *testing.T) {
	in := fetch.Response{
		Status: 201,
		Header: http.Header{"Content-Type": {"application/json"}},
		Body:   []byte(`{"ok":true}`),
	}
	out, err := FromHTTP(in).HTTPResult()
	if err != nil {
		t.Fatal(err)
	}
	if out.Status != in.Status || !bytes.Equal(out.Body, in.Body) || out.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("out = %+v", out)
	}
}

func TestKindMismatch(t *testing.T) {
	c := FromExec(run.Result{})
	if _, err := c.HTTPResult(); err == nil {
		t.Fatal("want kind error")
	}
}

func TestSaveLoad(t *testing.T) {
	root := t.TempDir()
	cap := &Capture{Version: Version, Unit: "unit-one", Cases: map[string]CaseCapture{"c": FromExec(run.Result{Stdout: []byte("x")})}}
	if err := Save(root, cap); err != nil {
		t.Fatal(err)
	}
	got, err := Load(root, "unit-one")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Cases) != 1 {
		t.Fatalf("cases = %+v", got.Cases)
	}
	if _, err := Load(root, "missing"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("err = %v, want not exist", err)
	}
	if _, err := os.Stat(filepath.Join(root, ".parity", "captured", "unit-one.json")); err != nil {
		t.Fatal(err)
	}
}

func TestCaptureFilesArePrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix file mode semantics")
	}
	root := t.TempDir()
	cap := &Capture{Version: Version, Unit: "private", Cases: map[string]CaseCapture{"c": FromExec(run.Result{Stdout: []byte("fixture")})}}
	if err := Save(root, cap); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{".parity", ".parity/captured", ".parity/captured/private.json"} {
		info, err := os.Stat(filepath.Join(root, rel))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm()&0o077 != 0 {
			t.Fatalf("%s is accessible to group or others: %o", rel, info.Mode().Perm())
		}
	}
}

func TestCaptureRejectsMismatchedOrUnsafeUnit(t *testing.T) {
	root := t.TempDir()
	if err := Save(root, &Capture{Version: Version, Unit: "unit/one"}); err == nil {
		t.Fatal("unsafe unit id accepted")
	}
	cap := &Capture{Version: Version, Unit: "one", Cases: map[string]CaseCapture{}}
	if err := Save(root, cap); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(Path(root, "one"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(root, "two"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(root, "two"); err == nil {
		t.Fatal("capture with another unit id was accepted")
	}
}

func TestOldCaptureMustBeRecordedAgain(t *testing.T) {
	root := t.TempDir()
	if err := Save(root, &Capture{Version: 1, Unit: "old", Cases: map[string]CaseCapture{}}); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(root, "old"); err == nil {
		t.Fatal("version 1 capture was accepted without the baseline fingerprints")
	}
}
