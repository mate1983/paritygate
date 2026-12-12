package cli

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTestsCommandRequiresFreshNonemptySuccessfulReport(t *testing.T) {
	for _, tc := range []struct {
		name, xml string
		exit      int
		want      int
	}{
		{"valid", `<testsuite><testcase name="works"/></testsuite>`, 0, 0},
		{"empty", `<testsuite tests="0"/>`, 0, 2},
		{"skip", `<testsuite><testcase><skipped/></testcase></testsuite>`, 0, 2},
		{"notrun", `<testsuite tests="1"><testcase status="notrun"/></testsuite>`, 0, 2},
		{"suite-declared-failure", `<testsuite failures="1"><testcase/></testsuite>`, 0, 2},
		{"suite-error-with-test", `<testsuite tests="1"><error/><testcase name="ok"/></testsuite>`, 0, 2},
		{"metadata-testcase", `<testsuite tests="1"><properties><testcase name="fake"/></properties></testsuite>`, 0, 2},
		{"child-suite-miscount", `<testsuites tests="1"><testsuite tests="2"><testcase name="ok"/></testsuite></testsuites>`, 0, 2},
		{"unknown-test-status", `<testsuite tests="1"><testcase status="waiting"/></testsuite>`, 0, 2},
		{"disabled-test", `<testsuite tests="1"><testcase disabled="true"/></testsuite>`, 0, 2},
		{"count-mismatch", `<testsuite tests="3"><testcase/></testsuite>`, 0, 2},
		{"fail", `<testsuite><testcase><failure/></testcase></testsuite>`, 0, 2},
		{"malformed", `<testsuite><testcase>`, 0, 2},
		{"child_failure", `<testsuite><testcase/></testsuite>`, 7, 7},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			xml := filepath.Join(dir, "fixture.xml")
			if err := os.WriteFile(xml, []byte(tc.xml), 0600); err != nil {
				t.Fatal(err)
			}
			evidence := filepath.Join(dir, "evidence")
			code, _, _ := run("tests", "--evidence-dir", evidence, "--", "sh", "-c", "cat \"$1\" > \"$2\"; exit \"$3\"", "_", xml, "{report}", string(rune('0'+tc.exit)))
			if code != tc.want {
				t.Fatalf("exit=%d want=%d", code, tc.want)
			}
			if _, err := os.Stat(filepath.Join(evidence, "result.json")); err != nil {
				t.Fatal(err)
			}
		})
	}
	if code, _, _ := run("tests", "--", "sh", "-c", "exit 0"); code != 2 {
		t.Fatal("missing report placeholder accepted")
	}
}
func TestFullCannotSelectOnlyOneUnit(t *testing.T) {
	if code, _, _ := run("gate", "--full", "--unit", "one"); code != 2 {
		t.Fatal("partial selection accepted as full")
	}
}
