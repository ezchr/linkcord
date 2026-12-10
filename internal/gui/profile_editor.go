package gui

import (
	"image"
	"log/slog"
	"net/url"

	"gioui.org/f32"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"github.com/ayn2op/arikawa/v3/api"
	"github.com/ayn2op/arikawa/v3/discord"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

// The Edit Profile window, as Discord's: the profile as others see it with
// the editing panel on its left, its sections (Nameplate, Avatar &
// Decoration, Display Name Style, Theme & Banner, Profile Effect & Frame)
// in tiles two to a row, and the Board, Activity and Wishlist tabs on the
// right. What is changed is saved by the Profiles page's code, piece by
// piece; what Discord sells (decorations, nameplates, effects, frames) is
// shown, not bought.

var iconBrush = mustIcon(icons.ImageBrush)

// profileEditor is the state of the Edit Profile window.
type profileEditor struct {
	// collapsed hides the panel, leaving the brush tab to show it again.
	collapsed        bool
	collapse, expand widget.Clickable
	// open is the tile whose editor is open under it: "name" or "theme".
	open  string
	tiles map[string]*widget.Clickable
	// removes are the little × on the avatar and banner tiles.
	removes map[string]*widget.Clickable
	panel   widget.List
	box     int

	tab  int
	tabs [3]widget.Clickable
	body widget.List

	// info is the last thing saved, to fetch the profile again after it.
	info string
}

// editProfile opens the Edit Profile window over the user's own card.
func (c *chatView) editProfile(p *profileView) {
	p.popout, p.panel, p.editing = false, false, true
	p.editor = profileEditor{}
	p.scroll.Position = layout.Position{}
	c.startProfileEdit()
	c.pedit.info, c.pedit.err = "", ""
}

// refetchProfile loads p's profile again, after a change was saved.
func (c *chatView) refetchProfile(p *profileView) {
	key := profileKey{p.user.ID, p.guildID}
	go func() {
		q := url.Values{}
		if p.guildID.IsValid() {
			q.Set("guild_id", p.guildID.String())
		}
		data, err := c.st.Client.RequestJSON[*profileData]("GET", api.EndpointUsers+p.user.ID.String()+"/profile?"+q.Encode())
		c.u.post(func() {
			if err != nil {
				slog.Warn("failed to load profile", "err", err, "user_id", p.user.ID)
				return
			}
			c.profiles[key] = data
			p.data = data
			if p.self {
				p.user = c.me
			}
			noteProfileExtras(data)
		})
	}()
}

// layoutProfileEditor draws the Edit Profile window in a window of size.
// Discord's is 962 wide and the panel's 240 more, at most 96 short of the
// window, and 800 high at most.
func (c *chatView) layoutProfileEditor(gtx layout.Context, p *profileView, size image.Point) {
	th := c.u.th
	e := &p.editor
	c.updateProfileEdit(gtx)
	if pe := &c.pedit; pe.info != e.info && !pe.busy {
		e.info = pe.info
		if pe.info != "" && !c.demo {
			c.refetchProfile(p)
		}
	}
	if e.collapse.Clicked(gtx) {
		e.collapsed = true
	}
	if e.expand.Clicked(gtx) {
		e.collapsed = false
	}
	for i := range e.tabs {
		if e.tabs[i].Clicked(gtx) {
			e.tab = i
			e.body.Position = layout.Position{}
		}
	}

	// Discord's backdrop is black at 70%, which Gio's blending in linear
	// light shows lighter: more here to look the same.
	paint.FillShape(gtx.Ops, withAlpha(rgb(0x000000), 0xe0), clip.Rect{Max: size}.Op())
	panelW := gtx.Dp(241)
	if e.collapsed {
		panelW = 0
	}
	margin := gtx.Dp(48)
	if size.X < gtx.Dp(800) {
		margin = gtx.Dp(12)
	}
	w := min(gtx.Dp(962)+panelW, size.X-2*margin)
	h := min(gtx.Dp(800), size.Y-2*margin)
	if w <= panelW+gtx.Dp(300) || h <= gtx.Dp(200) {
		return
	}
	defer op.Offset(image.Pt((size.X-w)/2, (size.Y-h)/2)).Push(gtx.Ops).Pop()
	box := image.Rectangle{Max: image.Pt(w, h)}
	radius := gtx.Dp(8)

	// The window is on the profile's theme, as Discord's; on its own
	// gray without one.
	look := c.cardLook(p)
	top, bottom, themed := p.data.themeColors(p.guildID)
	st := clip.UniformRRect(box, radius).Push(gtx.Ops)
	if themed {
		paint.LinearGradientOp{Stop1: f32.Pt(0, 0), Color1: top, Stop2: f32.Pt(0, float32(h)), Color2: bottom}.Add(gtx.Ops)
		paint.PaintOp{}.Add(gtx.Ops)
	} else {
		paint.Fill(gtx.Ops, colorCard)
	}
	st.Pop()
	hairline(gtx, box.Max, radius)
	solid(gtx, &e.box, layout.Dimensions{Size: box.Max})

	// The brush tab, on the window's left edge, shows the panel again.
	if e.collapsed {
		tw, tht := gtx.Dp(32), gtx.Dp(36)
		t := op.Offset(image.Pt(-tw+gtx.Dp(2), gtx.Dp(40))).Push(gtx.Ops)
		e.expand.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			pointer.CursorPointer.Add(gtx.Ops)
			r := image.Rectangle{Max: image.Pt(tw, tht)}
			bg := colorCard
			if themed {
				bg = top
			}
			rr := gtx.Dp(8)
			paint.FillShape(gtx.Ops, bg, clip.RRect{Rect: r, NW: rr, SW: rr}.Op(gtx.Ops))
			gtx.Constraints = layout.Exact(r.Max)
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return icon(gtx, iconBrush, 18, colorHeader) })
		})
		t.Pop()
	}

	// The panel.
	if panelW > 0 {
		pr := image.Rectangle{Max: image.Pt(panelW, h)}
		bg := colorPopup
		if themed {
			bg = withAlpha(rgb(0x000000), 0x40)
		}
		paint.FillShape(gtx.Ops, bg, clip.RRect{Rect: pr, NW: radius, SW: radius}.Op(gtx.Ops))
		paint.FillShape(gtx.Ops, look.rule, clip.Rect{Min: image.Pt(panelW-max(gtx.Dp(1), 1), 0), Max: pr.Max}.Op())
		pgtx := gtx
		pgtx.Constraints = layout.Exact(image.Pt(panelW-max(gtx.Dp(1), 1), h))
		c.layoutEditPanel(pgtx, p, look)
	}

	// The profile, and the tabs beside it. Discord's profile column is
	// 45.5% of the window, from 300 to 400 wide, 32 in from the edges.
	pad := gtx.Dp(32)
	x := panelW + pad
	cardW := min(max(int(0.455*float32(size.X-panelW-2*margin)), gtx.Dp(300)), gtx.Dp(400))
	cardW = min(cardW, w-x-pad)
	cgtx := gtx
	cgtx.Constraints = layout.Exact(image.Pt(cardW, h-2*pad))
	t := op.Offset(image.Pt(x, pad)).Push(gtx.Ops)
	c.layoutCard(cgtx, p)
	t.Pop()

	// The close button, top right.
	cs := gtx.Dp(32)
	t = op.Offset(image.Pt(w-cs-gtx.Dp(8), gtx.Dp(8))).Push(gtx.Ops)
	p.closeBtn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		pointer.CursorPointer.Add(gtx.Ops)
		r := image.Rectangle{Max: image.Pt(cs, cs)}
		if p.closeBtn.Hovered() {
			paint.FillShape(gtx.Ops, look.overlayHover, clip.Ellipse(r).Op(gtx.Ops))
		}
		gtx.Constraints = layout.Exact(r.Max)
		return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return icon(gtx, iconClose, 22, colorHeader) })
	})
	t.Pop()

	rx := x + cardW + gtx.Dp(32)
	rw := w - rx - pad
	if rw < gtx.Dp(160) {
		return
	}
	rgtx := gtx
	rgtx.Constraints = layout.Exact(image.Pt(rw, h-2*pad))
	t = op.Offset(image.Pt(rx, pad)).Push(gtx.Ops)
	defer t.Pop()
	names := []string{"Board", "Activity", "Wishlist"}
	var tabs []layout.FlexChild
	for i, name := range names {
		tabs = append(tabs, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Right: unit.Dp(24)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return e.tabs[i].Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					pointer.CursorPointer.Add(gtx.Ops)
					col := colorMuted
					if e.tab == i || e.tabs[i].Hovered() {
						col = colorHeader
					}
					d := layout.Inset{Bottom: unit.Dp(10)}.Layout(gtx, medium(label(th, 16, col, name)).Layout)
					if e.tab == i {
						paint.FillShape(gtx.Ops, colorHeader, clip.Rect{Min: image.Pt(0, d.Size.Y-gtx.Dp(2)), Max: d.Size}.Op())
					}
					return d
				})
			})
		}))
	}
	var body layout.Widget
	switch e.tab {
	case 1:
		body = c.fullProfileActivity(p)
	case 2:
		body = func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(24)}.Layout(gtx, label(th, 14, colorMuted, "Nothing on your wishlist yet.").Layout)
		}
	default:
		body = func(gtx layout.Context) layout.Dimensions { return c.layoutEditBoard(gtx, p, look) }
	}
	e.body.Axis = layout.Vertical
	layout.Flex{Axis: layout.Vertical}.Layout(rgtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			// Clear of the close button.
			gtx.Constraints.Max.X -= gtx.Dp(32)
			return layout.Flex{}.Layout(gtx, tabs...)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			paint.FillShape(gtx.Ops, look.rule, clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, max(gtx.Dp(1), 1))}.Op())
			return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, gtx.Dp(16))}
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			if e.tab == 1 {
				// The activities scroll on their own.
				p.tabList.Axis = layout.Vertical
				return body(gtx)
			}
			return listLayout(gtx, th, &e.body, 1, func(gtx layout.Context, _ int) layout.Dimensions { return body(gtx) })
		}),
	)
}

