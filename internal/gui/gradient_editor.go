package gui

import (
	"fmt"
	"image"
	"math"
	"slices"

	"gioui.org/f32"
	"gioui.org/gesture"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
)

// gradientEditor is the state of the gradient part of the Background
// section: the gradients to choose at once, and the editor of the one
// chosen, a small window with a dot for each color to drag where that
// color is, and a wheel to pick the color of the dot selected.
type gradientEditor struct {
	presets map[int]*widget.Clickable
	// previews are the presets drawn, by source.
	previews map[string]paint.ImageOp

	// The small window: its size, its picture and what it was made of,
	// and the dot being dragged, -1 for none.
	area     gesture.Drag
	areaSize image.Point
	img      paint.ImageOp
	imgOf    string
	dragging int

	// selected is the color the wheel edits.
	selected int
	wheel    colorWheel
	hex      widget.Editor
	stops    [maxGradientColors]widget.Clickable
	add, del widget.Clickable
	// editing is set while a color or a dot changes, until it is let go:
	// the theme is made of the colors only then.
	editing bool
	// shown is the color the wheel and the code show, and which, so that
	// they show the gradient's when it changes from elsewhere, as when the
	// page opens.
	shown string
}

// handlePad is the room around the small window for the dots at its
// edges.
const handlePad = 12

// chooseGradient makes the gradient of cols the background, from the top
// left corner to the bottom right, and its colors the theme.
func (c *chatView) chooseGradient(cols []string) {
	u := c.u
	cv := &c.settings.look.custom
	prev := u.appearance.Picture
	next := &pictureSettings{
		Gradient: slices.Clone(cols),
		Points:   defaultGradientPoints(len(cols)),
		Dim:      gradientDim,
	}
	if prev != nil {
		next.Opacity = prev.Opacity
		if prev.gradient() {
			next.Dim = prev.Dim
		}
	}
	cv.prevPicture, cv.pictureErr = prev, ""
	u.appearance.Picture = next
	g := &cv.grad
	g.selected = 0
	g.wheel.set(next.gradientColors()[0])
	g.hex.SetText(next.Gradient[0])
	c.rebuildGradient()
}

// rebuildGradient makes the background of the gradient as it is now, and
// a theme of its colors once made.
func (c *chatView) rebuildGradient() {
	u := c.u
	p := u.appearance.Picture
	if !p.gradient() {
		return
	}
	p.Colors = nil
	u.bg.failed = ""
	win := u.bg.seen
	if win.X <= 0 || win.Y <= 0 {
		win = image.Pt(1280, 720)
	}
	u.buildBackground(backgroundKey{path: p.source(), blur: min(max(p.Blur, 0), maxBlur), low: u.images != nil && u.images.lowPower, win: win}, true)
	c.themeChanged(true)
}

