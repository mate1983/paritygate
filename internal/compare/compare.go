// Package compare diffs a baseline result against a candidate result.
//
// Diffs omit stdout/stderr values, but JSON paths and metadata can themselves
// contain sensitive information. Review reports before sharing them.
package compare

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/mate1983/paritygate/internal/fetch"
	"github.com/mate1983/paritygate/internal/run"
)

// Diff is one observed difference.
type Diff struct {
	Kind   string `json:"kind"` // exit, stdout, stderr, json, frame, image, status, header, body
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
	// SortPaths compares only selected arrays as multisets.
	SortPaths []string
}

// HTTPOptions tunes HTTP comparison.
type HTTPOptions struct {
	// CompareHeaders lists headers to compare, case-insensitively. Empty skips
	// headers entirely, which avoids volatile Date/ETag noise.
	CompareHeaders []string
	JSONOptions
}

// ValidateJSON rejects invalid JSON and ambiguous duplicate object keys.
func ValidateJSON(data []byte) error {
	_, err := decodeJSON(data)
	return err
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
		diffs = append(diffs, diffValue("$", normalize(bv, "$", opt), normalize(cv, "$", opt), opt)...)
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
		bv := baseline.Header.Values(name)
		cv := candidate.Header.Values(name)
		if !slices.Equal(bv, cv) {
			diffs = append(diffs, Diff{Kind: "header", Path: strings.ToLower(name), Detail: "header differs"})
		}
	}

	bv, berr := decodeJSON(baseline.Body)
	cv, cerr := decodeJSON(candidate.Body)
	if berr == nil && cerr == nil {
		diffs = append(diffs, diffValue("$", normalize(bv, "$", opt.JSONOptions), normalize(cv, "$", opt.JSONOptions), opt.JSONOptions)...)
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
	v, err := readJSONValue(dec)
	if err != nil {
		return nil, err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, fmt.Errorf("trailing data after JSON value")
	}
	return v, nil
}

// readJSONValue preserves object-key uniqueness. The standard map decoder
// silently keeps the last duplicate value, which can hide a real difference.
func readJSONValue(dec *json.Decoder) (any, error) {
	token, err := dec.Token()
	if err != nil {
		return nil, err
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return token, nil
	}
	switch delim {
	case '{':
		object := make(map[string]any)
		for dec.More() {
			keyToken, err := dec.Token()
			if err != nil {
				return nil, err
			}
			key, ok := keyToken.(string)
			if !ok {
				return nil, fmt.Errorf("invalid JSON object key")
			}
			if _, duplicate := object[key]; duplicate {
				return nil, fmt.Errorf("duplicate JSON object key")
			}
			value, err := readJSONValue(dec)
			if err != nil {
				return nil, err
			}
			object[key] = value
		}
		if _, err := dec.Token(); err != nil {
			return nil, err
		}
		return object, nil
	case '[':
		array := make([]any, 0)
		for dec.More() {
			value, err := readJSONValue(dec)
			if err != nil {
				return nil, err
			}
			array = append(array, value)
		}
		if _, err := dec.Token(); err != nil {
			return nil, err
		}
		return array, nil
	default:
		return nil, fmt.Errorf("unexpected JSON delimiter")
	}
}

// normalize rebuilds the value so sorting does not mutate shared data.
func normalize(v any, path string, opt JSONOptions) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, x := range t {
			child := childPath(path, k)
			if !ignored(child, opt.IgnorePaths) {
				out[k] = normalize(x, child, opt)
			}
		}
		return out
	case []any:
		out := make([]any, 0, len(t))
		for i, x := range t {
			child := fmt.Sprintf("%s[%d]", path, i)
			if !ignored(child, opt.IgnorePaths) {
				out = append(out, normalize(x, child, opt))
			}
		}
		if opt.SortArrays || ignored(path, opt.SortPaths) {
			sort.SliceStable(out, func(i, j int) bool {
				return canonical(out[i]) < canonical(out[j])
			})
		}
		return out
	default:
		return v
	}
}

// childPath keeps a literal dotted key distinct from nested object members.
func childPath(parent, key string) string {
	simple := key != ""
	for i, r := range key {
		letter := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '_'
		digit := r >= '0' && r <= '9'
		if !letter && (i == 0 || !digit) {
			simple = false
			break
		}
	}
	if simple {
		return parent + "." + key
	}
	return parent + "[" + strconv.Quote(key) + "]"
}

func canonical(v any) string {
	// Include type tags so distinct JSON types cannot collide. Normalize
	// numbers by value so 1.0 and 1e0 sort as the same multiset element.
	switch t := v.(type) {
	case nil:
		return "n"
	case bool:
		return "b" + strconv.FormatBool(t)
	case string:
		return "s" + strconv.Quote(t)
	case json.Number:
		if n, ok := numberKey(string(t)); ok {
			return "d" + n
		}
		return "d!" + string(t)
	case []any:
		parts := make([]string, len(t))
		for i, x := range t {
			parts[i] = canonical(x)
		}
		b, _ := json.Marshal(parts)
		return "a" + string(b)
	case map[string]any:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys)*2)
		for _, k := range keys {
			parts = append(parts, k, canonical(t[k]))
		}
		b, _ := json.Marshal(parts)
		return "o" + string(b)
	default:
		return fmt.Sprintf("?%v", v)
	}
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
	// Child ignores are applied before sorting in normalize. Applying an
	// indexed path again after sorting could hide a different element.
	if path == "$" && ignored(path, opt.IgnorePaths) {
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
			child := childPath(path, k)
			a, aok := bv[k]
			b, bok := cv[k]
			switch {
			case aok && !bok:
				out = append(out, Diff{Kind: "json", Path: child, Detail: "missing on candidate"})
			case !aok && bok:
				out = append(out, Diff{Kind: "json", Path: child, Detail: "missing on baseline"})
			default:
				out = append(out, diffValue(child, a, b, opt)...)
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
	ra, okA := numberKey(a)
	rb, okB := numberKey(b)
	if okA && okB {
		return ra == rb
	}
	return a == b
}

// numberKey represents the exact decimal value without expanding exponents.
// This avoids allocating an integer with, for example, a billion zeroes for
// a small JSON token such as 1e1000000000.
func numberKey(s string) (string, bool) {
	negative := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	exponent := new(big.Int)
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		if _, ok := exponent.SetString(s[i+1:], 10); !ok {
			return "", false
		}
		s = s[:i]
	}
	fraction := 0
	if i := strings.IndexByte(s, '.'); i >= 0 {
		fraction = len(s) - i - 1
		s = s[:i] + s[i+1:]
	}
	s = strings.TrimLeft(s, "0")
	if s == "" {
		return "0", true
	}
	withoutTrailing := strings.TrimRight(s, "0")
	adjustment := int64(len(s) - len(withoutTrailing) - fraction)
	exponent.Add(exponent, big.NewInt(adjustment))
	sign := "+"
	if negative {
		sign = "-"
	}
	return sign + withoutTrailing + "e" + exponent.String(), true
}
