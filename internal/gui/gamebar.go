package gui

import (
	"image"
	"strconv"

	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/ayn2op/arikawa/v3/discord"
)

// gameBar is the game being played, shown above the user panel as on
// Discord: its picture and name, whether it is shared, and a button to
// stream it.
type gameBar struct {
	sharing, stream widget.Clickable
}

// gameSharing reports whether the game with the application id shows on
// the user's status: not while Invisible, nor when the user keeps it, or
// all activity, off.
func (c *chatView) gameSharing(id string) bool {
	if c.status(discord.NullGuildID, c.me.ID) == discord.InvisibleStatus || c.activityHidden(id) {
		return false
	}
	if a := &c.settings.acct; a.loaded && !a.settings.ShowCurrentGame {
		return false
	}
	return true
}

func (c *chatView) layoutGameBar(gtx layout.Context) layout.Dimensions {
	if len(c.games) == 0 {
		return layout.Dimensions{}
	}
	th := c.u.th
	g := c.games[0].game
	b := &c.gameBar
	shared := c.gameSharing(g.ID)
	if b.sharing.Clicked(gtx) {
		id, name := g.ID, g.Name
		c.openMenu(c.pointerAt, 240, func() []menuItem {
			items := []menuItem{
				{title: true, text: "Activity Sharing"},
				{key: "sharegame", text: tr("Share") + " " + name, check: checked(!c.activityHidden(id)), act: func() {
					c.toggleActivityHidden(id, name)
					c.menu.stay = true
				}},
			}
			if c.status(discord.NullGuildID, c.me.ID) == discord.InvisibleStatus {
				items = append(items, menuItem{sep: true},
					menuItem{key: "online", text: "Go Online", hint: "Invisible hides what you play.", act: func() {
						c.setStatus(discord.OnlineStatus)
					}})
			}
			return items
		})
	}
	if b.stream.Clicked(gtx) {
		c.screenShareClicked()
	}
	size := image.Pt(gtx.Constraints.Max.X, gtx.Dp(56))
	gtx.Constraints = layout.Exact(size)
	paint.FillShape(gtx.Ops, colorPanel, clip.Rect{Max: size}.Op())
	return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				// The game's icon, or a controller for one without.
				url := ""
				if n, err := strconv.ParseUint(g.ID, 10, 64); err == nil {
					url = c.appIconURL(discord.AppID(n))
				}
				if url != "" {
					return c.u.picture(gtx, url, 32, colorServers, g.Name, gtx.Dp(8))
				}
				s := gtx.Dp(32)
				r := image.Rectangle{Max: image.Pt(s, s)}
				paint.FillShape(gtx.Ops, colorServers, clip.UniformRRect(r, gtx.Dp(8)).Op(gtx.Ops))
				gtx.Constraints = layout.Exact(r.Max)
				return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return dcIconGameController.Layout(gtx, 20, colorMuted)
				})
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.Y = 0
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(oneLine(bold(label(th, 14, colorHeader, g.Name))).Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if shared {
							return layout.Dimensions{}
						}
						// As Discord's: what is not shared says so, and
						// opens what to share.
						return b.sharing.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							pointer.CursorPointer.Add(gtx.Ops)
							col := colorMuted
							if b.sharing.Hovered() {
								col = colorText
							}
							return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
								layout.Rigid(oneLine(medium(label(th, 12, col, "Not Sharing"))).Layout),
								layout.Rigid(layout.Spacer{Width: unit.Dp(2)}.Layout),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return icon(gtx, iconExpand, 14, col)
								}),
							)
						})
					}),
				)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				col := colorMuted
				if c.u.streaming() {
					col = colorGreen
				}
				return svgButton(gtx, &b.stream, dcIconScreenArrow, col, colorHeader)
			}),
		)
	})
}
