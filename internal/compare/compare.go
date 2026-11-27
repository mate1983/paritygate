// Package compare diffs a baseline result against a candidate result.
//
// Diffs never carry stdout/stderr values: only stream names, JSON paths,
// lengths, hashes and type names. A report can therefore be committed without
// leaking recorded business data.
package compare

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"sort"
	"strings"

	"github.com/mate1983/paritygate/internal/fetch"
	"github.com/mate1983/paritygate/internal/run"
)

// Diff is one observed difference.
type Diff struct {
	Kind   string `json:"kind"` // exit, stdout, stderr, json, frame, status, header, body
	Path   string `json:"path,omitempty"`
	Detail string `json:"detail"`
}

// Outcome is the result of one comparison.
type Outcome struct {
	OK    bool
	Diffs []Diff
}

// JSONOptions tunes JSON comparison.
type JSONOptions struct {
	// IgnorePaths lists JSON paths to skip. A trailing * matches a prefix.
	IgnorePaths []string
	// SortArrays compares arrays as multisets.
	SortArrays bool
}

// HTTPOptions tunes HTTP comparison.
type HTTPOptions struct {
	// CompareHeaders lists headers to compare, case-insensitively. Empty skips
	// headers entirely, which avoids volatile Date/ETag noise.
	CompareHeaders []string
	JSONOptions
}

// Exec compares exit status, stdout bytes and stderr bytes.
func Exec(baseline, candidate run.Result) Outcome {
	var diffs []Diff
	if baseline.ExitCode != candidate.ExitCode {
		diffs = append(diffs, Diff{Kind: "exit", Detail: fmt.Sprintf("%d != %d", baseline.ExitCode, candidate.ExitCode)})
	}
	if !bytes.Equal(baseline.Stdout, candidate.Stdout) {
		diffs = append(diffs, streamDiff("stdout", baseline.Stdout, candidate.Stdout))
	}
	if !bytes.Equal(baseline.Stderr, candidate.Stderr) {
		diffs = append(diffs, streamDiff("stderr", baseline.Stderr, candidate.Stderr))
	}
	return Outcome{OK: len(diffs) == 0, Diffs: diffs}
}

// Frame compares exit status and stderr, then diffs stdout as raw bytes. It is
// Exec with a hex offset in the stdout detail, for binary frames.
func Frame(baseline, candidate run.Result) Outcome {
	var diffs []Diff
	if baseline.ExitCode != candidate.ExitCode {
		diffs = append(diffs, Diff{Kind: "exit", Detail: fmt.Sprintf("%d != %d", baseline.ExitCode, candidate.ExitCode)})
	}
	if !bytes.Equal(baseline.Stdout, candidate.Stdout) {
		at := firstOffset(baseline.Stdout, candidate.Stdout)
		diffs = append(diffs, Diff{
			Kind: "frame",
			Path: "stdout",
			Detail: fmt.Sprintf("bytes %d != %d, first difference at %d (0x%x), sha256 %s/%s",
				len(baseline.Stdout), len(candidate.Stdout), at, at,
				shortHash(baseline.Stdout), shortHash(candidate.Stdout)),
		})
	}
	if !bytes.Equal(baseline.Stderr, candidate.Stderr) {
		diffs = append(diffs, streamDiff("stderr", baseline.Stderr, candidate.Stderr))
	}
	return Outcome{OK: len(diffs) == 0, Diffs: diffs}
}

// JSON compares exit status and stderr bytes, then diffs stdout as JSON.
// Numbers compare by value, so 1, 1.0 and 1e0 are equal.
func JSON(baseline, candidate run.Result) Outcome {
	return JSONWith(baseline, candidate, JSONOptions{})
}

// JSONWith is JSON with ignore/sort options.
func JSONWith(baseline, candidate run.Result, opt JSONOptions) Outcome {
	var diffs []Diff
	if baseline.ExitCode != candidate.ExitCode {
		diffs = append(diffs, Diff{Kind: "exit", Detail: fmt.Sprintf("%d != %d", baseline.ExitCode, candidate.ExitCode)})
	}
	if !bytes.Equal(baseline.Stderr, candidate.Stderr) {
		diffs = append(diffs, streamDiff("stderr", baseline.Stderr, candidate.Stderr))
	}

	bv, berr := decodeJSON(baseline.Stdout)
	cv, cerr := decodeJSON(candidate.Stdout)
	switch {
	case berr != nil && cerr != nil:
		diffs = append(diffs, Diff{Kind: "json", Detail: "baseline and candidate stdout are not valid JSON"})
	case berr != nil:
		diffs = append(diffs, Diff{Kind: "json", Detail: "baseline stdout is not valid JSON"})
	case cerr != nil:
		diffs = append(diffs, Diff{Kind: "json", Detail: "candidate stdout is not valid JSON"})
	default:
		diffs = append(diffs, diffValue("$", normalize(bv, opt.SortArrays), normalize(cv, opt.SortArrays), opt)...)
	}
	return Outcome{OK: len(diffs) == 0, Diffs: diffs}
}

