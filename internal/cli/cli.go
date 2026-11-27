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
	"github.com/mate1983/paritygate/internal/manifest"
	"github.com/mate1983/paritygate/internal/mcp"
	"github.com/mate1983/paritygate/internal/scaffold"
	"github.com/mate1983/paritygate/internal/version"
)

// Version is the tool version.
const Version = version.Number

const usage = `paritygate proves that a port behaves like the original, one unit at a time.

Usage:
  parity init    [--root DIR] [--force]
  parity units   [--root DIR] [--config FILE] [--json]
  parity capture [--root DIR] [--config FILE] [--unit ID ...]
  parity gate    [--root DIR] [--config FILE] [--unit ID ...] [--report] [--refresh-evidence] [--offline]
  parity doctor  [--root DIR] [--config FILE]
  parity mcp     [--root DIR] [--config FILE]
  parity version
  parity help

Exit codes:
  0  every selected case matched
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
	case "capture":
		return cmdCapture(args[1:], stdout, stderr)
	case "gate":
		return cmdGate(args[1:], stdout, stderr)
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
		fmt.Fprintln(stdout, "no units to capture")
		return gate.ExitPass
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
	refresh := fs.Bool("refresh-evidence", false, "accept changed input fingerprints")
	offline := fs.Bool("offline", false, "compare against captured baselines instead of running them")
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
		fmt.Fprintln(stdout, "no units to gate")
		return gate.ExitPass
	}
	sum := gate.Run(*root, selected, gate.Options{
		RefreshEvidence: *refresh,
		WriteReport:     *report,
		Offline:         *offline,
	})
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
