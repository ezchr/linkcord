package text

import (
	"testing"

	gotextot "github.com/go-text/typesetting/font/opentype"
)

func square(cw bool) []gotextot.Segment {
	pts := [][2]float32{{0, 0}, {100, 0}, {100, 100}, {0, 100}}
	if cw {
		pts = [][2]float32{{0, 0}, {0, 100}, {100, 100}, {100, 0}}
	}
	segs := []gotextot.Segment{{Op: gotextot.SegmentOpMoveTo}}
	segs[0].Args[0] = gotextot.SegmentPoint{X: pts[0][0], Y: pts[0][1]}
	for _, p := range append(pts[1:], pts[0]) {
		s := gotextot.Segment{Op: gotextot.SegmentOpLineTo}
		s.Args[0] = gotextot.SegmentPoint{X: p[0], Y: p[1]}
		segs = append(segs, s)
	}
	return segs
}

// A square grows by the strength on every side, whichever way it turns, and
// the original outline is kept.
func TestEmbolden(t *testing.T) {
	for _, cw := range []bool{false, true} {
		in := square(cw)
		out := embolden(in, 4)
		minX, maxX := float32(1e9), float32(-1e9)
		for _, s := range out {
			minX, maxX = min(minX, s.Args[0].X), max(maxX, s.Args[0].X)
		}
		if minX != -4 || maxX != 104 {
			t.Errorf("cw=%v: x from %v to %v, want -4 to 104", cw, minX, maxX)
		}
		if in[1].Args[0].X != 100 && in[1].Args[0].X != 0 {
			t.Errorf("cw=%v: the input changed", cw)
		}
	}
}

func TestSynthBoldBit(t *testing.T) {
	id := newGlyphID(12<<6, 3, 77) | synthBoldBit
	ppem, face, gid := splitGlyphID(id)
	if ppem != 12<<6 || face != 3 || gid != 77 || !synthBold(id) {
		t.Fatalf("got %v %v %v %v", ppem, face, gid, synthBold(id))
	}
}
