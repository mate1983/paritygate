// Package casefile loads the JSONL case files referenced by units.
package casefile

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Side is one command to run: the baseline (original) or the candidate (port).
type Side struct {
	Argv []string `json:"argv"`
	Dir  string   `json:"dir,omitempty"`
	Env  []string `json:"env,omitempty"`
}

// Case is one recorded input that both sides must agree on.
type Case struct {
	ID        string   `json:"id"`
	Compare   string   `json:"compare,omitempty"` // exec (default) or json
	Stdin     string   `json:"stdin,omitempty"`
	TimeoutMS int      `json:"timeout_ms,omitempty"`
	Inputs    []string `json:"inputs,omitempty"`
	Baseline  Side     `json:"baseline"`
	Candidate Side     `json:"candidate"`
}

// Mode returns the effective comparator name.
func (c Case) Mode() string {
	if c.Compare == "" {
		return "exec"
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
	if len(c.Baseline.Argv) == 0 {
		return fmt.Errorf("case %q: baseline.argv is required", c.ID)
	}
	if len(c.Candidate.Argv) == 0 {
		return fmt.Errorf("case %q: candidate.argv is required", c.ID)
	}
	switch c.Compare {
	case "", "exec", "json":
	default:
		return fmt.Errorf("case %q: unknown compare mode %q", c.ID, c.Compare)
	}
	if c.TimeoutMS < 0 {
		return fmt.Errorf("case %q: timeout_ms must be >= 0", c.ID)
	}
	return nil
}
