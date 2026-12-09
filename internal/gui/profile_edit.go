package gui

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"

	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"
	"github.com/ayn2op/arikawa/v3/api"
	"github.com/ayn2op/arikawa/v3/discord"
	"github.com/ayn2op/arikawa/v3/utils/httputil"
	"github.com/ncruces/zenity"
)

// The fonts and effects of a display name, as Discord's editor offers them
// (docs 14-display-name-styles.md of the study).
var (
	styleFonts = []struct {
		id   int
		name string
	}{
		{11, "Default"}, {3, "Sakura"}, {4, "Jellybean"}, {6, "Modern"}, {7, "Medieval"}, {8, "8Bit"},
		{10, "Vampyre"}, {12, "Tempo"}, {13, "Monkey Bars"}, {14, "Mainframe"}, {15, "Headbang"}, {16, "Journal"}, {17, "Pricedown"},
	}
	styleEffects = []struct {
		id     int
		name   string
		colors int
	}{
		{1, "Solid", 1}, {2, "Gradient", 2}, {3, "Neon", 1}, {4, "Toon", 1}, {5, "Pop", 1}, {8, "Gummy", 4}, {7, "Prism", 5},
	}
)

// profileEdit is the part of the Profiles page that changes the avatar,
// banner, profile colors and name style, each saved on its own.
type profileEdit struct {
	started bool
	busy    bool
	info    string
	err     string

	avatar, avatarOff, banner, bannerOff widget.Clickable
	theme                                [2]widget.Editor
	themeSave, themeOff                  widget.Clickable

	font, effect       int
	fontBtns           []widget.Clickable
	effectBtns         []widget.Clickable
	colors             [5]widget.Editor
	styleSave, styleOff widget.Clickable
}

func hexOfColor(v int) string { return fmt.Sprintf("#%06x", v&0xffffff) }

func parseHexColor(s string) (int, bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) != 6 {
		return 0, false
	}
	v, err := strconv.ParseUint(s, 16, 32)
	return int(v), err == nil
}

// startProfileEdit fills the editors from the user as Discord has them.
func (c *chatView) startProfileEdit() {
	e := &c.pedit
	if e.started {
		return
	}
	e.started = true
	e.fontBtns = make([]widget.Clickable, len(styleFonts))
	e.effectBtns = make([]widget.Clickable, len(styleEffects))
	for i := range e.theme {
		e.theme[i].SingleLine = true
	}
	for i := range e.colors {
		e.colors[i].SingleLine = true
		e.colors[i].SetText("#5865f2")
	}
	e.font, e.effect = 11, 1
	if st := c.me.DisplayNameStyles; st != nil {
		e.font, e.effect = st.FontID, st.EffectID
		for i, col := range st.Colors {
			if i < len(e.colors) {
				e.colors[i].SetText(hexOfColor(int(col)))
			}
		}
	}
	if p := c.profiles[profileKey{c.me.ID, discord.NullGuildID}]; p != nil {
		if tc := p.UserProfile.ThemeColors; len(tc) == 2 {
			e.theme[0].SetText(hexOfColor(tc[0]))
			e.theme[1].SetText(hexOfColor(tc[1]))
		}
	}
}

// profilePatch sends body to the user (me) or their profile, and says how
// it went on the page.
func (c *chatView) profilePatch(profile bool, body map[string]any, done string) {
	e := &c.pedit
	if c.demo {
		e.info, e.err = done+" (demo)", ""
		return
	}
	e.busy, e.info, e.err = true, "", ""
	url := api.EndpointMe
	if profile {
		url += "/profile"
	}
	go func() {
		u, err := c.st.Client.RequestJSON[discord.User]("PATCH", url, httputil.WithJSONBody(body))
		c.u.post(func() {
			e.busy = false
			if err != nil {
				e.err = "Discord did not take it: " + err.Error()
				return
			}
			e.info = done
			if !profile && u.ID.IsValid() {
				c.me = u
			}
			// The card shows it the next time it is opened.
			delete(c.profiles, profileKey{c.me.ID, discord.NullGuildID})
		})
	}()
}

