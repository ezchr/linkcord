package gui

import (
	"encoding/json"
	"fmt"
	"image"
	"log/slog"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"
	"github.com/ayn2op/arikawa/v3/api"
	"github.com/ayn2op/arikawa/v3/discord"
)

// The Board of the Edit Profile window: the user's widgets, which it adds,
// removes and orders as Discord's (whose Add Widget, removal and order are
// in the web bundle's 55c79837dd5d046f.js), pending like the rest and
// saved with PUT /users/@me/widgets. Games are found by name with
// Discord's /games/autocomplete.

// demoGames are what the demo finds, as no search is asked of Discord.
var demoGames = []gameResult{
	{"1001", "Minecraft"}, {"1002", "Rocket League"}, {"1003", "Stardew Valley"},
	{"1004", "Terraria"}, {"1005", "Celeste"}, {"1006", "Hollow Knight"},
}

// gameName is the name of the game id: as found, or as Discord names the
// application.
func (c *chatView) gameName(id string) (name, icon string) {
	if v, ok := gameNames.Load(id); ok {
		return v.(string), ""
	}
	if n, err := strconv.ParseUint(id, 10, 64); err == nil {
		name, icon, _ = c.appInfo(discord.AppID(n))
		return name, icon
	}
	return "", ""
}

// cloneWidgets copies ws, so that a change does not touch the draft's.
func cloneWidgets(ws []profileWidget) []profileWidget {
	out := slices.Clone(ws)
	for i := range out {
		out[i].games = slices.Clone(out[i].games)
	}
	return out
}

// addEditorWidget adds a widget of kind at the top, as Discord's, and
// opens its search for games.
func (c *chatView) addEditorWidget(p *profileView, kind string) {
	e := &p.editor
	if slices.ContainsFunc(e.widgets, func(w profileWidget) bool { return w.kind == kind }) {
		return
	}
	e.setWidgets(p, append([]profileWidget{{kind: kind}}, cloneWidgets(e.widgets)...))
	e.searchKind, e.results, e.searchFor = kind, nil, ""
	e.search.SetText("")
	e.tab = 0
}

// addWidgetItems are the widgets Add Widget offers: the kinds of game
// widgets not on the Board.
func (c *chatView) addWidgetItems(p *profileView) func() []menuItem {
	return func() []menuItem {
		e := &p.editor
		var items []menuItem
		for _, k := range gameWidgetKinds {
			if slices.ContainsFunc(e.widgets, func(w profileWidget) bool { return w.kind == k.kind }) {
				continue
			}
			kind := k.kind
			items = append(items, menuItem{key: "widget" + kind, text: k.title, hint: k.about, act: func() { c.addEditorWidget(p, kind) }})
		}
		if len(items) == 0 {
			items = append(items, menuItem{title: true, text: "All the widgets are on your Board"})
		}
		return items
	}
}

// updateEditorWidgets handles the clicks of the Board.
func (c *chatView) updateEditorWidgets(gtx layout.Context, p *profileView) {
	e := &p.editor
	if e.addWidget.Clicked(gtx) {
		c.openMenu(c.pointerAt, 260, c.addWidgetItems(p))
	}
	for _, k := range gameWidgetKinds {
		if clickOf(e.widgetBtns, "suggest"+k.kind).Clicked(gtx) {
			c.addEditorWidget(p, k.kind)
		}
	}
	for i := range e.widgets {
		key := strconv.Itoa(i)
		w := e.widgets[i]
		switch {
		case clickOf(e.widgetBtns, key+"up").Clicked(gtx) && i > 0:
			ws := cloneWidgets(e.widgets)
			ws[i-1], ws[i] = ws[i], ws[i-1]
			e.setWidgets(p, ws)
			return
		case clickOf(e.widgetBtns, key+"down").Clicked(gtx) && i < len(e.widgets)-1:
			ws := cloneWidgets(e.widgets)
			ws[i+1], ws[i] = ws[i], ws[i+1]
			e.setWidgets(p, ws)
			return
		case clickOf(e.widgetBtns, key+"remove").Clicked(gtx):
			ws := cloneWidgets(e.widgets)
			e.setWidgets(p, slices.Delete(ws, i, i+1))
			if e.searchKind == w.kind {
				e.searchKind = ""
			}
			return
		case clickOf(e.widgetBtns, key+"add").Clicked(gtx):
			if e.searchKind == w.kind {
				e.searchKind = ""
			} else {
				e.searchKind, e.results, e.searchFor = w.kind, nil, ""
				e.search.SetText("")
			}
		}
		for j, g := range w.games {
			if clickOf(e.widgetBtns, key+"game"+g.GameID).Clicked(gtx) {
				ws := cloneWidgets(e.widgets)
				ws[i].games = slices.Delete(ws[i].games, j, j+1)
				e.setWidgets(p, ws)
				return
			}
		}
		if w.kind == e.searchKind {
			for _, r := range e.results {
				if !clickOf(e.widgetBtns, "result"+r.id).Clicked(gtx) {
					continue
				}
				_, most, _ := gameWidgetKind(w.kind)
				if len(w.games) >= most || slices.ContainsFunc(w.games, func(g widgetEntry) bool { return g.GameID == r.id }) {
					continue
				}
				gameNames.Store(r.id, r.name)
				ws := cloneWidgets(e.widgets)
				// New games go first, as Discord adds them.
				ws[i].games = append([]widgetEntry{{GameID: r.id}}, ws[i].games...)
				e.setWidgets(p, ws)
				if len(ws[i].games) >= most {
					e.searchKind = ""
				}
				return
			}
		}
	}
	c.searchGames(gtx, p)
}

