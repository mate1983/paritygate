// Package manifest loads and validates the parity manifest (parity.yaml).
package manifest

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/mate1983/paritygate/internal/identifier"
	"gopkg.in/yaml.v3"
)

// Manifest is the root document of parity.yaml.
type Manifest struct {
	Version int              `yaml:"version"`
	Feature *FeatureContract `yaml:"feature,omitempty"`
	Units   []Unit           `yaml:"units"`
}

// FeatureContract declares the states required to close one feature. It cannot
// discover omissions in the author's list; reviewers must assess that list.
type FeatureContract struct {
	ID             string   `yaml:"id"`
	RequiredStates []string `yaml:"required_states"`
	RequiredTests  []string `yaml:"required_tests,omitempty"`
}

// Reference names a source or target repository and relevant paths. Revision
// may be a Git commit, artifact digest or other explicit version identifier.
type Reference struct {
	Repository string   `yaml:"repository,omitempty" json:"repository,omitempty"`
	Revision   string   `yaml:"revision,omitempty" json:"revision,omitempty"`
	Paths      []string `yaml:"paths,omitempty" json:"paths,omitempty"`
}

// Unit is one behavior being ported, together with the cases that prove it.
type Unit struct {
	ID        string      `yaml:"id" json:"id"`
	Kind      string      `yaml:"kind,omitempty" json:"kind,omitempty"`
	Title     string      `yaml:"title,omitempty" json:"title,omitempty"`
	Component string      `yaml:"component,omitempty" json:"component,omitempty"`
	Scope     string      `yaml:"scope,omitempty" json:"scope,omitempty"`
	Reason    string      `yaml:"reason,omitempty" json:"reason,omitempty"`
	Sources   []Reference `yaml:"sources,omitempty" json:"sources,omitempty"`
	Targets   []Reference `yaml:"targets,omitempty" json:"targets,omitempty"`
	Deps      []string    `yaml:"deps,omitempty" json:"deps,omitempty"`
	Cases     string      `yaml:"cases,omitempty" json:"cases,omitempty"`
	Evidence  []string    `yaml:"evidence,omitempty" json:"evidence,omitempty"`
	States    []string    `yaml:"states,omitempty" json:"states,omitempty"`
}

// EffectiveScope preserves the original manifest behavior when scope is absent.
func (u Unit) EffectiveScope() string {
	if u.Scope == "" {
		return "included"
	}
	return u.Scope
}

// EffectiveKind distinguishes behavior units from dependency-only rollups.
func (u Unit) EffectiveKind() string {
	if u.Kind == "" {
		return "behavior"
	}
	return u.Kind
}

// Load reads the manifest at config (relative to root unless absolute).
func Load(root, config string) (*Manifest, string, error) {
	m, path, _, err := LoadWithDigest(root, config)
	return m, path, err
}

// LoadWithDigest hashes the exact manifest bytes that were parsed and selected.
func LoadWithDigest(root, config string) (*Manifest, string, string, error) {
	path := config
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, config)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, path, "", fmt.Errorf("read manifest %s: %w", path, err)
	}
	var m Manifest
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&m); err != nil {
		return nil, path, "", fmt.Errorf("parse manifest %s: %w", path, err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err != nil {
			return nil, path, "", fmt.Errorf("parse manifest %s: %w", path, err)
		}
		return nil, path, "", fmt.Errorf("manifest %s must contain exactly one YAML document", path)
	}
	if err := m.Validate(); err != nil {
		return nil, path, "", err
	}
	sum := sha256.Sum256(data)
	return &m, path, fmt.Sprintf("%x", sum), nil
}

