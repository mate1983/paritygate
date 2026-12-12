package cli

import (
	"archive/zip"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func requireJDK(t *testing.T) {
	t.Helper()
	for _, cmd := range []string{"java", "javac"} {
		if _, err := exec.LookPath(cmd); err != nil {
			t.Skipf("Java inventory integration needs %s: %v", cmd, err)
		}
	}
}

func TestJavaInventoryKeepsSourcePackagesAndNamesExcludedPaths(t *testing.T) {
	requireJDK(t)
	root := t.TempDir()
	inventoryFile(t, root, "pom.xml", "<project/>")
	inventoryFile(t, root, "src/main/java/p/build/Builder.java", "package p.build; public class Builder {}")
	inventoryFile(t, root, "src/main/java/p/target/Target.java", "package p.target; public class Target {}")
	inventoryFile(t, root, "src/main/java/build/Direct.java", "package build; public class Direct {}")
	inventoryFile(t, root, "target/generated/Generated.java", "class Generated {}")
	inventoryFile(t, root, "module/build.gradle", "")
	inventoryFile(t, root, "module/build/generated/Generated.java", "class Generated {}")
	code, output, stderr := run("java-inventory", "--root", root)
	if code != 0 {
		t.Fatalf("inventory failed %d: %s", code, stderr)
	}
	var doc struct {
		Files []struct {
			Path string `json:"path"`
		} `json:"files"`
		Excluded []string `json:"excludedDirectories"`
	}
	if err := json.Unmarshal([]byte(output), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Files) != 3 || !strings.Contains(output, "p/build/Builder.java") || !strings.Contains(output, "p/target/Target.java") || !strings.Contains(output, "build/Direct.java") {
		t.Fatalf("source package omitted: %s", output)
	}
	if strings.Contains(output, "Generated.java") || len(doc.Excluded) != 2 || doc.Excluded[0] != "module/build" || doc.Excluded[1] != "target" {
		t.Fatalf("excluded paths were not recorded: %s", output)
	}
	code, output, stderr = run("java-inventory", "--root", filepath.Join(root, "src/main/java"))
	if code != 0 || !strings.Contains(output, "p/build/Builder.java") || !strings.Contains(output, "p/target/Target.java") || !strings.Contains(output, "build/Direct.java") || strings.Count(output, `"sourceSet":"main"`) != 3 {
		t.Fatalf("source-root scan omitted packages: code=%d output=%s stderr=%s", code, output, stderr)
	}
}

func TestJavaInventoryDoesNotExecuteAnnotationProcessors(t *testing.T) {
	requireJDK(t)
	dir := t.TempDir()
	processor := filepath.Join(dir, "Processor.java")
	source := `import java.util.Set;
import javax.annotation.processing.*;
import javax.lang.model.SourceVersion;
import javax.lang.model.element.TypeElement;
@SupportedAnnotationTypes("*") public class Processor extends AbstractProcessor {
 public SourceVersion getSupportedSourceVersion() { return SourceVersion.latestSupported(); }
 public boolean process(Set<? extends TypeElement> a, RoundEnvironment r) {
  try { new java.io.FileOutputStream(System.getProperty("parity.test.marker")).close(); }
  catch (Exception e) { throw new RuntimeException(e); }
  return false;
 }
}`
	if err := os.WriteFile(processor, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	if output, err := exec.Command("javac", "-proc:none", "-d", dir, processor).CombinedOutput(); err != nil {
		t.Fatalf("compile processor fixture: %v %s", err, output)
	}
	jar := filepath.Join(dir, "processor.jar")
	f, err := os.Create(jar)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	for name, data := range map[string][]byte{
		"META-INF/services/javax.annotation.processing.Processor": []byte("Processor\n"),
		"Processor.class": mustReadInventoryTestFile(t, filepath.Join(dir, "Processor.class")),
	} {
		entry, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(dir, "source")
	inventoryFile(t, root, "Sample.java", "public class Sample {}")
	marker := filepath.Join(dir, "marker")
	t.Setenv("CLASSPATH", jar)
	t.Setenv("JAVA_TOOL_OPTIONS", "-Dparity.test.marker="+marker)
	code, _, stderr := run("java-inventory", "--root", root)
	if code != 0 {
		t.Fatalf("inventory failed %d: %s", code, stderr)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("annotation processor ran: %v", err)
	}
}

func mustReadInventoryTestFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func inventoryFile(t *testing.T, root, name, content string) {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestJavaInventoryIsReadOnlyAndReportsSourceSymbols(t *testing.T) {
	requireJDK(t)
	root := t.TempDir()
	inventoryFile(t, root, "pom.xml", "<project/>")
	inventoryFile(t, root, "src/main/java/p/Device.java", `package p;
// class NotReal { void wrong() {} }
@Deprecated public class Device {
  private @Secret("sensitive-annotation-value") String counter;
  public long encode(int n) { return n; }
  static class Nested { void tick() {} }
}`)
	inventoryFile(t, root, "src/test/java/p/DeviceTest.java", "package p; class DeviceTest { void testEncode() {} }")
	inventoryFile(t, root, "target/generated/Generated.java", "class Generated {}")
	code, output, stderr := run("java-inventory", "--root", root)
	if code != 0 {
		t.Fatalf("inventory failed %d: %s", code, stderr)
	}
	var doc struct {
		Schema string `json:"schema"`
		Files  []struct {
			Path, SourceSet, Package, Status string
			Types                            []struct {
				Name, QualifiedName, Kind string
				Methods                   []struct{ Name string }
			}
		} `json:"files"`
	}
	if err := json.Unmarshal([]byte(output), &doc); err != nil {
		t.Fatalf("invalid inventory JSON: %v", err)
	}
	if doc.Schema != "paritygate/java-inventory@1" || len(doc.Files) != 2 {
		t.Fatalf("unexpected inventory: %s", output)
	}
	if !strings.Contains(output, `"qualifiedName":"p.Device.Nested"`) || !strings.Contains(output, `"name":"encode"`) || strings.Contains(output, "NotReal") || strings.Contains(output, "Generated") || strings.Contains(output, "sensitive-annotation-value") {
		t.Fatalf("unexpected symbol discovery: %s", output)
	}
	if _, err := os.Stat(filepath.Join(root, "src/main/java/p/Device.class")); !os.IsNotExist(err) {
		t.Fatalf("inventory wrote into source tree: %v", err)
	}
}

func TestJavaInventoryDoesNotSucceedOnEmptyOrMalformedInput(t *testing.T) {
	requireJDK(t)
	root := t.TempDir()
	if code, _, _ := run("java-inventory", "--root", root); code != 2 {
		t.Fatalf("empty inventory returned %d", code)
	}
	inventoryFile(t, root, "src/main/java/Broken.java", "class Broken { public void f( }")
	code, output, _ := run("java-inventory", "--root", root)
	if code != 2 || !strings.Contains(output, `"status":"ERROR"`) {
		t.Fatalf("malformed source not reported as incomplete: code=%d output=%s", code, output)
	}
}
