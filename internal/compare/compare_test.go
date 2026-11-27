package compare

import (
	"strings"
	"testing"

	"github.com/mate1983/paritygate/internal/run"
)

func TestExecMatch(t *testing.T) {
	out := Exec(run.Result{Stdout: []byte("ok\n"), ExitCode: 0}, run.Result{Stdout: []byte("ok\n")})
	if !out.OK {
		t.Fatalf("diffs = %v, want match", out.Diffs)
	}
}

func TestExecDiffDoesNotLeakValues(t *testing.T) {
	out := Exec(run.Result{Stdout: []byte("secret-a")}, run.Result{Stdout: []byte("secret-b")})
	if out.OK || len(out.Diffs) != 1 || out.Diffs[0].Kind != "stdout" {
		t.Fatalf("diffs = %+v, want one stdout diff", out.Diffs)
	}
	detail := out.Diffs[0].Detail
	if strings.Contains(detail, "secret") {
		t.Fatalf("detail leaked values: %q", detail)
	}
	if !strings.Contains(detail, "first difference at 7") {
		t.Fatalf("detail = %q, want first difference offset", detail)
	}
}

func TestJSONNestedPathAndType(t *testing.T) {
	baseline := run.Result{Stdout: []byte(`{"data":{"rows":[{"id":"1","temp":25}]},"n":1}`)}
	candidate := run.Result{Stdout: []byte(`{"data":{"rows":[{"id":"1","temp":"25"}]},"n":1.0}`)}
	out := JSON(baseline, candidate)
	if out.OK {
		t.Fatal("want diff")
	}
	if len(out.Diffs) != 1 {
		t.Fatalf("diffs = %+v, want exactly one", out.Diffs)
	}
	d := out.Diffs[0]
	if d.Path != "$.data.rows[0].temp" {
		t.Fatalf("path = %q", d.Path)
	}
	if d.Detail != "number != string" {
		t.Fatalf("detail = %q", d.Detail)
	}
}

func TestJSONNumbersCompareByValue(t *testing.T) {
	baseline := run.Result{Stdout: []byte(`{"n":1,"more":[2,3]}`)}
	candidate := run.Result{Stdout: []byte(`{"n":1.0,"more":[2,3.00]}`)}
	if out := JSON(baseline, candidate); !out.OK {
		t.Fatalf("diffs = %+v, want match", out.Diffs)
	}
}

func TestJSONArrayLength(t *testing.T) {
	out := JSON(run.Result{Stdout: []byte(`{"a":[1,2]}`)}, run.Result{Stdout: []byte(`{"a":[1]}`)})
	if len(out.Diffs) != 1 || out.Diffs[0].Path != "$.a" || !strings.Contains(out.Diffs[0].Detail, "array length 2 != 1") {
		t.Fatalf("diffs = %+v", out.Diffs)
	}
}

func TestJSONInvalid(t *testing.T) {
	out := JSON(run.Result{Stdout: []byte("not json")}, run.Result{Stdout: []byte("{}")})
	if len(out.Diffs) != 1 || out.Diffs[0].Detail != "baseline stdout is not valid JSON" {
		t.Fatalf("diffs = %+v", out.Diffs)
	}
}
