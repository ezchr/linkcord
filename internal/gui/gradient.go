package gui

import (
	"fmt"
	"image"
	"strconv"
	"strings"
)

// A gradient theme is a background made of two or three colors blending
// across the window, instead of a picture. It is kept in pictureSettings
// and goes through everything a picture does: the columns are shown over
// it, and a theme is made of its colors.
//
// Each color is at a point of the window. The gradient runs along the line
// from the first color's point to the last's: before the first it is all
// the first color, past the last all the last, and a middle color sits
// where its point falls along that line.

// gradientPrefix starts the source of a background that is a gradient,
// where a picture's source is its file.
const gradientPrefix = "gradient:"

const (
	// gradientDim is how dark a gradient is made at first. A gradient is
	// chosen for its colors, which a picture's darkening would hide.
	gradientDim       = 30
	maxGradientColors = 3
)

// gradientPreset is a gradient to choose at once, going from the top left
// corner to the bottom right.
type gradientPreset struct {
	name   string
	colors []string
}

var gradientPresets = []gradientPreset{
	{"Aurora", []string{"#00c9a7", "#3a6ff7", "#8e2de2"}},
	{"Ocean", []string{"#0f2027", "#2c5364", "#00b4db"}},
	{"Twilight", []string{"#2b1055", "#7597de"}},
	{"Blossom", []string{"#f8a5c2", "#c06c84", "#6c5b7b"}},
	{"Citrus", []string{"#f9d423", "#ff4e50"}},
	{"Mint", []string{"#1d976c", "#93f9b9"}},
	{"Ember", []string{"#200122", "#6f0000", "#c94b4b"}},
	{"Cotton Candy", []string{"#a1c4fd", "#c2e9fb", "#fbc2eb"}},
	{"Neon", []string{"#f72585", "#7209b7", "#4cc9f0"}},
	{"Moss", []string{"#134e5e", "#71b280"}},
	{"Dune", []string{"#3e2723", "#a1887f", "#d7ccc8"}},
	{"Blurple", []string{"#1e1f4b", "#5865f2", "#a5b4fc"}},
}

// defaultGradientPoints are where n colors go at first: evenly from the top
// left corner to the bottom right.
func defaultGradientPoints(n int) [][2]float64 {
	pts := make([][2]float64, n)
	for i := range pts {
		f := float64(i) / float64(max(n-1, 1))
		pts[i] = [2]float64{f, f}
	}
	return pts
}

// gradient reports whether the background is a gradient.
func (p *pictureSettings) gradient() bool {
	return p != nil && len(p.Gradient) >= 2
}

// points are where each color of the gradient is.
func (p *pictureSettings) points() [][2]float64 {
	if len(p.Points) == len(p.Gradient) {
		return p.Points
	}
	return defaultGradientPoints(len(p.Gradient))
}

// source is what the background is made from: its picture's file, or its
// gradient written out; "" for none.
func (p *pictureSettings) source() string {
	if p == nil {
		return ""
	}
	if p.gradient() {
		return gradientSource(p.gradientColors(), p.points())
	}
	return p.Path
}

// gradientSource writes a gradient out, as backgrounds are keyed.
func gradientSource(cols []colorT, pts [][2]float64) string {
	var b strings.Builder
	b.WriteString(gradientPrefix)
	for i, c := range cols {
		if i > 0 {
			b.WriteByte(';')
		}
		x, y := 0.0, 0.0
		if i < len(pts) {
			x, y = pts[i][0], pts[i][1]
		}
		fmt.Fprintf(&b, "%s %.4f %.4f", hexOf(c), x, y)
	}
	return b.String()
}

// gradientColors are the colors of p's gradient, read.
func (p *pictureSettings) gradientColors() []colorT {
	out := make([]colorT, 0, len(p.Gradient))
	for _, h := range p.Gradient {
		c, ok := parseHex(h)
		if !ok {
			c = colorT{A: 0xff}
		}
		out = append(out, c)
	}
	return out
}

