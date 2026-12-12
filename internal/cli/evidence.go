package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/mate1983/paritygate/internal/gate"
	"github.com/mate1983/paritygate/internal/runbundle"
	"github.com/mate1983/paritygate/internal/testreport"
	"os"
	"path/filepath"
	"reflect"
	"strings"
)

type runEvidence struct {
	Version       int                `json:"version"`
	Full          bool               `json:"full"`
	Exit          int                `json:"exit"`
	RuntimeStatus string             `json:"runtimeStatus"`
	Before        runbundle.Snapshot `json:"before"`
	After         runbundle.Snapshot `json:"after"`
	Reports       map[string]string  `json:"reports"`
}

func saveRunEvidence(dir string, sum gate.Summary, before, after runbundle.Snapshot, full bool, testDir, root string, required []string) error {
	if err := gate.WriteReport(dir, sum); err != nil {
		return err
	}
	reports := map[string]string{}
	for _, name := range []string{"parity-report.md", "mismatches.jsonl"} {
		p := filepath.Join(dir, name)
		if err := os.Chmod(p, 0600); err != nil {
			return err
		}
		h, err := runbundle.Hash(p)
		if err != nil {
			return err
		}
		reports[name] = h
	}
	if testDir != "" {
		testCopy := filepath.Join(dir, "tests")
		if err := os.Mkdir(testCopy, 0700); err != nil {
			return err
		}
		for _, name := range []string{"result.json", "junit.xml"} {
			data, err := os.ReadFile(filepath.Join(testDir, name))
			if err != nil {
				return err
			}
			if err = os.WriteFile(filepath.Join(testCopy, name), data, 0600); err != nil {
				return err
			}
			h, err := runbundle.Hash(filepath.Join(testCopy, name))
			if err != nil {
				return err
			}
			reports["tests/"+name] = h
		}
		if err := verifyTestEvidence(testCopy, before, root, required); err != nil {
			return err
		}
	}
	item := runEvidence{Version: 1, Full: full, Exit: sum.Exit, RuntimeStatus: sum.RuntimeStatus, Before: before, After: after, Reports: reports}
	data, err := json.MarshalIndent(item, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "run.json"), append(data, '\n'), 0600)
}
func markInvalid(sum *gate.Summary) {
	sum.Exit = gate.ExitBroken
	for i := range sum.Units {
		if sum.Units[i].Unit.EffectiveScope() == "included" && sum.Units[i].State != "NOT_RUN" {
			sum.Units[i].State = "ERROR"
		}
	}
}
func sameSnapshot(a, b runbundle.Snapshot) bool { return reflect.DeepEqual(a, b) }
func invalidBundle(stderr interface{ Write([]byte) (int, error) }, message string) int {
	fmt.Fprintln(stderr, "parity: "+message)
	return gate.ExitBroken
}

type testEvidence struct {
	Counts           testreport.Counts   `json:"counts"`
	Minimum          int                 `json:"minimum"`
	ChildExit        int                 `json:"childExit"`
	Exit             int                 `json:"exit"`
	ReportSHA256     string              `json:"reportSha256"`
	ReportValid      bool                `json:"reportValid"`
	RuntimeStatus    string              `json:"runtimeStatus"`
	Before           *runbundle.Snapshot `json:"before"`
	After            *runbundle.Snapshot `json:"after"`
	TestInputsBefore map[string]string   `json:"testInputsBefore"`
	TestInputsAfter  map[string]string   `json:"testInputsAfter"`
}

func verifyTestEvidence(dir string, current runbundle.Snapshot, testRoot string, required []string) error {
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return fmt.Errorf("private test evidence directory required")
	}
	resultPath := filepath.Join(dir, "result.json")
	info, err = os.Lstat(resultPath)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 4<<20 {
		return fmt.Errorf("missing test evidence result")
	}
	data, err := os.ReadFile(resultPath)
	if err != nil {
		return err
	}
	var ev testEvidence
	if err = json.Unmarshal(data, &ev); err != nil {
		return err
	}
	if ev.RuntimeStatus != "VERIFIED" || !ev.ReportValid || ev.Exit != 0 || ev.ChildExit != 0 || ev.Minimum < 1 || ev.Counts.Tests < ev.Minimum || ev.Counts.Errors != 0 || ev.Counts.Failures != 0 || ev.Counts.Skipped != 0 || ev.Before == nil || ev.After == nil || !sameSnapshot(*ev.Before, *ev.After) {
		return fmt.Errorf("test evidence incomplete")
	}
	if len(ev.TestInputsBefore) == 0 || !reflect.DeepEqual(ev.TestInputsBefore, ev.TestInputsAfter) {
		return fmt.Errorf("test input fingerprints missing or changed")
	}
	names := make([]string, 0, len(ev.TestInputsBefore))
	for name := range ev.TestInputsBefore {
		names = append(names, name)
	}
	actualInputs, err := hashTestInputs(testRoot, names)
	if err != nil || !reflect.DeepEqual(actualInputs, ev.TestInputsBefore) {
		return fmt.Errorf("test inputs changed")
	}
	if !sameSnapshot(*ev.Before, current) {
		return fmt.Errorf("test evidence is stale")
	}
	report := filepath.Join(dir, "junit.xml")
	info, err = os.Lstat(report)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxJUnit {
		return fmt.Errorf("test report missing")
	}
	data, err = os.ReadFile(report)
	if err != nil {
		return err
	}
	hash, err := runbundle.Hash(report)
	if err != nil || hash != ev.ReportSHA256 {
		return fmt.Errorf("test report digest mismatch")
	}
	counts, err := testreport.Parse(bytes.NewReader(data))
	if err != nil || counts != ev.Counts {
		return fmt.Errorf("test report count mismatch")
	}
	if err := testreport.RequireCases(bytes.NewReader(data), required); err != nil {
		return err
	}
	return nil
}

func hashTestInputs(root string, names []string) (map[string]string, error) {
	base, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	base, err = filepath.EvalSymlinks(base)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, name := range names {
		if name == "" || filepath.IsAbs(name) || filepath.Clean(name) != name || name == ".." || strings.HasPrefix(name, ".."+string(os.PathSeparator)) {
			return nil, fmt.Errorf("invalid test input")
		}
		if _, ok := out[name]; ok {
			return nil, fmt.Errorf("duplicate test input")
		}
		path := filepath.Join(base, name)
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil {
			return nil, err
		}
		rel, err := filepath.Rel(base, resolved)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			return nil, fmt.Errorf("test input escapes root")
		}
		info, err := os.Stat(resolved)
		if err != nil || !info.Mode().IsRegular() {
			return nil, fmt.Errorf("invalid test input")
		}
		h, err := runbundle.Hash(resolved)
		if err != nil {
			return nil, err
		}
		out[name] = h
	}
	return out, nil
}
