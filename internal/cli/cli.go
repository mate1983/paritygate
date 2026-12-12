// Package cli implements the parity command line.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/mate1983/paritygate/internal/capture"
	"github.com/mate1983/paritygate/internal/doctor"
	"github.com/mate1983/paritygate/internal/gate"
	"github.com/mate1983/paritygate/internal/ledger"
	"github.com/mate1983/paritygate/internal/manifest"
	"github.com/mate1983/paritygate/internal/mcp"
	"github.com/mate1983/paritygate/internal/runbundle"
	"github.com/mate1983/paritygate/internal/runtimecheck"
	"github.com/mate1983/paritygate/internal/scaffold"
	"github.com/mate1983/paritygate/internal/version"
)

// Version is the tool version.
const Version = version.Number

const usage = `paritygate compares selected behaviors of an original and a port using explicit cases.

Usage:
  parity init    [--root DIR] [--force]
  parity units   [--root DIR] [--config FILE] [--json]
  parity ledger  [--root DIR] [--config FILE] [--json]
  parity java-inventory [--root DIR] [--java PATH] [--javac PATH] [--timeout SECONDS]
  parity artifact-digest --path FILE_OR_DIR
  parity capture [--root DIR] [--config FILE] [--unit ID ...]
  parity gate    [--root DIR] [--config FILE] [--unit ID ... | --full] [--feature ID] [--runtime-contract FILE] [--run-evidence DIR] [--test-evidence DIR] [--report] [--require-provenance] [--refresh-evidence] [--no-evidence-write] [--offline]
  parity tests   [--root DIR] [--config FILE] [--runtime-contract FILE] [--test-input FILE ...] [--min N] [--timeout SECONDS] [--evidence-dir DIR] -- COMMAND ... {report}
  parity verify-tests --dir DIR --runtime-contract FILE [--root DIR] [--config FILE]
  parity verify-run --dir DIR --runtime-contract FILE [--root DIR] [--config FILE]
  parity doctor  [--root DIR] [--config FILE]
  parity mcp     [--root DIR] [--config FILE]
  parity version
  parity help

Gate exit codes:
  0  at least one selected unit ran and all selected in-scope cases matched
  1  at least one case differs
  2  invalid input, missing or stale evidence, or a case did not run
`

// Run executes one invocation and returns the process exit code.
func Run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stdout, usage)
		return gate.ExitPass
	}
	switch args[0] {
	case "init":
		return cmdInit(args[1:], stdout, stderr)
	case "units":
		return cmdUnits(args[1:], stdout, stderr)
	case "ledger":
		return cmdLedger(args[1:], stdout, stderr)
	case "java-inventory":
		return cmdJavaInventory(args[1:], stdout, stderr)
	case "artifact-digest":
		return cmdArtifactDigest(args[1:], stdout, stderr)
	case "capture":
		return cmdCapture(args[1:], stdout, stderr)
	case "gate":
		return cmdGate(args[1:], stdout, stderr)
	case "tests":
		return cmdTests(args[1:], stdout, stderr)
	case "verify-tests":
		return cmdVerifyTests(args[1:], stdout, stderr)
	case "verify-run":
		return cmdVerifyRun(args[1:], stdout, stderr)
	case "doctor":
		return cmdDoctor(args[1:], stdout, stderr)
	case "mcp":
		return cmdMCP(args[1:], stdout, stderr)
	case "version", "--version":
		fmt.Fprintf(stdout, "parity %s\n", Version)
		return gate.ExitPass
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return gate.ExitPass
	default:
		fmt.Fprintf(stderr, "parity: unknown command %q\n\n%s", args[0], usage)
		return gate.ExitBroken
	}
}

