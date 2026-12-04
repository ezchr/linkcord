package gui

import (
	"fmt"
	"image"
	"strings"

	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"github.com/ayn2op/arikawa/v3/discord"
)

// layoutCommandList is the list of slash commands above the box, as
// Discord's: the apps' icons down its left, which go to their commands, and
// the commands under the name of their app, each with its options and
// description, and the app at the right.
func (c *chatView) layoutCommandList(gtx layout.Context) layout.Dimensions {
	th := c.u.th
	cs := &c.comp
	items := cs.mentionItems
	// The apps, in the order their commands come.
	var apps []cmdApp
	first := map[discord.Snowflake]int{}
	for i, it := range items {
		if it.cmd == nil {
			continue
		}
		if _, ok := first[it.cmd.app.ID]; !ok {
			first[it.cmd.app.ID] = i
			apps = append(apps, it.cmd.app)
		}
	}
	if cs.appClicks == nil {
		cs.appClicks = make(map[discord.Snowflake]*widget.Clickable)
	}
	for _, a := range apps {
		if clickOf(cs.appClicks, a.ID).Clicked(gtx) {
			cs.mentionList.Position = layout.Position{First: first[a.ID]}
			cs.mentionSel = first[a.ID]
		}
	}
	appIcon := func(a cmdApp) string {
		if a.Icon == "" {
			return ""
		}
		return "https://cdn.discordapp.com/app-icons/" + a.ID.String() + "/" + a.Icon + ".png?size=64"
	}

	// As tall as the commands, up to Discord's 420.
	h := 0
	for i, it := range items {
		h += gtx.Dp(52)
		if it.cmd != nil && first[it.cmd.app.ID] == i {
			h += gtx.Dp(28)
		}
	}
	if len(items) == 0 {
		h = gtx.Dp(52)
	}
	gtx.Constraints.Max.Y = min(gtx.Constraints.Max.Y, gtx.Dp(420), h+gtx.Dp(16))
	gtx.Constraints.Min = gtx.Constraints.Max
	return roundedOutlined(gtx, colorPanel, 8, func(gtx layout.Context) layout.Dimensions {
		size := gtx.Constraints.Max
		defer clip.UniformRRect(image.Rectangle{Max: size}, gtx.Dp(8)).Push(gtx.Ops).Pop()
		return layout.Flex{}.Layout(gtx,
			// The apps' icons, on a darker strip.
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				w := gtx.Dp(56)
				paint.FillShape(gtx.Ops, withAlpha(rgb(0x000000), 0x40), clip.Rect{Max: image.Pt(w, size.Y)}.Op())
				gtx.Constraints = layout.Exact(image.Pt(w, size.Y))
				children := []layout.FlexChild{}
				for _, a := range apps {
					children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Top: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							cl := clickOf(cs.appClicks, a.ID)
							return cl.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								pointer.CursorPointer.Add(gtx.Ops)
								return c.u.picture(gtx, appIcon(a), 32, colorFor(uint64(a.ID)), a.Name, -1)
							})
						})
					}))
				}
				return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx, children...)
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				if len(items) == 0 {
					msg := "No commands match"
					if ix := c.commandsFor(c.selChannel); ix.loading {
						msg = "Loading commands…"
					}
					return layout.UniformInset(unit.Dp(16)).Layout(gtx, label(th, 14, colorMuted, msg).Layout)
				}
				return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return listLayout(gtx, th, &cs.mentionList, len(items), func(gtx layout.Context, i int) layout.Dimensions {
						it := items[i]
						e := it.cmd
						var rows []layout.FlexChild
						// The app's name over its first command.
						if e != nil && first[e.app.ID] == i {
							rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return layout.Inset{Top: unit.Dp(8), Bottom: unit.Dp(4), Left: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											return c.u.picture(gtx, appIcon(e.app), 16, colorFor(uint64(e.app.ID)), e.app.Name, -1)
										}),
										layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
										layout.Flexed(1, oneLine(bold(label(th, 14, colorText, e.app.Name))).Layout),
									)
								})
							}))
						}
						rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return c.layoutCommandRow(gtx, i, it)
						}))
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
					})
				})
			}),
		)
	})
}

// layoutCommandRow is a command of the list: its name, its options after a
// bar, its description under them, and its app at the right.
func (c *chatView) layoutCommandRow(gtx layout.Context, i int, it mentionItem) layout.Dimensions {
	th := c.u.th
	cs := &c.comp
	e := it.cmd
	cl := &cs.mentionClicks[i]
	return cl.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		pointer.CursorPointer.Add(gtx.Ops)
		return layout.Background{}.Layout(gtx,
			func(gtx layout.Context) layout.Dimensions {
				size := gtx.Constraints.Min
				if i == cs.mentionSel || cl.Hovered() {
					paint.FillShape(gtx.Ops, colorHover, clip.UniformRRect(image.Rectangle{Max: size}, gtx.Dp(4)).Op(gtx.Ops))
				}
				return layout.Dimensions{Size: size}
			},
			func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return layout.Inset{Top: unit.Dp(6), Bottom: unit.Dp(6), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									opts := ""
									if e != nil {
										opts = cmdOptions(e)
									}
									return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
										layout.Rigid(oneLine(bold(label(th, 16, colorHeader, it.name))).Layout),
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											if opts == "" {
												return layout.Dimensions{}
											}
											// A thin bar, then the options, as Discord's.
											return layout.Inset{Left: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
												return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
													layout.Rigid(func(gtx layout.Context) layout.Dimensions {
														s := image.Pt(max(gtx.Dp(1), 1), gtx.Dp(14))
														paint.FillShape(gtx.Ops, withAlpha(colorMuted, 0x80), clip.Rect{Max: s}.Op())
														return layout.Dimensions{Size: s}
													}),
													layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
													layout.Rigid(oneLine(label(th, 14, colorMuted, opts)).Layout),
												)
											})
										}),
									)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									if e == nil || e.desc == "" {
										return layout.Dimensions{}
									}
									return oneLine(label(th, 12, colorMuted, e.desc)).Layout(gtx)
								}),
							)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if e == nil {
								return layout.Dimensions{}
							}
							return layout.Inset{Left: unit.Dp(12)}.Layout(gtx, oneLine(label(th, 12, colorMuted, e.app.Name)).Layout)
						}),
					)
				})
			},
		)
	})
}

// cmdOptions is what a command takes, as Discord's list shows it: the
// required options by name, then how many are optional.
func cmdOptions(e *cmdEntry) string {
	var req []string
	optional := 0
	for _, o := range e.opts {
		if o.Required {
			req = append(req, o.Name)
		} else {
			optional++
		}
	}
	s := strings.Join(req, " ")
	if optional > 0 {
		if s != "" {
			s += " "
		}
		s += fmt.Sprintf("+%d %s", optional, tr("optional"))
	}
	return s
}
