package gui

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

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
	"github.com/ayn2op/arikawa/v3/utils/httputil"
	"github.com/ncruces/zenity"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

// The Edit Profile window, as Discord's: the profile as others see it with
// the editing panel on its left, its sections (Nameplate, Avatar &
// Decoration, Display Name Style, Theme & Banner, Profile Effect & Frame)
// in tiles two to a row, and the Board, Activity and Wishlist tabs on the
// right. The panel's header picks the profile edited: the main one or a
// server's. What is changed stays pending, shown on the profile at once,
// until the bar at the bottom saves or resets it; closing the window with
// changes pending shakes it, as Discord's. The collectibles worn are picked
// among those the user owns; nothing is bought here.

var iconBrush = mustIcon(icons.ImageBrush)

// profileEditor is the state of the Edit Profile window.
type profileEditor struct {
	// collapsed hides the panel, leaving the brush tab to show it again.
	collapsed        bool
	collapse, expand widget.Clickable
	// open is the tile whose editor is open under it.
	open  string
	tiles map[string]*widget.Clickable
	// removes are the little × on the tiles of what can be removed.
	removes map[string]*widget.Clickable
	panel   widget.List
	box     int

	tab  int
	tabs [3]widget.Clickable
	body widget.List

	// gen tells this opening of the window from earlier ones, for what
	// arrives late.
	gen int
	// guild is the server whose profile is edited, or none for the main
	// one; origin is the server the window was opened in, listed first.
	guild, origin discord.GuildID
	pick          widget.Clickable
	// base is the profile as saved, and worn what it wears.
	base    *profileData
	worn    []profileCollectible
	loading bool
	draft   profileDraft

	// The fields of the panel, which the draft follows.
	name, pronouns, bio widget.Editor
	theme               [2]widget.Editor
	themeOff            widget.Clickable
	font, effect        int
	fontBtns            []widget.Clickable
	effectBtns          []widget.Clickable
	colors              [5]widget.Editor
	styleOff            widget.Clickable
	styleRemoved        bool
	// themeInit and styleInit are the fields as they started, to tell
	// whether they were changed.
	themeInit, styleInit string

	// owned are the collectibles the user owns, once loaded.
	owned       []ownedItem
	ownedLoaded bool
	itemClicks  map[string]*widget.Clickable

	// widgets are the Board's widgets as shown, those that show nothing
	// included; the draft has them when they save otherwise than base.
	widgets    []profileWidget
	widgetBtns map[string]*widget.Clickable
	addWidget  widget.Clickable
	// searchKind is the game widget a game is being searched for.
	searchKind string
	search     widget.Editor
	searchFor  string
	searchAt   time.Time
	results    []gameResult

	// The bar of the changes: its buttons, and how saving went.
	reset, save widget.Clickable
	saving      bool
	err         string
	barSince    time.Time
	// The shake of the window, and the bar's warning, when it is closed
	// with changes pending.
	shakeUntil, warnUntil time.Time
	intensity             float32
	// bar takes the clicks on the bar, off the window under it.
	bar int
}

// gameResult is a game found by its name.
type gameResult struct {
	id, name string
}

// gameNames are the names of the games found, by id.
var gameNames sync.Map // string → string

// editProfile opens the Edit Profile window over the user's own card.
func (c *chatView) editProfile(p *profileView) {
	gen := p.editor.gen + 1
	p.popout, p.panel, p.editing = false, false, true
	p.editor = profileEditor{gen: gen, origin: c.selGuild, base: p.data}
	p.scroll.Position = layout.Position{}
	p.guildID = discord.NullGuildID
	e := &p.editor
	e.fontBtns = make([]widget.Clickable, len(styleFonts))
	e.effectBtns = make([]widget.Clickable, len(styleEffects))
	c.resetEditorFields(p)
	c.loadEditorProfile(p, discord.NullGuildID)
	c.loadOwnedItems(p)
}

// keepProfileEditor reports whether the window must stay open when asked
// to close: while changes are pending, which it shakes for, as Discord's.
func (c *chatView) keepProfileEditor(p *profileView) bool {
	if !p.editing || (!p.editor.draft.changed() && !p.editor.saving) {
		return false
	}
	c.shakeProfileEditor(p)
	return true
}

// shakeProfileEditor shakes the window and turns the bar red, harder each
// time, as Discord's: 1.4 pixels, 2 more each time up to 15, for 300 ms,
// and the bar for 2.5 s.
func (c *chatView) shakeProfileEditor(p *profileView) {
	e := &p.editor
	now := time.Now()
	if e.intensity == 0 {
		e.intensity = 1.4
	} else {
		e.intensity = min(e.intensity+2, 15)
	}
	e.shakeUntil, e.warnUntil = now.Add(300*time.Millisecond), now.Add(2500*time.Millisecond)
	c.u.win.Invalidate()
}

// editorOpen is the Edit Profile window, if it is open.
func (c *chatView) editorOpen() *profileEditor {
	if p := c.profile; p != nil && p.editing {
		return &p.editor
	}
	return nil
}

// previewAvatarURL is the avatar the user will have in guildID, as the
// window previews a pending change of it.
func (c *chatView) previewAvatarURL(guildID discord.GuildID, user discord.User) (string, bool) {
	e := c.editorOpen()
	if e == nil || user.ID != c.me.ID || guildID != e.guild || !e.draft.avatar.set {
		return "", false
	}
	if t := e.draft.avatar.v.token; t != "" {
		ext := ".png"
		if strings.HasPrefix(t, "a_") && !c.u.images.lowPower {
			ext = ".gif"
		}
		return "https://cdn.discordapp.com/avatars/" + user.ID.String() + "/" + t + ext, true
	}
	// Removed: the server's falls back to the main one, the main one to
	// Discord's own.
	if guildID.IsValid() {
		return c.animatedAvatarURL(discord.NullGuildID, c.me), true
	}
	u := c.me
	u.Avatar = ""
	return cdnSize(u.AvatarURLWithType(discord.PNGImage)), true
}

