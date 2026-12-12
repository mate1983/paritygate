// Package record stores captured baseline outcomes for offline replay.
package record

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mate1983/paritygate/internal/fetch"
	"github.com/mate1983/paritygate/internal/identifier"
	"github.com/mate1983/paritygate/internal/privatefile"
	"github.com/mate1983/paritygate/internal/run"
)

// Version is the on-disk capture format version.
const Version = 2

// Capture is one unit's recorded baselines, keyed by case id.
type Capture struct {
	Version    int                    `json:"version"`
	Unit       string                 `json:"unit"`
	CapturedAt time.Time              `json:"captured_at"`
	Inputs     map[string]string      `json:"inputs,omitempty"`
	Cases      map[string]CaseCapture `json:"cases"`
}

// CaseCapture is one side's recorded outcome.
type CaseCapture struct {
	Kind      string              `json:"kind"` // exec or http
	ExitCode  int                 `json:"exit_code,omitempty"`
	StdoutB64 string              `json:"stdout_b64,omitempty"`
	StderrB64 string              `json:"stderr_b64,omitempty"`
	Status    int                 `json:"status,omitempty"`
	Header    map[string][]string `json:"header,omitempty"`
	BodyB64   string              `json:"body_b64,omitempty"`
	Error     string              `json:"error,omitempty"`
}

// Path returns the per-unit capture file.
func Path(root, unitID string) string {
	return filepath.Join(root, ".parity", "captured", safeName(unitID)+".json")
}

// Load reads a unit capture. A missing file is reported as an error wrapping
// os.ErrNotExist.
func Load(root, unitID string) (*Capture, error) {
	if !identifier.Valid(unitID) {
		return nil, fmt.Errorf("invalid unit id")
	}
	data, err := os.ReadFile(Path(root, unitID))
	if err != nil {
		return nil, err
	}
	var c Capture
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("parse capture for %s: %w", unitID, err)
	}
	if c.Version != Version {
		return nil, fmt.Errorf("capture for %s has version %d, want %d; capture the baseline again", unitID, c.Version, Version)
	}
	if c.Unit != unitID {
		return nil, fmt.Errorf("capture unit does not match requested unit; capture the baseline again")
	}
	return &c, nil
}

// Save writes a unit capture.
func Save(root string, c *Capture) error {
	if c == nil || !identifier.Valid(c.Unit) {
		return fmt.Errorf("invalid capture unit id")
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	if err := privatefile.Write(root, "captured", safeName(c.Unit)+".json", append(data, '\n')); err != nil {
		return fmt.Errorf("write capture for %s: %w", c.Unit, err)
	}
	return nil
}

// FromExec converts a command result to a capture.
func FromExec(r run.Result) CaseCapture {
	c := CaseCapture{
		Kind:      "exec",
		ExitCode:  r.ExitCode,
		StdoutB64: base64.StdEncoding.EncodeToString(r.Stdout),
		StderrB64: base64.StdEncoding.EncodeToString(r.Stderr),
	}
	if r.Err != nil {
		c.Error = r.Err.Error()
	}
	return c
}

// ExecResult converts a capture back to a command result.
func (c CaseCapture) ExecResult() (run.Result, error) {
	if c.Kind != "exec" {
		return run.Result{}, fmt.Errorf("captured case is %q, want exec", c.Kind)
	}
	stdout, err := decode(c.StdoutB64)
	if err != nil {
		return run.Result{}, fmt.Errorf("decode stdout: %w", err)
	}
	stderr, err := decode(c.StderrB64)
	if err != nil {
		return run.Result{}, fmt.Errorf("decode stderr: %w", err)
	}
	res := run.Result{Stdout: stdout, Stderr: stderr, ExitCode: c.ExitCode}
	if c.Error != "" {
		res.Err = fmt.Errorf("%s", c.Error)
	}
	return res, nil
}

// FromHTTP converts a response to a capture.
func FromHTTP(r fetch.Response) CaseCapture {
	c := CaseCapture{
		Kind:    "http",
		Status:  r.Status,
		Header:  r.Header,
		BodyB64: base64.StdEncoding.EncodeToString(r.Body),
	}
	if r.Err != nil {
		c.Error = r.Err.Error()
	}
	return c
}

// HTTPResult converts a capture back to a response.
func (c CaseCapture) HTTPResult() (fetch.Response, error) {
	if c.Kind != "http" {
		return fetch.Response{}, fmt.Errorf("captured case is %q, want http", c.Kind)
	}
	body, err := decode(c.BodyB64)
	if err != nil {
		return fetch.Response{}, fmt.Errorf("decode body: %w", err)
	}
	res := fetch.Response{Status: c.Status, Header: c.Header, Body: body}
	if c.Error != "" {
		res.Err = fmt.Errorf("%s", c.Error)
	}
	return res, nil
}

func decode(s string) ([]byte, error) {
	if s == "" {
		return nil, nil
	}
	return base64.StdEncoding.DecodeString(s)
}

func safeName(id string) string {
	return strings.NewReplacer("/", "_", "\\", "_", "..", "_", " ", "_").Replace(id)
}
