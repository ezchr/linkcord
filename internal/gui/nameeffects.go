package gui

import (
	"image"
	"image/color"
	"math"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/ayn2op/arikawa/v3/discord"
)

// The effects of a display name, as Discord draws them (study, 14-display-
// name-styles.md), still: the first frame of those that move, which is how
// Discord shows them where motion is reduced.
const (
	nameEffectNeon  = 3
	nameEffectToon  = 4
	nameEffectPop   = 5
	nameEffectGlow  = 6
	nameEffectPrism = 7
	nameEffectGummy = 8
)

// effectName draws l in the colors and effect of st.
func effectName(gtx layout.Context, l material.LabelStyle, st *discord.DisplayNameStyles) layout.Dimensions {
	a := l.Color.A
	cols := make([]color.NRGBA, 0, len(st.Colors))
	for _, c := range st.Colors {
		cols = append(cols, nameRGB(c, a))
	}
	main := cols[0]
	em := float32(gtx.Sp(l.TextSize))
	white := color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: max(a, 1)}
	switch st.EffectID {
	case discord.DisplayNameEffectGradient, nameEffectGlow:
		if len(cols) < 2 {
			break
		}
		return gradientName(gtx, l, cols[0], cols[1])
	case nameEffectNeon:
		// A glow of the color around a white name outlined in it, a
		// little more saturated and lighter.
		h, s, li := nameToHSL(main)
		stroke := nameFromHSL(h, min(1, s*1.2), min(0.6, li+0.1), a)
		// The blur of Discord's text-shadow, as two faint rings.
		glow := main
		for _, ring := range []struct {
			r float32
			a uint8
		}{{1.5 + 0.06*em, a / 28}, {3 + 0.1*em, a / 50}} {
			glow.A = ring.a
			for i := range 12 {
				t := float64(i) * math.Pi / 6
				drawNameAt(gtx, l, glow, f32.Pt(ring.r*float32(math.Cos(t)), ring.r*float32(math.Sin(t))))
			}
		}
		outlineName(gtx, l, stroke, 1+0.04*em)
		l.Color = white
		return l.Layout(gtx)
	case nameEffectToon:
		// A dark outline, the name fading from white at its top to the
		// color at its bottom.
		h, s, li := nameToHSL(main)
		outlineName(gtx, l, nameFromHSL(h, s, max(0.12, 0.4*li), a), 1.6+0.04*em)
		return verticalGradientName(gtx, l, white, main)
	case nameEffectPop:
		// The name white, outlined dark, over a copy of it in the color a
		// little below.
		h, s, li := nameToHSL(main)
		drawNameAt(gtx, l, main, f32.Pt(0, 0.08*em))
		outlineName(gtx, l, nameFromHSL(h, s, li*0.2, a), 1.2+0.04*em)
		l.Color = white
		return l.Layout(gtx)
	case nameEffectPrism:
		return prismName(gtx, l, cols)
	case nameEffectGummy:
		return gummyName(gtx, l, cols)
	}
	l.Color = main
	return l.Layout(gtx)
}

