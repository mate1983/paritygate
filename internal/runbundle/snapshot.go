// Package runbundle binds declared gate inputs, executable and reports to a run.
// Undeclared dependencies and external state require separate verification.
package runbundle

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"github.com/mate1983/paritygate/internal/casefile"
	"github.com/mate1983/paritygate/internal/evidence"
	"github.com/mate1983/paritygate/internal/manifest"
	"io"
	"os"
	"path/filepath"
)

type Unit struct {
	ID          string            `json:"id"`
	Scope       string            `json:"scope"`
	CasesSHA256 string            `json:"casesSha256,omitempty"`
	Baseline    map[string]string `json:"baseline,omitempty"`
	Candidate   map[string]string `json:"candidate,omitempty"`
}
type Snapshot struct {
	ManifestSHA256 string `json:"manifestSha256"`
	EngineSHA256   string `json:"engineSha256"`
	RuntimeSHA256  string `json:"runtimeContractSha256"`
	Units          []Unit `json:"units"`
}

func fileHash(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
func Take(root, config, engine, runtime string, units []manifest.Unit) (Snapshot, error) {
	var s Snapshot
	var err error
	p := config
	if !filepath.IsAbs(p) {
		p = filepath.Join(root, p)
	}
	if s.ManifestSHA256, err = fileHash(p); err != nil {
		return s, err
	}
	if s.EngineSHA256, err = fileHash(engine); err != nil {
		return s, err
	}
	s.RuntimeSHA256 = runtime
	for _, u := range units {
		item := Unit{ID: u.ID, Scope: u.EffectiveScope()}
		if u.EffectiveScope() == "included" && u.Cases != "" {
			var cases []casefile.Case
			if cases, item.CasesSHA256, err = casefile.LoadWithDigest(root, u.Cases); err != nil {
				return s, err
			}
			if item.Baseline, err = evidence.Fingerprints(root, u, cases); err != nil {
				return s, err
			}
			if item.Candidate, err = evidence.CandidateFingerprints(root, cases); err != nil {
				return s, err
			}
		}
		s.Units = append(s.Units, item)
	}
	if len(s.Units) == 0 {
		return s, errors.New("empty unit selection")
	}
	return s, nil
}

// MatchesCases ensures a snapshot contains exactly the case bytes that were
// checked against the runtime contract. Nil is reserved for unbound runs.
func MatchesCases(snapshot Snapshot, digests map[string]string) bool {
	if digests == nil {
		return false
	}
	matched := 0
	for _, unit := range snapshot.Units {
		if unit.CasesSHA256 == "" {
			continue
		}
		want, ok := digests[unit.ID]
		if !ok || want != unit.CasesSHA256 {
			return false
		}
		matched++
	}
	return matched == len(digests)
}

func Hash(path string) (string, error) { return fileHash(path) }