// previewNick is the user's nickname in guildID as the window previews a
// pending change of it: none shows their name.
func (c *chatView) previewNick(guildID discord.GuildID, userID discord.UserID) (string, bool) {
	e := c.editorOpen()
	if e == nil || !guildID.IsValid() || guildID != e.guild || userID != c.me.ID || !e.draft.name.set {
		return "", false
	}
	if e.draft.name.v == "" {
		return c.me.DisplayOrUsername(), true
	}
	return e.draft.name.v, true
}

// editorBase is the profile as saved, or as the card had it while it
// loads.
func (e *profileEditor) editorBase(p *profileView) *profileData {
	if e.base != nil {
		return e.base
	}
	if p.data != nil {
		return p.data
	}
	return &profileData{}
}

// baseFields are what the fields start from: the profile as saved.
type baseFields struct {
	name, pronouns, bio string
	theme               []int
	style               *discord.DisplayNameStyles
	avatar, banner      bool
	decoration          *discord.AvatarDecoration
	nameplate           *discord.Nameplate
	effect, frame       string
}

func (c *chatView) editorBaseFields(p *profileView) baseFields {
	e := &p.editor
	d := e.editorBase(p)
	var b baseFields
	if e.guild.IsValid() {
		if m, err := c.st.Cabinet.Member(e.guild, c.me.ID); err == nil {
			b.name, b.avatar = m.Nick, m.Avatar != ""
		}
		if gm := d.GuildMemberProfile; gm != nil {
			b.pronouns, b.bio, b.theme, b.banner = gm.Pronouns, gm.Bio, gm.ThemeColors, gm.Banner != ""
			if gm.ProfileEffect != nil {
				b.effect = gm.ProfileEffect.ID
			}
		}
	} else {
		b.name, b.avatar, b.style = c.me.DisplayName, c.me.Avatar != "", c.me.DisplayNameStyles
		b.decoration = c.me.AvatarDecoration
		if col := c.me.Collectibles; col != nil {
			b.nameplate = col.Nameplate
		}
		b.pronouns, b.bio, b.theme = d.UserProfile.Pronouns, d.UserProfile.Bio, d.UserProfile.ThemeColors
		b.banner = d.UserProfile.Banner != "" || d.User.Banner != ""
		if d.UserProfile.ProfileEffect != nil {
			b.effect = d.UserProfile.ProfileEffect.ID
		}
	}
	for _, w := range e.worn {
		if w.Type == itemFrame {
			b.frame = w.SKU.String()
		}
	}
	return b
}

// resetEditorFields has the fields start again from the profile as saved,
// and drops what was pending.
func (c *chatView) resetEditorFields(p *profileView) {
	e := &p.editor
	b := c.editorBaseFields(p)
	e.draft = profileDraft{}
	e.err = ""
	e.name.SingleLine, e.pronouns.SingleLine = true, true
	e.name.MaxLen, e.pronouns.MaxLen = 32, 40
	e.name.SetText(b.name)
	e.pronouns.SetText(b.pronouns)
	e.bio.SetText(b.bio)
	for i := range e.theme {
		e.theme[i].SingleLine = true
		e.theme[i].SetText("")
	}
	if len(b.theme) == 2 {
		e.theme[0].SetText(hexOfColor(b.theme[0]))
		e.theme[1].SetText(hexOfColor(b.theme[1]))
	}
	e.themeInit = e.themeKey()
	for i := range e.colors {
		e.colors[i].SingleLine = true
		e.colors[i].SetText("#5865f2")
	}
	e.font, e.effect, e.styleRemoved = 11, 1, false
	if st := b.style; st != nil {
		e.font, e.effect = st.FontID, st.EffectID
		for i, col := range st.Colors {
			if i < len(e.colors) {
				e.colors[i].SetText(hexOfColor(int(col)))
			}
		}
	}
	e.styleInit = e.styleKey()
	e.widgets = parseWidgets(e.editorBase(p).Widgets)
	e.searchKind, e.results = "", nil
}

func (e *profileEditor) themeKey() string { return e.theme[0].Text() + "," + e.theme[1].Text() }

// styleColors is how many colors the effect picked takes.
func (e *profileEditor) styleColors() int {
	for _, ef := range styleEffects {
		if ef.id == e.effect {
			return ef.colors
		}
	}
	return 1
}

func (e *profileEditor) styleKey() string {
	k := fmt.Sprint(e.font, e.effect, e.styleRemoved)
	for i := range e.styleColors() {
		k += "," + e.colors[i].Text()
	}
	return k
}

// syncDraft has the draft follow the fields.
func (c *chatView) syncDraft(p *profileView) {
	e := &p.editor
	b := c.editorBaseFields(p)
	text := func(o *opt[string], ed *widget.Editor, base string) {
		if v := ed.Text(); v != base {
			*o = some(v)
		} else {
			*o = opt[string]{}
		}
	}
	text(&e.draft.name, &e.name, b.name)
	text(&e.draft.pronouns, &e.pronouns, b.pronouns)
	text(&e.draft.bio, &e.bio, b.bio)

	// The colors, once both are written, or removed by emptying both.
	if e.themeKey() == e.themeInit {
		e.draft.theme = opt[[]int]{}
	} else {
		t0, t1 := strings.TrimSpace(e.theme[0].Text()), strings.TrimSpace(e.theme[1].Text())
		a, ok0 := parseHexColor(t0)
		bb, ok1 := parseHexColor(t1)
		switch {
		case t0 == "" && t1 == "":
			if len(b.theme) == 2 {
				e.draft.theme = some[[]int](nil)
			} else {
				e.draft.theme = opt[[]int]{}
			}
		case ok0 && ok1:
			if len(b.theme) == 2 && b.theme[0] == a && b.theme[1] == bb {
				e.draft.theme = opt[[]int]{}
			} else {
				e.draft.theme = some([]int{a, bb})
			}
		}
	}

	// The name's style, once its colors are written.
	if e.styleKey() == e.styleInit {
		e.draft.style = opt[*discord.DisplayNameStyles]{}
	} else if e.styleRemoved {
		if b.style != nil || e.guild.IsValid() {
			e.draft.style = some[*discord.DisplayNameStyles](nil)
		} else {
			e.draft.style = opt[*discord.DisplayNameStyles]{}
		}
	} else {
		st := &discord.DisplayNameStyles{FontID: e.font, EffectID: e.effect}
		ok := true
		for i := range e.styleColors() {
			v, good := parseHexColor(e.colors[i].Text())
			ok = ok && good
			st.Colors = append(st.Colors, uint32(v))
		}
		if ok {
			if b.style != nil && b.style.FontID == st.FontID && b.style.EffectID == st.EffectID && slices.Equal(b.style.Colors, st.Colors) {
				e.draft.style = opt[*discord.DisplayNameStyles]{}
			} else {
				e.draft.style = some(st)
			}
		}
	}
}