// parseGradient reads a gradient's source: its colors and their points.
func parseGradient(src string) ([]colorT, [][2]float64, error) {
	spec, ok := strings.CutPrefix(src, gradientPrefix)
	if !ok {
		return nil, nil, fmt.Errorf("not a gradient: %q", src)
	}
	var cols []colorT
	var pts [][2]float64
	for _, stop := range strings.Split(spec, ";") {
		f := strings.Fields(stop)
		if len(f) != 3 {
			return nil, nil, fmt.Errorf("bad stop %q in a gradient", stop)
		}
		c, ok := parseHex(f[0])
		x, errX := strconv.ParseFloat(f[1], 64)
		y, errY := strconv.ParseFloat(f[2], 64)
		if !ok || errX != nil || errY != nil {
			return nil, nil, fmt.Errorf("bad stop %q in a gradient", stop)
		}
		cols = append(cols, c)
		pts = append(pts, [2]float64{x, y})
	}
	if len(cols) < 2 {
		return nil, nil, fmt.Errorf("a gradient needs two colors: %q", src)
	}
	return cols, pts, nil
}

// gradientImage paints the gradient of cols, each at its point of pts,
// over w by h pixels.
func gradientImage(cols []colorT, pts [][2]float64, w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	n := len(cols)
	if n == 0 || w <= 0 || h <= 0 {
		return img
	}
	fw, fh := float64(w), float64(h)
	ax, ay := pts[0][0]*fw, pts[0][1]*fh
	vx, vy := pts[n-1][0]*fw-ax, pts[n-1][1]*fh-ay
	l2 := vx*vx + vy*vy
	if l2 < 1 {
		// The first and last points together: no line to run along.
		l2, vx, vy = 1, 0, 0
	}
	// Where each color is along the line, from 0 to 1, in order.
	offs := make([]float64, n)
	offs[n-1] = 1
	for i := 1; i < n-1; i++ {
		o := ((pts[i][0]*fw-ax)*vx + (pts[i][1]*fh-ay)*vy) / l2
		offs[i] = min(max(o, offs[i-1]), 1)
	}
	for y := range h {
		row := img.Pix[y*img.Stride:]
		py := float64(y) + 0.5 - ay
		for x := range w {
			t := ((float64(x)+0.5-ax)*vx + py*vy) / l2
			t = min(max(t, 0), 1)
			k := 0
			for k < n-2 && t > offs[k+1] {
				k++
			}
			f := 1.0
			if span := offs[k+1] - offs[k]; span > 0 {
				f = min(max((t-offs[k])/span, 0), 1)
			}
			a, b := cols[k], cols[k+1]
			// A little noise, under one step of a color, keeps the
			// gradient from showing bands where it is stretched.
			noise := (float64((x*7+y*13)%16) - 7.5) / 32
			mix := func(p, q uint8) uint8 {
				v := float64(p) + (float64(q)-float64(p))*f + noise
				return uint8(min(max(v+0.5, 0), 255))
			}
			row[4*x+0] = mix(a.R, b.R)
			row[4*x+1] = mix(a.G, b.G)
			row[4*x+2] = mix(a.B, b.B)
			row[4*x+3] = 0xff
		}
	}
	return img
}

// makeGradientBackground makes the gradient src for a window of win, kept
// smaller as a picture is: stretched, a gradient stays smooth.
func makeGradientBackground(src string, win image.Point, low bool) (backgroundResult, error) {
	cols, pts, err := parseGradient(src)
	if err != nil {
		return backgroundResult{}, err
	}
	shrink := 2
	if low {
		shrink = 4
	}
	w, h := max(win.X/shrink, 16), max(win.Y/shrink, 16)
	img := gradientImage(cols, pts, w, h)
	samples := pictureSamples(img, 48)
	return backgroundResult{img: img, bright: brightSample(samples), palette: derivePalette(samples)}, nil
}
