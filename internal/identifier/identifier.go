// Package identifier validates IDs used as capture filenames and evidence keys.
package identifier

import "strings"

// Valid keeps IDs portable and prevents path traversal, filename collisions
// caused by sanitization, and the evidence key separator.
func Valid(id string) bool {
	if len(id) == 0 || len(id) > 128 || strings.Contains(id, "..") {
		return false
	}
	for i, r := range id {
		alnum := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
		if !alnum && (i == 0 || r != '-' && r != '_' && r != '.') {
			return false
		}
	}
	return !strings.HasSuffix(id, ".")
}
