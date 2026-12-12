package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"github.com/mate1983/paritygate/internal/casefile"
	"github.com/mate1983/paritygate/internal/gate"
	"github.com/mate1983/paritygate/internal/manifest"
	runpkg "github.com/mate1983/paritygate/internal/run"
	"github.com/mate1983/paritygate/internal/runbundle"
	"github.com/mate1983/paritygate/internal/runtimecheck"
	"github.com/mate1983/paritygate/internal/testreport"
)

const maxJUnit = 16 << 20

func cmdTests(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("tests", flag.ContinueOnError)
	fs.SetOutput(stderr)
	minimum := fs.Int("min", 1, "minimum executed tests")
	evidence := fs.String("evidence-dir", "", "new private directory for the raw report and result")
	timeout := fs.Int("timeout", 600, "timeout in seconds")
	root := fs.String("root", ".", "manifest and command root")
	config := fs.String("config", "", "manifest to bind tests to")
	runtimeContract := fs.String("runtime-contract", "", "verify runtime identity before and after tests")
	var inputNames stringList
	fs.Var(&inputNames, "test-input", "test source or adapter path (repeatable)")
	if err := fs.Parse(args); err != nil {
		return gate.ExitBroken
	}
	argv := fs.Args()
	if *minimum < 1 || *timeout < 1 || *timeout > 3600 || len(argv) == 0 {
		fmt.Fprintln(stderr, "parity: tests needs a command, positive minimum and timeout")
		return gate.ExitBroken
	}
	temp, err := os.MkdirTemp("", "parity-tests-")
	if err != nil {
		fmt.Fprintln(stderr, "parity: cannot create private test directory")
		return gate.ExitBroken
	}
	defer os.RemoveAll(temp)
	report := filepath.Join(temp, "junit.xml")
	replaced := false
	for i, arg := range argv {
		if strings.Contains(arg, "{report}") {
			argv[i] = strings.ReplaceAll(arg, "{report}", report)
			replaced = true
		}
	}
	if !replaced {
		fmt.Fprintln(stderr, "parity: command must write JUnit XML to {report}")
		return gate.ExitBroken
	}
	if *evidence != "" {
		if err := os.Mkdir(*evidence, 0700); err != nil {
			fmt.Fprintln(stderr, "parity: evidence directory must be new")
			return gate.ExitBroken
		}
	}
	var checker *runtimecheck.Checker
	runtimeDigest := ""
	runtimeStatus := "NOT_CHECKED"
	if *runtimeContract != "" {
		var err error
		checker, err = runtimecheck.Load(*runtimeContract)
		if err != nil || checker.Verify() != nil {
			return invalidBundle(stderr, "test runtime identity is unavailable or changed")
		}
		runtimeDigest = checker.Digest()
		runtimeStatus = "FAILED"
	}
	var before, after *runbundle.Snapshot
	var units []manifest.Unit
	engine, engineErr := os.Executable()
	if *config != "" {
		if engineErr != nil {
			return invalidBundle(stderr, "cannot identify executable")
		}
		m, _, manifestDigest, err := manifest.LoadWithDigest(*root, *config)
		if err != nil {
			return invalidBundle(stderr, "cannot load test manifest")
		}
		units, err = m.Select(nil)
		if err != nil {
			return invalidBundle(stderr, "cannot select test manifest")
		}
		var validatedCases map[string]string
		if checker != nil {
			validatedCases, err = checker.ValidateUnitsWithDigests(*root, units)
			if err != nil {
				return invalidBundle(stderr, "case commands do not match the runtime contract")
			}
		}
		snap, err := runbundle.Take(*root, *config, engine, runtimeDigest, units)
		if err != nil || snap.ManifestSHA256 != manifestDigest || (checker != nil && !runbundle.MatchesCases(snap, validatedCases)) {
			return invalidBundle(stderr, "cannot snapshot test inputs")
		}
		before = &snap
	}
	inputsBefore, inputsErr := hashTestInputs(*root, inputNames)
	if inputsErr != nil {
		return invalidBundle(stderr, "cannot snapshot test source")
	}
	result := runpkg.Execute(*root, casefile.Side{Argv: argv}, nil, time.Duration(*timeout)*time.Second)
	inputsAfter, inputsAfterErr := hashTestInputs(*root, inputNames)
	if checker != nil && checker.Verify() == nil {
		runtimeStatus = "VERIFIED"
	}
	if before != nil {
		snap, err := runbundle.Take(*root, *config, engine, runtimeDigest, units)
		if err == nil {
			after = &snap
		}
	}
	_, _ = stdout.Write(result.Stdout)
	_, _ = stderr.Write(result.Stderr)
	info, statErr := os.Lstat(report)
	var data []byte
	var parseErr error
	var counts testreport.Counts
	if statErr != nil || !info.Mode().IsRegular() || info.Size() > maxJUnit {
		parseErr = fmt.Errorf("fresh bounded JUnit report missing")
	} else {
		data, parseErr = os.ReadFile(report)
		if parseErr == nil {
			counts, parseErr = testreport.Parse(bytes.NewReader(data))
		}
	}
	code := gate.ExitPass
	if result.Err != nil {
		code = gate.ExitBroken
	} else if result.ExitCode != 0 {
		code = result.ExitCode
	} else if (checker != nil && runtimeStatus != "VERIFIED") || inputsAfterErr != nil || !reflect.DeepEqual(inputsBefore, inputsAfter) || (before != nil && (after == nil || !sameSnapshot(*before, *after))) || parseErr != nil || counts.Tests < *minimum || counts.Failures > 0 || counts.Errors > 0 || counts.Skipped > 0 {
		code = gate.ExitBroken
	}
	sum := sha256.Sum256(data)
	summary := struct {
		Counts           testreport.Counts   `json:"counts"`
		Minimum          int                 `json:"minimum"`
		ChildExit        int                 `json:"childExit"`
		Exit             int                 `json:"exit"`
		ReportSHA256     string              `json:"reportSha256,omitempty"`
		ReportValid      bool                `json:"reportValid"`
		RuntimeStatus    string              `json:"runtimeStatus"`
		Before           *runbundle.Snapshot `json:"before,omitempty"`
		After            *runbundle.Snapshot `json:"after,omitempty"`
		TestInputsBefore map[string]string   `json:"testInputsBefore"`
		TestInputsAfter  map[string]string   `json:"testInputsAfter"`
	}{Counts: counts, Minimum: *minimum, ChildExit: result.ExitCode, Exit: code, ReportValid: parseErr == nil, RuntimeStatus: runtimeStatus, Before: before, After: after, TestInputsBefore: inputsBefore, TestInputsAfter: inputsAfter}
	if len(data) > 0 {
		summary.ReportSHA256 = hex.EncodeToString(sum[:])
	}
	if *evidence != "" {
		if len(data) > 0 {
			if err := os.WriteFile(filepath.Join(*evidence, "junit.xml"), data, 0600); err != nil {
				fmt.Fprintln(stderr, "parity: cannot save test report")
				return gate.ExitBroken
			}
		}
		encoded, _ := json.MarshalIndent(summary, "", "  ")
		if err := os.WriteFile(filepath.Join(*evidence, "result.json"), append(encoded, '\n'), 0600); err != nil {
			fmt.Fprintln(stderr, "parity: cannot save test summary")
			return gate.ExitBroken
		}
	}
	fmt.Fprintf(stdout, "tests: %d; failures: %d; errors: %d; skipped: %d; exit: %d\n", counts.Tests, counts.Failures, counts.Errors, counts.Skipped, code)
	if parseErr != nil {
		fmt.Fprintln(stderr, "parity: test report invalid or missing")
	}
	if result.Err != nil {
		fmt.Fprintln(stderr, "parity: test command did not complete")
	}
	return code
}
