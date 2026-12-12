// Package evidence stores input fingerprints so a gate can detect stale
// recordings.
package evidence

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/mate1983/paritygate/internal/casefile"
	"github.com/mate1983/paritygate/internal/manifest"
	"github.com/mate1983/paritygate/internal/privatefile"
)

// Fingerprints binds a capture to its baseline definition, comparison rules,
// explicit inputs and stdin_file. Candidate commands are deliberately excluded:
// they may evolve while a fixed baseline is replayed.
func Fingerprints(root string, unit manifest.Unit, cases []casefile.Case) (map[string]string, error) {
	out := map[string]string{}
	for _, c := range cases {
		definition := struct {
			ID                 string               `json:"id"`
			Compare            string               `json:"compare"`
			AdapterContract    string               `json:"adapter_contract,omitempty"`
			Stdin              string               `json:"stdin"`
			StdinFile          string               `json:"stdin_file"`
			StdinHex           string               `json:"stdin_hex"`
			StdinBase64        string               `json:"stdin_base64"`
			TimeoutMS          int                  `json:"timeout_ms"`
			RequireExitZero    bool                 `json:"require_exit_zero,omitempty"`
			AllowNonzeroReason string               `json:"allow_nonzero_reason,omitempty"`
			Inputs             []string             `json:"inputs"`
			IgnorePaths        []string             `json:"ignore_paths"`
			SortArrays         bool                 `json:"sort_arrays"`
			SortPaths          []string             `json:"sort_paths"`
			CompareHeaders     []string             `json:"compare_headers"`
			Baseline           casefile.Side        `json:"baseline"`
			Sources            []manifest.Reference `json:"sources"`
		}{c.ID, c.Compare, c.AdapterContract, c.Stdin, c.StdinFile, c.StdinHex, c.StdinBase64, c.TimeoutMS, c.RequireExitZero, c.AllowNonzeroReason, c.Inputs, c.IgnorePaths, c.SortArrays, c.SortPaths, c.CompareHeaders, c.Baseline, unit.Sources}
		data, err := json.Marshal(definition)
		if err != nil {
			return nil, fmt.Errorf("fingerprint case %q: %w", c.ID, err)
		}
		sum := sha256.Sum256(data)
		out[c.ID+"|@definition"] = hex.EncodeToString(sum[:])
		if c.StdinFile != "" {
			if err := fingerprintFile(out, root, c.ID, "@stdin:"+c.StdinFile, c.StdinFile, casefile.MaxStdin); err != nil {
				return nil, err
			}
		}
		for _, input := range c.Inputs {
			if err := fingerprintFile(out, root, c.ID, "@input:"+input, input, 0); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

func fingerprintFile(out map[string]string, root, id, key, input string, maxSize int64) error {
	path := input
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, input)
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("case %q input %s: %w", id, input, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("case %q input %s is not a regular file", id, input)
	}
	if maxSize > 0 && info.Size() > maxSize {
		return fmt.Errorf("case %q input %s exceeds %d-byte limit", id, input, maxSize)
	}
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("case %q input %s: %w", id, input, err)
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return fmt.Errorf("case %q input %s: %w", id, input, err)
	}
	out[id+"|"+key] = hex.EncodeToString(h.Sum(nil))
	return nil
}

// CandidateFingerprints checks files used by the current candidate. They are
// deliberately not part of the fixed baseline capture.
func CandidateFingerprints(root string, cases []casefile.Case) (map[string]string, error) {
	out := map[string]string{}
	for _, c := range cases {
		for _, input := range c.CandidateInputs {
			if err := fingerprintFile(out, root, c.ID, "@candidate:"+input, input, 0); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// Path returns the per-unit evidence file.
func Path(root, unitID string) string {
	return filepath.Join(root, ".parity", "evidence", safeName(unitID)+".json")
}

// Load reads stored fingerprints for a unit. A missing file is not an error.
func Load(root, unitID string) (map[string]string, error) {
	data, err := os.ReadFile(Path(root, unitID))
	if os.IsNotExist(err) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read evidence for %s: %w", unitID, err)
	}
	var stored map[string]string
	if err := json.Unmarshal(data, &stored); err != nil {
		return nil, fmt.Errorf("parse evidence for %s: %w", unitID, err)
	}
	return stored, nil
}

// Save writes fingerprints for a unit.
func Save(root, unitID string, fingerprints map[string]string) error {
	data, err := json.MarshalIndent(fingerprints, "", "  ")
	if err != nil {
		return err
	}
	if err := privatefile.Write(root, "evidence", safeName(unitID)+".json", append(data, '\n')); err != nil {
		return fmt.Errorf("write evidence for %s: %w", unitID, err)
	}
	return nil
}

// StaleCapture checks both directions. Offline replay must not accept a missing,
// added, removed or changed fingerprint from the immutable capture.
func StaleCapture(stored, current map[string]string) map[string]string {
	out := map[string]string{}
	for key, hash := range current {
		if old, ok := stored[key]; !ok || old != hash {
			id, input, _ := strings.Cut(key, "|")
			out[id] = input
		}
	}
	for key := range stored {
		if _, ok := current[key]; !ok {
			id, input, _ := strings.Cut(key, "|")
			out[id] = input
		}
	}
	return out
}

// Stale reports inputs whose stored fingerprint differs from the current one.
// Inputs that were never recorded are not stale.
func Stale(stored, current map[string]string) map[string]string {
	out := map[string]string{}
	for key, hash := range current {
		if old, ok := stored[key]; ok && old != hash {
			caseID, input, _ := strings.Cut(key, "|")
			if _, seen := out[caseID]; !seen {
				out[caseID] = input
			}
		}
	}
	return out
}

func safeName(id string) string {
	return strings.NewReplacer("/", "_", "\\", "_", "..", "_", " ", "_").Replace(id)
}