// setWidgets changes the Board's widgets, pending.
func (e *profileEditor) setWidgets(p *profileView, ws []profileWidget) {
	e.widgets = ws
	if sameWidgets(ws, parseWidgets(e.editorBase(p).Widgets)) {
		e.draft.widgets = opt[[]profileWidget]{}
	} else {
		e.draft.widgets = some(ws)
	}
}

// editorUser is the user as the draft will have them.
func (c *chatView) editorUser(p *profileView) discord.User {
	return c.draftUser(p, c.me)
}

// draftUser is u with what the draft changes of the user.
func (c *chatView) draftUser(p *profileView, u discord.User) discord.User {
	e := &p.editor
	d := &e.draft
	if e.guild.IsValid() {
		// A server's name style and decoration are the member's, which the
		// preview shows in place of the user's.
		if d.style.set {
			u.DisplayNameStyles = d.style.v
		}
		if d.decoration.set {
			u.AvatarDecoration = itemDecorationOf(d.decoration.v)
		}
		return u
	}
	if d.name.set {
		u.DisplayName = d.name.v
	}
	if d.style.set {
		u.DisplayNameStyles = d.style.v
	}
	if d.decoration.set {
		u.AvatarDecoration = itemDecorationOf(d.decoration.v)
	}
	if d.nameplate.set {
		col := discord.Collectibles{}
		if u.Collectibles != nil {
			col = *u.Collectibles
		}
		col.Nameplate = nil
		if it := d.nameplate.v; it != nil {
			col.Nameplate = &discord.Nameplate{Asset: it.asset, Palette: it.palette, Label: it.label, SKUID: it.sku}
		}
		u.Collectibles = &col
	}
	return u
}

func itemDecorationOf(it *ownedItem) *discord.AvatarDecoration {
	if it == nil {
		return nil
	}
	return &discord.AvatarDecoration{Asset: it.asset, SKUID: it.sku}
}

// editorPreview is the profile as the draft will have it, which the card
// in the middle shows.
func (c *chatView) editorPreview(p *profileView) *profileData {
	e := &p.editor
	base := e.editorBase(p)
	d := &e.draft
	out := *base
	if base.User.ID.IsValid() {
		out.User.User = c.draftUser(p, base.User.User)
	} else {
		out.User.User = c.editorUser(p)
	}
	effect := func(it *ownedItem) *struct {
		ID string `json:"id"`
	} {
		if it == nil || it.id == "" {
			return nil
		}
		return &struct {
			ID string `json:"id"`
		}{it.id}
	}
	if e.guild.IsValid() {
		// The server's profile, made if it has none yet; json fills the
		// pointer, whose type has no name.
		if base.GuildMemberProfile != nil {
			gm := *base.GuildMemberProfile
			out.GuildMemberProfile = &gm
		} else {
			json.Unmarshal([]byte("{}"), &out.GuildMemberProfile)
		}
		gm := out.GuildMemberProfile
		if d.pronouns.set {
			gm.Pronouns = d.pronouns.v
		}
		if d.bio.set {
			gm.Bio = d.bio.v
		}
		if d.theme.set {
			gm.ThemeColors = d.theme.v
		}
		if d.banner.set {
			gm.Banner = d.banner.v.token
		}
		if d.effect.set {
			gm.ProfileEffect = effect(d.effect.v)
		}
	} else {
		up := &out.UserProfile
		if d.pronouns.set {
			up.Pronouns = d.pronouns.v
		}
		if d.bio.set {
			up.Bio = d.bio.v
		}
		if d.theme.set {
			up.ThemeColors = d.theme.v
		}
		if d.banner.set {
			up.Banner = d.banner.v.token
			out.User.Banner = ""
		}
		if d.effect.set {
			up.ProfileEffect = effect(d.effect.v)
		}
	}
	if d.widgets.set {
		out.Widgets = widgetsRaw(d.widgets.v)
	}
	return &out
}

// loadEditorProfile asks Discord for the profile edited, the main one or
// guildID's, with what it wears.
func (c *chatView) loadEditorProfile(p *profileView, guildID discord.GuildID) {
	e := &p.editor
	if c.demo {
		d := c.demoProfile(c.me)
		if guildID.IsValid() {
			json.Unmarshal([]byte(`{"pronouns":"they/them","bio":"My profile in this server."}`), &d.GuildMemberProfile)
		}
		e.base, e.worn = d, nil
		c.resetEditorFields(p)
		return
	}
	e.loading = true
	gen, me := e.gen, c.me.ID
	go func() {
		q := url.Values{"with_mutual_guilds": {"false"}, "with_mutual_friends": {"false"}}
		if guildID.IsValid() {
			q.Set("guild_id", guildID.String())
		}
		raw, err := c.st.Client.RequestJSON[json.RawMessage]("GET", api.EndpointUsers+me.String()+"/profile?"+q.Encode())
		var data *profileData
		var extras profileExtras
		if err == nil {
			if err = json.Unmarshal(raw, &data); err == nil {
				json.Unmarshal(raw, &extras)
			}
		}
		c.u.post(func() {
			if c.profile != p || !p.editing || e.gen != gen || e.guild != guildID {
				return
			}
			e.loading = false
			if err != nil || data == nil {
				slog.Warn("could not load the profile to edit", "err", err, "guild_id", guildID)
				e.err = "Could not load the profile."
				return
			}
			c.profiles[profileKey{me, guildID}] = data
			e.base, e.worn = data, extras.worn(guildID.IsValid())
			if !e.draft.changed() {
				c.resetEditorFields(p)
			}
		})
	}()
}

