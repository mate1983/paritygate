package testreport

import (
	"strings"
	"testing"
)

func TestRequireCases(t *testing.T) {
	cases := []struct {
		name, xml string
		required  []string
		wantError bool
	}{
		{"all present", `<testsuite><testcase name="one"/><testcase name="two"/><testcase name="other"/></testsuite>`, []string{"one", "two"}, false},
		{"missing", `<testsuite><testcase name="one"/></testsuite>`, []string{"one", "two"}, true},
		{"duplicate required", `<testsuite><testcase name="one"/><testcase name="one"/><testcase name="two"/></testsuite>`, []string{"one", "two"}, true},
		{"no name", `<testsuite><testcase/></testsuite>`, []string{"one"}, true},
		{"malformed", `<testsuite><testcase`, []string{"one"}, true},
		{"optional", `<testsuite><testcase/></testsuite>`, nil, false},
		{"testcase in metadata", `<testsuite><properties><testcase name="one"/></properties></testsuite>`, []string{"one"}, true},
		{"duplicate name attribute", `<testsuite><testcase name="other" name="one"/></testsuite>`, []string{"one"}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := RequireCases(strings.NewReader(tc.xml), tc.required)
			if (err != nil) != tc.wantError {
				t.Fatalf("error = %v", err)
			}
		})
	}
}