// updateGradient reads the gradient part's clicks, drags and colors.
func (c *chatView) updateGradient(gtx layout.Context) {
	cv := &c.settings.look.custom
	g := &cv.grad
	if g.hex.SingleLine == false {
		g.hex.SingleLine, g.hex.Submit = true, true
	}
	if g.presets == nil {
		g.presets = make(map[int]*widget.Clickable)
	}
	for i := range gradientPresets {
		if clickOf(g.presets, i).Clicked(gtx) {
			c.chooseGradient(gradientPresets[i].colors)
		}
	}
	p := c.u.appearance.Picture
	if !p.gradient() {
		g.dragging = -1
		return
	}
	if len(p.Points) != len(p.Gradient) {
		p.Points = slices.Clone(p.points())
	}
	g.selected = min(max(g.selected, 0), len(p.Gradient)-1)
	selectColor := func(i int) {
		g.selected = i
		col := p.gradientColors()[i]
		g.wheel.set(col)
		g.hex.SetText(hexOf(col))
		g.shown = fmt.Sprint(i, hexOf(col))
	}
	if cur := fmt.Sprint(g.selected, hexOf(p.gradientColors()[g.selected])); cur != g.shown && !g.editing {
		selectColor(g.selected)
	}
	for i := range p.Gradient {
		if g.stops[i].Clicked(gtx) {
			selectColor(i)
		}
	}
	if g.add.Clicked(gtx) && len(p.Gradient) < maxGradientColors {
		// A new color in the middle, between the last two, as the last.
		n := len(p.Gradient)
		a, b := p.Points[n-2], p.Points[n-1]
		mid := [2]float64{(a[0] + b[0]) / 2, (a[1] + b[1]) / 2}
		p.Gradient = slices.Insert(p.Gradient, n-1, p.Gradient[n-1])
		p.Points = slices.Insert(p.Points, n-1, mid)
		selectColor(n - 1)
		c.rebuildGradient()
	}
	if g.del.Clicked(gtx) && len(p.Gradient) > 2 {
		i := g.selected
		p.Gradient = slices.Delete(p.Gradient, i, i+1)
		p.Points = slices.Delete(p.Points, i, i+1)
		selectColor(min(i, len(p.Gradient)-1))
		c.rebuildGradient()
	}

	// Dragging a dot moves where its color is; pressing near one selects
	// it.
	for {
		e, ok := g.area.Update(gtx.Metric, gtx.Source, gesture.Both)
		if !ok {
			break
		}
		size := g.areaSize
		if size.X <= 0 || size.Y <= 0 {
			continue
		}
		pad := float32(gtx.Dp(handlePad))
		e.Position.X -= pad
		e.Position.Y -= pad
		switch e.Kind {
		case pointer.Press:
			g.dragging = -1
			best := float64(gtx.Dp(18))
			for i, pt := range p.Points {
				d := math.Hypot(float64(e.Position.X)-pt[0]*float64(size.X), float64(e.Position.Y)-pt[1]*float64(size.Y))
				if d <= best {
					best, g.dragging = d, i
				}
			}
			if g.dragging >= 0 {
				selectColor(g.dragging)
			}
		case pointer.Drag:
			if g.dragging >= 0 && g.dragging < len(p.Points) {
				p.Points[g.dragging] = [2]float64{
					min(max(float64(e.Position.X)/float64(size.X), 0), 1),
					min(max(float64(e.Position.Y)/float64(size.Y), 0), 1),
				}
				g.editing = true
			}
		case pointer.Release, pointer.Cancel:
			if g.dragging >= 0 && g.editing {
				g.editing = false
				c.rebuildGradient()
			}
			g.dragging = -1
		}
	}

	if changed, done := g.wheel.update(gtx); changed {
		v := g.wheel.color()
		p.Gradient[g.selected] = hexOf(v)
		g.hex.SetText(hexOf(v))
		g.shown = fmt.Sprint(g.selected, hexOf(v))
		g.editing = true
		if done {
			g.editing = false
			c.rebuildGradient()
		}
	}
	for {
		ev, ok := g.hex.Update(gtx)
		if !ok {
			break
		}
		if _, ok := ev.(widget.SubmitEvent); ok {
			if v, ok := parseHex(g.hex.Text()); ok {
				p.Gradient[g.selected] = hexOf(v)
				g.wheel.set(v)
				g.shown = fmt.Sprint(g.selected, hexOf(v))
				c.rebuildGradient()
			}
		}
	}
}

// gradientRows are the gradient part of the Background section.
func (c *chatView) gradientRows() []layout.Widget {
	th := c.u.th
	g := &c.settings.look.custom.grad
	return []layout.Widget{
		func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(16)}.Layout(gtx, label(th, 16, colorHeader, "Gradient").Layout)
		},
		settingsText(th, "Two or three colors blending across the window. Pick one, then drag the dots to where each color goes and pick their colors on the wheel."),
		func(gtx layout.Context) layout.Dimensions {
			p := c.u.appearance.Picture
			var children []layout.FlexChild
			for i, gp := range gradientPresets {
				chosen := p.gradient() && slices.Equal(p.Gradient, gp.colors) && slices.Equal(p.points(), defaultGradientPoints(len(gp.colors)))
				children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return c.layoutGradientPreset(gtx, clickOf(g.presets, i), gp, chosen)
				}))
			}
			return layout.Inset{Top: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return wrapLayout(gtx, children)
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			if !c.u.appearance.Picture.gradient() {
				return layout.Dimensions{}
			}
			return layout.Inset{Top: unit.Dp(12)}.Layout(gtx, c.layoutGradientEditor)
		},
	}
}

