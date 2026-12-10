// SPDX-License-Identifier: Unlicense OR MIT

package headless

import (
	"image"
	"image/color"
	"testing"

	"gioui.org/f32"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
)

// holeImage is a shared image a picture under the window shows in place of.
type holeImage struct {
	size  image.Point
	show  bool
	calls int
	dst   [4]float32
	shown image.Rectangle
}

func (h *holeImage) Size() image.Point                                 { return h.size }
func (h *holeImage) UseSharedTexture(f func(handle uintptr, v uint64)) { f(0, 0) }
func (h *holeImage) SharedTextureFailed(error)                         {}
func (h *holeImage) VideoHole(tag uintptr, dst [4]float32, shown image.Rectangle) bool {
	h.calls++
	h.dst, h.shown = dst, shown
	return h.show
}

// TestVideoHole checks that a shared image whose picture shows under the
// window leaves the window transparent where it is drawn, with the clip's
// round corners, and is told where it is.
func TestVideoHole(t *testing.T) {
	w, release := newTestWindow(t)
	defer release()
	g, ok := w.gpu.(interface{ SetWindowTag(uintptr) })
	if !ok {
		t.Fatal("the renderer takes no window tag")
	}
	g.SetWindowTag(1)

	white := color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}
	draw := func(h *holeImage, layer bool) *image.RGBA {
		var ops op.Ops
		paint.FillShape(&ops, white, clip.Rect{Max: image.Pt(800, 600)}.Op())
		off := op.Offset(image.Pt(100, 50)).Push(&ops)
		rr := clip.UniformRRect(image.Rect(0, 0, 400, 300), 40).Push(&ops)
		var opacity paint.OpacityStack
		if layer {
			opacity = paint.PushOpacity(&ops, 0.5)
		}
		// 200 by 150 drawn twice as large.
		sc := op.Affine(f32.Affine2D{}.Scale(f32.Point{}, f32.Pt(2, 2))).Push(&ops)
		paint.NewSharedImageOp(h).Add(&ops)
		paint.PaintOp{}.Add(&ops)
		sc.Pop()
		if layer {
			opacity.Pop()
		}
		rr.Pop()
		off.Pop()
		if err := w.Frame(&ops); err != nil {
			t.Fatal(err)
		}
		img := image.NewRGBA(image.Rectangle{Max: w.Size()})
		if err := w.Screenshot(img); err != nil {
			t.Fatal(err)
		}
		return img
	}

	h := &holeImage{size: image.Pt(200, 150), show: true}
	img := draw(h, false)
	if h.calls != 1 {
		t.Fatalf("VideoHole called %d times, want 1", h.calls)
	}
	if want := [4]float32{100, 50, 500, 350}; h.dst != want {
		t.Errorf("dst %v, want %v", h.dst, want)
	}
	if want := image.Rect(100, 50, 500, 350); h.shown != want {
		t.Errorf("shown %v, want %v", h.shown, want)
	}
	for _, c := range []struct {
		x, y  int
		alpha uint8
	}{
		{300, 200, 0},    // the middle of the hole
		{110, 200, 0},    // its left edge, inside
		{101, 51, 0xff},  // a round corner: the window shows
		{50, 50, 0xff},   // outside
		{600, 400, 0xff}, // outside
	} {
		if a := img.RGBAAt(c.x, c.y).A; a != c.alpha {
			t.Errorf("alpha at %d,%d is %#x, want %#x", c.x, c.y, a, c.alpha)
		}
	}

	// Not shown under the window yet: drawn as before.
	h = &holeImage{size: image.Pt(200, 150)}
	img = draw(h, false)
	if h.calls != 1 {
		t.Errorf("VideoHole called %d times, want 1", h.calls)
	}
	if a := img.RGBAAt(300, 200).A; a != 0xff {
		t.Errorf("drawn image has alpha %#x, want opaque", a)
	}

	// In a layer of its own: no hole, as its transparency would not reach
	// the window.
	h = &holeImage{size: image.Pt(200, 150), show: true}
	img = draw(h, true)
	if h.calls != 0 {
		t.Errorf("VideoHole called %d times in an opacity layer, want 0", h.calls)
	}
	if a := img.RGBAAt(300, 200).A; a != 0xff {
		t.Errorf("image in a layer has alpha %#x, want opaque", a)
	}

	// A window that shows nothing under it draws the image.
	g.SetWindowTag(0)
	h = &holeImage{size: image.Pt(200, 150), show: true}
	draw(h, false)
	if h.calls != 0 {
		t.Errorf("VideoHole called %d times without a window tag, want 0", h.calls)
	}
}
