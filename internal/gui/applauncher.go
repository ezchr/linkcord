package gui

import (
	"image"
	"slices"
	"strings"

	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/ayn2op/arikawa/v3/discord"
)

// appLauncher is Discord's App Launcher, which the apps button of the box
// opens: a search of apps and commands, the apps used last and those of the
// server, and the page of an app with its commands.
type appLauncher struct {
	open    bool
	focused bool
	search  widget.Editor
	// app is the app whose page shows, 0 for the first page.
	app      discord.Snowflake
	list     widget.List
	backdrop widget.Clickable
	back     widget.Clickable
	apps     map[discord.Snowflake]*widget.Clickable
	cmds     map[string]*widget.Clickable
	sends    map[string]*widget.Clickable
}

// recentAppsMax is how many apps Recents keeps.
const recentAppsMax = 8

// noteAppUsed puts the app first in the launcher's Recents.
func (c *chatView) noteAppUsed(id discord.Snowflake) {
	if !id.IsValid() {
		return
	}
	a := &c.u.app
	a.RecentApps = slices.DeleteFunc(a.RecentApps, func(x discord.Snowflake) bool { return x == id })
	a.RecentApps = slices.Insert(a.RecentApps, 0, id)
	if len(a.RecentApps) > recentAppsMax {
		a.RecentApps = a.RecentApps[:recentAppsMax]
	}
	c.u.saveAppSettings()
}

// toggleAppLauncher opens the launcher, or closes it if open.
func (c *chatView) toggleAppLauncher() {
	l := &c.launcher
	if l.open {
		l.open = false
		return
	}
	*l = appLauncher{open: true, apps: l.apps, cmds: l.cmds, sends: l.sends}
	l.search.SingleLine = true
	l.list.Axis = layout.Vertical
	c.comp.emoji = nil
	c.comp.mentionOn = false
	if c.selChannel != nil {
		c.commandsFor(c.selChannel)
	}
}

// launcherCommand picks e in the box, as a click on a command does.
func (c *chatView) launcherCommand(e *cmdEntry) {
	c.launcher.open = false
	c.pickCommand(e)
}

