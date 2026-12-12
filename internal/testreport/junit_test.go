package testreport

import (
	"strings"
	"testing"
)

func TestJUnitRejectsEmptyMiscountsAndUnrunAttributes(t *testing.T) {
	cases := []struct {
		name, xml                        string
		wantErr                          bool
		tests, skipped, failures, errors int
	}{
		{"normal", `<testsuites tests="1"><testsuite tests="1"><testcase name="ok"/></testsuite></testsuites>`, false, 1, 0, 0, 0},
		{"declared count mismatch", `<testsuite tests="2"><testcase/></testsuite>`, true, 1, 0, 0, 0},
		{"not run attribute", `<testsuite tests="1"><testcase status="notrun"/></testsuite>`, false, 1, 1, 0, 0},
		{"suppressed attribute", `<testsuite tests="1"><testcase result="suppressed"/></testsuite>`, false, 1, 1, 0, 0},
		{"suite reports skipped", `<testsuite tests="1" skipped="1"><testcase/></testsuite>`, false, 1, 1, 0, 0},
		{"suite reports failures", `<testsuite tests="1" failures="1"><testcase/></testsuite>`, false, 1, 0, 1, 0},
		{"invalid count", `<testsuite tests="NaN"><testcase/></testsuite>`, true, 0, 0, 0, 0},
		{"suite-level error", `<testsuite tests="1"><error message="collection failed"/><testcase name="ok"/></testsuite>`, false, 1, 0, 0, 1},
		{"suite-level failure", `<testsuite tests="1"><failure/><testcase name="ok"/></testsuite>`, false, 1, 0, 1, 0},
		{"testcase under metadata", `<testsuite tests="1"><properties><testcase name="not-a-test"/></properties></testsuite>`, true, 0, 0, 0, 0},
		{"nested suite count mismatch", `<testsuites tests="1"><testsuite tests="2"><testcase name="only"/></testsuite></testsuites>`, true, 0, 0, 0, 0},
		{"valid nested suites", `<testsuites tests="2"><testsuite tests="2"><testsuite tests="1"><testcase name="one"/></testsuite><testcase name="two"/></testsuite></testsuites>`, false, 2, 0, 0, 0},
		{"root cannot directly contain testcase", `<testsuites tests="1"><testcase name="fake"/></testsuites>`, true, 0, 0, 0, 0},
		{"unknown testcase status", `<testsuite tests="1"><testcase status="waiting"/></testsuite>`, true, 0, 0, 0, 0},
		{"disabled attribute", `<testsuite tests="1"><testcase disabled="true"/></testsuite>`, false, 1, 1, 0, 0},
		{"common successful statuses", `<testsuite tests="2"><testcase status="run" result="completed"/><testcase status="passed"/></testsuite>`, false, 2, 0, 0, 0},
		{"duplicate testcase status", `<testsuite tests="1"><testcase status="run" status="passed"/></testsuite>`, true, 0, 0, 0, 0},
		{"duplicate testcase name", `<testsuite tests="1"><testcase name="fake" name="required"/></testsuite>`, true, 0, 0, 0, 0},
		{"duplicate suite count", `<testsuite tests="0" tests="1"><testcase/></testsuite>`, true, 0, 0, 0, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Parse(strings.NewReader(tc.xml))
			if (err != nil) != tc.wantErr {
				t.Fatalf("error %v", err)
			}
			if !tc.wantErr && (got.Tests != tc.tests || got.Skipped != tc.skipped || got.Failures != tc.failures || got.Errors != tc.errors) {
				t.Fatalf("counts %+v", got)
			}
		})
	}
}