// pickProfileImage asks for a picture and sends it as the avatar, or the
// banner, as Discord takes them: a data URI.
func (c *chatView) pickProfileImage(banner bool) {
	owner := zenity.Attach(c.u.hwnd)
	title := "Avatar"
	if banner {
		title = "Profile banner"
	}
	go func() {
		path, err := zenity.SelectFile(zenity.Title(title), owner, zenity.FileFilter{Name: "Images", Patterns: []string{"*.png", "*.jpg", "*.jpeg", "*.gif", "*.webp"}})
		if err != nil {
			return
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return
		}
		c.u.post(func() {
			if len(data) > 10<<20 {
				c.pedit.err = "That picture is over 10 MB, more than Discord takes."
				return
			}
			uri := "data:" + http.DetectContentType(data) + ";base64," + base64.StdEncoding.EncodeToString(data)
			if banner {
				c.profilePatch(true, map[string]any{"banner": uri}, "Banner changed.")
			} else {
				c.profilePatch(false, map[string]any{"avatar": uri}, "Avatar changed.")
			}
		})
	}()
}

// updateProfileEdit handles the clicks of the editing part.
func (c *chatView) updateProfileEdit(gtx layout.Context) {
	e := &c.pedit
	if e.busy {
		return
	}
	switch {
	case e.avatar.Clicked(gtx):
		c.pickProfileImage(false)
	case e.avatarOff.Clicked(gtx):
		c.profilePatch(false, map[string]any{"avatar": nil}, "Avatar removed.")
	case e.banner.Clicked(gtx):
		c.pickProfileImage(true)
	case e.bannerOff.Clicked(gtx):
		c.profilePatch(true, map[string]any{"banner": nil}, "Banner removed.")
	case e.themeSave.Clicked(gtx):
		a, ok1 := parseHexColor(e.theme[0].Text())
		b, ok2 := parseHexColor(e.theme[1].Text())
		if !ok1 || !ok2 {
			e.err = "Write both colors as #rrggbb."
			return
		}
		c.profilePatch(true, map[string]any{"theme_colors": []int{a, b}}, "Profile colors changed.")
	case e.themeOff.Clicked(gtx):
		c.profilePatch(true, map[string]any{"theme_colors": nil}, "Profile colors removed.")
	case e.styleSave.Clicked(gtx):
		n := 1
		for _, ef := range styleEffects {
			if ef.id == e.effect {
				n = ef.colors
			}
		}
		cols := make([]int, 0, n)
		for i := range n {
			v, ok := parseHexColor(e.colors[i].Text())
			if !ok {
				e.err = "Write the colors as #rrggbb."
				return
			}
			cols = append(cols, v)
		}
		c.profilePatch(false, map[string]any{"display_name_font_id": e.font, "display_name_effect_id": e.effect, "display_name_colors": cols}, "Name style saved.")
	case e.styleOff.Clicked(gtx):
		c.profilePatch(false, map[string]any{"display_name_font_id": nil, "display_name_effect_id": nil, "display_name_colors": nil}, "Name style removed.")
	}
	for i := range e.fontBtns {
		if e.fontBtns[i].Clicked(gtx) {
			e.font = styleFonts[i].id
		}
	}
	for i := range e.effectBtns {
		if e.effectBtns[i].Clicked(gtx) {
			e.effect = styleEffects[i].id
		}
	}
}

