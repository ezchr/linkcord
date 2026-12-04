package gui

import (
	"image"
	"image/color"
	"strings"
	"unicode"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

// pane fills a column of the given width with bg and lays out w inside it.
func pane(gtx layout.Context, bg color.NRGBA, width int, w layout.Widget) layout.Dimensions {
	size := image.Pt(width, gtx.Constraints.Max.Y)
	gtx.Constraints = layout.Exact(size)
	paint.FillShape(gtx.Ops, bg, clip.Rect{Max: size}.Op())
	w(gtx)
	return layout.Dimensions{Size: size}
}

// vcenter lays out w at the left of the area, centered vertically. Unlike
// layout.W, it frees w from the minimum height, which would make a label as
// tall as the area with its text at the top.
func vcenter(gtx layout.Context, w layout.Widget) layout.Dimensions {
	return layout.W.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.Y = 0
		return w(gtx)
	})
}

// fillMax paints the whole area available to it.
func fillMax(gtx layout.Context, bg color.NRGBA) {
	paint.FillShape(gtx.Ops, bg, clip.Rect{Max: gtx.Constraints.Max}.Op())
}

// rounded lays out w over a rounded rectangle of color bg.
func rounded(gtx layout.Context, bg color.NRGBA, radius unit.Dp, w layout.Widget) layout.Dimensions {
	return layout.Background{}.Layout(gtx,
		func(gtx layout.Context) layout.Dimensions {
			r := image.Rectangle{Max: gtx.Constraints.Min}
			paint.FillShape(gtx.Ops, bg, clip.UniformRRect(r, gtx.Dp(radius)).Op(gtx.Ops))
			return layout.Dimensions{Size: gtx.Constraints.Min}
		},
		w,
	)
}

// roundedOutlined is rounded with a thin line round it, as Discord's box to
// write a message.
func roundedOutlined(gtx layout.Context, bg color.NRGBA, radius unit.Dp, w layout.Widget) layout.Dimensions {
	dims := rounded(gtx, bg, radius, w)
	hairline(gtx, dims.Size, gtx.Dp(radius))
	return dims
}

// hairline draws a line one pixel wide, whatever the scale, just inside a
// box of size rounded by radius, as Discord's borders: sharp, not blurred
// over two pixels as a line on the box's edge would be.
func hairline(gtx layout.Context, size image.Point, radius int) {
	x0, y0 := float32(0.5), float32(0.5)
	x1, y1 := float32(size.X)-0.5, float32(size.Y)-0.5
	r := min(float32(radius)-0.5, (x1-x0)/2, (y1-y0)/2)
	r = max(r, 0)
	// The handles of a quarter circle drawn as a cubic curve.
	k := r * 0.5523
	var p clip.Path
	p.Begin(gtx.Ops)
	p.MoveTo(f32.Pt(x0+r, y0))
	p.LineTo(f32.Pt(x1-r, y0))
	p.CubeTo(f32.Pt(x1-r+k, y0), f32.Pt(x1, y0+r-k), f32.Pt(x1, y0+r))
	p.LineTo(f32.Pt(x1, y1-r))
	p.CubeTo(f32.Pt(x1, y1-r+k), f32.Pt(x1-r+k, y1), f32.Pt(x1-r, y1))
	p.LineTo(f32.Pt(x0+r, y1))
	p.CubeTo(f32.Pt(x0+r-k, y1), f32.Pt(x0, y1-r+k), f32.Pt(x0, y1-r))
	p.LineTo(f32.Pt(x0, y0+r))
	p.CubeTo(f32.Pt(x0, y0+r-k), f32.Pt(x0+r-k, y0), f32.Pt(x0+r, y0))
	p.Close()
	paint.FillShape(gtx.Ops, colorHairline(), clip.Stroke{Path: p.End(), Width: 1}.Op())
}

// colorHairline is the color of the thin lines round boxes and between
// rows, as Discord's: a little of the text's in the chat's, following the
// colors chosen.
func colorHairline() colorT { return mixSRGB(colorChat, colorText, 0.10) }

// colorEdge is the fainter line between the chat and the columns beside it.
func colorEdge() colorT { return mixSRGB(colorChat, colorText, 0.06) }

// mixSRGB is a, with t of b, mixed as the eye sees colors, opaque. Gio blends
// see-through colors in linear light, where a few percent of white over black
// shows as a fifth of it: the faint lines came out bright.
func mixSRGB(a, b colorT, t float32) colorT {
	m := func(x, y uint8) uint8 { return uint8(float32(x) + (float32(y)-float32(x))*t + 0.5) }
	return colorT{R: m(a.R, b.R), G: m(a.G, b.G), B: m(a.B, b.B), A: 0xff}
}

