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

func TestJSONDuplicateObjectKeysCannotMatchCollapsedObject(t *testing.T) {
	baseline := run.Result{Stdout: []byte(`{"outer":{"n":1,"n":2}}`)}
	candidate := run.Result{Stdout: []byte(`{"outer":{"n":2}}`)}
	if out := JSON(baseline, candidate); out.OK {
		t.Fatal("duplicate keys were silently collapsed before comparison")
	}
	if out := HTTP(jsonResponse(200, nil, string(baseline.Stdout)), jsonResponse(200, nil, string(candidate.Stdout)), HTTPOptions{}); out.OK {
		t.Fatal("HTTP body with duplicate keys matched a different object")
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

func TestJSONIgnorePathMayBeAbsentOnOneSide(t *testing.T) {
	baseline := run.Result{Stdout: []byte(`{"data":{"value":1,"traceId":"private"}}`)}
	candidate := run.Result{Stdout: []byte(`{"data":{"value":1}}`)}
	if out := JSONWith(baseline, candidate, JSONOptions{IgnorePaths: []string{"$.data.traceId"}}); !out.OK {
		t.Fatalf("ignored missing field produced diffs: %+v", out.Diffs)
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

func TestIgnoredNestedPathDoesNotHideDottedKey(t *testing.T) {
	baseline := run.Result{Stdout: []byte(`{"a.b":1,"a":{"b":1}}`)}
	candidate := run.Result{Stdout: []byte(`{"a.b":2,"a":{"b":1}}`)}
	out := JSONWith(baseline, candidate, JSONOptions{IgnorePaths: []string{"$.a.b"}})
	if out.OK || len(out.Diffs) != 1 || out.Diffs[0].Path != `$["a.b"]` {
		t.Fatalf("dotted object key was hidden or ambiguous: %+v", out.Diffs)
	}
}

func TestSortPathsPreservesOtherArrayOrder(t *testing.T) {
	baseline := run.Result{Stdout: []byte(`{"rows":[{"id":"a"},{"id":"b"}],"timeline":[1,2]}`)}
	candidate := run.Result{Stdout: []byte(`{"rows":[{"id":"b"},{"id":"a"}],"timeline":[2,1]}`)}
	out := JSONWith(baseline, candidate, JSONOptions{SortPaths: []string{"$.rows"}})
	if out.OK || len(out.Diffs) != 2 || !strings.HasPrefix(out.Diffs[0].Path, "$.timeline[") {
		t.Fatalf("timeline order was lost or rows were not sorted: %+v", out.Diffs)
	}
	candidate.Stdout = []byte(`{"rows":[{"id":"b"},{"id":"a"}],"timeline":[1,2]}`)
	if out := JSONWith(baseline, candidate, JSONOptions{SortPaths: []string{"$.rows"}}); !out.OK {
		t.Fatalf("explicitly unordered rows differed: %+v", out.Diffs)
	}
}

func TestSortedArraysIgnoreFieldsBeforeMatchingElements(t *testing.T) {
	baseline := run.Result{Stdout: []byte(`{"rows":[{"id":1,"value":"A"},{"id":2,"value":"B"}]}`)}
	candidate := run.Result{Stdout: []byte(`{"rows":[{"id":1,"value":"B"},{"id":2,"value":"A"}]}`)}
	options := JSONOptions{SortPaths: []string{"$.rows"}, IgnorePaths: []string{"$.rows[0].id", "$.rows[1].id"}}
	if out := JSONWith(baseline, candidate, options); !out.OK {
		t.Fatalf("ignored fields affected unordered matching: %+v", out.Diffs)
	}
}

func TestSortedArraysDoNotIgnoreAnotherElementAfterSorting(t *testing.T) {
	baseline := run.Result{Stdout: []byte(`{"rows":[{"id":2,"value":"ignored"},{"id":1,"value":"A"}]}`)}
	candidate := run.Result{Stdout: []byte(`{"rows":[{"id":2,"value":"ignored"},{"id":1,"value":"B"}]}`)}
	options := JSONOptions{SortPaths: []string{"$.rows"}, IgnorePaths: []string{"$.rows[0].value"}}
	if out := JSONWith(baseline, candidate, options); out.OK {
		t.Fatal("difference in the second input element was incorrectly ignored after sorting")
	}
}

func TestSortedArraysMatchEquivalentNumberRepresentations(t *testing.T) {
	baseline := run.Result{Stdout: []byte(`[{"n":1.00},{"n":1.01}]`)}
	candidate := run.Result{Stdout: []byte(`[{"n":1.01},{"n":1e0}]`)}
	if out := JSONWith(baseline, candidate, JSONOptions{SortArrays: true}); !out.OK {
		t.Fatalf("equivalent numbers sorted differently: %+v", out.Diffs)
	}
}

func TestJSONNumbersWithHugeExponents(t *testing.T) {
	baseline := run.Result{Stdout: []byte(`{"n":1e1000000000}`)}
	candidate := run.Result{Stdout: []byte(`{"n":10e999999999}`)}
	if out := JSON(baseline, candidate); !out.OK {
		t.Fatalf("equal numbers with large exponents differed: %+v", out.Diffs)
	}
	candidate.Stdout = []byte(`{"n":10e999999998}`)
	if out := JSON(baseline, candidate); out.OK {
		t.Fatal("different numbers with large exponents matched")
	}
}

func TestIgnoreArrayElementBeforeSorting(t *testing.T) {
	baseline := run.Result{Stdout: []byte(`{"rows":[99,2,1]}`)}
	candidate := run.Result{Stdout: []byte(`{"rows":[88,1,2]}`)}
	options := JSONOptions{SortPaths: []string{"$.rows"}, IgnorePaths: []string{"$.rows[0]"}}
	if out := JSONWith(baseline, candidate, options); !out.OK {
		t.Fatalf("ignored element affected comparison: %+v", out.Diffs)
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

func TestHTTPHeadersDistinguishMultipleValuesFromOneCombinedValue(t *testing.T) {
	baseline := jsonResponse(200, http.Header{"Set-Cookie": {"a=1", "b=2"}}, `{}`)
	candidate := jsonResponse(200, http.Header{"Set-Cookie": {"a=1, b=2"}}, `{}`)
	if out := HTTP(baseline, candidate, HTTPOptions{CompareHeaders: []string{"set-cookie"}}); out.OK {
		t.Fatal("separate header values were treated as a combined value")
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
