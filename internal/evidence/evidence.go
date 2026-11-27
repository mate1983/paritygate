// Package evidence stores input fingerprints so a gate can detect stale
// recordings.
package evidence

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/mate1983/paritygate/internal/casefile"
)

// Fingerprints hashes every input referenced by cases. Keys are caseID|input.
func Fingerprints(root string, cases []casefile.Case) (map[string]string, error) {
	out := map[string]string{}
	for _, c := range cases {
		for _, input := range c.Inputs {
			path := input
			if !filepath.IsAbs(path) {
				path = filepath.Join(root, input)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return nil, fmt.Errorf("case %q input %s: %w", c.ID, input, err)
			}
			sum := sha256.Sum256(data)
			out[c.ID+"|"+input] = hex.EncodeToString(sum[:])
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
	path := Path(root, unitID)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create evidence dir: %w", err)
	}
	data, err := json.MarshalIndent(fingerprints, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, append(data, '\n'), 0o644); err != nil {
		return fmt.Errorf("write evidence for %s: %w", unitID, err)
	}
	return nil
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