// layoutEditBoard is the Board tab: the user's widgets and, under them, the
// ones Discord suggests adding.
func (c *chatView) layoutEditBoard(gtx layout.Context, p *profileView, look cardLook) layout.Dimensions {
	th := c.u.th
	var widgets []profileGames
	if p.data != nil {
		widgets = gameWidgets(p.data.Widgets)
	}
	heading := func(txt string) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Bottom: unit.Dp(8)}.Layout(gtx, medium(label(th, 14, colorMuted, txt)).Layout)
		})
	}
	card := func(w layout.Widget) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Bottom: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return rounded(gtx, look.overlay, 8, func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					return layout.UniformInset(unit.Dp(12)).Layout(gtx, w)
				})
			})
		})
	}
	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Bottom: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, medium(label(th, 14, colorMuted, "Your Widgets")).Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						// Adding a widget is Discord's: shown, not done here.
						return rounded(gtx, look.overlay, 8, func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Top: unit.Dp(6), Bottom: unit.Dp(6), Left: unit.Dp(10), Right: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
									layout.Rigid(func(gtx layout.Context) layout.Dimensions { return dcIconPlus.Layout(gtx, 16, colorMuted) }),
									layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
									layout.Rigid(medium(label(th, 14, colorMuted, "Add Widget")).Layout),
								)
							})
						})
					}),
				)
			})
		}),
	}
	if len(widgets) == 0 {
		children = append(children, card(label(th, 14, colorMuted, "No widgets yet: games you like, play or want to play show here.").Layout))
	}
	have := make(map[string]bool)
	for _, w := range widgets {
		have[w.title] = true
		children = append(children, card(func(gtx layout.Context) layout.Dimensions { return c.layoutProfileGames(gtx, w) }))
	}
	// Discord's suggestions, of the kinds the user has not.
	suggested := []struct{ kind, title, about string }{
		{"Favorite Games", "Games I Like", "The games you like the most."},
		{"Playing", "Games in Rotation", "What you are playing these days."},
		{"Wants to Play", "Want to Play", "The games you want to play next."},
	}
	var rest []layout.FlexChild
	for _, s := range suggested {
		if have[s.kind] {
			continue
		}
		rest = append(rest, card(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(bold(label(th, 14, colorHeader, s.title)).Layout),
				layout.Rigid(label(th, 12, colorMuted, s.about).Layout),
			)
		}))
	}
	if len(rest) > 0 {
		children = append(children, layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout), heading("Suggested"))
		children = append(children, rest...)
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

