package compare

import (
	"net/http"
	"strings"
	"testing"

	"github.com/mate1983/paritygate/internal/fetch"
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

func TestJSONIgnorePaths(t *testing.T) {
	baseline := run.Result{Stdout: []byte(`{"data":{"serverTime":"a","traceId":"x","rows":[{"id":1}]}}`)}
	candidate := run.Result{Stdout: []byte(`{"data":{"serverTime":"b","traceId":"y","rows":[{"id":1}]}}`)}

	if out := JSON(baseline, candidate); out.OK {
		t.Fatal("want diff without ignore paths")
	}
	opt := JSONOptions{IgnorePaths: []string{"$.data.serverTime", "$.data.trace*"}}
	if out := JSONWith(baseline, candidate, opt); !out.OK {
		t.Fatalf("diffs = %+v, want match", out.Diffs)
	}
}

func TestJSONSortArrays(t *testing.T) {
	baseline := run.Result{Stdout: []byte(`{"rows":[{"id":"a"},{"id":"b"}]}`)}
	candidate := run.Result{Stdout: []byte(`{"rows":[{"id":"b"},{"id":"a"}]}`)}

	if out := JSON(baseline, candidate); out.OK {
		t.Fatal("want diff without sort_arrays")
	}
	if out := JSONWith(baseline, candidate, JSONOptions{SortArrays: true}); !out.OK {
		t.Fatalf("diffs = %+v, want match", out.Diffs)
	}
}

func TestFrameOffset(t *testing.T) {
	out := Frame(run.Result{Stdout: []byte{0x01, 0x02}}, run.Result{Stdout: []byte{0x01, 0x03}})
	if out.OK || len(out.Diffs) != 1 {
		t.Fatalf("diffs = %+v, want one frame diff", out.Diffs)
	}
	d := out.Diffs[0]
	if d.Kind != "frame" || !strings.Contains(d.Detail, "0x1") {
		t.Fatalf("diff = %+v", d)
	}
}

func jsonResponse(status int, header http.Header, body string) fetch.Response {
	return fetch.Response{Status: status, Header: header, Body: []byte(body)}
}

func TestHTTPCompare(t *testing.T) {
	header := http.Header{"Content-Type": {"application/json"}}
	baseline := jsonResponse(200, header, `{"temp":25,"serverTime":"a"}`)
	candidate := jsonResponse(200, header, `{"serverTime":"b","temp":25.0}`)

	out := HTTP(baseline, candidate, HTTPOptions{JSONOptions: JSONOptions{IgnorePaths: []string{"$.serverTime"}}})
	if !out.OK {
		t.Fatalf("diffs = %+v, want match", out.Diffs)
	}

	out = HTTP(baseline, candidate, HTTPOptions{})
	if len(out.Diffs) != 1 || out.Diffs[0].Path != "$.serverTime" {
		t.Fatalf("diffs = %+v, want $.serverTime", out.Diffs)
	}
}

func TestHTTPStatusHeaderAndBytes(t *testing.T) {
	baseline := jsonResponse(200, http.Header{"Content-Type": {"application/json"}}, `{}`)
	candidate := jsonResponse(500, http.Header{"Content-Type": {"text/plain"}}, `{}`)
	out := HTTP(baseline, candidate, HTTPOptions{CompareHeaders: []string{"content-type"}})
	if len(out.Diffs) != 2 {
		t.Fatalf("diffs = %+v, want status and header", out.Diffs)
	}
	if out.Diffs[0].Kind != "status" || out.Diffs[1].Kind != "header" {
		t.Fatalf("diffs = %+v", out.Diffs)
	}

	binary := HTTP(jsonResponse(200, nil, "abc"), jsonResponse(200, nil, "abd"), HTTPOptions{})
	if len(binary.Diffs) != 1 || binary.Diffs[0].Kind != "body" {
		t.Fatalf("diffs = %+v, want body", binary.Diffs)
	}
	if strings.Contains(binary.Diffs[0].Detail, "abd") {
		t.Fatalf("detail leaked values: %q", binary.Diffs[0].Detail)
	}
}
