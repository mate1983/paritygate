package manifest

import (
	"strings"
	"testing"
)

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
