package gui

import (
	"image"
	"testing"
)

// TestGradientSource checks that a gradient written out as a background's
// source reads back the same.
func TestGradientSource(t *testing.T) {
	p := &pictureSettings{Gradient: []string{"#ff0000", "#00ff00", "#0000ff"}, Points: [][2]float64{{0.1, 0.2}, {0.5, 0.5}, {0.9, 0.8}}}
	cols, pts, err := parseGradient(p.source())
	if err != nil {
		t.Fatal(err)
	}
	if len(cols) != 3 || cols[1] != rgb(0x00ff00) || pts[2] != [2]float64{0.9, 0.8} {
		t.Errorf("read back %v %v", cols, pts)
	}
	if (&pictureSettings{Path: "a.png"}).source() != "a.png" {
		t.Error("a picture's source is not its file")
	}
}

// TestGradientImage checks that each color is at its point: the first
// before its dot, the last past its dot, a middle one at its own.
func TestGradientImage(t *testing.T) {
	red, green, blue := rgb(0xff0000), rgb(0x00ff00), rgb(0x0000ff)
	img := gradientImage([]colorT{red, green, blue}, [][2]float64{{0.25, 0.5}, {0.5, 0.5}, {0.75, 0.5}}, 200, 20)
	near := func(at image.Point, want colorT) {
		t.Helper()
		got := img.RGBAAt(at.X, at.Y)
		d := func(a, b uint8) int {
			if a > b {
				return int(a - b)
			}
			return int(b - a)
		}
		if d(got.R, want.R) > 3 || d(got.G, want.G) > 3 || d(got.B, want.B) > 3 {
			t.Errorf("at %v: %v, want %v", at, got, want)
		}
	}
	near(image.Pt(10, 10), red)
	near(image.Pt(50, 10), red)
	near(image.Pt(100, 10), green)
	near(image.Pt(150, 10), blue)
	near(image.Pt(190, 10), blue)
}