func (c *chatView) layoutAppLauncher(gtx layout.Context) layout.Dimensions {
	th := c.u.th
	l := &c.launcher
	if !l.focused {
		gtx.Execute(key.FocusCmd{Tag: &l.search})
		l.focused = true
	}
	for {
		if _, ok := l.search.Update(gtx); !ok {
			break
		}
	}
	for {
		ev, ok := gtx.Event(key.Filter{Focus: &l.search, Name: key.NameEscape})
		if !ok {
			break
		}
		if e, ok := ev.(key.Event); ok && e.State == key.Press {
			if l.app.IsValid() {
				l.app = 0
				continue
			}
			l.open = false
			gtxFocus(c)
			return layout.Dimensions{Size: gtx.Constraints.Max}
		}
	}
	if l.back.Clicked(gtx) {
		l.app = 0
		l.list.Position = layout.Position{}
	}
	if l.apps == nil {
		l.apps = make(map[discord.Snowflake]*widget.Clickable)
		l.cmds = make(map[string]*widget.Clickable)
		l.sends = make(map[string]*widget.Clickable)
	}
	ix := c.commandsFor(c.selChannel)
	for _, a := range ix.apps {
		if clickOf(l.apps, a.ID).Clicked(gtx) {
			l.app = a.ID
			l.list.Position = layout.Position{}
			l.search.SetText("")
		}
	}
	for _, e := range ix.entries {
		k := e.cmd.ID.String() + " " + e.name()
		if clickOf(l.sends, k).Clicked(gtx) {
			l.open = false
			c.sendCommand(e, "")
			return layout.Dimensions{Size: gtx.Constraints.Max}
		}
		if clickOf(l.cmds, k).Clicked(gtx) {
			c.launcherCommand(e)
			return layout.Dimensions{Size: gtx.Constraints.Max}
		}
	}

	size := gtx.Constraints.Max
	paint.FillShape(gtx.Ops, colorPanel, clip.UniformRRect(image.Rectangle{Max: size}, gtx.Dp(8)).Op(gtx.Ops))
	defer clip.UniformRRect(image.Rectangle{Max: size}, gtx.Dp(8)).Push(gtx.Ops).Pop()
	gtx.Constraints.Min = size

	var rows []layout.Widget
	app, onPage := cmdApp{}, false
	if l.app.IsValid() {
		for _, a := range ix.apps {
			if a.ID == l.app {
				app, onPage = a, true
			}
		}
	}
	q := strings.ToLower(strings.TrimSpace(l.search.Text()))
	switch {
	case ix.loading:
		rows = append(rows, launcherNote(th, "Loading apps…"))
	case onPage:
		rows = append(rows, c.launcherAppHeader(app))
		rows = append(rows, launcherTitle(th, "Commands"))
		n := 0
		for _, e := range ix.entries {
			if e.app.ID != app.ID {
				continue
			}
			if q != "" && !strings.Contains(strings.ToLower(e.name()+" "+e.desc), q) {
				continue
			}
			rows = append(rows, c.launcherCommandRow(e, false))
			n++
		}
		if n == 0 {
			rows = append(rows, launcherNote(th, "No apps or commands match your search"))
		}
	case q != "":
		var apps, cmds []layout.Widget
		for _, a := range ix.apps {
			if strings.Contains(strings.ToLower(a.Name), q) {
				apps = append(apps, c.launcherAppRow(a))
			}
		}
		for _, e := range ix.entries {
			if strings.Contains(strings.ToLower(e.name()+" "+e.desc), q) {
				cmds = append(cmds, c.launcherCommandRow(e, true))
			}
		}
		if len(apps) > 0 {
			rows = append(rows, launcherTitle(th, "Apps"))
			rows = append(rows, apps...)
		}
		if len(cmds) > 0 {
			rows = append(rows, launcherTitle(th, "Commands"))
			rows = append(rows, cmds...)
		}
		if len(apps)+len(cmds) == 0 {
			rows = append(rows, launcherNote(th, "No apps or commands match your search"))
		}
	default:
		var recent []layout.Widget
		for _, id := range c.u.app.RecentApps {
			for _, a := range ix.apps {
				if a.ID == id {
					recent = append(recent, c.launcherAppRow(a))
				}
			}
		}
		if len(recent) > 0 {
			rows = append(rows, launcherTitle(th, "Recents"))
			rows = append(rows, recent...)
		}
		title := "Apps in this Server"
		if c.selChannel == nil || !c.selChannel.GuildID.IsValid() {
			title = "Apps"
		}
		if len(ix.apps) > 0 {
			rows = append(rows, launcherTitle(th, title))
			for _, a := range ix.apps {
				rows = append(rows, c.launcherAppRow(a))
			}
		} else {
			msg := "No apps have been installed in this server yet"
			if ix.err != "" {
				msg = "Could not load the apps: " + ix.err
			}
			rows = append(rows, launcherNote(th, msg))
		}
	}

	hint := "Search Apps & Commands"
	if onPage {
		hint = "Search " + app.Name
	}
	return layout.UniformInset(unit.Dp(12)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if !onPage {
							return layout.Dimensions{}
						}
						return layout.Inset{Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return iconButton(gtx, &l.back, iconBack, colorMuted, colorHeader)
						})
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return textField(gtx, th, &l.search, hint)
					}),
				)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return listLayout(gtx, th, &l.list, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
					return rows[i](gtx)
				})
			}),
		)
	})
}

// launcherTitle is the name of a section of the launcher.
func launcherTitle(th *material.Theme, text string) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Top: unit.Dp(12), Bottom: unit.Dp(6), Left: unit.Dp(4)}.Layout(gtx, oneLine(bold(label(th, 14, colorText, text))).Layout)
	}
}

// launcherNote is a line of the launcher that only says something.
func launcherNote(th *material.Theme, text string) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		return layout.UniformInset(unit.Dp(16)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return layout.N.Layout(gtx, label(th, 14, colorMuted, text).Layout)
		})
	}
}

