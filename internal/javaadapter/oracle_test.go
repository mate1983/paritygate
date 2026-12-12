package javaadapter

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func oracleFixture(t *testing.T) (string, string) {
	t.Helper()
	java, err := exec.LookPath("java")
	if err != nil {
		t.Skipf("Java oracle integration needs java: %v", err)
	}
	javac, err := exec.LookPath("javac")
	if err != nil {
		t.Skipf("Java oracle integration needs javac: %v", err)
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "LegacyMath.java")
	fixture := `public class LegacyMath {
  public static void main(String[] args) { encodedOutput(); }
  public static void encodedOutput() { System.out.print("\u00e9"); System.err.print("\u00e9"); }
  public static int add(int a, int b) { System.out.print("legacy"); return a + b; }
  public static byte[] bump(byte[] a) { a[0]++; return a; }
  public static void fail() { throw new IllegalArgumentException("bad input"); }
  public static String lone() { return new String(new char[]{(char)0xd800}); }
  public static Object unsupported() { return new Object(); }
  public static java.math.BigDecimal decimal(java.math.BigDecimal x) { return x; }
  public static java.util.Date shift(java.util.Date d) { d.setTime(d.getTime() + 1); return d; }
  public static class Counter {
    private int count = 4;
    public int add(int n) { count += n; return count; }
  }
}`
	if err := os.WriteFile(src, []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(javac, "-encoding", "UTF-8", "-d", dir, filepath.Join("..", "..", "adapters", "java", "ParityOracle.java"), src)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("compile Java fixture: %v\n%s", err, output)
	}
	return java, dir
}

func TestOracleCapturesTheOriginalStreamEncoding(t *testing.T) {
	java, dir := oracleFixture(t)
	for name, flags := range map[string][]string{
		"legacy default":          {"-Dfile.encoding=ISO-8859-1"},
		"legacy stream overrides": {"-Dsun.stdout.encoding=ISO-8859-1", "-Dsun.stderr.encoding=US-ASCII"},
		"modern stream overrides": {"-Dstdout.encoding=ISO-8859-1", "-Dstderr.encoding=US-ASCII"},
		"multibyte default":       {"-Dfile.encoding=UTF-16"},
	} {
		t.Run(name, func(t *testing.T) {
			args := append(append([]string{}, flags...), "-cp", dir)
			direct := exec.Command(java, append(append([]string{}, args...), "LegacyMath")...)
			var stdout, stderr bytes.Buffer
			direct.Stdout, direct.Stderr = &stdout, &stderr
			if err := direct.Run(); err != nil {
				t.Fatal(err)
			}
			if stdout.Len() == 0 || stderr.Len() == 0 {
				t.Fatal("fixture produced no output")
			}
			oracle := exec.Command(java, append(append([]string{}, args...), "ParityOracle", "LegacyMath", "encodedOutput", "static")...)
			data, err := oracle.Output()
			if err != nil {
				t.Fatal(err)
			}
			var got struct {
				Stdout string `json:"stdout"`
				Stderr string `json:"stderr"`
			}
			if err := json.Unmarshal(data, &got); err != nil {
				t.Fatalf("invalid UTF-8 envelope: %v", err)
			}
			out, err := base64.StdEncoding.DecodeString(got.Stdout)
			if err != nil {
				t.Fatal(err)
			}
			errout, err := base64.StdEncoding.DecodeString(got.Stderr)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(out, stdout.Bytes()) || !bytes.Equal(errout, stderr.Bytes()) {
				t.Fatalf("stream encoding changed: stdout %x != %x; stderr %x != %x", out, stdout.Bytes(), errout, stderr.Bytes())
			}
		})
	}
}

func TestOraclePreservesBigDecimalScaleAndDateMutation(t *testing.T) {
	java, dir := oracleFixture(t)
	got, err := oracleRun(t, java, dir, "decimal", []string{"BigDecimal"}, encoded("1.00"))
	if err != nil {
		t.Fatal(err)
	}
	value := got["value"].(map[string]any)
	if value["type"] != "BigDecimal" || value["unscaled"] != "100" || value["scale"] != "2" {
		t.Fatalf("BigDecimal precision or scale lost: %#v", got)
	}
	got, err = oracleRun(t, java, dir, "shift", []string{"Date"}, encoded("1000"))
	if err != nil {
		t.Fatal(err)
	}
	value = got["value"].(map[string]any)
	arg := got["arguments"].([]any)[0].(map[string]any)
	if value["epochMillis"] != "1001" || arg["epochMillis"] != "1001" {
		t.Fatalf("Date mutation lost: %#v", got)
	}
}

