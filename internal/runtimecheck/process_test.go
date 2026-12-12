package runtimecheck

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mate1983/paritygate/internal/casefile"
	"github.com/mate1983/paritygate/internal/manifest"
)

func fileDigest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func TestProcessContractBindsEveryExecutedCommand(t *testing.T) {
	path, baseline, candidate, _, _ := processFixture(t)
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	casePath := filepath.Join(root, "cases.jsonl")
	item := casefile.Case{ID: "c", Baseline: casefile.Side{Argv: []string{baseline, "--run"}}, Candidate: casefile.Side{Argv: []string{candidate}}}
	write := func() {
		t.Helper()
		b, err := json.Marshal(item)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(casePath, append(b, '\n'), 0600); err != nil {
			t.Fatal(err)
		}
	}
	units := []manifest.Unit{{ID: "u", Cases: "cases.jsonl"}}
	write()
	if err := c.ValidateUnits(root, units); err != nil {
		t.Fatalf("valid commands rejected: %v", err)
	}
	item.Candidate.Argv = []string{baseline}
	write()
	if err := c.ValidateUnits(root, units); err == nil {
		t.Fatal("different candidate command accepted")
	}
	item.Candidate.Argv = []string{candidate}
	item.Baseline.Env = []string{"JAVA_TOOL_OPTIONS=-agentlib:other"}
	write()
	if err := c.ValidateUnits(root, units); err == nil {
		t.Fatal("case environment override accepted")
	}
}

