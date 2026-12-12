package manifest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadRejectsAdditionalYAMLDocuments(t *testing.T) {
	root := t.TempDir()
	data := "version: 1\nunits: []\n---\nversion: 1\nunits:\n  - id: silently-ignored\n"
	if err := os.WriteFile(filepath.Join(root, "parity.yaml"), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Load(root, "parity.yaml"); err == nil {
		t.Fatal("second YAML document was silently ignored")
	}
}

func TestOrderKeepsManifestOrder(t *testing.T) {
	m := &Manifest{Version: 1, Units: []Unit{
		{ID: "c", Deps: []string{"b"}, Cases: "c.jsonl"},
		{ID: "a", Cases: "a.jsonl"},
		{ID: "b", Deps: []string{"a"}, Cases: "b.jsonl"},
	}}
	if err := m.Validate(); err != nil {
		t.Fatal(err)
	}
	ordered, err := m.Order()
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, u := range ordered {
		got = append(got, u.ID)
	}
	if strings.Join(got, ",") != "a,b,c" {
		t.Fatalf("order = %v, want a,b,c", got)
	}
}

func TestCycleIsRejected(t *testing.T) {
	m := &Manifest{Version: 1, Units: []Unit{
		{ID: "a", Deps: []string{"b"}, Cases: "a.jsonl"},
		{ID: "b", Deps: []string{"a"}, Cases: "b.jsonl"},
	}}
	err := m.Validate()
	if err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("err = %v, want cycle", err)
	}
}

func TestUnknownDependencyAndUnit(t *testing.T) {
	m := &Manifest{Version: 1, Units: []Unit{{ID: "a", Deps: []string{"ghost"}, Cases: "a.jsonl"}}}
	if err := m.Validate(); err == nil {
		t.Fatal("want error for unknown dependency")
	}
	good := &Manifest{Version: 1, Units: []Unit{{ID: "a", Cases: "a.jsonl"}}}
	if _, err := good.Select([]string{"missing"}); err == nil {
		t.Fatal("want error for unknown selection")
	}
}

func TestSelectIncludesTransitiveDependencies(t *testing.T) {
	m := &Manifest{Version: 1, Units: []Unit{
		{ID: "c", Deps: []string{"b"}, Cases: "c.jsonl"},
		{ID: "a", Cases: "a.jsonl"},
		{ID: "b", Deps: []string{"a"}, Cases: "b.jsonl"},
	}}
	selected, err := m.Select([]string{"c"})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, u := range selected {
		ids = append(ids, u.ID)
	}
	if strings.Join(ids, ",") != "a,b,c" {
		t.Fatalf("selected = %v, want transitive dependencies in order", ids)
	}
}

func TestUnsafeOrCollidingUnitIDsAreRejected(t *testing.T) {
	for _, ids := range [][]string{{"a/b"}, {"a..b"}, {"alpha", "ALPHA"}} {
		var units []Unit
		for _, id := range ids {
			units = append(units, Unit{ID: id, Cases: "cases.jsonl"})
		}
		if err := (&Manifest{Version: 1, Units: units}).Validate(); err == nil {
			t.Fatalf("accepted unsafe or colliding unit ids: %v", ids)
		}
	}
}

func TestScopeRequiresAnExplanation(t *testing.T) {
	for _, scope := range []string{"pending", "excluded"} {
		m := &Manifest{Version: 1, Units: []Unit{{ID: "x", Scope: scope}}}
		if err := m.Validate(); err == nil {
			t.Fatalf("scope %q accepted without reason", scope)
		}
	}
}
