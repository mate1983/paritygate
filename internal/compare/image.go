package compare

import (
	"bytes"
	"fmt"
	"image"
	"image/png"

	"github.com/mate1983/paritygate/internal/run"
)

// MaxImagePixels bounds memory and CPU used by a decoded screenshot.
const MaxImagePixels = 16_000_000

func decodePNG(data []byte) (image.Image, error) {
	config, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("invalid PNG")
	}
	if config.Width <= 0 || config.Height <= 0 || int64(config.Width) > MaxImagePixels/int64(config.Height) {
		return nil, fmt.Errorf("PNG exceeds the %d-pixel limit", MaxImagePixels)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("invalid PNG")
	}
	return img, nil
}

// Image compares PNG dimensions and every decoded pixel exactly. Encoding and
// metadata differences do not change the result; no tolerance or mask is used.
// Invalid images are execution errors, rather than matching or differing images.
func Image(baseline, candidate run.Result) (Outcome, error) {
	var diffs []Diff
	if baseline.ExitCode != candidate.ExitCode {
		diffs = append(diffs, Diff{Kind: "exit", Detail: fmt.Sprintf("%d != %d", baseline.ExitCode, candidate.ExitCode)})
	}
	if !bytes.Equal(baseline.Stderr, candidate.Stderr) {
		diffs = append(diffs, streamDiff("stderr", baseline.Stderr, candidate.Stderr))
	}
	a, err := decodePNG(baseline.Stdout)
	if err != nil {
		return Outcome{}, fmt.Errorf("baseline image: %w", err)
	}
	b, err := decodePNG(candidate.Stdout)
	if err != nil {
		return Outcome{}, fmt.Errorf("candidate image: %w", err)
	}
	ab, bb := a.Bounds(), b.Bounds()
	if ab.Dx() != bb.Dx() || ab.Dy() != bb.Dy() {
		diffs = append(diffs, Diff{Kind: "image", Path: "stdout", Detail: fmt.Sprintf("dimensions %dx%d != %dx%d", ab.Dx(), ab.Dy(), bb.Dx(), bb.Dy())})
		return Outcome{OK: false, Diffs: diffs}, nil
	}
	var changed int64
	firstX, firstY := -1, -1
	for y := 0; y < ab.Dy(); y++ {
		for x := 0; x < ab.Dx(); x++ {
			ar, ag, ablue, aa := a.At(ab.Min.X+x, ab.Min.Y+y).RGBA()
			br, bg, bblue, ba := b.At(bb.Min.X+x, bb.Min.Y+y).RGBA()
			if ar != br || ag != bg || ablue != bblue || aa != ba {
				changed++
				if firstX < 0 {
					firstX, firstY = x, y
				}
			}
		}
	}
	if changed > 0 {
		total := int64(ab.Dx()) * int64(ab.Dy())
		diffs = append(diffs, Diff{Kind: "image", Path: "stdout", Detail: fmt.Sprintf("%d/%d pixels differ (%.4f%%); first at (%d,%d)", changed, total, 100*float64(changed)/float64(total), firstX, firstY)})
	}
	return Outcome{OK: len(diffs) == 0, Diffs: diffs}, nil
}