func cmdLedger(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("ledger", stderr)
	root := fs.String("root", ".", "project root")
	config := fs.String("config", "parity.yaml", "manifest path")
	asJSON := fs.Bool("json", false, "print JSON")
	if code, ok := parse(fs, args, stdout); !ok {
		return code
	}
	m, _, err := manifest.Load(*root, *config)
	if err != nil {
		fmt.Fprintf(stderr, "parity: %v\n", err)
		return gate.ExitBroken
	}
	units, err := m.Select(nil)
	if err != nil {
		fmt.Fprintf(stderr, "parity: %v\n", err)
		return gate.ExitBroken
	}
	entries := ledger.Entries(units)
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(entries); err != nil {
			fmt.Fprintf(stderr, "parity: %v\n", err)
			return gate.ExitBroken
		}
	} else {
		ledger.Print(stdout, entries)
	}
	return gate.ExitPass
}

type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }

func (s *stringList) Set(v string) error {
	*s = append(*s, v)
	return nil
}

func newFlagSet(name string, stderr io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	return fs
}

func parse(fs *flag.FlagSet, args []string, stdout io.Writer) (int, bool) {
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(stdout, usage)
			return gate.ExitPass, false
		}
		return gate.ExitBroken, false
	}
	return 0, true
}

func cmdInit(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("init", stderr)
	root := fs.String("root", ".", "project root")
	force := fs.Bool("force", false, "overwrite an existing parity.yaml")
	if code, ok := parse(fs, args, stdout); !ok {
		return code
	}
	if err := scaffold.Init(*root, *force, stdout); err != nil {
		fmt.Fprintf(stderr, "parity: %v\n", err)
		return gate.ExitBroken
	}
	return gate.ExitPass
}

func cmdUnits(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("units", stderr)
	root := fs.String("root", ".", "project root")
	config := fs.String("config", "parity.yaml", "manifest path")
	asJSON := fs.Bool("json", false, "print JSON")
	if code, ok := parse(fs, args, stdout); !ok {
		return code
	}
	m, _, err := manifest.Load(*root, *config)
	if err != nil {
		fmt.Fprintf(stderr, "parity: %v\n", err)
		return gate.ExitBroken
	}
	ordered, err := m.Select(nil)
	if err != nil {
		fmt.Fprintf(stderr, "parity: %v\n", err)
		return gate.ExitBroken
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(ordered); err != nil {
			fmt.Fprintf(stderr, "parity: %v\n", err)
			return gate.ExitBroken
		}
		return gate.ExitPass
	}
	for i, u := range ordered {
		title := ""
		if u.Title != "" {
			title = "  " + u.Title
		}
		deps := ""
		if len(u.Deps) > 0 {
			deps = "  deps=" + strings.Join(u.Deps, ",")
		}
		fmt.Fprintf(stdout, "%d. %-28s%s%s\n", i+1, u.ID, title, deps)
	}
	return gate.ExitPass
}

func cmdCapture(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("capture", stderr)
	root := fs.String("root", ".", "project root")
	config := fs.String("config", "parity.yaml", "manifest path")
	var units stringList
	fs.Var(&units, "unit", "unit id to capture (repeatable; default: all)")
	if code, ok := parse(fs, args, stdout); !ok {
		return code
	}
	m, _, err := manifest.Load(*root, *config)
	if err != nil {
		fmt.Fprintf(stderr, "parity: %v\n", err)
		return gate.ExitBroken
	}
	selected, err := m.Select(units)
	if err != nil {
		fmt.Fprintf(stderr, "parity: %v\n", err)
		return gate.ExitBroken
	}
	if len(selected) == 0 {
		fmt.Fprintln(stderr, "no units to capture")
		return gate.ExitBroken
	}
	sum := capture.Run(*root, selected)
	capture.Print(stdout, sum)
	return sum.Exit
}