// searchGames asks for the games named as written, 300 ms after the
// writing stops.
func (c *chatView) searchGames(gtx layout.Context, p *profileView) {
	e := &p.editor
	if e.searchKind == "" {
		return
	}
	q := strings.TrimSpace(e.search.Text())
	if q == e.searchFor {
		return
	}
	now := gtx.Now
	if e.searchAt.IsZero() {
		e.searchAt = now.Add(300 * time.Millisecond)
	}
	if now.Before(e.searchAt) {
		gtx.Execute(op.InvalidateCmd{At: e.searchAt})
		return
	}
	e.searchAt, e.searchFor = time.Time{}, q
	if q == "" {
		e.results = nil
		return
	}
	if c.demo {
		e.results = nil
		for _, g := range demoGames {
			if strings.Contains(strings.ToLower(g.name), strings.ToLower(q)) {
				e.results = append(e.results, g)
			}
		}
		return
	}
	gen := e.gen
	go func() {
		list, err := c.st.Client.RequestJSON[[]struct {
			ID   json.RawMessage `json:"id"`
			Name string          `json:"name"`
		}]("GET", api.Endpoint+"games/autocomplete?q="+url.QueryEscape(q))
		c.u.post(func() {
			if c.profile != p || e.gen != gen || e.searchFor != q {
				return
			}
			if err != nil {
				slog.Warn("could not search the games", "err", err)
				return
			}
			e.results = nil
			for _, g := range list {
				// Discord sends the id as a number or a string.
				id := strings.Trim(string(g.ID), `"`)
				if id != "" && g.Name != "" {
					e.results = append(e.results, gameResult{id, g.Name})
				}
			}
		})
	}()
}

