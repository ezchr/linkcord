package gui

import (
	"image"
	"image/color"

	"gioui.org/app"
	"gioui.org/f32"
	"gioui.org/io/pointer"
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/ayn2op/arikawa/v3/discord"
)

// titleBar is the bar Discord's desktop app draws across the top of its
// window in place of the system's: the server open in its middle, the
// window's buttons at its right, and dragged anywhere else to move the
// window.
type titleBar struct {
	// mode is the window's, as the last ConfigEvent said.
	mode                     app.WindowMode
	minBtn, maxBtn, closeBtn widget.Clickable
	helpBtn                  widget.Clickable
}

// titleBarHeight is Discord's --custom-app-top-bar-height.
const titleBarHeight = unit.Dp(32)

// titleBarShown reports whether the window has the bar: not in full screen.
func (u *ui) titleBarShown() bool {
	return u.bar.mode != app.Fullscreen
}

// layoutTitleBar lays out the bar in gtx's width, 32 dp high.
func (u *ui) layoutTitleBar(gtx layout.Context) layout.Dimensions {
	b := &u.bar
	if b.minBtn.Clicked(gtx) {
		u.win.Perform(system.ActionMinimize)
	}
	if b.maxBtn.Clicked(gtx) {
		if b.mode == app.Maximized {
			u.win.Perform(system.ActionUnmaximize)
		} else {
			u.win.Perform(system.ActionMaximize)
		}
	}
	if b.closeBtn.Clicked(gtx) {
		// As the system's button: what closing does is decided where the
		// window is told it closes.
		u.win.Perform(system.ActionClose)
	}
	size := image.Pt(gtx.Constraints.Max.X, gtx.Dp(titleBarHeight))
	gtx.Constraints = layout.Exact(size)
	// The color of the window's frame, as the server list's.
	paint.FillShape(gtx.Ops, colorServers, clip.Rect{Max: size}.Op())
	// All of it moves the window; the buttons, laid out after, take their
	// own presses.
	area := clip.Rect{Max: size}.Push(gtx.Ops)
	system.ActionInputOp(system.ActionMove).Add(gtx.Ops)
	area.Pop()

	layout.Center.Layout(gtx, u.layoutTitle)
	// Back and forward at its left, and the inbox, help and the update
	// before the window's buttons, as Discord's.
	if c := u.chat; c != nil && u.screen == screenChat {
		t := op.Offset(image.Pt(gtx.Dp(8), (size.Y-gtx.Dp(24))/2)).Push(gtx.Ops)
		ngtx := gtx
		ngtx.Constraints = layout.Constraints{Max: size}
		c.layoutNavButtons(ngtx)
		t.Pop()
		if b.helpBtn.Clicked(gtx) {
			openLink("https://support.discord.com")
		}
		macro := op.Record(gtx.Ops)
		rgtx := gtx
		rgtx.Constraints = layout.Constraints{Max: size}
		dims := layout.Flex{Alignment: layout.Middle}.Layout(rgtx,
			layout.Rigid(c.layoutInboxButton),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return svgButton(gtx, &b.helpBtn, dcIconHelp, colorMuted, colorHeader)
			}),
			layout.Rigid(c.layoutUpdateButton),
		)
		call := macro.Stop()
		t = op.Offset(image.Pt(size.X-3*gtx.Dp(46)-gtx.Dp(8)-dims.Size.X, (size.Y-dims.Size.Y)/2)).Push(gtx.Ops)
		call.Add(gtx.Ops)
		t.Pop()
	}

	bw := gtx.Dp(46)
	btn := func(i int, cl *widget.Clickable, hoverBg color.NRGBA, glyph func(gtx layout.Context, col color.NRGBA)) {
		t := op.Offset(image.Pt(size.X-(3-i)*bw, 0)).Push(gtx.Ops)
		bgtx := gtx
		bgtx.Constraints = layout.Exact(image.Pt(bw, size.Y))
		cl.Layout(bgtx, func(gtx layout.Context) layout.Dimensions {
			pointer.CursorPointer.Add(gtx.Ops)
			col := colorMuted
			if cl.Hovered() {
				paint.FillShape(gtx.Ops, hoverBg, clip.Rect{Max: gtx.Constraints.Max}.Op())
				col = colorHeader
				if hoverBg == colorRed {
					col = rgb(0xffffff)
				}
			}
			glyph(gtx, col)
			return layout.Dimensions{Size: gtx.Constraints.Max}
		})
		t.Pop()
	}
	btn(0, &b.minBtn, colorHover, func(gtx layout.Context, col color.NRGBA) {
		windowGlyph(gtx, col, func(p *clip.Path, s float32) {
			p.MoveTo(f32.Pt(0, s/2))
			p.LineTo(f32.Pt(s, s/2))
		})
	})
	btn(1, &b.maxBtn, colorHover, func(gtx layout.Context, col color.NRGBA) {
		if b.mode == app.Maximized {
			// Restoring: two windows, one behind the other.
			windowGlyph(gtx, col, func(p *clip.Path, s float32) {
				o := s * 0.2
				p.MoveTo(f32.Pt(0, o))
				p.LineTo(f32.Pt(s-o, o))
				p.LineTo(f32.Pt(s-o, s))
				p.LineTo(f32.Pt(0, s))
				p.Close()
				p.MoveTo(f32.Pt(o, o))
				p.LineTo(f32.Pt(o, 0))
				p.LineTo(f32.Pt(s, 0))
				p.LineTo(f32.Pt(s, s-o))
				p.LineTo(f32.Pt(s-o, s-o))
			})
			return
		}
		windowGlyph(gtx, col, func(p *clip.Path, s float32) {
			p.MoveTo(f32.Pt(0, 0))
			p.LineTo(f32.Pt(s, 0))
			p.LineTo(f32.Pt(s, s))
			p.LineTo(f32.Pt(0, s))
			p.Close()
		})
	})
	btn(2, &b.closeBtn, colorRed, func(gtx layout.Context, col color.NRGBA) {
		windowGlyph(gtx, col, func(p *clip.Path, s float32) {
			p.MoveTo(f32.Pt(0, 0))
			p.LineTo(f32.Pt(s, s))
			p.MoveTo(f32.Pt(s, 0))
			p.LineTo(f32.Pt(0, s))
		})
	})
	return layout.Dimensions{Size: size}
}