// loadOwnedItems asks Discord for the collectibles the user owns, once.
func (c *chatView) loadOwnedItems(p *profileView) {
	e := &p.editor
	if c.demo {
		e.owned = []ownedItem{
			{kind: itemDecoration, sku: 9001, asset: "demo_decoration", label: "Demo Halo"},
			{kind: itemNameplate, sku: 9002, asset: "nameplates/demo/", label: "Demo Nameplate", palette: "violet"},
			{kind: itemEffect, sku: 9003, id: "9003", label: "Demo Sparkles"},
			{kind: itemFrame, sku: 9004, label: "Demo Frame"},
		}
		e.ownedLoaded = true
		return
	}
	gen := e.gen
	go func() {
		raw, err := c.st.Client.RequestJSON[json.RawMessage]("GET", api.EndpointMe+"/collectibles-purchases?variants_return_style=2")
		c.u.post(func() {
			if c.profile != p || e.gen != gen {
				return
			}
			e.ownedLoaded = true
			if err != nil {
				slog.Warn("could not load the collectibles owned", "err", err)
				return
			}
			e.owned = parseOwnedItems(raw)
		})
	}()
}

// switchEditorProfile edits guildID's profile, or the main one; not while
// changes are pending, which shakes the window, as Discord's.
func (c *chatView) switchEditorProfile(p *profileView, guildID discord.GuildID) {
	e := &p.editor
	if e.guild == guildID {
		return
	}
	if e.draft.changed() || e.saving {
		c.shakeProfileEditor(p)
		return
	}
	e.guild, p.guildID = guildID, guildID
	e.base, e.worn, e.open = nil, nil, ""
	if !guildID.IsValid() {
		e.base = c.profiles[profileKey{c.me.ID, discord.NullGuildID}]
	}
	c.resetEditorFields(p)
	c.loadEditorProfile(p, guildID)
}

// editorProfileItems are the profiles the picker offers, as Discord's:
// the main one, the server the window was opened in, then the others in
// the servers' order, each with the nickname there.
func (c *chatView) editorProfileItems(p *profileView) func() []menuItem {
	return func() []menuItem {
		e := &p.editor
		items := []menuItem{{key: "profile-main", text: "Main Profile", check: checked(!e.guild.IsValid()),
			lead: func(gtx layout.Context) layout.Dimensions { return icon(gtx, dcIconClyde, 20, colorText) },
			act:  func() { c.switchEditorProfile(p, discord.NullGuildID) }}}
		order := c.guildOrder
		if e.origin.IsValid() {
			order = append([]discord.GuildID{e.origin}, slices.DeleteFunc(slices.Clone(order), func(id discord.GuildID) bool { return id == e.origin })...)
		}
		for _, gid := range order {
			g, err := c.st.Cabinet.Guild(gid)
			if err != nil {
				continue
			}
			gid, icon, name := gid, cdnSize(g.IconURLWithType(discord.PNGImage)), g.Name
			hint := ""
			if m, err := c.st.Cabinet.Member(gid, c.me.ID); err == nil {
				hint = m.Nick
			}
			items = append(items, menuItem{key: "profile" + gid.String(), text: name, hint: hint, check: checked(e.guild == gid),
				lead: func(gtx layout.Context) layout.Dimensions { return c.u.picture(gtx, icon, 20, colorSidebar, name, -1) },
				act:  func() { c.switchEditorProfile(p, gid) }})
		}
		return items
	}
}

// pickPendingImage asks for a picture for the avatar, or the banner, and
// keeps it pending, previewed from this computer.
func (c *chatView) pickPendingImage(p *profileView, banner bool) {
	owner := zenity.Attach(c.u.hwnd)
	title := "Avatar"
	if banner {
		title = "Profile banner"
	}
	gen := p.editor.gen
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
			e := &p.editor
			if c.profile != p || e.gen != gen {
				return
			}
			if len(data) > 10<<20 {
				e.err = "That picture is over 10 MB, more than Discord takes."
				return
			}
			c.setPendingImage(p, banner, data)
		})
	}()
}

// setPendingImage keeps data pending as the avatar or banner.
func (c *chatView) setPendingImage(p *profileView, banner bool, data []byte) {
	e := &p.editor
	kind := http.DetectContentType(data)
	token := "lcpending" + strconv.FormatInt(time.Now().UnixNano(), 36)
	if kind == "image/gif" {
		token = "a_" + token
	}
	c.u.images.addLocal(token, data)
	img := some(pendingImage{uri: "data:" + kind + ";base64," + base64.StdEncoding.EncodeToString(data), token: token})
	if banner {
		e.draft.banner = img
	} else {
		e.draft.avatar = img
	}
	e.err = ""
}

// saveProfileDraft sends what is pending, each part to where it goes, as
// Discord's Save; the demo keeps it here only.
func (c *chatView) saveProfileDraft(p *profileView) {
	// The profile picker, if open, goes with the save.
	c.closeMenu()
	e := &p.editor
	if utf8.RuneCountInString(e.bio.Text()) > 190 {
		e.err = "Bio is 190 characters at most."
		return
	}
	reqs := draftRequests(&e.draft, e.guild, e.worn)
	if c.demo {
		// Kept as if Discord took it: the profile and the user as the
		// draft has them.
		preview := c.editorPreview(p)
		c.me = c.editorUser(p)
		if e.draft.avatar.set && !e.guild.IsValid() {
			c.me.Avatar = discord.Hash(e.draft.avatar.v.token)
		}
		if e.guild.IsValid() && (e.draft.name.set || e.draft.avatar.set) {
			if m, err := c.st.Cabinet.Member(e.guild, c.me.ID); err == nil {
				mm := *m
				if e.draft.name.set {
					mm.Nick = e.draft.name.v
				}
				if e.draft.avatar.set {
					mm.Avatar = discord.Hash(e.draft.avatar.v.token)
				}
				c.st.Cabinet.MemberSet(e.guild, &mm, true)
			}
		}
		e.base = preview
		c.profiles[profileKey{c.me.ID, e.guild}] = preview
		p.user = c.me
		c.resetEditorFields(p)
		return
	}
	e.saving, e.err = true, ""
	gen, guildID := e.gen, e.guild
	go func() {
		var errs []string
		var me *discord.User
		for _, r := range reqs {
			if r.url == api.EndpointMe {
				u, err := c.st.Client.RequestJSON[discord.User](r.method, r.url, httputil.WithJSONBody(r.body))
				if err != nil {
					errs = append(errs, err.Error())
				} else {
					me = &u
				}
				continue
			}
			if err := c.st.Client.FastRequest(r.method, r.url, httputil.WithJSONBody(r.body)); err != nil {
				errs = append(errs, err.Error())
			}
		}
		c.u.post(func() {
			if me != nil && me.ID.IsValid() {
				c.me = *me
			}
			delete(c.profiles, profileKey{c.me.ID, guildID})
			if c.profile != p || e.gen != gen {
				return
			}
			e.saving = false
			if len(errs) > 0 {
				e.err = "There was a problem updating your profile: " + strings.Join(errs, "; ")
				return
			}
			p.user = c.me
			e.draft = profileDraft{}
			if e.guild == guildID {
				c.loadEditorProfile(p, guildID)
			}
		})
	}()
}