// layoutGradientPreset is a preset as a small window of its gradient with
// its name under it, outlined when chosen.
func (c *chatView) layoutGradientPreset(gtx layout.Context, click *widget.Clickable, gp gradientPreset, chosen bool) layout.Dimensions {
	th := c.u.th
	g := &c.settings.look.custom.grad
	w, h := gtx.Dp(76), gtx.Dp(48)
	return layout.Inset{Right: unit.Dp(10), Bottom: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			pointer.CursorPointer.Add(gtx.Ops)
			cols := make([]colorT, len(gp.colors))
			for i, h := range gp.colors {
				cols[i], _ = parseHex(h)
			}
			pts := defaultGradientPoints(len(cols))
			key := gradientSource(cols, pts)
			if g.previews == nil {
				g.previews = make(map[string]paint.ImageOp)
			}
			img, ok := g.previews[key]
			if !ok {
				img = paint.NewImageOp(gradientImage(cols, pts, 76, 48))
				g.previews[key] = img
			}
			r := gtx.Dp(8)
			box := image.Rect(0, 0, w, h)
			area := clip.UniformRRect(box, r).Push(gtx.Ops)
			sc := op.Affine(f32.Affine2D{}.Scale(f32.Point{}, f32.Pt(float32(w)/76, float32(h)/48))).Push(gtx.Ops)
			img.Add(gtx.Ops)
			paint.PaintOp{}.Add(gtx.Ops)
			sc.Pop()
			area.Pop()
			outline, width := withAlpha(colorMuted, 0x60), max(gtx.Dp(1), 1)
			if chosen {
				outline, width = colorAccent, gtx.Dp(2)
			} else if click.Hovered() {
				outline = colorMuted
			}
			paint.FillShape(gtx.Ops, outline, clip.Stroke{Path: clip.UniformRRect(box, r).Path(gtx.Ops), Width: float32(width)}.Op())
			lgtx := gtx
			lgtx.Constraints = layout.Exact(image.Pt(w, gtx.Dp(20)))
			layoutAt(lgtx, image.Pt(0, h+gtx.Dp(4)), func(gtx layout.Context) layout.Dimensions {
				return layout.Center.Layout(gtx, oneLine(label(th, 12, colorText, gp.name)).Layout)
			})
			return layout.Dimensions{Size: image.Pt(w, h+gtx.Dp(24))}
		})
	})
}