// layoutEditPanel is the editing panel: the header with the collapse
// button and the profile picked, then its sections 24 apart, padded by 16.
func (c *chatView) layoutEditPanel(gtx layout.Context, p *profileView, look cardLook) layout.Dimensions {
	th := c.u.th
	e := &p.editor
	pe := &c.pedit
	e.panel.Axis = layout.Vertical
	if e.tiles == nil {
		e.tiles = make(map[string]*widget.Clickable)
		e.removes = make(map[string]*widget.Clickable)
	}
	for _, k := range []string{"name", "theme"} {
		if clickOf(e.tiles, k).Clicked(gtx) {
			if e.open == k {
				e.open = ""
			} else {
				e.open = k
			}
		}
	}
	if !pe.busy {
		if clickOf(e.tiles, "avatar").Clicked(gtx) {
			c.pickProfileImage(false)
		}
		if clickOf(e.tiles, "banner").Clicked(gtx) {
			c.pickProfileImage(true)
		}
		if clickOf(e.removes, "avatar").Clicked(gtx) {
			c.profilePatch(false, map[string]any{"avatar": nil}, "Avatar removed.")
		}
		if clickOf(e.removes, "banner").Clicked(gtx) {
			c.profilePatch(true, map[string]any{"banner": nil}, "Banner removed.")
		}
	}
	user := c.me
	header := func(gtx layout.Context) layout.Dimensions {
		d := layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					// Discord's picks a server's profile too; Linkcord edits
					// the main one here, and servers' on their own page.
					return layout.Inset{Left: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(medium(label(th, 14, colorHeader, "Main Profile")).Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions { return icon(gtx, iconExpand, 18, colorMuted) }),
						)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return e.collapse.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						pointer.CursorPointer.Add(gtx.Ops)
						s := gtx.Dp(32)
						r := image.Rectangle{Max: image.Pt(s, s)}
						if e.collapse.Hovered() {
							paint.FillShape(gtx.Ops, look.overlayHover, clip.UniformRRect(r, gtx.Dp(8)).Op(gtx.Ops))
						}
						// », two chevrons.
						for _, dx := range []int{-gtx.Dp(4), gtx.Dp(3)} {
							t := op.Offset(image.Pt((s-gtx.Dp(18))/2+dx, (s-gtx.Dp(18))/2)).Push(gtx.Ops)
							icon(gtx, iconChevron, 18, colorText)
							t.Pop()
						}
						return layout.Dimensions{Size: r.Max}
					})
				}),
			)
		})
		paint.FillShape(gtx.Ops, look.rule, clip.Rect{Min: image.Pt(0, d.Size.Y-max(gtx.Dp(1), 1)), Max: d.Size}.Op())
		return d
	}
	section := func(title string, tiles ...layout.Widget) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Bottom: unit.Dp(24)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				children := []layout.FlexChild{layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Bottom: unit.Dp(8)}.Layout(gtx, medium(label(th, 14, colorHeader, title)).Layout)
				})}
				for _, t := range tiles {
					children = append(children, layout.Rigid(t))
				}
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
			})
		})
	}
	// pair lays two square tiles side by side, 8 apart.
	pair := func(a, b layout.Widget) layout.Widget {
		return func(gtx layout.Context) layout.Dimensions {
			gap := gtx.Dp(8)
			tw := (gtx.Constraints.Max.X - gap) / 2
			tgtx := gtx
			tgtx.Constraints = layout.Exact(image.Pt(tw, tw))
			a(tgtx)
			t := op.Offset(image.Pt(tw+gap, 0)).Push(gtx.Ops)
			b(tgtx)
			t.Pop()
			return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, tw)}
		}
	}
	// tile is a square or bar of the panel, its preview in the middle and
	// its name under it; click is nil for one that only shows.
	tile := func(key, name string, click *widget.Clickable, removable bool, preview layout.Widget) layout.Widget {
		return func(gtx layout.Context) layout.Dimensions {
			size := gtx.Constraints.Min
			if size.Y == 0 {
				size = image.Pt(gtx.Constraints.Max.X, gtx.Dp(56))
			}
			draw := func(gtx layout.Context) layout.Dimensions {
				hovered := click != nil && click.Hovered()
				bg := look.overlay
				if hovered || e.open == key {
					bg = look.overlayHover
				}
				r := image.Rectangle{Max: size}
				paint.FillShape(gtx.Ops, bg, clip.UniformRRect(r, gtx.Dp(8)).Op(gtx.Ops))
				gtx.Constraints = layout.Exact(size)
				layout.Inset{Top: unit.Dp(8), Bottom: unit.Dp(8), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return layout.Center.Layout(gtx, preview)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							col := colorMuted
							if click != nil {
								col = colorText
							}
							return oneLine(medium(label(th, 12, col, name))).Layout(gtx)
						}),
					)
				})
				return layout.Dimensions{Size: size}
			}
			var d layout.Dimensions
			if click == nil {
				d = draw(gtx)
			} else {
				d = click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					pointer.CursorPointer.Add(gtx.Ops)
					return draw(gtx)
				})
			}
			if removable {
				rm := clickOf(e.removes, key)
				s := gtx.Dp(20)
				t := op.Offset(image.Pt(size.X-s-gtx.Dp(4), gtx.Dp(4))).Push(gtx.Ops)
				rm.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					pointer.CursorPointer.Add(gtx.Ops)
					r := image.Rectangle{Max: image.Pt(s, s)}
					bg := withAlpha(rgb(0x000000), 0x85)
					if rm.Hovered() {
						bg = colorRed
					}
					paint.FillShape(gtx.Ops, bg, clip.Ellipse(r).Op(gtx.Ops))
					gtx.Constraints = layout.Exact(r.Max)
					return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return icon(gtx, iconClose, 14, colorHeader) })
				})
				t.Pop()
			}
			return d
		}
	}
	none := func(gtx layout.Context) layout.Dimensions {
		return label(th, 12, colorMuted, "None").Layout(gtx)
	}

	// Nameplate.
	var nameplate layout.Widget = none
	if col := user.Collectibles; col != nil && col.Nameplate != nil && col.Nameplate.Asset != "" {
		u := col.Nameplate.URL()
		nameplate = func(gtx layout.Context) layout.Dimensions {
			w := gtx.Constraints.Max.X
			h := min(gtx.Constraints.Max.Y, w/4)
			if img := c.u.images.frame(gtx, u, gtx.Dp(480)); img != nil {
				st := clip.UniformRRect(image.Rectangle{Max: image.Pt(w, h)}, gtx.Dp(4)).Push(gtx.Ops)
				igtx := gtx
				igtx.Constraints = layout.Exact(image.Pt(w, h))
				widget.Image{Src: *img, Fit: widget.Cover}.Layout(igtx)
				st.Pop()
			}
			return layout.Dimensions{Size: image.Pt(w, h)}
		}
	}

	// Avatar & Decoration.
	avatar := func(gtx layout.Context) layout.Dimensions {
		return c.u.picture(gtx, c.animatedAvatarURL(discord.NullGuildID, user), 56, colorFor(uint64(user.ID)), user.DisplayOrUsername(), -1)
	}
	var decoration layout.Widget = none
	if deco := user.AvatarDecoration; deco != nil && deco.Asset != "" {
		decoration = func(gtx layout.Context) layout.Dimensions {
			d := c.u.picture(gtx, c.animatedAvatarURL(discord.NullGuildID, user), 48, colorFor(uint64(user.ID)), user.DisplayOrUsername(), -1)
			c.u.decoration(gtx, deco.URL(!c.u.images.lowPower), d.Size.X)
			return d
		}
	}

	// Display Name Style.
	nameStyle := func(gtx layout.Context) layout.Dimensions {
		return styledName(gtx, bold(label(th, 16, colorHeader, user.DisplayOrUsername())), user, roleLook{})
	}

	// Theme & Banner.
	theme := func(gtx layout.Context) layout.Dimensions {
		s := gtx.Dp(28)
		var cols []colorT
		if p.data != nil {
			for _, v := range p.data.UserProfile.ThemeColors {
				cols = append(cols, rgb(uint32(v)))
			}
		}
		if len(cols) == 0 {
			return label(th, 12, colorMuted, "None").Layout(gtx)
		}
		for i, col := range cols {
			r := image.Rectangle{Min: image.Pt(i*(s+gtx.Dp(4)), 0), Max: image.Pt(i*(s+gtx.Dp(4))+s, s)}
			paint.FillShape(gtx.Ops, col, clip.Ellipse(r).Op(gtx.Ops))
		}
		return layout.Dimensions{Size: image.Pt(len(cols)*(s+gtx.Dp(4))-gtx.Dp(4), s)}
	}
	bannerURL, bannerColor := c.profileBanner(p, user)
	banner := func(gtx layout.Context) layout.Dimensions {
		w := gtx.Constraints.Max.X
		h := min(gtx.Constraints.Max.Y, w*9/25)
		r := image.Rectangle{Max: image.Pt(w, h)}
		st := clip.UniformRRect(r, gtx.Dp(4)).Push(gtx.Ops)
		paint.Fill(gtx.Ops, bannerColor)
		if bannerURL != "" {
			if img := c.u.images.frame(gtx, bannerURL, w); img != nil {
				igtx := gtx
				igtx.Constraints = layout.Exact(r.Max)
				widget.Image{Src: *img, Fit: widget.Cover}.Layout(igtx)
			}
		}
		st.Pop()
		return layout.Dimensions{Size: r.Max}
	}

	// Profile Effect & Frame: shown, as Discord sells them.
	var effect layout.Widget = none
	if p.data != nil && p.data.UserProfile.ProfileEffect != nil {
		effect = func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return icon(gtx, iconBrush, 24, colorHeader) }),
				layout.Rigid(label(th, 11, colorMuted, "On").Layout),
			)
		}
	}

	status := func(gtx layout.Context) layout.Dimensions {
		switch {
		case pe.busy:
			return label(th, 13, colorMuted, "Saving…").Layout(gtx)
		case pe.err != "":
			return label(th, 13, colorRed, pe.err).Layout(gtx)
		case pe.info != "":
			return label(th, 13, colorGreen, pe.info).Layout(gtx)
		}
		return layout.Dimensions{}
	}

	sections := []layout.FlexChild{
		section("Nameplate", tile("nameplate", "Nameplate", nil, false, nameplate)),
		section("Avatar & Decoration", pair(
			tile("avatar", "Avatar", clickOf(e.tiles, "avatar"), user.Avatar != "", avatar),
			tile("decoration", "Decoration", nil, false, decoration),
		)),
		section("Display Name Style", func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(tile("name", "Display Name Style", clickOf(e.tiles, "name"), false, nameStyle)),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if e.open != "name" {
						return layout.Dimensions{}
					}
					return layout.Inset{Top: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return c.layoutEditNameStyle(gtx, look) })
				}),
			)
		}),
		section("Theme & Banner", func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(pair(
					tile("theme", "Theme", clickOf(e.tiles, "theme"), false, theme),
					tile("banner", "Banner", clickOf(e.tiles, "banner"), bannerURL != "", banner),
				)),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if e.open != "theme" {
						return layout.Dimensions{}
					}
					return layout.Inset{Top: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return c.layoutEditTheme(gtx, look) })
				}),
			)
		}),
		section("Profile Effect & Frame", pair(
			tile("effect", "Profile Effect", nil, false, effect),
			tile("frame", "Profile Frame", nil, false, none),
		)),
		layout.Rigid(status),
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(header),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return listLayout(gtx, th, &e.panel, 1, func(gtx layout.Context, _ int) layout.Dimensions {
				return layout.UniformInset(unit.Dp(16)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx, sections...)
				})
			})
		}),
	)
}

