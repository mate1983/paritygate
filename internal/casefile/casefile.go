// Package casefile loads the JSONL case files referenced by units.
package casefile

import (
	"bufio"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// Modes understood by the gate.
const (
	ModeExec  = "exec"
	ModeJSON  = "json"
	ModeFrame = "frame"
	ModeHTTP  = "http"
)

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
	// Compare selects the comparator: exec (default), json, frame or http.
	Compare string `json:"compare,omitempty"`
	// Stdin variants feed the same bytes to both commands. At most one may be set.
	Stdin       string `json:"stdin,omitempty"`
	StdinFile   string `json:"stdin_file,omitempty"`
	StdinHex    string `json:"stdin_hex,omitempty"`
	StdinBase64 string `json:"stdin_base64,omitempty"`
	TimeoutMS   int    `json:"timeout_ms,omitempty"`
	// Inputs are files fingerprinted as evidence for this case.
	Inputs []string `json:"inputs,omitempty"`
	// IgnorePaths skips JSON paths during json/http comparison. A trailing *
	// matches a prefix, for example "$.data.serverTime" or "$.data.trace*".
	IgnorePaths []string `json:"ignore_paths,omitempty"`
	// SortArrays compares arrays as multisets, which hides incidental row order.
	SortArrays bool `json:"sort_arrays,omitempty"`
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
	path := rel
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, rel)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open cases %s: %w", path, err)
	}
	defer f.Close()

	var cases []Case
	seen := map[string]bool{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1024*1024), 8*1024*1024)
	line := 0
	for sc.Scan() {
		line++
		text := strings.TrimSpace(sc.Text())
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		var c Case
		if err := json.Unmarshal([]byte(text), &c); err != nil {
			return nil, fmt.Errorf("%s:%d: %w", path, line, err)
		}
		if err := c.validate(); err != nil {
			return nil, fmt.Errorf("%s:%d: %w", path, line, err)
		}
		if seen[c.ID] {
			return nil, fmt.Errorf("%s:%d: duplicate case id %q", path, line, c.ID)
		}
		seen[c.ID] = true
		cases = append(cases, c)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("read cases %s: %w", path, err)
	}
	if len(cases) == 0 {
		return nil, fmt.Errorf("%s: no cases", path)
	}
	return cases, nil
}

func (c Case) validate() error {
	if c.ID == "" {
		return fmt.Errorf("case id is required")
	}
	switch c.Compare {
	case "", ModeExec, ModeJSON, ModeFrame, ModeHTTP:
	default:
		return fmt.Errorf("case %q: unknown compare mode %q", c.ID, c.Compare)
	}
	if c.TimeoutMS < 0 {
		return fmt.Errorf("case %q: timeout_ms must be >= 0", c.ID)
	}
	if n := c.stdinSources(); n > 1 {
		return fmt.Errorf("case %q: set only one of stdin, stdin_file, stdin_hex, stdin_base64", c.ID)
	}
	for _, p := range c.IgnorePaths {
		if strings.TrimSpace(p) == "" {
			return fmt.Errorf("case %q: ignore_paths entries must not be empty", c.ID)
		}
	}

	if c.Mode() == ModeHTTP {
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
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("stdin_file: %w", err)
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
