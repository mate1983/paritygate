package record

import (
	"bytes"
	"errors"
	"net/http"
	"os"
	"path/filepath"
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
	cap := &Capture{Version: Version, Unit: "unit/one", Cases: map[string]CaseCapture{"c": FromExec(run.Result{Stdout: []byte("x")})}}
	if err := Save(root, cap); err != nil {
		t.Fatal(err)
	}
	got, err := Load(root, "unit/one")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Cases) != 1 {
		t.Fatalf("cases = %+v", got.Cases)
	}
	if _, err := Load(root, "missing"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("err = %v, want not exist", err)
	}
	if _, err := os.Stat(filepath.Join(root, ".parity", "captured", "unit_one.json")); err != nil {
		t.Fatal(err)
	}
}