// hairRule is a line one pixel high across w, between rows.
func hairRule(gtx layout.Context, w int) layout.Dimensions {
	size := image.Pt(w, 1)
	paint.FillShape(gtx.Ops, colorHairline(), clip.Rect{Max: size}.Op())
	return layout.Dimensions{Size: size}
}

// label returns a text label of the given size and color.
func label(th *material.Theme, size unit.Sp, c color.NRGBA, txt string) material.LabelStyle {
	txt = drawable(tr(txt))
	noteText(txt)
	l := material.Label(th, size, txt)
	l.Color = c
	return l
}

// medium is gg sans' medium weight, as Discord's menus and buttons.
func medium(l material.LabelStyle) material.LabelStyle {
	l.Font.Weight = font.Medium
	return l
}

// bold is semibold, as Discord's names and titles are in gg sans.
func bold(l material.LabelStyle) material.LabelStyle {
	l.Font.Weight = font.SemiBold
	return l
}

func italic(l material.LabelStyle) material.LabelStyle {
	l.Font.Style = font.Italic
	return l
}

func oneLine(l material.LabelStyle) material.LabelStyle {
	l.MaxLines = 1
	l.Truncator = "…"
	return l
}

// header is the title bar at the top of a column, with a line below it.
func header(gtx layout.Context, th *material.Theme, title string) layout.Dimensions {
	height := gtx.Dp(48)
	size := image.Pt(gtx.Constraints.Max.X, height)
	gtx.Constraints = layout.Exact(size)
	paint.FillShape(gtx.Ops, colorServers, clip.Rect{Min: image.Pt(0, height-1), Max: size}.Op())
	layout.Inset{Left: unit.Dp(16), Right: unit.Dp(16)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return vcenter(gtx, oneLine(bold(label(th, 16, colorHeader, title))).Layout)
	})
	return layout.Dimensions{Size: size}
}

// rowItem is a selectable line of a sidebar list.
// rowItem is a row of a list with its hover and selection background. A
// highlighted row, such as a conversation with unread messages, is tinted.
func rowItem(gtx layout.Context, click *widget.Clickable, w func(gtx layout.Context, hovered bool) layout.Dimensions, selected bool, highlighted ...bool) layout.Dimensions {
	return rowItemPad(gtx, click, 6, w, selected, highlighted...)
}

// rowItemPad is rowItem with pad above and below what it holds: 4 for a
// channel, whose row is 34 dp high as on Discord.
func rowItemPad(gtx layout.Context, click *widget.Clickable, pad unit.Dp, w func(gtx layout.Context, hovered bool) layout.Dimensions, selected bool, highlighted ...bool) layout.Dimensions {
	return click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		pointer.CursorPointer.Add(gtx.Ops)
		hovered := click.Hovered()
		return layout.Background{}.Layout(gtx,
			func(gtx layout.Context) layout.Dimensions {
				var bg color.NRGBA
				switch {
				case selected:
					bg = colorSelected
				case hovered:
					bg = colorHover
				case len(highlighted) > 0 && highlighted[0]:
					bg = withAlpha(colorAccent, 0x30)
				}
				// Rows are rounded by 8, as Discord's.
				size := image.Pt(gtx.Constraints.Max.X, gtx.Constraints.Min.Y)
				paint.FillShape(gtx.Ops, bg, clip.UniformRRect(image.Rectangle{Max: size}, gtx.Dp(8)).Op(gtx.Ops))
				return layout.Dimensions{Size: size}
			},
			func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return layout.Inset{Top: pad, Bottom: pad, Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return w(gtx, hovered)
				})
			},
		)
	})
}

