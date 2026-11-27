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

	"github.com/mate1983/paritygate/internal/run"
)

// Diff is one observed difference.
type Diff struct {
	Kind   string `json:"kind"` // stdout, stderr, exit, json
	Path   string `json:"path,omitempty"`
	Detail string `json:"detail"`
}

// Outcome is the result of one comparison.
type Outcome struct {
	OK    bool
	Diffs []Diff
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

// JSON compares exit status and stderr bytes, then diffs stdout as JSON.
// Numbers compare by value, so 1, 1.0 and 1e0 are equal.
func JSON(baseline, candidate run.Result) Outcome {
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
		diffs = append(diffs, diffValue("$", bv, cv)...)
	}
	return Outcome{OK: len(diffs) == 0, Diffs: diffs}
}

func streamDiff(name string, baseline, candidate []byte) Diff {
	at := 0
	for at < len(baseline) && at < len(candidate) && baseline[at] == candidate[at] {
		at++
	}
	return Diff{
		Kind: name,
		Path: name,
		Detail: fmt.Sprintf("bytes %d != %d, first difference at %d, sha256 %s/%s",
			len(baseline), len(candidate), at, shortHash(baseline), shortHash(candidate)),
	}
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

func diffValue(path string, baseline, candidate any) []Diff {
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
				out = append(out, diffValue(path+"."+k, a, b)...)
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
			out = append(out, diffValue(fmt.Sprintf("%s[%d]", path, i), bv[i], cv[i])...)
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