// HTTP compares status, selected headers and the body. JSON bodies are diffed
// structurally and inherit JSONOptions; anything else is compared as bytes.
func HTTP(baseline, candidate fetch.Response, opt HTTPOptions) Outcome {
	var diffs []Diff
	if baseline.Status != candidate.Status {
		diffs = append(diffs, Diff{Kind: "status", Detail: fmt.Sprintf("%d != %d", baseline.Status, candidate.Status)})
	}
	for _, name := range opt.CompareHeaders {
		bv := strings.Join(baseline.Header.Values(name), ", ")
		cv := strings.Join(candidate.Header.Values(name), ", ")
		if bv != cv {
			diffs = append(diffs, Diff{Kind: "header", Path: strings.ToLower(name), Detail: "header differs"})
		}
	}

	bv, berr := decodeJSON(baseline.Body)
	cv, cerr := decodeJSON(candidate.Body)
	if berr == nil && cerr == nil {
		diffs = append(diffs, diffValue("$", normalize(bv, opt.SortArrays), normalize(cv, opt.SortArrays), opt.JSONOptions)...)
	} else if !bytes.Equal(baseline.Body, candidate.Body) {
		diffs = append(diffs, streamDiff("body", baseline.Body, candidate.Body))
	}
	return Outcome{OK: len(diffs) == 0, Diffs: diffs}
}

func streamDiff(name string, baseline, candidate []byte) Diff {
	at := firstOffset(baseline, candidate)
	return Diff{
		Kind: name,
		Path: name,
		Detail: fmt.Sprintf("bytes %d != %d, first difference at %d, sha256 %s/%s",
			len(baseline), len(candidate), at, shortHash(baseline), shortHash(candidate)),
	}
}

func firstOffset(baseline, candidate []byte) int {
	at := 0
	for at < len(baseline) && at < len(candidate) && baseline[at] == candidate[at] {
		at++
	}
	return at
}

func shortHash(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:4])
}

func decodeJSON(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, fmt.Errorf("trailing data after JSON value")
	}
	return v, nil
}

// normalize rebuilds the value so sorting does not mutate shared data.
func normalize(v any, sortArrays bool) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, x := range t {
			out[k] = normalize(x, sortArrays)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = normalize(x, sortArrays)
		}
		if sortArrays {
			sort.SliceStable(out, func(i, j int) bool {
				return canonical(out[i]) < canonical(out[j])
			})
		}
		return out
	default:
		return v
	}
}

func canonical(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf("%v", v)
	}
	return string(b)
}

func ignored(path string, patterns []string) bool {
	for _, p := range patterns {
		if p == path {
			return true
		}
		if strings.HasSuffix(p, "*") && strings.HasPrefix(path, strings.TrimSuffix(p, "*")) {
			return true
		}
	}
	return false
}

func diffValue(path string, baseline, candidate any, opt JSONOptions) []Diff {
	if ignored(path, opt.IgnorePaths) {
		return nil
	}
	switch bv := baseline.(type) {
	case map[string]any:
		cv, ok := candidate.(map[string]any)
		if !ok {
			return []Diff{typeDiff(path, baseline, candidate)}
		}
		keys := make(map[string]bool, len(bv)+len(cv))
		for k := range bv {
			keys[k] = true
		}
		for k := range cv {
			keys[k] = true
		}
		sorted := make([]string, 0, len(keys))
		for k := range keys {
			sorted = append(sorted, k)
		}
		sort.Strings(sorted)
		var out []Diff
		for _, k := range sorted {
			a, aok := bv[k]
			b, bok := cv[k]
			switch {
			case aok && !bok:
				out = append(out, Diff{Kind: "json", Path: path + "." + k, Detail: "missing on candidate"})
			case !aok && bok:
				out = append(out, Diff{Kind: "json", Path: path + "." + k, Detail: "missing on baseline"})
			default:
				out = append(out, diffValue(path+"."+k, a, b, opt)...)
			}
		}
		return out
	case []any:
		cv, ok := candidate.([]any)
		if !ok {
			return []Diff{typeDiff(path, baseline, candidate)}
		}
		if len(bv) != len(cv) {
			return []Diff{{Kind: "json", Path: path, Detail: fmt.Sprintf("array length %d != %d", len(bv), len(cv))}}
		}
		var out []Diff
		for i := range bv {
			out = append(out, diffValue(fmt.Sprintf("%s[%d]", path, i), bv[i], cv[i], opt)...)
		}
		return out
	case json.Number:
		cv, ok := candidate.(json.Number)
		if !ok {
			return []Diff{typeDiff(path, baseline, candidate)}
		}
		if !numberEqual(string(bv), string(cv)) {
			return []Diff{{Kind: "json", Path: path, Detail: "number differs"}}
		}
		return nil
	default:
		if typeName(baseline) != typeName(candidate) {
			return []Diff{typeDiff(path, baseline, candidate)}
		}
		if baseline != candidate {
			return []Diff{{Kind: "json", Path: path, Detail: "value differs"}}
		}
		return nil
	}
}

func typeDiff(path string, baseline, candidate any) Diff {
	return Diff{Kind: "json", Path: path, Detail: fmt.Sprintf("%s != %s", typeName(baseline), typeName(candidate))}
}

func typeName(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case map[string]any:
		return "object"
	case []any:
		return "array"
	case string:
		return "string"
	case bool:
		return "bool"
	case json.Number:
		return "number"
	default:
		return fmt.Sprintf("%T", v)
	}
}

func numberEqual(a, b string) bool {
	ra, okA := new(big.Rat).SetString(a)
	rb, okB := new(big.Rat).SetString(b)
	if okA && okB {
		return ra.Cmp(rb) == 0
	}
	return a == b
}
