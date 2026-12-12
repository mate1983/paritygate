// Package doctor checks that a manifest and its commands are usable before a
// gate run.
package doctor

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/mate1983/paritygate/internal/casefile"
	"github.com/mate1983/paritygate/internal/evidence"
	"github.com/mate1983/paritygate/internal/manifest"
)

// Run prints findings and returns ExitBroken (2) when anything is wrong.
func Run(root string, m *manifest.Manifest, configPath string, out, errw io.Writer) int {
	broken := false
	fail := func(format string, args ...any) {
		broken = true
		fmt.Fprintf(errw, "FAIL %s\n", fmt.Sprintf(format, args...))
	}
	ok := func(format string, args ...any) {
		fmt.Fprintf(out, "ok   %s\n", fmt.Sprintf(format, args...))
	}

	ok("manifest %s (%d units)", configPath, len(m.Units))
	for _, u := range m.Units {
		if u.EffectiveScope() == "excluded" {
			ok("unit %s: excluded", u.ID)
			continue
		}
		if u.EffectiveScope() == "pending" {
			fail("unit %s: scope pending", u.ID)
			continue
		}
		if u.Cases == "" {
			fail("unit %s: no cases", u.ID)
			continue
		}
		cases, err := casefile.Load(root, u.Cases)
		if err != nil {
			fail("unit %s: %v", u.ID, err)
			continue
		}
		bad := 0
		if _, err := evidence.Fingerprints(root, u, cases); err != nil {
			fail("unit %s: %v", u.ID, err)
			bad++
		}
		for _, c := range cases {
			if c.Mode() == casefile.ModeHTTP {
				// URLs were validated while loading the case file.
				continue
			}
			if _, err := c.StdinBytes(root); err != nil {
				fail("unit %s case %s: %v", u.ID, c.ID, err)
				bad++
			}
			for sideName, side := range map[string]casefile.Side{"baseline": c.Baseline, "candidate": c.Candidate} {
				if err := checkCommand(root, side, c); err != nil {
					fail("unit %s case %s %s: %v", u.ID, c.ID, sideName, err)
					bad++
				}
			}
		}
		if bad == 0 {
			ok("unit %s: %d cases, commands resolve", u.ID, len(cases))
		}
	}
	if broken {
		return 2
	}
	return 0
}

func checkCommand(root string, side casefile.Side, c casefile.Case) error {
	cmd := side.Argv[0]
	if strings.ContainsAny(cmd, `/\`) {
		path := cmd
		if !filepath.IsAbs(path) {
			base := root
			if side.Dir != "" {
				if filepath.IsAbs(side.Dir) {
					base = side.Dir
				} else {
					base = filepath.Join(root, side.Dir)
				}
			}
			path = filepath.Join(base, path)
		}
		info, err := os.Stat(path)
		if err != nil {
			return fmt.Errorf("command %s: %w", cmd, err)
		}
		if info.IsDir() {
			return fmt.Errorf("command %s is a directory", cmd)
		}
		return nil
	}
	if _, err := exec.LookPath(cmd); err != nil {
		return fmt.Errorf("command %s not found on PATH", cmd)
	}
	return nil
}