// drawNameAt draws l in col, moved by off, taking no room.
func drawNameAt(gtx layout.Context, l material.LabelStyle, col color.NRGBA, off f32.Point) {
	l.Color = col
	m := op.Record(gtx.Ops)
	l.Layout(gtx)
	call := m.Stop()
	t := op.Affine(f32.Affine2D{}.Offset(off)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	t.Pop()
}

// outlineName draws l in col all around where it will be drawn, w pixels
// out: an outline, the name drawn over it.
func outlineName(gtx layout.Context, l material.LabelStyle, col color.NRGBA, w float32) {
	// A CSS text stroke is centered on the letters' edge: half of it shows
	// outside them.
	w /= 2
	for i := range 8 {
		t := float64(i) * math.Pi / 4
		drawNameAt(gtx, l, col, f32.Pt(w*float32(math.Cos(t)), w*float32(math.Sin(t))))
	}
}

// verticalGradientName draws l fading from top to bottom.
func verticalGradientName(gtx layout.Context, l material.LabelStyle, top, bottom color.NRGBA) layout.Dimensions {
	m := op.Record(gtx.Ops)
	dims := l.Layout(gtx)
	m.Stop()
	mat := op.Record(gtx.Ops)
	paint.LinearGradientOp{Stop1: f32.Pt(0, 0), Color1: top, Stop2: f32.Pt(0, float32(max(dims.Size.Y, 1))), Color2: bottom}.Add(gtx.Ops)
	return widget.Label{Alignment: l.Alignment, MaxLines: l.MaxLines, Truncator: l.Truncator}.
		Layout(gtx, l.Shaper, l.Font, l.TextSize, l.Text, mat.Stop())
}

// prismName draws l through the colors from left to right, each fading
// into the next, as Discord's prism.
func prismName(gtx layout.Context, l material.LabelStyle, cols []color.NRGBA) layout.Dimensions {
	m := op.Record(gtx.Ops)
	dims := l.Layout(gtx)
	m.Stop()
	n := len(cols)
	if n < 2 {
		return dims
	}
	w := float32(max(dims.Size.X, 1))
	seg := w / float32(n)
	for i := range n {
		x0, x1 := float32(i)*seg, float32(i+1)*seg
		st := clip.Rect{Min: image.Pt(int(x0), -dims.Size.Y), Max: image.Pt(int(math.Ceil(float64(x1))), 2*dims.Size.Y)}.Push(gtx.Ops)
		mat := op.Record(gtx.Ops)
		paint.LinearGradientOp{Stop1: f32.Pt(x0, 0), Color1: cols[i], Stop2: f32.Pt(x1, 0), Color2: cols[(i+1)%n]}.Add(gtx.Ops)
		widget.Label{Alignment: l.Alignment, MaxLines: l.MaxLines, Truncator: l.Truncator}.
			Layout(gtx, l.Shaper, l.Font, l.TextSize, l.Text, mat.Stop())
		st.Pop()
	}
	return dims
}

// gummyName draws each letter of l in the next of the colors.
func gummyName(gtx layout.Context, l material.LabelStyle, cols []color.NRGBA) layout.Dimensions {
	full := op.Record(gtx.Ops)
	dims := l.Layout(gtx)
	full.Stop()
	x := 0
	k := 0
	for _, r := range l.Text {
		ll := l
		ll.Text = string(r)
		ll.MaxLines = 1
		ll.Color = cols[k%len(cols)]
		if r != ' ' {
			k++
		}
		lg := gtx
		lg.Constraints.Min = image.Point{}
		lg.Constraints.Max.X = max(gtx.Constraints.Max.X-x, 0)
		if lg.Constraints.Max.X == 0 {
			break
		}
		t := op.Offset(image.Pt(x, 0)).Push(gtx.Ops)
		d := ll.Layout(lg)
		t.Pop()
		x += d.Size.X
	}
	return dims
}

// nameToHSL is col's hue, saturation and lightness, each 0 to 1.
func nameToHSL(col color.NRGBA) (h, s, l float64) {
	r, g, b := float64(col.R)/255, float64(col.G)/255, float64(col.B)/255
	mx, mn := max(r, g, b), min(r, g, b)
	l = (mx + mn) / 2
	if mx == mn {
		return 0, 0, l
	}
	d := mx - mn
	if l > 0.5 {
		s = d / (2 - mx - mn)
	} else {
		s = d / (mx + mn)
	}
	switch mx {
	case r:
		h = (g - b) / d
		if g < b {
			h += 6
		}
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	return h / 6, s, l
}

// nameFromHSL is the color of hue h, saturation s and lightness l, alpha a.
func nameFromHSL(h, s, l float64, a uint8) color.NRGBA {
	l = min(max(l, 0), 1)
	if s == 0 {
		v := uint8(l*255 + 0.5)
		return color.NRGBA{R: v, G: v, B: v, A: a}
	}
	q := l * (1 + s)
	if l >= 0.5 {
		q = l + s - l*s
	}
	p := 2*l - q
	hue := func(t float64) float64 {
		t = t - math.Floor(t)
		switch {
		case t < 1.0/6:
			return p + (q-p)*6*t
		case t < 0.5:
			return q
		case t < 2.0/3:
			return p + (q-p)*(2.0/3-t)*6
		}
		return p
	}
	return color.NRGBA{R: uint8(hue(h+1.0/3)*255 + 0.5), G: uint8(hue(h)*255 + 0.5), B: uint8(hue(h-1.0/3)*255 + 0.5), A: a}
}