// windowGlyph strokes, 1 dp wide, the 10 dp glyph of a window button drawn
// by path in the middle of gtx's size.
func windowGlyph(gtx layout.Context, col color.NRGBA, path func(p *clip.Path, s float32)) {
	s := float32(gtx.Dp(10))
	w := float32(gtx.Dp(1))
	size := gtx.Constraints.Max
	// On whole pixels and half ones, for a 1 px line to stay sharp.
	x := float32((size.X-int(s))/2) + w/2
	y := float32((size.Y-int(s))/2) + w/2
	defer op.Affine(f32.Affine2D{}.Offset(f32.Pt(x, y))).Push(gtx.Ops).Pop()
	var p clip.Path
	p.Begin(gtx.Ops)
	path(&p, s-w)
	paint.FillShape(gtx.Ops, col, clip.Stroke{Path: p.End(), Width: w}.Op())
}

// layoutTitle is what the bar says in its middle: the server open with its
// icon, as Discord's, or Linkcord's name out of a server.
func (u *ui) layoutTitle(gtx layout.Context) layout.Dimensions {
	th := u.th
	name, icon, seed, hasIcon := appName, "", uint64(0), false
	if c := u.chat; c != nil && u.screen == screenChat {
		if c.selGuild.IsValid() {
			if g, err := c.st.Cabinet.Guild(c.selGuild); err == nil {
				name, seed, hasIcon = g.Name, uint64(g.ID), true
				if g.Icon != "" {
					icon = cdnSize(g.IconURLWithType(discord.PNGImage))
				}
			}
		} else {
			name = "Direct messages"
		}
	}
	gtx.Constraints.Min = image.Point{}
	gtx.Constraints.Max.X = gtx.Constraints.Max.X / 2
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if !hasIcon {
				return layout.Dimensions{}
			}
			return layout.Inset{Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return u.picture(gtx, icon, 16, colorFor(seed), name, gtx.Dp(4))
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return oneLine(medium(label(th, 14, colorText, name))).Layout(gtx)
		}),
	)
}