// launcherAppRow is an app of the launcher's lists, as Discord's rows: its
// icon, its name and what it says it does; a click opens its page.
func (c *chatView) launcherAppRow(a cmdApp) layout.Widget {
	th := c.u.th
	return func(gtx layout.Context) layout.Dimensions {
		return rowItemPad(gtx, clickOf(c.launcher.apps, a.ID), 8, func(gtx layout.Context, hovered bool) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return c.u.picture(gtx, a.iconURL(40), 40, colorFor(uint64(a.ID)), a.Name, gtx.Dp(12))
				}),
				layout.Rigid(layout.Spacer{Width: unit.Dp(12)}.Layout),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					rows := []layout.FlexChild{layout.Rigid(oneLine(bold(label(th, 16, colorHeader, a.Name))).Layout)}
					if a.Description != "" {
						d := label(th, 14, colorMuted, firstLine(a.Description))
						d.MaxLines = 1
						d.Truncator = "…"
						rows = append(rows, layout.Rigid(d.Layout))
					}
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return icon(gtx, iconChevron, 18, colorMuted)
				}),
			)
		}, false)
	}
}

// launcherAppHeader is the top of an app's page: its icon, name and what it
// does.
func (c *chatView) launcherAppHeader(a cmdApp) layout.Widget {
	th := c.u.th
	return func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return c.u.picture(gtx, a.iconURL(64), 64, colorFor(uint64(a.ID)), a.Name, gtx.Dp(16))
				}),
				layout.Rigid(layout.Spacer{Width: unit.Dp(16)}.Layout),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					rows := []layout.FlexChild{layout.Rigid(oneLine(bold(label(th, 20, colorHeader, a.Name))).Layout)}
					if a.Description != "" {
						d := label(th, 14, colorText, a.Description)
						d.MaxLines = 3
						d.Truncator = "…"
						rows = append(rows, layout.Rigid(layout.Spacer{Height: unit.Dp(4)}.Layout), layout.Rigid(d.Layout))
					}
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
				}),
			)
		})
	}
}

// launcherCommandRow is a command of the launcher: its name and options, what
// it does under them, and, for one without options, Discord's Send. withApp
// shows its app's icon at the left, as in a search of every app.
func (c *chatView) launcherCommandRow(e *cmdEntry, withApp bool) layout.Widget {
	th := c.u.th
	l := &c.launcher
	k := e.cmd.ID.String() + " " + e.name()
	return func(gtx layout.Context) layout.Dimensions {
		return rowItemPad(gtx, clickOf(l.cmds, k), 8, func(gtx layout.Context, hovered bool) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if !withApp {
						return layout.Dimensions{}
					}
					return layout.Inset{Right: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return c.u.picture(gtx, e.app.iconURL(32), 32, colorFor(uint64(e.app.ID)), e.app.Name, -1)
					})
				}),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					head := []layout.FlexChild{layout.Rigid(oneLine(bold(label(th, 15, colorHeader, "/"+e.name()))).Layout)}
					if o := cmdOptions(e); o != "" {
						head = append(head, layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout), layout.Flexed(1, oneLine(label(th, 13, colorMuted, o)).Layout))
					}
					rows := []layout.FlexChild{layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Alignment: layout.Baseline}.Layout(gtx, head...)
					})}
					if e.desc != "" {
						d := label(th, 14, colorMuted, e.desc)
						d.MaxLines = 2
						d.Truncator = "…"
						rows = append(rows, layout.Rigid(d.Layout))
					}
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if !hovered || len(e.opts) > 0 {
						return layout.Dimensions{}
					}
					return layout.Inset{Left: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						send := clickOf(l.sends, k)
						return send.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							pointer.CursorPointer.Add(gtx.Ops)
							bg := colorAccent
							if send.Hovered() {
								bg = withAlpha(colorAccent, 0xd0)
							}
							return rounded(gtx, bg, 8, func(gtx layout.Context) layout.Dimensions {
								return layout.Inset{Top: unit.Dp(6), Bottom: unit.Dp(6), Left: unit.Dp(12), Right: unit.Dp(12)}.Layout(gtx, medium(label(th, 14, colorHeader, "Send")).Layout)
							})
						})
					})
				}),
			)
		}, false)
	}
}