// editButtons are the save and remove buttons of an editor of the panel.
func (c *chatView) editButtons(save, off *widget.Clickable, saveTxt string) layout.Widget {
	th := c.u.th
	return func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Top: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return button(gtx, th, save, colorAccent, saveTxt) }),
				layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return button(gtx, th, off, colorMenu, "Remove") }),
			)
		})
	}
}

// colorField is a #rrggbb field with a swatch of its color before it.
func (c *chatView) colorField(ed *widget.Editor, hint string) layout.Widget {
	th := c.u.th
	return func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					col := colorMuted
					if v, ok := parseHexColor(ed.Text()); ok {
						col = rgb(uint32(v))
					}
					return dot(gtx, col, 16)
				}),
				layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return textField(gtx, th, ed, hint) }),
			)
		})
	}
}

// layoutEditTheme edits the profile's two colors.
func (c *chatView) layoutEditTheme(gtx layout.Context, look cardLook) layout.Dimensions {
	e := &c.pedit
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(c.colorField(&e.theme[0], "Primary")),
		layout.Rigid(c.colorField(&e.theme[1], "Accent")),
		layout.Rigid(c.editButtons(&e.themeSave, &e.themeOff, "Save")),
	)
}

// layoutEditNameStyle edits the display name's font, effect and colors.
func (c *chatView) layoutEditNameStyle(gtx layout.Context, look cardLook) layout.Dimensions {
	th := c.u.th
	e := &c.pedit
	chips := func(btns []widget.Clickable, name func(i int) string, on func(i int) bool) layout.Widget {
		return func(gtx layout.Context) layout.Dimensions {
			var children []layout.FlexChild
			for i := range btns {
				children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Right: unit.Dp(6), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return chip(gtx, th, &btns[i], name(i), on(i), true)
					})
				}))
			}
			return wrapLayout(gtx, children)
		}
	}
	ncolors := 1
	for _, ef := range styleEffects {
		if ef.id == e.effect {
			ncolors = ef.colors
		}
	}
	small := func(txt string) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(6)}.Layout(gtx, medium(label(th, 12, colorMuted, txt)).Layout)
		})
	}
	children := []layout.FlexChild{
		small("Font"),
		layout.Rigid(chips(e.fontBtns, func(i int) string { return styleFonts[i].name }, func(i int) bool { return styleFonts[i].id == e.font })),
		small("Effect"),
		layout.Rigid(chips(e.effectBtns, func(i int) string { return styleEffects[i].name }, func(i int) bool { return styleEffects[i].id == e.effect })),
		small("Colors"),
	}
	for i := range ncolors {
		children = append(children, layout.Rigid(c.colorField(&e.colors[i], "#rrggbb")))
	}
	children = append(children, layout.Rigid(c.editButtons(&e.styleSave, &e.styleOff, "Save")))
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}