// layoutGradientEditor is the small window with the dots, the wheel beside
// it, and the colors under them.
func (c *chatView) layoutGradientEditor(gtx layout.Context) layout.Dimensions {
	th := c.u.th
	g := &c.settings.look.custom.grad
	p := c.u.appearance.Picture
	wheel := gtx.Dp(150)
	gap := gtx.Dp(20)
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					// The window's shape, as large as there is room.
					pad := gtx.Dp(handlePad)
					win := c.u.bg.seen
					if win.X <= 0 || win.Y <= 0 {
						win = image.Pt(16, 10)
					}
					w := min(gtx.Constraints.Max.X-2*pad, gtx.Dp(400))
					h := w * win.Y / win.X
					if maxH := gtx.Dp(240); h > maxH {
						h, w = maxH, maxH*win.X/win.Y
					}
					return c.layoutGradientArea(gtx, p, image.Pt(w, h))
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Dimensions{Size: image.Pt(gap, 0)}
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return g.wheel.layout(gtx, th, wheel)
				}),
			)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				children := []layout.FlexChild{}
				for i := range p.Gradient {
					children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return g.stops[i].Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								pointer.CursorPointer.Add(gtx.Ops)
								d := swatch(gtx, p.gradientColors()[i], 28)
								if i == g.selected {
									s := d.Size.X
									paint.FillShape(gtx.Ops, colorAccent, clip.Stroke{Path: clip.UniformRRect(image.Rect(-2, -2, s+2, s+2), gtx.Dp(7)).Path(gtx.Ops), Width: float32(gtx.Dp(2))}.Op())
								}
								return d
							})
						})
					}))
				}
				children = append(children,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						gtx.Constraints.Max.X = gtx.Dp(110)
						gtx.Constraints.Min.X = gtx.Constraints.Max.X
						return layout.Inset{Left: unit.Dp(4), Right: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return textField(gtx, th, &g.hex, "#rrggbb")
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if len(p.Gradient) >= maxGradientColors {
							return layout.Dimensions{}
						}
						return layout.Inset{Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return button(gtx, th, &g.add, colorSecondaryButton, "Add Color")
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if len(p.Gradient) <= 2 {
							return layout.Dimensions{}
						}
						return button(gtx, th, &g.del, colorSecondaryButton, "Remove Color")
					}),
				)
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx, children...)
			})
		}),
	)
}

// layoutGradientArea is the window in small, size, painted with the
// gradient, with a dot of each color where it is.
func (c *chatView) layoutGradientArea(gtx layout.Context, p *pictureSettings, size image.Point) layout.Dimensions {
	g := &c.settings.look.custom.grad
	g.areaSize = size
	pad := gtx.Dp(handlePad)
	defer op.Offset(image.Pt(pad, pad)).Push(gtx.Ops).Pop()
	src := p.source()
	if g.imgOf != src {
		g.img = paint.NewImageOp(gradientImage(p.gradientColors(), p.points(), max(size.X/2, 1), max(size.Y/2, 1)))
		g.imgOf = src
	}
	r := gtx.Dp(8)
	box := image.Rectangle{Max: size}
	// The dots are dragged from the room around the window as well.
	drag := clip.Rect(box.Inset(-pad)).Push(gtx.Ops)
	pointer.CursorPointer.Add(gtx.Ops)
	g.area.Add(gtx.Ops)
	drag.Pop()
	area := clip.UniformRRect(box, r).Push(gtx.Ops)
	b := g.img.Size()
	sc := op.Affine(f32.Affine2D{}.Scale(f32.Point{}, f32.Pt(float32(size.X)/float32(max(b.X, 1)), float32(size.Y)/float32(max(b.Y, 1))))).Push(gtx.Ops)
	g.img.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	sc.Pop()
	area.Pop()
	paint.FillShape(gtx.Ops, withAlpha(colorMuted, 0x60), clip.Stroke{Path: clip.UniformRRect(box, r).Path(gtx.Ops), Width: float32(max(gtx.Dp(1), 1))}.Op())
	cols := p.gradientColors()
	pts := p.points()
	// The line the gradient runs along, from the first dot to the last.
	first, last := pts[0], pts[len(pts)-1]
	var line clip.Path
	line.Begin(gtx.Ops)
	line.MoveTo(f32.Pt(float32(first[0])*float32(size.X), float32(first[1])*float32(size.Y)))
	line.LineTo(f32.Pt(float32(last[0])*float32(size.X), float32(last[1])*float32(size.Y)))
	paint.FillShape(gtx.Ops, withAlpha(colorT{R: 0xff, G: 0xff, B: 0xff, A: 0xff}, 0x90), clip.Stroke{Path: line.End(), Width: float32(max(gtx.Dp(1.5), 1))}.Op())
	for i, pt := range pts {
		at := image.Pt(int(pt[0]*float64(size.X)), int(pt[1]*float64(size.Y)))
		dot := gtx.Dp(8)
		if i == g.selected {
			dot = gtx.Dp(10)
		}
		ring(gtx, at, dot, cols[i])
	}
	return layout.Dimensions{Size: size.Add(image.Pt(2*pad, 2*pad))}
}
