// Package manifest loads and validates the parity manifest (parity.yaml).
package manifest

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"gopkg.in/yaml.v3"
)

// Manifest is the root document of parity.yaml.
type Manifest struct {
	Version int    `yaml:"version"`
	Units   []Unit `yaml:"units"`
}

// Unit is one behavior being ported, together with the cases that prove it.
type Unit struct {
	ID       string   `yaml:"id"`
	Title    string   `yaml:"title,omitempty"`
	Deps     []string `yaml:"deps,omitempty"`
	Cases    string   `yaml:"cases"`
	Evidence []string `yaml:"evidence,omitempty"`
}

// Load reads the manifest at config (relative to root unless absolute).
func Load(root, config string) (*Manifest, string, error) {
	path := config
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, config)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, path, fmt.Errorf("read manifest %s: %w", path, err)
	}
	var m Manifest
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&m); err != nil {
		return nil, path, fmt.Errorf("parse manifest %s: %w", path, err)
	}
	if err := m.Validate(); err != nil {
		return nil, path, err
	}
	return &m, path, nil
}

// Validate checks identifiers, references and dependency cycles.
func (m *Manifest) Validate() error {
	if m.Version != 1 {
		return fmt.Errorf("unsupported manifest version %d (want 1)", m.Version)
	}
	seen := make(map[string]bool, len(m.Units))
	for i, u := range m.Units {
		if u.ID == "" {
			return fmt.Errorf("unit #%d: id is required", i+1)
		}
		if seen[u.ID] {
			return fmt.Errorf("duplicate unit id %q", u.ID)
		}
		seen[u.ID] = true
		if u.Cases == "" {
			return fmt.Errorf("unit %q: cases file is required", u.ID)
		}
	}
	for _, u := range m.Units {
		for _, d := range u.Deps {
			if !seen[d] {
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

// Select filters the ordered units down to ids. An empty ids slice selects all.
func (m *Manifest) Select(ids []string) ([]Unit, error) {
	ordered, err := m.Order()
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return ordered, nil
	}
	known := make(map[string]bool, len(m.Units))
	for _, u := range m.Units {
		known[u.ID] = true
	}
	want := make(map[string]bool, len(ids))
	for _, id := range ids {
		if !known[id] {
			return nil, fmt.Errorf("unknown unit %q", id)
		}
		want[id] = true
	}
	var out []Unit
	for _, u := range ordered {
		if want[u.ID] {
			out = append(out, u)
		}
	}
	return out, nil
}
