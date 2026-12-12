package testreport

import (
	"encoding/xml"
	"fmt"
	"io"
)

// RequireCases checks exact testcase name attributes in an already validated JUnit report.
// A duplicate required name is ambiguous even if both instances report success.
func RequireCases(r io.Reader, required []string) error {
	needed := make(map[string]bool, len(required))
	for _, name := range required {
		needed[name] = false
	}
	dec := xml.NewDecoder(r)
	var stack []string
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("invalid JUnit XML")
		}
		switch item := tok.(type) {
		case xml.EndElement:
			if len(stack) == 0 {
				return fmt.Errorf("invalid JUnit XML")
			}
			stack = stack[:len(stack)-1]
		case xml.StartElement:
			parent := ""
			if len(stack) > 0 {
				parent = stack[len(stack)-1]
			}
			stack = append(stack, item.Name.Local)
			if item.Name.Local != "testcase" {
				continue
			}
			if parent != "testsuite" {
				return fmt.Errorf("JUnit testcase outside testsuite")
			}
			nameSeen := false
			for _, attr := range item.Attr {
				if attr.Name.Local != "name" {
					continue
				}
				if nameSeen {
					return fmt.Errorf("duplicate testcase name attribute")
				}
				nameSeen = true
				if seen, ok := needed[attr.Value]; ok {
					if seen {
						return fmt.Errorf("duplicate required test: %s", attr.Value)
					}
					needed[attr.Value] = true
				}
			}
		}
	}
	for _, name := range required {
		if !needed[name] {
			return fmt.Errorf("required test missing: %s", name)
		}
	}
	return nil
}