// profileEditRows are the avatar, banner, profile colors and name style
// parts of the Profiles page.
func (c *chatView) profileEditRows() []layout.Widget {
	th := c.u.th
	c.startProfileEdit()
	e := &c.pedit
	btn := func(click *widget.Clickable, txt string, col colorT) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return button(gtx, th, click, col, txt)
			})
		})
	}
	section := func(title, note string, body layout.Widget) layout.Widget {
		return func(gtx layout.Context) layout.Dimensions {
			parts := []layout.Widget{settingsHeading(th, title)}
			if note != "" {
				parts = append(parts, settingsText(th, note))
			}
			parts = append(parts, body)
			return layout.Inset{Bottom: unit.Dp(20)}.Layout(gtx, stacked(parts...))
		}
	}
	chips := func(btns []widget.Clickable, names func(i int) string, on func(i int) bool) layout.Widget {
		return func(gtx layout.Context) layout.Dimensions {
			var rows []layout.FlexChild
			var row []layout.FlexChild
			per := max(gtx.Constraints.Max.X/gtx.Dp(110), 1)
			for i := range btns {
				i := i
				row = append(row, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Right: unit.Dp(6), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return chip(gtx, th, &btns[i], names(i), on(i), true)
					})
				}))
				if len(row) == per || i == len(btns)-1 {
					r := row
					rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layout.Flex{}.Layout(gtx, r...) }))
					row = nil
				}
			}
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
		}
	}
	ncolors := 1
	for _, ef := range styleEffects {
		if ef.id == e.effect {
			ncolors = ef.colors
		}
	}
	colorFields := func(gtx layout.Context) layout.Dimensions {
		var fields []layout.FlexChild
		for i := range ncolors {
			i := i
			fields = append(fields, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Max.X = gtx.Dp(130)
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					sw := gtx.Dp(14)
					if v, ok := parseHexColor(e.colors[i].Text()); ok {
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions { return dot(gtx, rgb(uint32(v)), 14) }),
							layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return textField(gtx, th, &e.colors[i], "#rrggbb") }),
						)
					}
					_ = sw
					return textField(gtx, th, &e.colors[i], "#rrggbb")
				})
			}))
		}
		return layout.Flex{}.Layout(gtx, fields...)
	}
	status := func(gtx layout.Context) layout.Dimensions {
		switch {
		case e.busy:
			return label(th, 13, colorMuted, "Saving…").Layout(gtx)
		case e.err != "":
			return label(th, 13, colorRed, e.err).Layout(gtx)
		case e.info != "":
			return label(th, 13, colorGreen, e.info).Layout(gtx)
		}
		return layout.Dimensions{}
	}
	return []layout.Widget{
		status,
		section("AVATAR", "", func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{}.Layout(gtx, btn(&e.avatar, "Change Avatar", colorAccent), btn(&e.avatarOff, "Remove Avatar", colorMenu))
		}),
		section("PROFILE BANNER", "Needs Nitro, as on Discord.", func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{}.Layout(gtx, btn(&e.banner, "Change Banner", colorAccent), btn(&e.bannerOff, "Remove Banner", colorMenu))
		}),
		section("PROFILE THEME", "The two colors your card fades between, as #rrggbb. Needs Nitro.", func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Max.X, gtx.Constraints.Min.X = gtx.Dp(110), gtx.Dp(110)
					return textField(gtx, th, &e.theme[0], "Primary")
				}),
				layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Max.X, gtx.Constraints.Min.X = gtx.Dp(110), gtx.Dp(110)
					return textField(gtx, th, &e.theme[1], "Accent")
				}),
				layout.Rigid(layout.Spacer{Width: unit.Dp(12)}.Layout),
				btn(&e.themeSave, "Save Colors", colorAccent),
				btn(&e.themeOff, "Remove", colorMenu),
			)
		}),
		section("DISPLAY NAME STYLE", "Its font, effect and colors. Discord shows the colors and effects in DMs and on profiles; in servers, the font only.", func(gtx layout.Context) layout.Dimensions {
			return stacked(
				settingsText(th, "Font"),
				chips(e.fontBtns, func(i int) string { return styleFonts[i].name }, func(i int) bool { return styleFonts[i].id == e.font }),
				settingsText(th, "Effect"),
				chips(e.effectBtns, func(i int) string { return styleEffects[i].name }, func(i int) bool { return styleEffects[i].id == e.effect }),
				settingsText(th, fmt.Sprintf("Color%s", map[bool]string{true: "s", false: ""}[ncolors > 1])),
				colorFields,
				func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Top: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{}.Layout(gtx, btn(&e.styleSave, "Save Style", colorAccent), btn(&e.styleOff, "Remove Style", colorMenu))
					})
				},
			)(gtx)
		}),
	}
}