// updateProfileEditor handles the clicks of the window.
func (c *chatView) updateProfileEditor(gtx layout.Context, p *profileView) {
	e := &p.editor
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
	if e.pick.Clicked(gtx) {
		c.openMenu(c.pointerAt, 260, c.editorProfileItems(p))
	}
	if e.reset.Clicked(gtx) && !e.saving {
		c.resetEditorFields(p)
	}
	if e.save.Clicked(gtx) && !e.saving && e.draft.changed() {
		c.saveProfileDraft(p)
	}
	if e.tiles == nil {
		e.tiles = make(map[string]*widget.Clickable)
		e.removes = make(map[string]*widget.Clickable)
		e.itemClicks = make(map[string]*widget.Clickable)
		e.widgetBtns = make(map[string]*widget.Clickable)
	}
	for _, k := range []string{"name", "theme", "decoration", "nameplate", "effect", "frame"} {
		if clickOf(e.tiles, k).Clicked(gtx) {
			if e.open == k {
				e.open = ""
			} else {
				e.open = k
			}
		}
	}
	if !e.saving {
		if clickOf(e.tiles, "avatar").Clicked(gtx) {
			c.pickPendingImage(p, false)
		}
		if clickOf(e.tiles, "banner").Clicked(gtx) {
			c.pickPendingImage(p, true)
		}
		if clickOf(e.removes, "avatar").Clicked(gtx) {
			e.draft.avatar = some(pendingImage{})
			if !c.editorBaseFields(p).avatar {
				e.draft.avatar = opt[pendingImage]{}
			}
		}
		if clickOf(e.removes, "banner").Clicked(gtx) {
			e.draft.banner = some(pendingImage{})
			if !c.editorBaseFields(p).banner {
				e.draft.banner = opt[pendingImage]{}
			}
		}
	}
	if e.themeOff.Clicked(gtx) {
		e.theme[0].SetText("")
		e.theme[1].SetText("")
	}
	if e.styleOff.Clicked(gtx) {
		e.styleRemoved = true
	}
	for i := range e.fontBtns {
		if e.fontBtns[i].Clicked(gtx) {
			e.font, e.styleRemoved = styleFonts[i].id, false
		}
	}
	for i := range e.effectBtns {
		if e.effectBtns[i].Clicked(gtx) {
			e.effect, e.styleRemoved = styleEffects[i].id, false
		}
	}
	// The collectibles picked.
	b := c.editorBaseFields(p)
	pickItem := func(kind int, o *opt[*ownedItem], current string) {
		if clickOf(e.itemClicks, fmt.Sprint(kind, "none")).Clicked(gtx) {
			*o = some[*ownedItem](nil)
			if current == "" {
				*o = opt[*ownedItem]{}
			}
		}
		for i := range e.owned {
			it := &e.owned[i]
			if it.kind == kind && clickOf(e.itemClicks, fmt.Sprint(kind, it.sku)).Clicked(gtx) {
				*o = some(it)
				if current == it.sku.String() || (kind == itemEffect && current == it.id) {
					*o = opt[*ownedItem]{}
				}
			}
		}
	}
	deco, plate := "", ""
	if b.decoration != nil {
		deco = b.decoration.SKUID.String()
	}
	if b.nameplate != nil {
		plate = b.nameplate.SKUID.String()
	}
	pickItem(itemDecoration, &e.draft.decoration, deco)
	pickItem(itemNameplate, &e.draft.nameplate, plate)
	pickItem(itemEffect, &e.draft.effect, b.effect)
	pickItem(itemFrame, &e.draft.frame, b.frame)
	c.updateEditorWidgets(gtx, p)
	c.syncDraft(p)
}

// layoutProfileEditor draws the Edit Profile window in a window of size.
// Discord's is 962 wide and the panel's 240 more, at most 96 short of the
// window, and 800 high at most.
func (c *chatView) layoutProfileEditor(gtx layout.Context, p *profileView, size image.Point) {
	e := &p.editor
	c.updateProfileEditor(gtx, p)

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
	origin := image.Pt((size.X-w)/2, (size.Y-h)/2)
	// The shake: a random step within the intensity every other frame.
	if now := gtx.Now; now.Before(e.shakeUntil) {
		if gtx.Now.UnixMilli()/16%2 == 0 {
			r := e.intensity * gtx.Metric.PxPerDp
			origin = origin.Add(image.Pt(int(rand.Float32()*2*r-r), int(rand.Float32()*2*r-r)))
		}
		gtx.Execute(op.InvalidateCmd{})
	}
	if !e.draft.changed() && !e.saving {
		e.intensity = 0
	}
	defer op.Offset(origin).Push(gtx.Ops).Pop()
	box := image.Rectangle{Max: image.Pt(w, h)}
	radius := gtx.Dp(8)

	// The card shows the profile as the draft has it, and the window is
	// on its theme, as Discord's; on its own gray without one.
	saved := p.data
	p.data = c.editorPreview(p)
	defer func() { p.data = saved }()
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
	if rw >= gtx.Dp(160) {
		rgtx := gtx
		rgtx.Constraints = layout.Exact(image.Pt(rw, h-2*pad))
		t = op.Offset(image.Pt(rx, pad)).Push(gtx.Ops)
		c.layoutEditTabs(rgtx, p, look)
		t.Pop()
	}

	// The bar of the pending changes, 24 over the window's bottom, in its
	// middle.
	c.layoutPendingBar(gtx, p, box)
}

