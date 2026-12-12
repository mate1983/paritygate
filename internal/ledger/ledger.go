// Package ledger presents the manifest as a source-to-target work inventory.
// It does not claim that any unit has run or that discovered work is complete.
package ledger

import (
	"fmt"
	"io"
	"strings"

	"github.com/mate1983/paritygate/internal/manifest"
)

type Entry struct {
	manifest.Unit
	Status string `json:"status"`
}

// Entries reports static scope and NOT_RUN, not cached or inferred pass states.
func Entries(units []manifest.Unit) []Entry {
	out := make([]Entry, 0, len(units))
	for _, u := range units {
		state := "NOT_RUN"
		switch u.EffectiveScope() {
		case "pending":
			state = "PENDING_SCOPE"
		case "excluded":
			state = "EXCLUDED"
		}
		out = append(out, Entry{Unit: u, Status: state})
	}
	return out
}

// References formats declared metadata, not a claim that paths exist or match.
func References(refs []manifest.Reference) string {
	var out []string
	for _, r := range refs {
		name := r.Repository
		if name == "" {
			name = "repository unknown"
		}
		if r.Revision != "" {
			name += "@" + r.Revision
		} else {
			name += "@revision unknown"
		}
		if len(r.Paths) > 0 {
			name += ": " + strings.Join(r.Paths, ", ")
		}
		out = append(out, name)
	}
	if len(out) == 0 {
		return "not specified"
	}
	return strings.Join(out, "; ")
}

func Escape(s string) string {
	s = strings.ReplaceAll(s, "|", "\\|")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.ReplaceAll(s, "\r", " ")
}

// Print writes a Markdown inventory. No test execution occurs here.
func Print(w io.Writer, entries []Entry) {
	fmt.Fprint(w, "# Parity ledger\n\nInventory only; no case was run by this command.\n\n")
	fmt.Fprintln(w, "| Unit | Kind | Title | Component | Scope | Status | Sources | Targets | Dependencies | Cases | Reason |")
	fmt.Fprintln(w, "|---|---|---|---|---|---|---|---|---|---|---|")
	for _, e := range entries {
		fmt.Fprintf(w, "| %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s |\n",
			Escape(e.ID), Escape(e.EffectiveKind()), Escape(e.Title), Escape(e.Component), Escape(e.EffectiveScope()), e.Status,
			Escape(References(e.Sources)), Escape(References(e.Targets)),
			Escape(strings.Join(e.Deps, ", ")), Escape(e.Cases), Escape(e.Reason))
	}
}
