package text

import (
	"math"

	gotextot "github.com/go-text/typesetting/font/opentype"
)

// synthBoldStrength is how far, in pixels, a glyph's outline moves out on
// each side when drawn bolder than its face, at ppem pixels: as Skia's
// fake bold, which Chromium uses, it is 1/24 of the size at 9 pixels and
// 1/32 at 36 and up, between them in proportion, shared by both sides.
func synthBoldStrength(ppem float32) float32 {
	const lo, hi = 9, 36
	ratio := float32(1.0 / 24)
	switch {
	case ppem >= hi:
		ratio = 1.0 / 32
	case ppem > lo:
		t := (ppem - lo) / (hi - lo)
		ratio = 1.0/24 + t*(1.0/32-1.0/24)
	}
	return ppem * ratio / 2
}

// embolden returns the outline segs with every contour moved out by d font
// units, the holes shrinking, as FreeType's FT_Outline_Embolden: each point
// moves along the bisector of its two edges' outward normals, so far that
// both edges move d. The original segments are left as they are.
func embolden(segs []gotextot.Segment, d float32) []gotextot.Segment {
	if d <= 0 || len(segs) == 0 {
		return segs
	}
	out := make([]gotextot.Segment, len(segs))
	copy(out, segs)
	// The points of each contour, in order: references into out's args.
	type ref struct{ seg, arg int }
	var contours [][]ref
	var cur []ref
	for i, s := range out {
		n := 1
		switch s.Op {
		case gotextot.SegmentOpQuadTo:
			n = 2
		case gotextot.SegmentOpCubeTo:
			n = 3
		case gotextot.SegmentOpMoveTo:
			if len(cur) > 0 {
				contours = append(contours, cur)
			}
			cur = nil
		}
		for a := range n {
			cur = append(cur, ref{i, a})
		}
	}
	if len(cur) > 0 {
		contours = append(contours, cur)
	}
	pt := func(r ref) (float32, float32) {
		p := segs[r.seg].Args[r.arg]
		return p.X, p.Y
	}
	// The whole outline's orientation says on which side of an edge the
	// ink is: positive area is counterclockwise, with the ink on the left.
	var area float64
	for _, c := range contours {
		for i := range c {
			x0, y0 := pt(c[i])
			x1, y1 := pt(c[(i+1)%len(c)])
			area += float64(x0)*float64(y1) - float64(x1)*float64(y0)
		}
	}
	sign := float32(1)
	if area < 0 {
		sign = -1
	}
	for _, c := range contours {
		n := len(c)
		if n < 3 {
			continue
		}
		for i := range c {
			x, y := pt(c[i])
			// The nearest points before and after that are elsewhere, as a
			// closed contour repeats its first point at its end.
			var px, py, nx, ny float32
			found := false
			for k := 1; k < n; k++ {
				px, py = pt(c[(i-k+n)%n])
				if px != x || py != y {
					found = true
					break
				}
			}
			if !found {
				continue
			}
			found = false
			for k := 1; k < n; k++ {
				nx, ny = pt(c[(i+k)%n])
				if nx != x || ny != y {
					found = true
					break
				}
			}
			if !found {
				continue
			}
			// The outward normals of the edge in and the edge out.
			ix, iy := unit(x-px, y-py)
			ox, oy := unit(nx-x, ny-y)
			n1x, n1y := sign*iy, -sign*ix
			n2x, n2y := sign*oy, -sign*ox
			bx, by := n1x+n2x, n1y+n2y
			cos := 1 + n1x*n2x + n1y*n2y
			// A point where the contour turns back on itself moves along
			// one normal only, as FreeType's does.
			if cos < 0.0625 {
				bx, by, cos = n1x, n1y, 1
			}
			// So far that each edge moves d, at most twice d at sharp corners.
			k := d / cos
			if k > 2*d {
				k = 2 * d
			}
			p := &out[c[i].seg].Args[c[i].arg]
			p.X = x + bx*k
			p.Y = y + by*k
		}
	}
	return out
}

func unit(x, y float32) (float32, float32) {
	l := float32(math.Hypot(float64(x), float64(y)))
	if l == 0 {
		return 0, 0
	}
	return x / l, y / l
}
