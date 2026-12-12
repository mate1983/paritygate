package gate

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"path/filepath"
	"testing"

	"github.com/mate1983/paritygate/internal/capture"
	"github.com/mate1983/paritygate/internal/casefile"
)

func TestImageCaseReportsMatchDifferenceAndInvalidOutput(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "parity.yaml"), "version: 1\nunits:\n  - id: u\n    cases: cases/u.jsonl\n")
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	writeImage := func(name string) {
		var out bytes.Buffer
		if err := png.Encode(&out, img); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(root, name), out.String())
	}
	writeImage("baseline.png")
	writeImage("candidate.png")
	c := casefile.Case{ID: "screenshot", Compare: casefile.ModeImage, Baseline: casefile.Side{Argv: []string{"cat", "baseline.png"}}, Candidate: casefile.Side{Argv: []string{"cat", "candidate.png"}}}
	writeCase(t, root, "u", c)
	units := selectedUnits(t, root)
	if sum := Run(root, units, Options{}); sum.Exit != ExitPass {
		t.Fatalf("identical screenshot = %+v", sum)
	}
	if sum := capture.Run(root, units); sum.Exit != ExitPass {
		t.Fatalf("capture screenshot = %+v", sum)
	}
	if sum := Run(root, units, Options{Offline: true}); sum.Exit != ExitPass {
		t.Fatalf("offline identical screenshot = %+v", sum)
	}
	img.Set(1, 1, color.White)
	writeImage("candidate.png")
	if sum := Run(root, units, Options{}); sum.Exit != ExitMismatch {
		t.Fatalf("different screenshot = %+v", sum)
	}
	if sum := Run(root, units, Options{Offline: true}); sum.Exit != ExitMismatch {
		t.Fatalf("offline different screenshot = %+v", sum)
	}
	writeFile(t, filepath.Join(root, "candidate.png"), "invalid")
	if sum := Run(root, units, Options{}); sum.Exit != ExitBroken {
		t.Fatalf("invalid screenshot = %+v", sum)
	}
}