// centerIn lays out w centered in a line h high, and takes that height
// whether w is lower or higher: a glyph whose line is taller than its look,
// as a big #, keeps the row it is in at h.
func centerIn(gtx layout.Context, h unit.Dp, w layout.Widget) layout.Dimensions {
	hh := gtx.Dp(h)
	cgtx := gtx
	cgtx.Constraints.Min.Y = 0
	m := op.Record(gtx.Ops)
	dims := w(cgtx)
	call := m.Stop()
	off := op.Offset(image.Pt(0, (hh-dims.Size.Y)/2)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	off.Pop()
	return layout.Dimensions{Size: image.Pt(dims.Size.X, hh), Baseline: dims.Baseline}
}

// button is a filled button with a hand cursor, as Discord's small ones:
// rounded by 8, 32 high, in gg sans' medium.
func button(gtx layout.Context, th *material.Theme, click *widget.Clickable, bg color.NRGBA, txt string) layout.Dimensions {
	return buttonColored(gtx, th, click, bg, colorHeader, txt)
}

// criticalButton is Discord's button for what removes: red on a faint red.
func criticalButton(gtx layout.Context, th *material.Theme, click *widget.Clickable, txt string) layout.Dimensions {
	return buttonColored(gtx, th, click, withAlpha(colorRed, 0x26), colorRed, txt)
}

// buttonColored is button with its text in fg.
func buttonColored(gtx layout.Context, th *material.Theme, click *widget.Clickable, bg, fg color.NRGBA, txt string) layout.Dimensions {
	b := material.Button(th, click, tr(txt))
	b.Background = bg
	b.Color = fg
	b.CornerRadius = unit.Dp(8)
	b.TextSize = 14
	b.Font.Weight = font.Medium
	b.Inset = layout.Inset{Top: unit.Dp(7), Bottom: unit.Dp(7), Left: unit.Dp(12), Right: unit.Dp(12)}
	// Stack drops the minimum size of its children; keep it so that callers
	// can stretch the button.
	minSize := gtx.Constraints.Min
	return layout.Stack{}.Layout(gtx,
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min = minSize
			return b.Layout(gtx)
		}),
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			defer clip.Rect{Max: gtx.Constraints.Min}.Push(gtx.Ops).Pop()
			pointer.CursorPointer.Add(gtx.Ops)
			return layout.Dimensions{Size: gtx.Constraints.Min}
		}),
	)
}

// textField is an editor over a dark rounded background.
func textField(gtx layout.Context, th *material.Theme, ed *widget.Editor, hint string) layout.Dimensions {
	// Outlined, so that it shows on any colors chosen, even all black.
	return layout.Stack{}.Layout(gtx,
		layout.Stacked(func(gtx layout.Context) layout.Dimensions { return textFieldBody(gtx, th, ed, hint) }),
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			hairline(gtx, gtx.Constraints.Min, gtx.Dp(8))
			return layout.Dimensions{Size: gtx.Constraints.Min}
		}),
	)
}

// textFieldBody is the box of a text field as Discord's: 40 high for a
// line, rounded by 8, the text 12 from its sides.
func textFieldBody(gtx layout.Context, th *material.Theme, ed *widget.Editor, hint string) layout.Dimensions {
	return rounded(gtx, colorServers, 8, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return layout.Inset{Top: unit.Dp(10), Bottom: unit.Dp(10), Left: unit.Dp(12), Right: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			e := material.Editor(th, ed, tr(hint))
			e.HintColor = colorMuted
			e.Color = colorText
			e.TextSize = 16
			e.SelectionColor = withAlpha(colorAccent, 0x80)
			return e.Layout(gtx)
		})
	})
}

// avatar is a circle of color bg with the initials of name, the stand-in for
// a picture that is not loaded.
func avatar(gtx layout.Context, th *material.Theme, size unit.Dp, bg color.NRGBA, name string, radius int) layout.Dimensions {
	px := gtx.Dp(size)
	if radius < 0 {
		radius = px / 2
	}
	r := image.Rectangle{Max: image.Pt(px, px)}
	paint.FillShape(gtx.Ops, bg, clip.UniformRRect(r, radius).Op(gtx.Ops))
	gtx.Constraints = layout.Exact(r.Max)
	layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		l := bold(label(th, unit.Sp(float32(size)*0.36), colorHeader, initials(name)))
		l.Alignment = text.Middle
		l.MaxLines = 1
		return l.Layout(gtx)
	})
	return layout.Dimensions{Size: r.Max}
}

// initials returns up to three letters that stand for name, as Discord does
// for servers without an icon.
func initials(name string) string {
	var b strings.Builder
	n := 0
	for _, word := range strings.Fields(name) {
		for _, r := range word {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				b.WriteRune(r)
				n++
			}
			break
		}
		if n == 3 {
			break
		}
	}
	if n == 0 {
		for _, r := range name {
			return string(r)
		}
		return "?"
	}
	return b.String()
}

// colorFor returns a stable color for an id, for avatars without a picture.
func colorFor(id uint64) color.NRGBA {
	palette := []color.NRGBA{rgb(0x5865f2), rgb(0x3ba55c), rgb(0xfaa61a), rgb(0xed4245), rgb(0xeb459e), rgb(0x747f8d)}
	return palette[(id>>22)%uint64(len(palette))]
}

func withAlpha(c color.NRGBA, a uint8) color.NRGBA {
	c.A = a
	return c
}

// dot is a small filled circle, used for unread and status indicators.
func dot(gtx layout.Context, c color.NRGBA, size unit.Dp) layout.Dimensions {
	px := gtx.Dp(size)
	r := image.Rectangle{Max: image.Pt(px, px)}
	paint.FillShape(gtx.Ops, c, clip.Ellipse(r).Op(gtx.Ops))
	return layout.Dimensions{Size: r.Max}
}
