package cli

import (
	"encoding/json"
	"fmt"
	"github.com/mate1983/paritygate/internal/gate"
	"github.com/mate1983/paritygate/internal/manifest"
	"github.com/mate1983/paritygate/internal/runbundle"
	"github.com/mate1983/paritygate/internal/runtimecheck"
	"io"
	"os"
	"path/filepath"
)

// Verify a bundle's recorded inputs, outputs and runtime again; this does not
// establish undeclared coverage, external database state or manual acceptance.
func cmdVerifyRun(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("verify-run", stderr)
	dir := fs.String("dir", "", "private run evidence directory")
	root := fs.String("root", ".", "project root")
	config := fs.String("config", "parity.yaml", "manifest")
	contract := fs.String("runtime-contract", "", "runtime contract")
	if code, ok := parse(fs, args, stdout); !ok {
		return code
	}
	if *dir == "" || *contract == "" {
		return invalidBundle(stderr, "verify-run requires evidence and runtime contract")
	}
	info, err := os.Lstat(*dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return invalidBundle(stderr, "private run evidence required")
	}
	path := filepath.Join(*dir, "run.json")
	info, err = os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 16<<20 {
		return invalidBundle(stderr, "run evidence is missing")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return gate.ExitBroken
	}
	var ev runEvidence
	if json.Unmarshal(data, &ev) != nil || ev.Version != 1 || ev.RuntimeStatus != "VERIFIED" || !sameSnapshot(ev.Before, ev.After) {
		return invalidBundle(stderr, "run evidence is incomplete or inputs changed")
	}
	for _, name := range []string{"parity-report.md", "mismatches.jsonl"} {
		expected := ev.Reports[name]
		info, err = os.Lstat(filepath.Join(*dir, name))
		if err != nil || !info.Mode().IsRegular() {
			return invalidBundle(stderr, "recorded report missing")
		}
		actual, err := runbundle.Hash(filepath.Join(*dir, name))
		if err != nil || expected == "" || actual != expected {
			return invalidBundle(stderr, "report digest mismatch")
		}
	}
	c, err := runtimecheck.Load(*contract)
	if err != nil || c.Digest() != ev.Before.RuntimeSHA256 || c.Verify() != nil {
		return invalidBundle(stderr, "runtime identity is unavailable or changed")
	}
	m, _, manifestDigest, err := manifest.LoadWithDigest(*root, *config)
	if err != nil {
		return invalidBundle(stderr, "manifest unavailable")
	}
	ids := make([]string, 0, len(ev.Before.Units))
	for _, u := range ev.Before.Units {
		ids = append(ids, u.ID)
	}
	if ev.Full {
		// A full run must still cover every unit in the parsed manifest.
		ids = nil
	}
	units, err := m.Select(ids)
	if err != nil {
		return invalidBundle(stderr, "unit selection changed")
	}
	validatedCases, err := c.ValidateUnitsWithDigests(*root, units)
	if err != nil {
		return invalidBundle(stderr, "case commands do not match the runtime contract")
	}
	exe, err := os.Executable()
	if err != nil {
		return gate.ExitBroken
	}
	now, err := runbundle.Take(*root, *config, exe, c.Digest(), units)
	if err != nil || now.ManifestSHA256 != manifestDigest || !runbundle.MatchesCases(now, validatedCases) || !sameSnapshot(ev.Before, now) {
		return invalidBundle(stderr, "declared inputs or executable changed")
	}
	if ev.Full {
		if err := verifyTestEvidence(filepath.Join(*dir, "tests"), now, *root, requiredTests(m)); err != nil {
			return invalidBundle(stderr, "test evidence incomplete or stale")
		}
		for _, name := range []string{"tests/result.json", "tests/junit.xml"} {
			actual, err := runbundle.Hash(filepath.Join(*dir, name))
			if err != nil || ev.Reports[name] != actual {
				return invalidBundle(stderr, "test evidence digest mismatch")
			}
		}
	}
	fmt.Fprintf(stdout, "run evidence is current; original gate exit: %d\n", ev.Exit)
	if ev.Exit != 0 && ev.Exit != 1 && ev.Exit != 2 {
		return gate.ExitBroken
	}
	return ev.Exit
}

// cmdVerifyTests checks a completed test bundle against current declared inputs
// and the same bound runtime without starting a parity gate.
func cmdVerifyTests(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("verify-tests", stderr)
	dir := fs.String("dir", "", "private test evidence directory")
	root := fs.String("root", ".", "project root")
	config := fs.String("config", "parity.yaml", "manifest")
	contract := fs.String("runtime-contract", "", "runtime contract")
	if code, ok := parse(fs, args, stdout); !ok {
		return code
	}
	if *dir == "" || *contract == "" {
		return invalidBundle(stderr, "verify-tests requires evidence and runtime contract")
	}
	c, err := runtimecheck.Load(*contract)
	if err != nil || !c.HasBinding() || c.Verify() != nil {
		return invalidBundle(stderr, "test runtime identity is unavailable or changed")
	}
	m, _, manifestDigest, err := manifest.LoadWithDigest(*root, *config)
	if err != nil {
		return invalidBundle(stderr, "manifest unavailable")
	}
	units, err := m.Select(nil)
	if err != nil || len(units) == 0 {
		return invalidBundle(stderr, "manifest has no units")
	}
	validatedCases, err := c.ValidateUnitsWithDigests(*root, units)
	if err != nil {
		return invalidBundle(stderr, "case commands do not match the runtime contract")
	}
	exe, err := os.Executable()
	if err != nil {
		return gate.ExitBroken
	}
	snapshot, err := runbundle.Take(*root, *config, exe, c.Digest(), units)
	if err != nil || snapshot.ManifestSHA256 != manifestDigest || !runbundle.MatchesCases(snapshot, validatedCases) {
		return invalidBundle(stderr, "cannot snapshot test inputs")
	}
	if err := verifyTestEvidence(*dir, snapshot, *root, nil); err != nil {
		return invalidBundle(stderr, "test evidence is missing, failed or stale")
	}
	fmt.Fprintln(stdout, "test evidence is current")
	return gate.ExitPass
}

func requiredTests(m *manifest.Manifest) []string {
	if m.Feature == nil {
		return nil
	}
	return m.Feature.RequiredTests
}