// layoutEditTabs are the Board, Activity and Wishlist tabs beside the
// profile.
func (c *chatView) layoutEditTabs(gtx layout.Context, p *profileView, look cardLook) layout.Dimensions {
	th := c.u.th
	e := &p.editor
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
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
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
			return listLayout(gtx, th, &e.body, 1, func(gtx layout.Context, _ int) layout.Dimensions {
				// Room under the last widget for the bar of the changes.
				return layout.Inset{Bottom: unit.Dp(72)}.Layout(gtx, body)
			})
		}),
	)
}

// layoutPendingBar is Discord's bar of unsaved changes: "Don't forget to
// save your changes!" with Reset and Save, on the highest surface with a
// subtle border, rounded 8, at least 500 wide, the text 32 from the
// buttons. It rises 80 into place, and turns red for 2.5 s when the
// window is closed with changes pending.
func (c *chatView) layoutPendingBar(gtx layout.Context, p *profileView, box image.Rectangle) {
	th := c.u.th
	e := &p.editor
	if !e.draft.changed() && !e.saving && e.err == "" {
		e.barSince = time.Time{}
		return
	}
	now := gtx.Now
	if e.barSince.IsZero() {
		e.barSince = now
	}
	// Discord's spring, as an ease out over 250 ms.
	k := min(float32(now.Sub(e.barSince))/float32(250*time.Millisecond), 1)
	if k < 1 {
		gtx.Execute(op.InvalidateCmd{})
	}
	k = 1 - (1-k)*(1-k)*(1-k)
	warn := now.Before(e.warnUntil)
	if warn {
		gtx.Execute(op.InvalidateCmd{At: e.warnUntil})
	}
	msg, textCol := "Don't forget to save your changes!", colorHeader
	switch {
	case e.saving:
		msg = "Saving…"
	case e.err != "":
		msg, textCol = e.err, colorRed
	case warn:
		textCol = rgb(0xff9a9c)
	}
	bg := rgb(0x2b2d31)
	border := withAlpha(rgb(0xffffff), 0x14)
	if warn {
		border = colorRed
	}
	minW := min(gtx.Dp(500), box.Dx()-gtx.Dp(32))
	m := op.Record(gtx.Ops)
	bgtx := gtx
	bgtx.Constraints = layout.Constraints{Min: image.Pt(minW, 0), Max: image.Pt(box.Dx()-gtx.Dp(32), gtx.Dp(80))}
	dims := layout.Inset{Top: unit.Dp(8), Bottom: unit.Dp(8), Left: unit.Dp(12), Right: unit.Dp(8)}.Layout(bgtx, func(gtx layout.Context) layout.Dimensions {
		// As wide as it needs, 500 at least: the text, then the buttons at
		// the end.
		buttons := e.draft.changed()
		children := []layout.FlexChild{
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if buttons {
					gtx.Constraints.Max.X = max(gtx.Constraints.Max.X-gtx.Dp(160), 0)
				}
				gtx.Constraints.Min.X = 0
				return layout.Inset{Right: unit.Dp(32)}.Layout(gtx, oneLine(label(th, 14, textCol, msg)).Layout)
			}),
		}
		if buttons {
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = 0
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return button(gtx, th, &e.reset, colorSecondaryButton, "Reset")
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return button(gtx, th, &e.save, colorAccent, "Save")
					}),
				)
			}))
		}
		return layout.Flex{Alignment: layout.Middle, Spacing: layout.SpaceBetween}.Layout(gtx, children...)
	})
	call := m.Stop()
	pos := image.Pt((box.Dx()-dims.Size.X)/2, box.Dy()-gtx.Dp(24)-dims.Size.Y+int((1-k)*float32(gtx.Dp(80))))
	defer op.Offset(pos).Push(gtx.Ops).Pop()
	defer paint.PushOpacity(gtx.Ops, k).Pop()
	r := image.Rectangle{Max: dims.Size}
	// Discord's --shadow-high, under it.
	paint.FillShape(gtx.Ops, withAlpha(rgb(0x000000), 0x40), clip.UniformRRect(r.Add(image.Pt(0, gtx.Dp(4))), gtx.Dp(8)).Op(gtx.Ops))
	paint.FillShape(gtx.Ops, bg, clip.UniformRRect(r, gtx.Dp(8)).Op(gtx.Ops))
	if warn {
		paint.FillShape(gtx.Ops, withAlpha(colorRed, 0x30), clip.UniformRRect(r, gtx.Dp(8)).Op(gtx.Ops))
	}
	solid(gtx, &e.bar, dims)
	call.Add(gtx.Ops)
	outline(gtx, r, gtx.Dp(8), border)
}

// outline is a line of 1 round the rounded rectangle r.
func outline(gtx layout.Context, r image.Rectangle, radius int, col colorT) {
	w := float32(max(gtx.Dp(1), 1))
	rr := clip.UniformRRect(r, radius)
	paint.FillShape(gtx.Ops, col, clip.Stroke{Path: rr.Path(gtx.Ops), Width: w}.Op())
}

