package compare

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"github.com/mate1983/paritygate/internal/run"
)

func encodedPNG(t *testing.T, img image.Image, level png.CompressionLevel) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: level}).Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestImageComparesPixelsRatherThanPNGEncoding(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	img.SetNRGBA(0, 0, color.NRGBA{R: 10, G: 30, B: 50, A: 255})
	first := encodedPNG(t, img, png.NoCompression)
	second := encodedPNG(t, img, png.BestCompression)
	if bytes.Equal(first, second) {
		t.Fatal("test did not produce different PNG encodings")
	}
	result, err := Image(run.Result{Stdout: first}, run.Result{Stdout: second})
	if err != nil || !result.OK {
		t.Fatalf("same pixels in different encodings = %+v, %v", result, err)
	}
	img.SetNRGBA(1, 1, color.NRGBA{R: 255, A: 255})
	result, err = Image(run.Result{Stdout: first}, run.Result{Stdout: encodedPNG(t, img, png.DefaultCompression)})
	if err != nil || result.OK || len(result.Diffs) != 1 || !strings.Contains(result.Diffs[0].Detail, "1/4 pixels differ") || !strings.Contains(result.Diffs[0].Detail, "(1,1)") {
		t.Fatalf("changed pixel = %+v, %v", result, err)
	}
}

func TestImageRejectsInvalidOrOversizedPNG(t *testing.T) {
	valid := encodedPNG(t, image.NewRGBA(image.Rect(0, 0, 2, 2)), png.DefaultCompression)
	for _, raw := range [][]byte{[]byte("not a PNG"), valid[:len(valid)-1]} {
		if _, err := Image(run.Result{Stdout: raw}, run.Result{Stdout: raw}); err == nil {
			t.Fatal("invalid PNG was accepted")
		}
	}
	oversized := append([]byte(nil), valid...)
	binary.BigEndian.PutUint32(oversized[16:20], MaxImagePixels+1)
	binary.BigEndian.PutUint32(oversized[20:24], 1)
	binary.BigEndian.PutUint32(oversized[29:33], crc32.ChecksumIEEE(oversized[12:29]))
	if _, err := Image(run.Result{Stdout: oversized}, run.Result{Stdout: valid}); err == nil || !strings.Contains(err.Error(), "pixel limit") {
		t.Fatalf("oversized image error = %v", err)
	}
}

func TestImageReportsDimensionsAndProcessDifferences(t *testing.T) {
	a := encodedPNG(t, image.NewRGBA(image.Rect(0, 0, 2, 2)), png.DefaultCompression)
	b := encodedPNG(t, image.NewRGBA(image.Rect(0, 0, 2, 3)), png.DefaultCompression)
	result, err := Image(run.Result{Stdout: a}, run.Result{Stdout: b, ExitCode: 1, Stderr: []byte("error")})
	if err != nil || result.OK || len(result.Diffs) != 3 || !strings.Contains(result.Diffs[2].Detail, "2x2 != 2x3") {
		t.Fatalf("dimensions and process differences = %+v, %v", result, err)
	}
}