// layoutEditBoard is the Board tab: the user's widgets, each with its
// order, its removal and its games, and under them the ones Discord
// suggests adding.
func (c *chatView) layoutEditBoard(gtx layout.Context, p *profileView, look cardLook) layout.Dimensions {
	th := c.u.th
	e := &p.editor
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
	// small is a round button of an icon.
	small := func(click *widget.Clickable, ic *svgIcon, enabled bool) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				s := gtx.Dp(24)
				col := colorMuted
				if !enabled {
					col = withAlpha(colorMuted, 0x60)
				}
				return click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					if enabled {
						pointer.CursorPointer.Add(gtx.Ops)
						if click.Hovered() {
							col = colorHeader
							rounded(gtx, look.overlayHover, 6, func(gtx layout.Context) layout.Dimensions {
								return layout.Dimensions{Size: image.Pt(s, s)}
							})
						}
					}
					gtx.Constraints = layout.Exact(image.Pt(s, s))
					return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return icon(gtx, ic, 16, col) })
				})
			})
		})
	}
	addButton := func(click *widget.Clickable, txt string) layout.Widget {
		return func(gtx layout.Context) layout.Dimensions {
			return click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				pointer.CursorPointer.Add(gtx.Ops)
				bg := look.overlay
				if click.Hovered() {
					bg = look.overlayHover
				}
				return rounded(gtx, bg, 8, func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Top: unit.Dp(6), Bottom: unit.Dp(6), Left: unit.Dp(10), Right: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions { return dcIconPlus.Layout(gtx, 16, colorText) }),
							layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
							layout.Rigid(medium(label(th, 14, colorText, txt)).Layout),
						)
					})
				})
			})
		}
	}
	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Bottom: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, medium(label(th, 14, colorMuted, "Your Widgets")).Layout),
					layout.Rigid(addButton(&e.addWidget, "Add Widget")),
				)
			})
		}),
	}
	if len(e.widgets) == 0 {
		children = append(children, card(label(th, 14, colorMuted, "Choose from our library of Widgets to share more about yourself and your interests").Layout))
	}
	for i, w := range e.widgets {
		key := strconv.Itoa(i)
		title, most, game := gameWidgetKind(w.kind)
		if !game {
			title = map[string]string{"clips_gallery": "Clips Gallery", "application": "App Widget"}[w.kind]
			if title == "" {
				title = w.kind
			}
		}
		children = append(children, card(func(gtx layout.Context) layout.Dimensions {
			rows := []layout.FlexChild{
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					head := []layout.FlexChild{layout.Flexed(1, bold(label(th, 14, colorHeader, title)).Layout)}
					if game {
						head = append(head, layout.Rigid(label(th, 12, colorMuted, fmt.Sprintf("%d/%d", len(w.games), most)).Layout))
					}
					head = append(head,
						small(clickOf(e.widgetBtns, key+"up"), dcIconChevronUp, i > 0),
						small(clickOf(e.widgetBtns, key+"down"), dcIconChevronDown, i < len(e.widgets)-1),
						small(clickOf(e.widgetBtns, key+"remove"), dcIconTrash, true),
					)
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx, head...)
				}),
			}
			if !game {
				rows = append(rows, layout.Rigid(label(th, 12, colorMuted, "Edited on Discord; kept as it is.").Layout))
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
			}
			if len(w.games) == 0 {
				rows = append(rows, layout.Rigid(label(th, 12, colorMuted, "Add a game to show this widget.").Layout))
			}
			for _, g := range w.games {
				rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					name, iconURL := c.gameName(g.GameID)
					if name == "" {
						name = "…"
					}
					return layout.Inset{Top: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions { return c.u.picture(gtx, iconURL, 28, colorPanel, name, 6) }),
							layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
							layout.Flexed(1, oneLine(label(th, 13, colorText, name)).Layout),
							small(clickOf(e.widgetBtns, key+"game"+g.GameID), iconClose, true),
						)
					})
				}))
			}
			if len(w.games) < most {
				rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Top: unit.Dp(8)}.Layout(gtx, addButton(clickOf(e.widgetBtns, key+"add"), "Add Game"))
				}))
			}
			if e.searchKind == w.kind {
				rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Top: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						e.search.SingleLine = true
						return textField(gtx, th, &e.search, "Search")
					})
				}))
				for _, r := range e.results {
					click := clickOf(e.widgetBtns, "result"+r.id)
					rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							pointer.CursorPointer.Add(gtx.Ops)
							col := colorText
							if click.Hovered() {
								col = colorHeader
							}
							return layout.Inset{Top: unit.Dp(6), Bottom: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
									layout.Rigid(func(gtx layout.Context) layout.Dimensions { return dcIconPlus.Layout(gtx, 16, colorMuted) }),
									layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
									layout.Flexed(1, oneLine(label(th, 13, col, r.name)).Layout),
								)
							})
						})
					}))
				}
			}
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
		}))
	}
	// Discord's suggestions, of the kinds the user has not.
	var rest []layout.FlexChild
	for _, k := range gameWidgetKinds {
		if slices.ContainsFunc(e.widgets, func(w profileWidget) bool { return w.kind == k.kind }) {
			continue
		}
		click := clickOf(e.widgetBtns, "suggest"+k.kind)
		rest = append(rest, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Bottom: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					pointer.CursorPointer.Add(gtx.Ops)
					bg := look.overlay
					if click.Hovered() {
						bg = look.overlayHover
					}
					return rounded(gtx, bg, 8, func(gtx layout.Context) layout.Dimensions {
						gtx.Constraints.Min.X = gtx.Constraints.Max.X
						return layout.UniformInset(unit.Dp(12)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
										layout.Rigid(bold(label(th, 14, colorHeader, k.title)).Layout),
										layout.Rigid(label(th, 12, colorMuted, k.about).Layout),
									)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions { return dcIconPlus.Layout(gtx, 20, colorText) }),
							)
						})
					})
				})
			})
		}))
	}
	if len(rest) > 0 {
		children = append(children, layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout), heading("Suggested"))
		children = append(children, rest...)
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}