// layoutEditPanel is the editing panel: the header with the collapse
// button and the profile picked, then its sections 24 apart, padded by 16.
func (c *chatView) layoutEditPanel(gtx layout.Context, p *profileView, look cardLook) layout.Dimensions {
	th := c.u.th
	e := &p.editor
	e.panel.Axis = layout.Vertical
	user := c.editorUser(p)
	b := c.editorBaseFields(p)
	header := func(gtx layout.Context) layout.Dimensions {
		d := layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					// The profile picked, which picks another, as Discord's.
					return e.pick.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						pointer.CursorPointer.Add(gtx.Ops)
						name, iconURL := "Main Profile", ""
						if e.guild.IsValid() {
							if g, err := c.st.Cabinet.Guild(e.guild); err == nil {
								name, iconURL = g.Name, cdnSize(g.IconURLWithType(discord.PNGImage))
							}
						}
						return layout.Inset{Left: unit.Dp(4), Top: unit.Dp(6), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							var row []layout.FlexChild
							if e.guild.IsValid() {
								row = append(row, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return layout.Inset{Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return c.u.picture(gtx, iconURL, 20, colorSidebar, name, -1)
									})
								}))
							}
							row = append(row,
								layout.Flexed(1, oneLine(medium(label(th, 14, colorHeader, name))).Layout),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions { return icon(gtx, dcIconChevronDown, 16, colorMuted) }),
							)
							gtx.Constraints.Min.X = 0
							return layout.Flex{Alignment: layout.Middle}.Layout(gtx, row...)
						})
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
	// under is what opens under a tile when it is clicked.
	under := func(key string, w layout.Widget) layout.Widget {
		return func(gtx layout.Context) layout.Dimensions {
			if e.open != key {
				return layout.Dimensions{}
			}
			return layout.Inset{Top: unit.Dp(8)}.Layout(gtx, w)
		}
	}
	// tile is a square or bar of the panel, its preview in the middle and
	// its name under it; a dot marks it while its change is pending.
	tile := func(key, name string, pending, removable bool, preview layout.Widget) layout.Widget {
		click := clickOf(e.tiles, key)
		return func(gtx layout.Context) layout.Dimensions {
			size := gtx.Constraints.Min
			if size.Y == 0 {
				size = image.Pt(gtx.Constraints.Max.X, gtx.Dp(56))
			}
			d := click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				pointer.CursorPointer.Add(gtx.Ops)
				bg := look.overlay
				if click.Hovered() || e.open == key {
					bg = look.overlayHover
				}
				r := image.Rectangle{Max: size}
				paint.FillShape(gtx.Ops, bg, clip.UniformRRect(r, gtx.Dp(8)).Op(gtx.Ops))
				gtx.Constraints = layout.Exact(size)
				layout.UniformInset(unit.Dp(8)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return layout.Center.Layout(gtx, preview)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
								layout.Flexed(1, oneLine(medium(label(th, 12, colorText, name))).Layout),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									if !pending {
										return layout.Dimensions{}
									}
									return dot(gtx, colorAccent, 8)
								}),
							)
						}),
					)
				})
				return layout.Dimensions{Size: size}
			})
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
	d := &e.draft

	// The name, pronouns and bio, which Discord edits on the profile
	// itself; here under the tiles.
	field := func(title string, ed *widget.Editor, hint string) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Bottom: unit.Dp(4)}.Layout(gtx, label(th, 12, colorMuted, title).Layout)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return textField(gtx, th, ed, hint) }),
				)
			})
		})
	}
	nameTitle, nameHint, bioTitle, bioHint := "Display name", c.me.Username, "Bio", "Tell us a bit about you"
	if e.guild.IsValid() {
		nameTitle, nameHint, bioTitle, bioHint = "Server nickname", c.me.DisplayOrUsername(), "Server Bio", "Tell this server a bit about yourself"
	}
	about := func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			field(nameTitle, &e.name, nameHint),
			field("Pronouns", &e.pronouns, "Add pronouns"),
			field(bioTitle, &e.bio, bioHint),
		)
	}

	// Nameplate.
	var nameplate layout.Widget = none
	if col := user.Collectibles; col != nil && col.Nameplate != nil && col.Nameplate.Asset != "" {
		u := col.Nameplate.URL()
		plateLabel := col.Nameplate.Label
		nameplate = func(gtx layout.Context) layout.Dimensions {
			w := gtx.Constraints.Max.X
			h := min(gtx.Constraints.Max.Y, w/4)
			if img := c.u.images.frame(gtx, u, gtx.Dp(480)); img != nil {
				st := clip.UniformRRect(image.Rectangle{Max: image.Pt(w, h)}, gtx.Dp(4)).Push(gtx.Ops)
				igtx := gtx
				igtx.Constraints = layout.Exact(image.Pt(w, h))
				widget.Image{Src: *img, Fit: widget.Cover}.Layout(igtx)
				st.Pop()
				return layout.Dimensions{Size: image.Pt(w, h)}
			}
			return oneLine(label(th, 12, colorText, plateLabel)).Layout(gtx)
		}
	}

	// Avatar & Decoration.
	avatar := func(gtx layout.Context) layout.Dimensions {
		return c.u.picture(gtx, c.animatedAvatarURL(e.guild, c.me), 56, colorFor(uint64(user.ID)), user.DisplayOrUsername(), -1)
	}
	var decoration layout.Widget = none
	if deco := user.AvatarDecoration; deco != nil && deco.Asset != "" {
		decoration = func(gtx layout.Context) layout.Dimensions {
			d := c.u.picture(gtx, c.animatedAvatarURL(e.guild, c.me), 48, colorFor(uint64(user.ID)), user.DisplayOrUsername(), -1)
			c.u.decoration(gtx, deco.URL(!c.u.images.lowPower), d.Size.X)
			return d
		}
	}

	// Display Name Style.
	nameStyle := func(gtx layout.Context) layout.Dimensions {
		name := user.DisplayOrUsername()
		if e.guild.IsValid() {
			name = c.memberName(e.guild, user.ID, nil)
		}
		return styledName(gtx, bold(label(th, 16, colorHeader, name)), user, roleLook{})
	}

	// Theme & Banner.
	preview := p.data
	theme := func(gtx layout.Context) layout.Dimensions {
		s := gtx.Dp(28)
		var cols []colorT
		colors := preview.UserProfile.ThemeColors
		if gm := preview.GuildMemberProfile; gm != nil && e.guild.IsValid() {
			colors = gm.ThemeColors
		}
		for _, v := range colors {
			cols = append(cols, rgb(uint32(v)))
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

	// Profile Effect & Frame.
	itemName := func(o opt[*ownedItem], current string, kind int) layout.Widget {
		name := ""
		switch {
		case o.set && o.v != nil:
			name = o.v.label
		case !o.set && current != "":
			name = "On"
			for _, it := range e.owned {
				if it.kind == kind && (it.sku.String() == current || it.id == current) {
					name = it.label
				}
			}
		}
		if name == "" {
			return none
		}
		return func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return icon(gtx, iconBrush, 24, colorHeader) }),
				layout.Rigid(oneLine(label(th, 11, colorMuted, name)).Layout),
			)
		}
	}
	effect := itemName(d.effect, b.effect, itemEffect)
	frame := itemName(d.frame, b.frame, itemFrame)

	status := func(gtx layout.Context) layout.Dimensions {
		if e.loading {
			return label(th, 13, colorMuted, "Loading…").Layout(gtx)
		}
		return layout.Dimensions{}
	}

	sections := []layout.FlexChild{
		layout.Rigid(status),
		section("Nameplate", tile("nameplate", "Nameplate", d.nameplate.set, false, nameplate), under("nameplate", c.itemPicker(p, itemNameplate, look))),
		section("Avatar & Decoration",
			pair(
				tile("avatar", "Avatar", d.avatar.set, b.avatar || (d.avatar.set && d.avatar.v.token != ""), avatar),
				tile("decoration", "Decoration", d.decoration.set, false, decoration),
			),
			under("decoration", c.itemPicker(p, itemDecoration, look)),
		),
		section("Display Name Style",
			tile("name", "Display Name Style", d.style.set, false, nameStyle),
			under("name", func(gtx layout.Context) layout.Dimensions { return c.layoutEditNameStyle(gtx, p) }),
		),
		section("Theme & Banner",
			pair(
				tile("theme", "Theme", d.theme.set, false, theme),
				tile("banner", "Banner", d.banner.set, b.banner || (d.banner.set && d.banner.v.token != ""), banner),
			),
			under("theme", func(gtx layout.Context) layout.Dimensions { return c.layoutEditTheme(gtx, p) }),
		),
		section("Profile Effect & Frame",
			pair(
				tile("effect", "Profile Effect", d.effect.set, false, effect),
				tile("frame", "Profile Frame", d.frame.set, false, frame),
			),
			under("effect", c.itemPicker(p, itemEffect, look)),
			under("frame", c.itemPicker(p, itemFrame, look)),
		),
		section("Name, Pronouns & Bio", about),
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

// itemPicker lists the collectibles of kind the user owns, and None, to
// wear one or none.
func (c *chatView) itemPicker(p *profileView, kind int, look cardLook) layout.Widget {
	th := c.u.th
	e := &p.editor
	return func(gtx layout.Context) layout.Dimensions {
		if !e.ownedLoaded {
			return label(th, 13, colorMuted, "Loading…").Layout(gtx)
		}
		row := func(click *widget.Clickable, txt string, lead layout.Widget) layout.FlexChild {
			return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						pointer.CursorPointer.Add(gtx.Ops)
						bg := look.overlay
						if click.Hovered() {
							bg = look.overlayHover
						}
						return rounded(gtx, bg, 6, func(gtx layout.Context) layout.Dimensions {
							gtx.Constraints.Min.X = gtx.Constraints.Max.X
							return layout.UniformInset(unit.Dp(6)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										gtx.Constraints = layout.Exact(image.Pt(gtx.Dp(32), gtx.Dp(32)))
										return layout.Center.Layout(gtx, lead)
									}),
									layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
									layout.Flexed(1, oneLine(label(th, 13, colorText, txt)).Layout),
								)
							})
						})
					})
				})
			})
		}
		rows := []layout.FlexChild{row(clickOf(e.itemClicks, fmt.Sprint(kind, "none")), "None", func(gtx layout.Context) layout.Dimensions {
			return icon(gtx, iconClose, 18, colorMuted)
		})}
		n := 0
		for i := range e.owned {
			it := e.owned[i]
			if it.kind != kind {
				continue
			}
			n++
			lead := func(gtx layout.Context) layout.Dimensions { return icon(gtx, iconBrush, 18, colorHeader) }
			switch kind {
			case itemDecoration:
				lead = func(gtx layout.Context) layout.Dimensions {
					d := c.u.picture(gtx, c.animatedAvatarURL(e.guild, c.me), 24, colorFor(uint64(c.me.ID)), c.me.DisplayOrUsername(), -1)
					c.u.decoration(gtx, discord.AvatarDecoration{Asset: it.asset}.URL(false), d.Size.X)
					return d
				}
			case itemNameplate:
				lead = func(gtx layout.Context) layout.Dimensions {
					if img := c.u.images.frame(gtx, discord.Nameplate{Asset: it.asset}.URL(), gtx.Dp(128)); img != nil {
						gtx.Constraints = layout.Exact(image.Pt(gtx.Dp(32), gtx.Dp(16)))
						return widget.Image{Src: *img, Fit: widget.Cover}.Layout(gtx)
					}
					return icon(gtx, iconBrush, 18, colorHeader)
				}
			}
			rows = append(rows, row(clickOf(e.itemClicks, fmt.Sprint(kind, it.sku)), it.label, lead))
		}
		if n == 0 {
			rows = append(rows, layout.Rigid(label(th, 12, colorMuted, "You don't own any of these.").Layout))
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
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

// resetButton is a button that takes a part of the profile back to none.
func (c *chatView) resetButton(click *widget.Clickable, txt string) layout.Widget {
	th := c.u.th
	return func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Top: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return button(gtx, th, click, colorSecondaryButton, txt)
		})
	}
}

