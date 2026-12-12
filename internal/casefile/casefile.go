// Package casefile loads the JSONL case files referenced by units.
package casefile

import (
	"bufio"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/mate1983/paritygate/internal/identifier"
)

// Modes understood by the gate.
const (
	ModeExec  = "exec"
	ModeJSON  = "json"
	ModeFrame = "frame"
	ModeImage = "image"
	ModeHTTP  = "http"
)

// MaxStdin limits file-backed command input; oversized fixtures fail closed.
const MaxStdin = 32 << 20

// MaxTimeoutMS is the largest millisecond count representable by time.Duration.
const MaxTimeoutMS = int64((1<<63 - 1) / 1_000_000)

// HTTPRequest describes a request sent to one side of an http case.
type HTTPRequest struct {
	Method  string            `json:"method,omitempty"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    string            `json:"body,omitempty"`
}

// Side is one participant: a command to run, or an HTTP request to send.
type Side struct {
	Argv []string     `json:"argv,omitempty"`
	Dir  string       `json:"dir,omitempty"`
	Env  []string     `json:"env,omitempty"`
	HTTP *HTTPRequest `json:"http,omitempty"`
}

// Case is one recorded input that both sides must agree on.
type Case struct {
	ID string `json:"id"`
	// Compare selects the comparator: exec (default), json, frame, image or http.
	Compare string `json:"compare,omitempty"`
	// AdapterContract enables fail-closed validation of a specific output envelope.
	AdapterContract string `json:"adapter_contract,omitempty"`
	// Stdin variants feed the same bytes to both commands. At most one may be set.
	Stdin       string `json:"stdin,omitempty"`
	StdinFile   string `json:"stdin_file,omitempty"`
	StdinHex    string `json:"stdin_hex,omitempty"`
	StdinBase64 string `json:"stdin_base64,omitempty"`
	TimeoutMS   int    `json:"timeout_ms,omitempty"`
	// RequireExitZero makes failed command adapters execution errors.
	RequireExitZero    bool   `json:"require_exit_zero,omitempty"`
	AllowNonzeroReason string `json:"allow_nonzero_reason,omitempty"`
	// Inputs are files fingerprinted as evidence for this case.
	Inputs []string `json:"inputs,omitempty"`
	// CandidateInputs are checked for stability during a gate, not stored in
	// the baseline capture. A changed candidate is allowed between gate runs.
	CandidateInputs []string `json:"candidate_inputs,omitempty"`
	// IgnorePaths skips JSON paths during json/http comparison. A trailing *
	// matches a prefix, for example "$.data.serverTime" or "$.data.trace*".
	IgnorePaths []string `json:"ignore_paths,omitempty"`
	// SortArrays compares arrays as multisets, which hides incidental row order.
	SortArrays bool `json:"sort_arrays,omitempty"`
	// SortPaths selects arrays that may be compared without regard to order.
	SortPaths []string `json:"sort_paths,omitempty"`
	// CompareHeaders lists HTTP headers to compare (case-insensitive).
	CompareHeaders []string `json:"compare_headers,omitempty"`

	Baseline  Side `json:"baseline"`
	Candidate Side `json:"candidate"`
}

// Mode returns the effective comparator name.
func (c Case) Mode() string {
	if c.Compare == "" {
		return ModeExec
	}
	return c.Compare
}

// Load reads a JSONL case file. Blank lines and lines starting with # are
// ignored.
func Load(root, rel string) ([]Case, error) {
	cases, _, err := LoadWithDigest(root, rel)
	return cases, err
}

// LoadWithDigest hashes exactly the bytes parsed into the returned cases.
// The caller can bind validation and execution to this same snapshot.
func LoadWithDigest(root, rel string) ([]Case, string, error) {
	path := rel
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, rel)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, "", fmt.Errorf("open cases %s: %w", path, err)
	}
	defer f.Close()

	var cases []Case
	seen := map[string]bool{}
	h := sha256.New()
	sc := bufio.NewScanner(io.TeeReader(f, h))
	sc.Buffer(make([]byte, 1024*1024), 8*1024*1024)
	line := 0
	for sc.Scan() {
		line++
		text := strings.TrimSpace(sc.Text())
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		var c Case
		dec := json.NewDecoder(strings.NewReader(text))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&c); err != nil {
			return nil, "", fmt.Errorf("%s:%d: %w", path, line, err)
		}
		if err := dec.Decode(new(any)); err != io.EOF {
			return nil, "", fmt.Errorf("%s:%d: trailing JSON data", path, line)
		}
		if err := c.validate(); err != nil {
			return nil, "", fmt.Errorf("%s:%d: %w", path, line, err)
		}
		if seen[c.ID] {
			return nil, "", fmt.Errorf("%s:%d: duplicate case id %q", path, line, c.ID)
		}
		seen[c.ID] = true
		cases = append(cases, c)
	}
	if err := sc.Err(); err != nil {
		return nil, "", fmt.Errorf("read cases %s: %w", path, err)
	}
	if len(cases) == 0 {
		return nil, "", fmt.Errorf("%s: no cases", path)
	}
	return cases, hex.EncodeToString(h.Sum(nil)), nil
}

func (c Case) validate() error {
	if !identifier.Valid(c.ID) {
		return fmt.Errorf("case id must contain only letters, digits, dot, dash or underscore")
	}
	switch c.Compare {
	case "", ModeExec, ModeJSON, ModeFrame, ModeImage, ModeHTTP:
	default:
		return fmt.Errorf("case %q: unknown compare mode %q", c.ID, c.Compare)
	}
	if c.AdapterContract != "" {
		if c.AdapterContract != "java-oracle-v1" || c.Mode() != ModeJSON || !c.RequireExitZero || len(c.IgnorePaths) != 0 || len(c.SortPaths) != 0 || c.SortArrays {
			return fmt.Errorf("case %q: invalid Java adapter contract or comparison options", c.ID)
		}
	}
	if c.TimeoutMS < 0 || int64(c.TimeoutMS) > MaxTimeoutMS {
		return fmt.Errorf("case %q: timeout_ms must be between 0 and %d", c.ID, MaxTimeoutMS)
	}
	if n := c.stdinSources(); n > 1 {
		return fmt.Errorf("case %q: set only one of stdin, stdin_file, stdin_hex, stdin_base64", c.ID)
	}
	for name, paths := range map[string][]string{"ignore_paths": c.IgnorePaths, "sort_paths": c.SortPaths} {
		for _, p := range paths {
			if !strings.HasPrefix(p, "$") || strings.Count(p, "*") > 1 || (strings.Contains(p, "*") && !strings.HasSuffix(p, "*")) {
				return fmt.Errorf("case %q: invalid %s path", c.ID, name)
			}
		}
	}

	if len(c.AllowNonzeroReason) > 500 || (c.AllowNonzeroReason != "" && strings.TrimSpace(c.AllowNonzeroReason) == "") || (c.RequireExitZero && c.AllowNonzeroReason != "") {
		return fmt.Errorf("case %q: invalid nonzero exit policy", c.ID)
	}
	if c.Mode() == ModeHTTP && c.AllowNonzeroReason != "" {
		return fmt.Errorf("case %q: nonzero exit policy applies only to commands", c.ID)
	}
	if c.Mode() == ModeHTTP {
		if c.RequireExitZero {
			return fmt.Errorf("case %q: require_exit_zero applies only to commands", c.ID)
		}
		if c.Baseline.HTTP == nil || c.Candidate.HTTP == nil {
			return fmt.Errorf("case %q: http mode requires baseline.http and candidate.http", c.ID)
		}
		if len(c.Baseline.Argv) > 0 || len(c.Candidate.Argv) > 0 {
			return fmt.Errorf("case %q: http mode does not take argv", c.ID)
		}
		if c.stdinSources() > 0 {
			return fmt.Errorf("case %q: http mode does not take stdin", c.ID)
		}
		if err := c.Baseline.HTTP.validate(); err != nil {
			return fmt.Errorf("case %q baseline: %w", c.ID, err)
		}
		if err := c.Candidate.HTTP.validate(); err != nil {
			return fmt.Errorf("case %q candidate: %w", c.ID, err)
		}
		return nil
	}

	if c.Baseline.HTTP != nil || c.Candidate.HTTP != nil {
		return fmt.Errorf("case %q: http request set without compare: http", c.ID)
	}
	if len(c.Baseline.Argv) == 0 {
		return fmt.Errorf("case %q: baseline.argv is required", c.ID)
	}
	if len(c.Candidate.Argv) == 0 {
		return fmt.Errorf("case %q: candidate.argv is required", c.ID)
	}
	return nil
}

func (c Case) stdinSources() int {
	n := 0
	for _, v := range []string{c.Stdin, c.StdinFile, c.StdinHex, c.StdinBase64} {
		if v != "" {
			n++
		}
	}
	return n
}

// StdinBytes resolves the case's stdin source into bytes.
func (c Case) StdinBytes(root string) ([]byte, error) {
	switch {
	case c.StdinFile != "":
		path := c.StdinFile
		if !filepath.IsAbs(path) {
			path = filepath.Join(root, path)
		}
		info, err := os.Stat(path)
		if err != nil {
			return nil, fmt.Errorf("stdin_file: %w", err)
		}
		if !info.Mode().IsRegular() || info.Size() > MaxStdin {
			return nil, fmt.Errorf("stdin_file must be a regular file of at most %d bytes", MaxStdin)
		}
		f, err := os.Open(path)
		if err != nil {
			return nil, fmt.Errorf("stdin_file: %w", err)
		}
		defer f.Close()
		data, err := io.ReadAll(io.LimitReader(f, MaxStdin+1))
		if err != nil {
			return nil, fmt.Errorf("stdin_file: %w", err)
		}
		if len(data) > MaxStdin {
			return nil, fmt.Errorf("stdin_file exceeds %d-byte limit", MaxStdin)
		}
		return data, nil
	case c.StdinHex != "":
		clean := strings.NewReplacer(" ", "", ":", "", "_", "", "\n", "", "\t", "", "\r", "").Replace(c.StdinHex)
		data, err := hex.DecodeString(clean)
		if err != nil {
			return nil, fmt.Errorf("stdin_hex: %w", err)
		}
		return data, nil
	case c.StdinBase64 != "":
		clean := strings.Map(func(r rune) rune {
			if r == ' ' || r == '\n' || r == '\t' || r == '\r' {
				return -1
			}
			return r
		}, c.StdinBase64)
		data, err := base64.StdEncoding.DecodeString(clean)
		if err != nil {
			data, err = base64.RawStdEncoding.DecodeString(clean)
		}
		if err != nil {
			return nil, fmt.Errorf("stdin_base64: %w", err)
		}
		return data, nil
	case c.Stdin != "":
		return []byte(c.Stdin), nil
	default:
		return nil, nil
	}
}

func (r *HTTPRequest) validate() error {
	if r.URL == "" {
		return fmt.Errorf("http.url is required")
	}
	u, err := url.Parse(r.URL)
	if err != nil {
		return fmt.Errorf("http.url: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("http.url scheme must be http or https")
	}
	if u.Host == "" {
		return fmt.Errorf("http.url must include a host")
	}
	return nil
}
