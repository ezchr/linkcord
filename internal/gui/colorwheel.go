package gui

import (
	"fmt"
	"image"
	"image/color"
	"math"

	"gioui.org/gesture"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget/material"
)

// colorWheel picks a color on a wheel of hues: around it the hue, from its
// middle out how strong the color is, and a slider under it how bright.
type colorWheel struct {
	// hue, sat and val are the color, from 0 to 1, kept apart from it so
	// that the hue stays while the color is gray or black.
	hue, sat, val float32

	disk     gesture.Drag
	diameter int
	bright   slider
	// img is the wheel drawn, at full brightness, for imgSize.
	img     paint.ImageOp
	imgSize int
}

// set has the wheel show c.
func (w *colorWheel) set(c colorT) {
	h, s, v := rgbToHSV(c)
	if s > 0 && v > 0 {
		w.hue = h
	}
	w.sat, w.val = s, v
}

// color is the color picked.
func (w *colorWheel) color() colorT { return hsvToRGB(w.hue, w.sat, w.val) }

// update reads the pointer, and reports whether the color changed, and
// whether the change is done, the pointer let go.
func (w *colorWheel) update(gtx layout.Context) (changed, done bool) {
	for {
		e, ok := w.disk.Update(gtx.Metric, gtx.Source, gesture.Both)
		if !ok {
			break
		}
		switch e.Kind {
		case pointer.Press, pointer.Drag:
			if w.diameter > 0 {
				r := float32(w.diameter) / 2
				dx, dy := e.Position.X-r, e.Position.Y-r
				a := math.Atan2(float64(dy), float64(dx))
				w.hue = float32(math.Mod(a/(2*math.Pi)+1, 1))
				w.sat = clamp01(float32(math.Hypot(float64(dx), float64(dy))) / r)
				// Picking a color on a black one makes it seen.
				if w.val < 0.05 {
					w.val = 1
				}
				changed = true
			}
		case pointer.Release, pointer.Cancel:
			changed, done = true, true
		}
	}
	if r := w.bright.update(gtx); r.changed || r.released {
		w.val = r.value
		changed = true
		done = done || r.released
	}
	return changed, done
}

// layout draws the wheel, d across, and the brightness slider under it.
func (w *colorWheel) layout(gtx layout.Context, th *material.Theme, d int) layout.Dimensions {
	w.diameter = d
	if w.imgSize != d {
		w.img = paint.NewImageOp(wheelImage(d))
		w.imgSize = d
	}
	disk := image.Rect(0, 0, d, d)
	area := clip.Ellipse(disk).Push(gtx.Ops)
	w.img.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	// Darker as the brightness goes down.
	paint.ColorOp{Color: color.NRGBA{A: uint8((1-w.val)*255 + 0.5)}}.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	pointer.CursorCrosshair.Add(gtx.Ops)
	w.disk.Add(gtx.Ops)
	area.Pop()
	r := float64(d) / 2
	a := float64(w.hue) * 2 * math.Pi
	at := image.Pt(int(r+math.Cos(a)*float64(w.sat)*r), int(r+math.Sin(a)*float64(w.sat)*r))
	ring(gtx, at, gtx.Dp(7), w.color())

	y := d + gtx.Dp(12)
	t := op.Offset(image.Pt(0, y)).Push(gtx.Ops)
	sgtx := gtx
	sgtx.Constraints = layout.Exact(image.Pt(d, gtx.Constraints.Max.Y))
	sgtx.Constraints.Min.Y = 0
	sd := layout.Flex{Axis: layout.Vertical}.Layout(sgtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{}.Layout(gtx,
				layout.Flexed(1, label(th, 13, colorMuted, "Brightness").Layout),
				layout.Rigid(label(th, 13, colorText, fmt.Sprintf("%d%%", int(w.val*100+0.5))).Layout),
			)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return w.bright.layout(gtx, 0, w.val)
			})
		}),
	)
	t.Pop()
	return layout.Dimensions{Size: image.Pt(d, y+sd.Size.Y)}
}

// wheelImage draws a wheel of hues d across at full brightness: the hue by
// the angle, white in the middle. The corners, cut off by the round clip,
// go on as the rim does.
func wheelImage(d int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, d, d))
	r := float64(d) / 2
	for y := range d {
		row := img.Pix[y*img.Stride:]
		for x := range d {
			dx, dy := float64(x)+0.5-r, float64(y)+0.5-r
			h := math.Mod(math.Atan2(dy, dx)/(2*math.Pi)+1, 1)
			s := min(math.Hypot(dx, dy)/r, 1)
			c := hsvToRGB(float32(h), float32(s), 1)
			row[4*x+0], row[4*x+1], row[4*x+2], row[4*x+3] = c.R, c.G, c.B, 0xff
		}
	}
	return img
}