// Validate checks identifiers, references and dependency cycles.
func (m *Manifest) Validate() error {
	if m.Version != 1 {
		return fmt.Errorf("unsupported manifest version %d (want 1)", m.Version)
	}
	if m.Feature != nil {
		if !identifier.Valid(m.Feature.ID) || len(m.Feature.RequiredStates) == 0 {
			return errors.New("feature requires a valid id and nonempty required_states")
		}
		requiredTests := make(map[string]bool, len(m.Feature.RequiredTests))
		for _, name := range m.Feature.RequiredTests {
			if name == "" || strings.TrimSpace(name) != name || len(name) > 512 || requiredTests[name] {
				return fmt.Errorf("feature %q has invalid or duplicate required test %q", m.Feature.ID, name)
			}
			requiredTests[name] = true
		}
		states := make(map[string]bool, len(m.Feature.RequiredStates))
		for _, state := range m.Feature.RequiredStates {
			if !identifier.Valid(state) || states[state] {
				return fmt.Errorf("feature %q has invalid or duplicate state %q", m.Feature.ID, state)
			}
			states[state] = true
		}
		covered := make(map[string]bool, len(states))
		for _, u := range m.Units {
			if u.Kind == "aggregate" {
				if len(u.States) != 0 {
					return fmt.Errorf("aggregate %q cannot claim feature states", u.ID)
				}
				continue
			}
			if len(u.States) == 0 {
				return fmt.Errorf("feature unit %q must declare states", u.ID)
			}
			for _, state := range u.States {
				if !states[state] {
					return fmt.Errorf("feature unit %q references undeclared state %q", u.ID, state)
				}
				covered[state] = true
			}
		}
		for _, state := range m.Feature.RequiredStates {
			if !covered[state] {
				return fmt.Errorf("feature %q has no unit for required state %q", m.Feature.ID, state)
			}
		}
	} else {
		for _, u := range m.Units {
			if len(u.States) != 0 {
				return fmt.Errorf("unit %q declares states without a feature contract", u.ID)
			}
		}
	}
	seen := make(map[string]bool, len(m.Units))
	exact := make(map[string]bool, len(m.Units))
	for i, u := range m.Units {
		if !identifier.Valid(u.ID) {
			return fmt.Errorf("unit #%d: id must contain only letters, digits, dot, dash or underscore", i+1)
		}
		key := strings.ToLower(u.ID)
		if seen[key] {
			return fmt.Errorf("duplicate unit id %q", u.ID)
		}
		seen[key] = true
		exact[u.ID] = true
		switch u.Kind {
		case "":
		case "aggregate":
			if len(u.Deps) == 0 || u.Cases != "" {
				return fmt.Errorf("aggregate %q needs dependencies and cannot declare cases", u.ID)
			}
			deps := make(map[string]bool, len(u.Deps))
			for _, dep := range u.Deps {
				if deps[dep] {
					return fmt.Errorf("aggregate %q repeats dependency %q", u.ID, dep)
				}
				deps[dep] = true
			}
		default:
			return fmt.Errorf("unit %q: unknown kind %q", u.ID, u.Kind)
		}
		switch u.EffectiveScope() {
		case "included":
		case "pending", "excluded":
			if strings.TrimSpace(u.Reason) == "" {
				return fmt.Errorf("unit %q: reason is required for %s scope", u.ID, u.Scope)
			}
		default:
			return fmt.Errorf("unit %q: unknown scope %q", u.ID, u.Scope)
		}
	}
	for _, u := range m.Units {
		for _, d := range u.Deps {
			if !exact[d] {
				return fmt.Errorf("unit %q depends on unknown unit %q", u.ID, d)
			}
		}
	}
	_, err := m.Order()
	return err
}

// Order returns the units in dependency order, keeping manifest order between
// units that do not depend on each other.
func (m *Manifest) Order() ([]Unit, error) {
	index := make(map[string]int, len(m.Units))
	for i, u := range m.Units {
		index[u.ID] = i
	}
	indeg := make([]int, len(m.Units))
	adj := make([][]int, len(m.Units))
	for i, u := range m.Units {
		for _, d := range u.Deps {
			j, ok := index[d]
			if !ok {
				return nil, fmt.Errorf("unit %q depends on unknown unit %q", u.ID, d)
			}
			adj[j] = append(adj[j], i)
			indeg[i]++
		}
	}
	var ready []int
	for i, n := range indeg {
		if n == 0 {
			ready = append(ready, i)
		}
	}
	sort.Ints(ready)
	out := make([]Unit, 0, len(m.Units))
	for len(ready) > 0 {
		i := ready[0]
		ready = ready[1:]
		out = append(out, m.Units[i])
		for _, j := range adj[i] {
			indeg[j]--
			if indeg[j] == 0 {
				ready = append(ready, j)
				sort.Ints(ready)
			}
		}
	}
	if len(out) != len(m.Units) {
		return nil, errors.New("dependency cycle detected")
	}
	return out, nil
}

// Select includes each requested unit and its transitive prerequisites. An
// empty ids slice selects all units.
func (m *Manifest) Select(ids []string) ([]Unit, error) {
	ordered, err := m.Order()
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return ordered, nil
	}
	known := make(map[string]Unit, len(m.Units))
	for _, u := range m.Units {
		known[u.ID] = u
	}
	want := make(map[string]bool, len(ids))
	var include func(string)
	include = func(id string) {
		if want[id] {
			return
		}
		want[id] = true
		for _, dep := range known[id].Deps {
			include(dep)
		}
	}
	for _, id := range ids {
		if _, ok := known[id]; !ok {
			return nil, fmt.Errorf("unknown unit %q", id)
		}
		include(id)
	}
	var out []Unit
	for _, u := range ordered {
		if want[u.ID] {
			out = append(out, u)
		}
	}
	return out, nil
}