// layoutEditTheme edits the profile's two colors: emptied, they are
// removed.
func (c *chatView) layoutEditTheme(gtx layout.Context, p *profileView) layout.Dimensions {
	e := &p.editor
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(c.colorField(&e.theme[0], "Primary")),
		layout.Rigid(c.colorField(&e.theme[1], "Accent")),
		layout.Rigid(c.resetButton(&e.themeOff, "Reset Theme")),
	)
}

// layoutEditNameStyle edits the display name's font, effect and colors.
func (c *chatView) layoutEditNameStyle(gtx layout.Context, p *profileView) layout.Dimensions {
	th := c.u.th
	e := &p.editor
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
	small := func(txt string) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(6)}.Layout(gtx, medium(label(th, 12, colorMuted, txt)).Layout)
		})
	}
	children := []layout.FlexChild{
		small("Font"),
		layout.Rigid(chips(e.fontBtns, func(i int) string { return styleFonts[i].name }, func(i int) bool { return !e.styleRemoved && styleFonts[i].id == e.font })),
		small("Effect"),
		layout.Rigid(chips(e.effectBtns, func(i int) string { return styleEffects[i].name }, func(i int) bool { return !e.styleRemoved && styleEffects[i].id == e.effect })),
		small("Colors"),
	}
	for i := range e.styleColors() {
		children = append(children, layout.Rigid(c.colorField(&e.colors[i], "#rrggbb")))
	}
	children = append(children, layout.Rigid(c.resetButton(&e.styleOff, "Remove display name style")))
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}
