package manifest

import (
	"strings"
	"testing"
)

func TestFeatureContractRejectsMissingAndForeignStates(t *testing.T) {
	valid := Manifest{Version: 1, Feature: &FeatureContract{ID: "create", RequiredStates: []string{"dialog", "success"}}, Units: []Unit{
		{ID: "dialog", States: []string{"dialog"}},
		{ID: "success", States: []string{"success"}, Scope: "pending", Reason: "not yet verified"},
	}}
	if err := valid.Validate(); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name   string
		mutate func(*Manifest)
		want   string
	}{
		{"missing", func(m *Manifest) { m.Units = m.Units[:1] }, "no unit for required state"},
		{"foreign", func(m *Manifest) { m.Units[0].States = []string{"other"} }, "undeclared state"},
		{"untagged", func(m *Manifest) { m.Units[0].States = nil }, "must declare states"},
		{"duplicate", func(m *Manifest) { m.Feature.RequiredStates = []string{"dialog", "dialog"} }, "duplicate state"},
		{"empty", func(m *Manifest) { m.Feature.RequiredStates = nil }, "nonempty required_states"},
		{"blank required test", func(m *Manifest) { m.Feature.RequiredTests = []string{""} }, "invalid or duplicate required test"},
		{"duplicate required test", func(m *Manifest) { m.Feature.RequiredTests = []string{"test.one", "test.one"} }, "invalid or duplicate required test"},
		{"whitespace required test", func(m *Manifest) { m.Feature.RequiredTests = []string{" test.one"} }, "invalid or duplicate required test"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := Manifest{Version: 1, Feature: &FeatureContract{ID: valid.Feature.ID, RequiredStates: append([]string(nil), valid.Feature.RequiredStates...)}, Units: append([]Unit(nil), valid.Units...)}
			tc.mutate(&m)
			if err := m.Validate(); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected %q, got %v", tc.want, err)
			}
		})
	}
}