func cmdGate(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("gate", stderr)
	root := fs.String("root", ".", "project root")
	config := fs.String("config", "parity.yaml", "manifest path")
	var units stringList
	fs.Var(&units, "unit", "unit id to gate (repeatable; default: all)")
	report := fs.Bool("report", false, "write parity-report.md and mismatches.jsonl")
	provenance := fs.Bool("require-provenance", false, "require source and target repositories, revisions and paths")
	refresh := fs.Bool("refresh-evidence", false, "accept changed input fingerprints")
	offline := fs.Bool("offline", false, "compare against captured baselines instead of running them")
	noEvidenceWrite := fs.Bool("no-evidence-write", false, "do not modify the baseline evidence cache")
	full := fs.Bool("full", false, "require all declared units including excluded scopes")
	feature := fs.String("feature", "", "close the named feature using its complete declared state contract (requires --full)")
	runtimeContract := fs.String("runtime-contract", "", "verify declared HTTP or process identities before and after the gate")
	runEvidenceDir := fs.String("run-evidence", "", "write a new owner-only invocation evidence bundle")
	testEvidenceDir := fs.String("test-evidence", "", "verify a fresh nonempty test run against the same inputs")
	if code, ok := parse(fs, args, stdout); !ok {
		return code
	}
	if *noEvidenceWrite && *refresh {
		fmt.Fprintln(stderr, "parity: --no-evidence-write cannot refresh baseline evidence")
		return gate.ExitBroken
	}
	if *testEvidenceDir != "" && *runEvidenceDir == "" {
		fmt.Fprintln(stderr, "parity: --test-evidence requires --run-evidence")
		return gate.ExitBroken
	}
	if *full && len(units) != 0 {
		fmt.Fprintln(stderr, "parity: --full cannot be combined with --unit")
		return gate.ExitBroken
	}
	if *feature != "" && !*full {
		fmt.Fprintln(stderr, "parity: --feature requires --full")
		return gate.ExitBroken
	}
	if *full && *runtimeContract == "" {
		fmt.Fprintln(stderr, "parity: --full requires an explicit runtime contract")
		return gate.ExitBroken
	}
	if *full && (*runEvidenceDir == "" || *testEvidenceDir == "") {
		fmt.Fprintln(stderr, "parity: --full requires --run-evidence and --test-evidence")
		return gate.ExitBroken
	}

	var checker *runtimecheck.Checker
	if *runtimeContract != "" {
		var err error
		checker, err = runtimecheck.Load(*runtimeContract)
		if err != nil {
			fmt.Fprintln(stderr, "parity: invalid runtime contract:", err)
			return gate.ExitBroken
		}
		if *full && !checker.HasBinding() {
			fmt.Fprintln(stderr, "parity: --full requires bound runtime probes or process commands")
			return gate.ExitBroken
		}
	}
	m, manifestPath, manifestDigest, err := manifest.LoadWithDigest(*root, *config)
	if err != nil {
		fmt.Fprintf(stderr, "parity: %v\n", err)
		return gate.ExitBroken
	}
	if *feature != "" && (m.Feature == nil || m.Feature.ID != *feature) {
		fmt.Fprintln(stderr, "parity: --feature does not match the manifest feature contract")
		return gate.ExitBroken
	}
	selected, err := m.Select(units)
	if err != nil {
		fmt.Fprintf(stderr, "parity: %v\n", err)
		return gate.ExitBroken
	}
	if len(selected) == 0 {
		fmt.Fprintln(stderr, "no units to gate")
		return gate.ExitBroken
	}
	var validatedCases map[string]string
	if checker != nil {
		if *offline {
			return invalidBundle(stderr, "runtime contracts cannot bind offline captures")
		}
		validatedCases, err = checker.ValidateUnitsWithDigests(*root, selected)
		if err != nil {
			return invalidBundle(stderr, "case commands do not match the runtime contract")
		}
	}
	var allUnits []manifest.Unit
	if *report {
		allUnits, err = m.Select(nil)
		if err != nil {
			fmt.Fprintf(stderr, "parity: %v\n", err)
			return gate.ExitBroken
		}
	}
	var verify func() error
	digest := ""
	var processBindings []runtimecheck.Binding
	if checker != nil {
		verify = checker.Verify
		digest = checker.Digest()
		processBindings = checker.ProcessBindings()
	}
	var requiredTests []string
	if *full && m.Feature != nil {
		requiredTests = m.Feature.RequiredTests
	}
	var before runbundle.Snapshot
	enginePath, pathErr := os.Executable()
	if *runEvidenceDir != "" {
		if pathErr != nil {
			return invalidBundle(stderr, "cannot identify executable")
		}
		var snapErr error
		before, snapErr = runbundle.Take(*root, *config, enginePath, digest, selected)
		if snapErr != nil || before.ManifestSHA256 != manifestDigest || (checker != nil && !runbundle.MatchesCases(before, validatedCases)) {
			return invalidBundle(stderr, "cannot snapshot declared inputs")
		}
		if *testEvidenceDir != "" {
			if err := verifyTestEvidence(*testEvidenceDir, before, *root, requiredTests); err != nil {
				return invalidBundle(stderr, "test evidence is missing, failed or stale")
			}
		}
		if err := os.Mkdir(*runEvidenceDir, 0700); err != nil {
			return invalidBundle(stderr, "run evidence directory must be new")
		}
	}
	currentManifest, hashErr := runbundle.Hash(manifestPath)
	if hashErr != nil || currentManifest != manifestDigest {
		return invalidBundle(stderr, "manifest changed after selection")
	}
	sum := gate.Run(*root, selected, gate.Options{
		Full: *full, VerifyRuntime: verify, RuntimeDigest: digest, ProcessBindings: processBindings,
		ValidatedCaseDigests: validatedCases,
		RefreshEvidence:      *refresh,
		WriteReport:          false,
		RequireProvenance:    *provenance || *full,
		Offline:              *offline,
		NoEvidenceWrite:      *noEvidenceWrite,
		AllUnits:             allUnits,
	})
	if currentManifest, hashErr = runbundle.Hash(manifestPath); hashErr != nil || currentManifest != manifestDigest {
		markInvalid(&sum)
	}
	var after runbundle.Snapshot
	if *runEvidenceDir != "" {
		var snapErr error
		after, snapErr = runbundle.Take(*root, *config, enginePath, digest, selected)
		if snapErr != nil || !sameSnapshot(before, after) {
			markInvalid(&sum)
		}
	}
	if *report {
		if err := gate.WriteReport(*root, sum); err != nil {
			fmt.Fprintln(stderr, "parity: cannot write report")
			markInvalid(&sum)
		}
	}
	if *runEvidenceDir != "" {
		if err := saveRunEvidence(*runEvidenceDir, sum, before, after, *full, *testEvidenceDir, *root, requiredTests); err != nil {
			fmt.Fprintln(stderr, "parity: cannot save run evidence")
			markInvalid(&sum)
			if *report {
				_ = gate.WriteReport(*root, sum)
			}
		}
	}

	gate.Print(stdout, sum)
	return sum.Exit
}

func cmdDoctor(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("doctor", stderr)
	root := fs.String("root", ".", "project root")
	config := fs.String("config", "parity.yaml", "manifest path")
	if code, ok := parse(fs, args, stdout); !ok {
		return code
	}
	m, path, err := manifest.Load(*root, *config)
	if err != nil {
		fmt.Fprintf(stderr, "parity: %v\n", err)
		return gate.ExitBroken
	}
	return doctor.Run(*root, m, path, stdout, stderr)
}

func cmdMCP(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("mcp", stderr)
	root := fs.String("root", ".", "project root")
	config := fs.String("config", "parity.yaml", "manifest path")
	if code, ok := parse(fs, args, stdout); !ok {
		return code
	}
	if _, _, err := manifest.Load(*root, *config); err != nil {
		fmt.Fprintf(stderr, "parity: %v\n", err)
		return gate.ExitBroken
	}
	if err := mcp.Serve(context.Background(), *root, *config, os.Stdin, stdout); err != nil {
		fmt.Fprintf(stderr, "parity: mcp: %v\n", err)
		return gate.ExitBroken
	}
	return gate.ExitPass
}
