// Package scaffold writes the starter files for a new parity project.
package scaffold

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const starterManifest = `version: 1

# A unit is one behavior moved from the original to the new implementation.
# Cases for the unit live in a JSONL file; see README for the format.
#
# units:
#   - id: my-unit
#     title: what this unit covers
#     deps: []
#     cases: cases/my-unit.jsonl
units: []
`

// Init writes parity.yaml and cases/ under root.
func Init(root string, force bool, out io.Writer) error {
	info, err := os.Stat(root)
	if err != nil {
		return fmt.Errorf("root %s: %w", root, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("root %s is not a directory", root)
	}

	manifestPath := filepath.Join(root, "parity.yaml")
	if _, err := os.Stat(manifestPath); err == nil && !force {
		return fmt.Errorf("%s already exists (use --force to overwrite)", manifestPath)
	}
	if err := ensureIgnored(root); err != nil {
		return fmt.Errorf("protect local capture files: %w", err)
	}
	if err := os.WriteFile(manifestPath, []byte(starterManifest), 0o644); err != nil {
		return fmt.Errorf("write manifest: %w", err)
	}

	casesDir := filepath.Join(root, "cases")
	if err := os.MkdirAll(casesDir, 0o755); err != nil {
		return fmt.Errorf("create cases dir: %w", err)
	}
	gitkeep := filepath.Join(casesDir, ".gitkeep")
	if _, err := os.Stat(gitkeep); os.IsNotExist(err) {
		if err := os.WriteFile(gitkeep, nil, 0o644); err != nil {
			return fmt.Errorf("write cases/.gitkeep: %w", err)
		}
	}

	fmt.Fprintln(out, "wrote parity.yaml and cases/")
	fmt.Fprintln(out, "next: add a unit to parity.yaml, then run `parity gate`")
	fmt.Fprintln(out, "local .parity/ evidence is ignored; captures can contain sensitive data")
	return nil
}

func ensureIgnored(root string) error {
	path := filepath.Join(root, ".gitignore")
	if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf(".gitignore must not be a symbolic link")
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	var lastRule string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			lastRule = line
		}
	}
	if lastRule == "/.parity/" {
		return nil
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if len(data) > 0 && data[len(data)-1] != '\n' {
		if _, err := f.WriteString("\n"); err != nil {
			return err
		}
	}
	_, err = f.WriteString("/.parity/\n")
	return err
}