func oracleRun(t *testing.T, java, dir, method string, types []string, input string) (map[string]any, error) {
	t.Helper()
	return oracleRunMode(t, java, dir, "LegacyMath", method, "static", types, input)
}

func oracleRunMode(t *testing.T, java, dir, class, method, mode string, types []string, input string) (map[string]any, error) {
	t.Helper()
	args := append([]string{"-cp", dir, "ParityOracle", class, method, mode}, types...)
	cmd := exec.Command(java, args...)
	cmd.Stdin = strings.NewReader(input)
	var out bytes.Buffer
	cmd.Stdout = &out
	err := cmd.Run()
	if err != nil {
		return nil, err
	}
	if err := Validate(out.Bytes()); err != nil {
		t.Fatalf("oracle violated its output contract: %v", err)
	}
	var result map[string]any
	if err := json.Unmarshal(out.Bytes(), &result); err != nil {
		t.Fatalf("invalid oracle JSON %q: %v", out.String(), err)
	}
	return result, nil
}

func TestOracleRequiresAndCapturesInstanceFields(t *testing.T) {
	java, dir := oracleFixture(t)
	if _, err := oracleRunMode(t, java, dir, "LegacyMath$Counter", "add", "instance", []string{"int"}, encoded("3")); err == nil {
		t.Fatal("instance without observed state accepted")
	}
	got, err := oracleRunMode(t, java, dir, "LegacyMath$Counter", "add", "instance:count", []string{"int"}, encoded("3"))
	if err != nil {
		t.Fatal(err)
	}
	state := got["receiverState"].(map[string]any)
	field := state["count"].(map[string]any)
	if field["type"] != "int" || field["value"] != "7" {
		t.Fatalf("receiver mutation missing: %#v", got)
	}
	if _, err := oracleRunMode(t, java, dir, "LegacyMath$Counter", "add", "instance:missing", []string{"int"}, encoded("3")); err == nil {
		t.Fatal("missing observed field accepted")
	}
}

func encoded(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) + "\n" }

func TestOracleComparesReturnsOutputAndMutableBytes(t *testing.T) {
	java, dir := oracleFixture(t)
	got, err := oracleRun(t, java, dir, "add", []string{"int", "int"}, encoded("2")+encoded("5"))
	if err != nil {
		t.Fatal(err)
	}
	if got["outcome"] != "return" || got["stdout"] != base64.StdEncoding.EncodeToString([]byte("legacy")) {
		t.Fatalf("missing return or stdout: %#v", got)
	}
	value := got["value"].(map[string]any)
	if value["type"] != "int" || value["value"] != "7" {
		t.Fatalf("wrong result: %#v", value)
	}
	got, err = oracleRun(t, java, dir, "bump", []string{"byte[]"}, encoded("A"))
	if err != nil {
		t.Fatal(err)
	}
	value = got["value"].(map[string]any)
	arg := got["arguments"].([]any)[0].(map[string]any)
	if value["base64"] != encoded("B")[:4] || arg["base64"] != value["base64"] {
		t.Fatalf("byte mutation missing: %#v", got)
	}
}

func TestOracleRecordsThrownExceptionAndRejectsUnsupportedResults(t *testing.T) {
	java, dir := oracleFixture(t)
	got, err := oracleRun(t, java, dir, "fail", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if got["outcome"] != "throw" || got["exception"].(map[string]any)["class"] != "java.lang.IllegalArgumentException" {
		t.Fatalf("exception not recorded: %#v", got)
	}
	got, err = oracleRun(t, java, dir, "lone", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if got["value"].(map[string]any)["utf16be"] != "2AA=" {
		t.Fatalf("unpaired surrogate changed: %#v", got)
	}
	if _, err := oracleRun(t, java, dir, "unsupported", nil, ""); err == nil {
		t.Fatal("unsupported object returned as a false match")
	}
	if _, err := oracleRun(t, java, dir, "missing", nil, ""); err == nil {
		t.Fatal("missing method was accepted")
	}
}