func TestProcessContractSupportsSeveralMethodsWithoutLosingBindings(t *testing.T) {
	path, baseline, candidate, _, raw := processFixture(t)
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	processes := doc["processes"].([]any)
	clone := func(original any, argv []string) map[string]any {
		item := map[string]any{}
		for k, v := range original.(map[string]any) {
			item[k] = v
		}
		item["argv"] = argv
		return item
	}
	processes = append(processes, clone(processes[0], []string{baseline, "--second"}), clone(processes[1], []string{candidate, "--second"}))
	doc["processes"] = processes
	encoded, _ := json.Marshal(doc)
	if err := os.WriteFile(path, encoded, 0600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(path)
	if err != nil {
		t.Fatalf("multiple bound methods rejected: %v", err)
	}
	root := t.TempDir()
	items := []casefile.Case{
		{ID: "first", Baseline: casefile.Side{Argv: []string{baseline, "--run"}}, Candidate: casefile.Side{Argv: []string{candidate}}},
		{ID: "second", Baseline: casefile.Side{Argv: []string{baseline, "--second"}}, Candidate: casefile.Side{Argv: []string{candidate, "--second"}}},
	}
	var lines strings.Builder
	for _, item := range items {
		b, err := json.Marshal(item)
		if err != nil {
			t.Fatal(err)
		}
		lines.Write(b)
		lines.WriteByte('\n')
	}
	if err := os.WriteFile(filepath.Join(root, "cases.jsonl"), []byte(lines.String()), 0600); err != nil {
		t.Fatal(err)
	}
	if err := c.ValidateUnits(root, []manifest.Unit{{ID: "u", Cases: "cases.jsonl"}}); err != nil {
		t.Fatalf("bound cases rejected: %v", err)
	}
	processes = append(processes, clone(processes[0], []string{baseline, "--run"}))
	doc["processes"] = processes
	encoded, _ = json.Marshal(doc)
	if err := os.WriteFile(path, encoded, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("ambiguous duplicate command accepted")
	}
}

func TestJavaOracleRequiresItsClasspathToBeBound(t *testing.T) {
	path, baseline, candidate, _, raw := processFixture(t)
	root := t.TempDir()
	classes := filepath.Join(root, "classes")
	if err := os.Mkdir(classes, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(classes, "Sample.class"), []byte("bytecode"), 0600); err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	processes := doc["processes"].([]any)
	args := []string{baseline, "-cp", classes, "ParityOracle", "Sample", "value", "static"}
	processes[0].(map[string]any)["argv"] = args
	b, _ := json.Marshal(doc)
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	item := casefile.Case{ID: "c", Compare: "json", AdapterContract: "java-oracle-v1", RequireExitZero: true, Baseline: casefile.Side{Argv: args}, Candidate: casefile.Side{Argv: []string{candidate}}}
	encoded, _ := json.Marshal(item)
	if err := os.WriteFile(filepath.Join(root, "cases.jsonl"), append(encoded, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	if err := c.ValidateUnits(root, []manifest.Unit{{ID: "u", Cases: "cases.jsonl"}}); err == nil {
		t.Fatal("Java command with unbound classpath accepted")
	}
	kind, sum, err := DigestPath(classes)
	if err != nil {
		t.Fatal(err)
	}
	processes[0].(map[string]any)["artifacts"] = []any{map[string]string{"path": classes, "kind": kind, "sha256": sum}}
	b, _ = json.Marshal(doc)
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	c, err = Load(path)
	if err != nil || c.Verify() != nil {
		t.Fatalf("bound classpath rejected: %v", err)
	}
	if err := c.ValidateUnits(root, []manifest.Unit{{ID: "u", Cases: "cases.jsonl"}}); err != nil {
		t.Fatalf("bound classpath rejected: %v", err)
	}
	if err := os.WriteFile(filepath.Join(classes, "Extra.class"), []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := c.Verify(); err == nil {
		t.Fatal("added class not detected")
	}
	if err := os.Symlink(filepath.Join(classes, "Sample.class"), filepath.Join(classes, "link.class")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := DigestPath(classes); err == nil {
		t.Fatal("classpath symlink accepted")
	}
}

func processFixture(t *testing.T) (string, string, string, string, []byte) {
	t.Helper()
	dir := t.TempDir()
	baseline, candidate, artifact := filepath.Join(dir, "java"), filepath.Join(dir, "candidate"), filepath.Join(dir, "classes.jar")
	for path, data := range map[string][]byte{baseline: []byte("baseline"), candidate: []byte("candidate"), artifact: []byte("classes")} {
		if err := os.WriteFile(path, data, 0700); err != nil {
			t.Fatal(err)
		}
	}
	doc := map[string]any{"version": 2, "processes": []any{
		map[string]any{"role": "baseline", "argv": []string{baseline, "--run"}, "sha256": fileDigest([]byte("baseline")), "artifacts": []any{map[string]string{"path": artifact, "sha256": fileDigest([]byte("classes"))}}},
		map[string]any{"role": "candidate", "argv": []string{candidate}, "sha256": fileDigest([]byte("candidate")), "artifacts": []any{map[string]string{"path": candidate, "sha256": fileDigest([]byte("candidate"))}}},
	}}
	encoded, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "runtime.json")
	if err := os.WriteFile(path, encoded, 0600); err != nil {
		t.Fatal(err)
	}
	return path, baseline, candidate, artifact, encoded
}

func TestProcessContractDetectsExecutableAndArtifactDrift(t *testing.T) {
	path, baseline, _, artifact, original := processFixture(t)
	c, err := Load(path)
	if err != nil || !c.HasBinding() {
		t.Fatalf("valid process contract rejected: %v", err)
	}
	if err := c.Verify(); err != nil {
		t.Fatalf("valid process identity rejected: %v", err)
	}
	if err := os.WriteFile(artifact, []byte("changed"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := c.Verify(); err == nil {
		t.Fatal("changed Java artifact accepted")
	}
	if err := os.WriteFile(artifact, []byte("classes"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(baseline, []byte("other executable"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := c.Verify(); err == nil {
		t.Fatal("changed executable accepted")
	}
	if err := os.WriteFile(baseline, []byte("baseline"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(original, ' '), 0600); err != nil {
		t.Fatal(err)
	}
	if err := c.Verify(); err == nil {
		t.Fatal("changed contract accepted")
	}
}

func TestProcessContractRejectsMissingRolesAndRelativeCommands(t *testing.T) {
	path, _, _, _, raw := processFixture(t)
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	processes := doc["processes"].([]any)
	for name, mutate := range map[string]func(){
		"missing candidate": func() { doc["processes"] = processes[:1] },
		"relative executable": func() {
			processes[0].(map[string]any)["argv"] = []string{"java"}
		},
	} {
		t.Run(name, func(t *testing.T) {
			var fresh map[string]any
			if err := json.Unmarshal(raw, &fresh); err != nil {
				t.Fatal(err)
			}
			doc = fresh
			processes = doc["processes"].([]any)
			mutate()
			encoded, _ := json.Marshal(doc)
			if err := os.WriteFile(path, encoded, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := Load(path); err == nil {
				t.Fatal("unsafe process contract accepted")
			}
		})
	}
}

func TestProcessContractRejectsAmbiguousDuplicateKeys(t *testing.T) {
	path, _, _, _, raw := processFixture(t)
	ambiguous := strings.Replace(string(raw), `"version":2`, `"version":1,"version":2`, 1)
	if ambiguous == string(raw) {
		t.Fatal("version field not found in fixture")
	}
	if err := os.WriteFile(path, []byte(ambiguous), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("ambiguous runtime contract accepted")
	}
}
