package runbundle

import "testing"

func TestMatchesCasesRejectsMissingChangedOrExtraValidation(t *testing.T) {
	snapshot := Snapshot{Units: []Unit{
		{ID: "a", Scope: "included", CasesSHA256: "hash-a"},
		{ID: "aggregate", Scope: "included"},
		{ID: "pending", Scope: "pending"},
	}}
	if !MatchesCases(snapshot, map[string]string{"a": "hash-a"}) {
		t.Fatal("matching case snapshot rejected")
	}
	for name, digests := range map[string]map[string]string{
		"nil":     nil,
		"missing": {},
		"changed": {"a": "other"},
		"extra":   {"a": "hash-a", "other": "hash-b"},
	} {
		t.Run(name, func(t *testing.T) {
			if MatchesCases(snapshot, digests) {
				t.Fatal("mismatched case snapshot accepted")
			}
		})
	}
}
