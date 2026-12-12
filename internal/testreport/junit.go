// Package testreport validates the cases actually present in a JUnit XML report.
package testreport

import (
	"encoding/xml"
	"errors"
	"io"
	"strconv"
	"strings"
)

type Counts struct {
	Tests    int `json:"tests"`
	Failures int `json:"failures"`
	Errors   int `json:"errors"`
	Skipped  int `json:"skipped"`
}

type suiteCount struct{ depth, start, declared int }

func Parse(r io.Reader) (Counts, error) {
	var c Counts
	decoder := xml.NewDecoder(r)
	var stack []string
	var suites []suiteCount
	inCase, rootSeen := false, false
	declaredFailure, declaredError, declaredSkipped := false, false, false
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return c, errors.New("invalid JUnit XML")
		}
		switch t := token.(type) {
		case xml.StartElement:
			// Duplicate recognized attributes make execution status or counts
			// ambiguous; encoding/xml does not reject them on its own.
			seenAttrs := map[string]bool{}
			for _, a := range t.Attr {
				name := a.Name.Local
				if name == "tests" || name == "failures" || name == "errors" || name == "skipped" || name == "disabled" || name == "status" || name == "result" || name == "name" {
					if seenAttrs[name] {
						return c, errors.New("duplicate JUnit status or count attribute")
					}
					seenAttrs[name] = true
				}
			}
			parent := ""
			if len(stack) > 0 {
				parent = stack[len(stack)-1]
			}
			depth := len(stack) + 1
			if depth == 1 {
				if rootSeen || (t.Name.Local != "testsuite" && t.Name.Local != "testsuites") {
					return c, errors.New("JUnit root must be testsuite or testsuites")
				}
				rootSeen = true
			}
			switch t.Name.Local {
			case "testsuite", "testsuites":
				if depth > 1 && parent != "testsuite" && parent != "testsuites" {
					return c, errors.New("JUnit suite outside suite container")
				}
				declared := -1
				for _, a := range t.Attr {
					switch a.Name.Local {
					case "tests", "failures", "errors", "skipped", "disabled":
						value, err := strconv.Atoi(a.Value)
						if err != nil || value < 0 {
							return c, errors.New("invalid JUnit count")
						}
						switch a.Name.Local {
						case "tests":
							declared = value
						case "failures":
							declaredFailure = declaredFailure || value > 0
						case "errors":
							declaredError = declaredError || value > 0
						case "skipped", "disabled":
							declaredSkipped = declaredSkipped || value > 0
						}
					}
				}
				suites = append(suites, suiteCount{depth: depth, start: c.Tests, declared: declared})
			case "testcase":
				if inCase || parent != "testsuite" {
					return c, errors.New("JUnit testcase must be a direct child of a testsuite")
				}
				inCase = true
				c.Tests++
				skip, fail, bad := false, false, false
				for _, a := range t.Attr {
					switch a.Name.Local {
					case "status", "result":
						switch strings.ToLower(strings.TrimSpace(a.Value)) {
						case "run", "passed", "pass", "success", "successful", "completed", "executed":
						case "skipped", "skip", "disabled", "notrun", "not-run", "suppressed", "pending":
							skip = true
						case "failed", "failure":
							fail = true
						case "error":
							bad = true
						default:
							return c, errors.New("unknown JUnit testcase status")
						}
					case "disabled":
						switch strings.ToLower(strings.TrimSpace(a.Value)) {
						case "true", "1":
							skip = true
						case "false", "0":
						default:
							return c, errors.New("invalid JUnit disabled attribute")
						}
					}
				}
				if skip {
					c.Skipped++
				}
				if fail {
					c.Failures++
				}
				if bad {
					c.Errors++
				}
			default:
				if inCase || parent == "testsuite" || parent == "testsuites" {
					switch t.Name.Local {
					case "failure":
						c.Failures++
					case "error":
						c.Errors++
					case "skipped":
						c.Skipped++
					}
				}
			}
			stack = append(stack, t.Name.Local)
		case xml.EndElement:
			depth := len(stack)
			if t.Name.Local == "testcase" {
				inCase = false
			}
			if t.Name.Local == "testsuite" || t.Name.Local == "testsuites" {
				if len(suites) == 0 || suites[len(suites)-1].depth != depth {
					return c, errors.New("invalid JUnit suite nesting")
				}
				suite := suites[len(suites)-1]
				suites = suites[:len(suites)-1]
				if suite.declared >= 0 && suite.declared != c.Tests-suite.start {
					return c, errors.New("JUnit declared test count does not match testcase elements")
				}
			}
			if depth == 0 {
				return c, errors.New("incomplete JUnit XML")
			}
			stack = stack[:depth-1]
		}
	}
	if !rootSeen || len(stack) != 0 || len(suites) != 0 || inCase {
		return c, errors.New("incomplete JUnit XML")
	}
	if declaredFailure && c.Failures == 0 {
		c.Failures = 1
	}
	if declaredError && c.Errors == 0 {
		c.Errors = 1
	}
	if declaredSkipped && c.Skipped == 0 {
		c.Skipped = 1
	}
	return c, nil
}
