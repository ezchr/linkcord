package gui

import (
	"cmp"
	"fmt"
	"image"
	"slices"
	"strings"
	"time"

	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"gioui.org/x/richtext"
	"github.com/ayn2op/arikawa/v3/discord"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

// The small profile cards, the one of others opened by their name and the
// user's own opened from the user panel, laid out as Discord's popouts:
// a banner 105 high, the avatar 80 at 16 from the left and 61 from the
// top, the custom status in a thought bubble beside it, then a body 16 in
// from the sides whose sections stand 12 apart, the cards in it being
// Discord's overlays: rounded by 8, padded by 8.

// The icons before the time of a song or a show, as Discord's.
var (
	iconProfileMusic = dcIconMusic
	iconProfileTV    = mustIcon(icons.HardwareTV)
)

// profileGray is the gray of Discord's see-through overlays, --opacity-N.
var profileGray = rgb(0x9a9aa1)

// cardLook is the colors of a profile card, as its theme makes them.
type cardLook struct {
	// themed is whether the profile has its own two colors.
	themed bool
	// bg is the card's own color where unthemed, and ring the color round
	// the avatar.
	bg, ring colorT
	// overlay is the cards' color in it, overlayHover theirs hovered, and
	// rule the lines between rows.
	overlay, overlayHover, rule colorT
	// pill is the background of the tag and the badges, and pillEdge
	// their outline.
	pill, pillEdge colorT
	// bubble is the custom status' bubble, bubbleEdge its outline.
	bubble, bubbleEdge colorT
	// tile is a game's tile behind its icon.
	tile colorT
	// button is a small secondary button, buttonHover hovered.
	button, buttonHover colorT
	// rolePill is the background of a role, rolePillEdge its outline.
	rolePill, rolePillEdge colorT
	// field is the box to message them, fieldHover hovered.
	field, fieldHover colorT
}

// cardLook is how p's card is colored: Discord's popout on
// --background-surface-high, its cards on --user-profile-overlay-background,
// or, on a profile with its own colors, see-through over them.
func (c *chatView) cardLook(p *profileView) cardLook {
	l := cardLook{
		bg:           colorCard,
		ring:         colorCard,
		overlay:      mixSRGB(colorCard, colorText, 0.03),
		overlayHover: mixSRGB(colorCard, profileGray, 0.16),
		rule:         mixSRGB(colorCard, profileGray, 0.16),
		pill:         mixSRGB(colorCard, profileGray, 0.12),
		pillEdge:     mixSRGB(colorCard, profileGray, 0.18),
		bubble:       mixSRGB(colorCard, colorText, 0.03),
		bubbleEdge:   mixSRGB(colorCard, profileGray, 0.12),
		tile:         mixSRGB(colorCard, profileGray, 0.20),
		button:       withAlpha(profileGray, 0x20),
		buttonHover:  withAlpha(profileGray, 0x38),
		field:        mixSRGB(colorCard, rgb(0x000000), 0.12),
		fieldHover:   mixSRGB(colorCard, rgb(0x000000), 0.2),
	}
	l.rolePill, l.rolePillEdge = l.pill, colorT{}
	// Discord's overlay is --neutral-73 on --neutral-79: #2c2d32 on
	// #242429, as Linkcord's own card color is.
	if colorCard == rgb(0x242429) {
		l.overlay, l.bubble = rgb(0x2c2d32), rgb(0x2c2d32)
	}
	top, _, ok := p.data.themeColors(p.guildID)
	if !ok {
		return l
	}
	// Gio mixes see-through colors in linear light, which shows them far
	// stronger than a browser does: these are about half Discord's.
	l.themed = true
	l.ring = top
	l.overlay = withAlpha(profileGray, 0x14)
	l.overlayHover = withAlpha(profileGray, 0x22)
	l.rule = withAlpha(rgb(0xffffff), 0x10)
	l.pill = withAlpha(profileGray, 0x12)
	l.pillEdge = withAlpha(rgb(0xffffff), 0x14)
	l.tile = withAlpha(rgb(0xffffff), 0x1c)
	l.rolePill = l.pill
	// The custom theme's secondary buttons are white at 8%, 16% hovered.
	l.button, l.buttonHover = withAlpha(rgb(0xffffff), 0x14), withAlpha(rgb(0xffffff), 0x29)
	l.field, l.fieldHover = withAlpha(rgb(0x000000), 0x30), withAlpha(rgb(0x000000), 0x48)
	// The bubble is --background-surface-highest mixed half with the
	// profile's darker color at its full saturation, as Discord's theme
	// mixes its base color: a dark tint of the theme, or a light one for
	// a light profile.
	pt, pb, _ := p.data.themeFrame(p.guildID)
	base := pt
	if luminance(pb) < luminance(pt) {
		base = pb
	}
	h := toHSL(base).h
	if profileLight(pt) {
		l.bubble = mixSRGB(rgb(0xf2f2f3), hsl{h: h, s: 1, l: 0.9}.rgb(), 0.5)
		l.bubbleEdge = mixSRGB(l.bubble, rgb(0x000000), 0.08)
		// Discord's light profile: its cards are white at 24%, 36%
		// hovered, its lines black at 8%, its pills the light theme's
		// faint gray outlined at 20%, its roles white at half outlined in
		// --primary-660 at 20%, its buttons white at 72%, 92% hovered.
		// Black over light shows lighter in Gio's blending: a little more.
		l.overlay = withAlpha(rgb(0xffffff), 0x3d)
		l.overlayHover = withAlpha(rgb(0xffffff), 0x5c)
		l.rule = withAlpha(rgb(0x000000), 0x1f)
		l.pill = withAlpha(profileGray, 0x26)
		l.pillEdge = withAlpha(profileGray, 0x40)
		l.tile = withAlpha(rgb(0x000000), 0x1c)
		l.rolePill = withAlpha(rgb(0xffffff), 0x80)
		l.rolePillEdge = withAlpha(rgb(0x23252b), 0x40)
		l.button, l.buttonHover = withAlpha(rgb(0xffffff), 0xb8), withAlpha(rgb(0xffffff), 0xeb)
		l.field, l.fieldHover = withAlpha(rgb(0xffffff), 0x80), withAlpha(rgb(0xffffff), 0xb0)
	} else {
		l.bubble = mixSRGB(rgb(0x2c2d32), hsl{h: h, s: 1, l: 0.05}.rgb(), 0.5)
		l.bubbleEdge = mixSRGB(l.bubble, rgb(0xffffff), 0.16)
	}
	return l
}

// profileLight reports whether a profile's top color makes it a light
// profile, as Discord decides: by how dark the color is.
func profileLight(c colorT) bool {
	y := (0.299*float64(c.R) + 0.587*float64(c.G) + 0.114*float64(c.B)) / 255
	return 1-y <= 0.5
}

// profileBanner is the banner of the profile shown, as a picture's URL,
// and its color where it has none or while it loads.
func (c *chatView) profileBanner(p *profileView, user discord.User) (string, colorT) {
	bannerColor := colorFor(uint64(user.ID))
	if user.Accent != 0 {
		bannerColor = rgb(uint32(user.Accent))
	}
	d := p.data
	if d == nil {
		return "", bannerColor
	}
	if d.UserProfile.AccentColor != nil {
		bannerColor = rgb(uint32(*d.UserProfile.AccentColor))
	} else if len(d.UserProfile.ThemeColors) == 2 {
		// A themed profile's banner is its first color.
		bannerColor = rgb(uint32(d.UserProfile.ThemeColors[0]))
	}
	hash := d.UserProfile.Banner
	if hash == "" {
		hash = string(d.User.Banner)
	}
	// An animated banner, whose hash starts with a_, is a GIF, which moves.
	ext := func(hash string) string {
		// Performance Mode keeps it still.
		if strings.HasPrefix(hash, "a_") && !c.u.images.lowPower {
			return ".gif?size=600"
		}
		return ".png?size=600"
	}
	if gm := d.GuildMemberProfile; gm != nil && gm.Banner != "" && p.guildID.IsValid() {
		return "https://cdn.discordapp.com/guilds/" + p.guildID.String() + "/users/" + user.ID.String() + "/banners/" + gm.Banner + ext(gm.Banner), bannerColor
	}
	if hash != "" {
		return "https://cdn.discordapp.com/banners/" + user.ID.String() + "/" + hash + ext(hash), bannerColor
	}
	return "", bannerColor
}

// customStatusOf is the custom status of a presence, or nil.
func customStatusOf(pr *discord.Presence) *discord.Activity {
	if pr == nil {
		return nil
	}
	for i := range pr.Activities {
		if pr.Activities[i].Type == discord.CustomActivity {
			return &pr.Activities[i]
		}
	}
	return nil
}

// layoutPopoutContent is the small card of a profile, others' or the
// user's own, as Discord's popout: header, body and, for others, the box to
// message them.
func (c *chatView) layoutPopoutContent(gtx layout.Context, p *profileView, inset int) layout.Dimensions {
	width := gtx.Constraints.Max.X
	user := p.user
	if p.data != nil && p.data.User.ID.IsValid() {
		user = p.data.User.User
	}
	look := c.cardLook(p)
	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return c.layoutPopoutHeader(gtx, p, user, look, inset) }),
		// The header and the body stand 8 apart, the body's top 4 within.
		layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
	}
	body := c.popoutSections(p, user, look)
	for i, w := range body {
		if i > 0 {
			children = append(children, layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout))
		}
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(16), Right: unit.Dp(16)}.Layout(gtx, w)
		}))
	}
	bottom := unit.Dp(16)
	if !p.panel {
		// The box to message them, 8 under the body, as Discord's footer.
		children = append(children,
			layout.Rigid(layout.Spacer{Height: unit.Dp(16)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(16), Right: unit.Dp(16)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return c.layoutMessageBox(gtx, p, user, look)
				})
			}),
		)
	}
	children = append(children, layout.Rigid(layout.Spacer{Height: bottom}.Layout))
	gtx.Constraints.Min.X = width
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

// popoutSections are the sections of the card's body, in Discord's order.
func (c *chatView) popoutSections(p *profileView, user discord.User, look cardLook) []layout.Widget {
	th := c.u.th
	var out []layout.Widget
	out = append(out, func(gtx layout.Context) layout.Dimensions { return c.layoutPopoutNames(gtx, p, user, look) })
	d := p.data
	if d != nil && p.openBadge != "" {
		out = append(out, func(gtx layout.Context) layout.Dimensions { return c.layoutOpenBadge(gtx, p, d.Badges) })
	}
	if d != nil && !p.self {
		if mutual := c.layoutMutuals(p, d); mutual != nil {
			out = append(out, mutual)
		}
	}
	if d == nil && p.loading {
		out = append(out, label(th, 13, colorMuted, "Loading profile…").Layout)
	}
	if bio := p.bioText(); bio != "" {
		out = append(out, func(gtx layout.Context) layout.Dimensions { return c.layoutPopoutBio(gtx, p, bio) })
	}
	if d != nil {
		if games := profileGameIDs(d); len(games) > 0 {
			out = append(out, func(gtx layout.Context) layout.Dimensions { return c.layoutGameCollection(gtx, p, games, look) })
		}
	}
	// What they do: Discord's cards of the stream, the activities and the
	// voice channel, none while they are offline.
	if !c.profileOffline(p, user.ID) {
		if pr := c.presence(p.guildID, user.ID); pr != nil {
			for _, a := range profileActivities(pr.Activities) {
				out = append(out, func(gtx layout.Context) layout.Dimensions { return c.layoutPopoutActivity(gtx, p, a, user.ID, look) })
			}
		}
		if card := c.layoutVoiceCard(p, user.ID); card != nil {
			out = append(out, card)
		}
	}
	if p.panel {
		out = append(out, func(gtx layout.Context) layout.Dimensions { return c.layoutSelfActions(gtx, p) })
		return out
	}
	if p.guildID.IsValid() {
		if m, err := c.st.Cabinet.Member(p.guildID, user.ID); err == nil {
			ids := m.RoleIDs
			if len(ids) > 0 || c.canEditRoles(p.guildID, user.ID) {
				out = append(out, func(gtx layout.Context) layout.Dimensions { return c.layoutProfileRoles(gtx, p, user, ids, look) })
			}
		}
	}
	return out
}

// bioText is the bio shown: the server profile's in a server, else the
// user's.
func (p *profileView) bioText() string {
	d := p.data
	if d == nil {
		return ""
	}
	bio := d.UserProfile.Bio
	if gm := d.GuildMemberProfile; gm != nil && gm.Bio != "" && p.guildID.IsValid() {
		bio = gm.Bio
	}
	return strings.TrimSpace(bio)
}

// profileOffline reports whether the user shows as offline, when Discord
// shows none of what they do.
func (c *chatView) profileOffline(p *profileView, id discord.UserID) bool {
	if id == c.me.ID {
		return false
	}
	s := c.status(p.guildID, id)
	return s == discord.OfflineStatus || s == discord.InvisibleStatus || s == ""
}

// profileActivities are the activities of a card, as Discord's: not the
// custom status, and one of each game.
func profileActivities(acts []discord.Activity) []discord.Activity {
	var out []discord.Activity
	for _, a := range latestActivities(acts) {
		if a.Type == discord.CustomActivity {
			continue
		}
		if slices.ContainsFunc(out, func(b discord.Activity) bool {
			return a.AppID.IsValid() && a.AppID == b.AppID || a.Name != "" && a.Name == b.Name
		}) {
			continue
		}
		out = append(out, a)
	}
	return out
}

// layoutPopoutHeader is the banner, the avatar on its edge, the custom
// status beside it, and the buttons over the banner.
func (c *chatView) layoutPopoutHeader(gtx layout.Context, p *profileView, user discord.User, look cardLook, inset int) layout.Dimensions {
	width := gtx.Constraints.Max.X
	bannerURL, bannerColor := c.profileBanner(p, user)
	bannerH := min(gtx.Dp(105), width*105/300)
	// The header is 35 under the banner, the avatar 61 from the top of
	// the card, both from its edge, inside the theme's frame.
	headerH := bannerH + gtx.Dp(35) - inset
	// The banner's color shows where it has no picture, and while it loads.
	paint.FillShape(gtx.Ops, bannerColor, clip.Rect{Max: image.Pt(width, bannerH)}.Op())
	if img := c.u.images.frame(gtx, bannerURL, width); img != nil {
		bgtx := gtx
		bgtx.Constraints = layout.Exact(image.Pt(width, bannerH))
		st := clip.Rect{Max: image.Pt(width, bannerH)}.Push(gtx.Ops)
		widget.Image{Src: *img, Fit: widget.Cover}.Layout(bgtx)
		st.Pop()
	}
	p.bannerURL, p.bannerW = bannerURL, width
	if bannerURL != "" {
		// A click on the banner shows it big, to look at or save.
		p.bannerBtn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			pointer.CursorPointer.Add(gtx.Ops)
			return layout.Dimensions{Size: image.Pt(width, bannerH)}
		})
	}

	// The avatar, in a ring of the card's color cut into the banner.
	avatarSize := unit.Dp(80)
	avatarPx := gtx.Dp(avatarSize)
	ringPx := gtx.Dp(6)
	ax, ay := gtx.Dp(16)-inset, gtx.Dp(61)-inset
	ring := image.Rect(ax-ringPx, ay-ringPx, ax+avatarPx+ringPx, ay+avatarPx+ringPx)
	paint.FillShape(gtx.Ops, look.ring, clip.Ellipse(ring).Op(gtx.Ops))
	t := op.Offset(image.Pt(ax, ay)).Push(gtx.Ops)
	c.layoutCardAvatar(gtx, p, user, avatarSize, look.ring)
	p.avatarBtn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		defer clip.Ellipse(image.Rect(0, 0, avatarPx, avatarPx)).Push(gtx.Ops).Pop()
		pointer.CursorPointer.Add(gtx.Ops)
		return layout.Dimensions{Size: image.Pt(avatarPx, avatarPx)}
	})
	t.Pop()

	// The custom status, 105 from the left, 7 over the banner's bottom.
	cs := customStatusOf(c.presence(p.guildID, user.ID))
	if cs != nil || p.panel {
		bx := gtx.Dp(105) - inset
		bgtx := gtx
		bgtx.Constraints = layout.Constraints{Max: image.Pt(min(gtx.Dp(181), width-bx-gtx.Dp(12)), gtx.Dp(80))}
		t := op.Offset(image.Pt(bx, bannerH-gtx.Dp(7))).Push(gtx.Ops)
		c.layoutStatusBubble(bgtx, p, cs, look)
		t.Pop()
	}

	// The buttons over the banner, 12 from the right and 8 from the top,
	// 8 apart, as Discord's: Mod View, its friend button and the menu,
	// their icons white whatever the theme.
	white := rgb(0xffffff)
	if !p.panel {
		s := gtx.Dp(32)
		x := width - s - gtx.Dp(12) + inset
		round := func(click *widget.Clickable, ic *svgIcon, col colorT) {
			t := op.Offset(image.Pt(x, gtx.Dp(8))).Push(gtx.Ops)
			bgtx := gtx
			bgtx.Constraints = layout.Exact(image.Pt(s, s))
			c.bannerButton(bgtx, p, click, func(gtx layout.Context) layout.Dimensions { return icon(gtx, ic, 18, col) })
			t.Pop()
			x -= s + gtx.Dp(8)
		}
		round(&p.more, iconMore, white)
		if rel := c.relationship(user.ID); rel != discord.BlockedRelationship && !user.Bot && user.ID != c.me.ID {
			ic, col := iconMenuInvite, white
			switch rel {
			case discord.FriendRelationship:
				ic = iconFriends
			case discord.SentFriendRequest:
				ic = iconPending
			case discord.IncomingFriendRequest:
				ic, col = iconCheck, colorGreen
			}
			round(&p.friend, ic, col)
		}
		if c.canModView(p.guildID, user.ID) {
			round(&p.modView, iconModView, white)
		}
		// Linkcord's own: saving the banner.
		if bannerURL != "" && !c.u.app.NoBannerDownload {
			round(&p.saveBanner, iconDownload, white)
		}
	} else if bannerURL != "" && !c.u.app.NoBannerDownload {
		s := gtx.Dp(32)
		t := op.Offset(image.Pt(width-s-gtx.Dp(12)+inset, gtx.Dp(8))).Push(gtx.Ops)
		bgtx := gtx
		bgtx.Constraints = layout.Exact(image.Pt(s, s))
		c.bannerButton(bgtx, p, &p.saveBanner, func(gtx layout.Context) layout.Dimensions { return icon(gtx, iconDownload, 18, white) })
		t.Pop()
	}
	return layout.Dimensions{Size: image.Pt(width, headerH)}
}

// iconModView is Discord's Moderation glyph, of its Mod View button.
var iconModView = dcIconSetAutoMod

// canModView reports whether the banner of id's card in a server has
// Discord's Mod View button: for one who may moderate its members, on
// others' cards (study, module 985925).
func (c *chatView) canModView(guildID discord.GuildID, id discord.UserID) bool {
	return guildID.IsValid() && id != c.me.ID && c.guildPerms(guildID)&memberSafetyPerms != 0
}

// openModView shows id in the server's Members page, Linkcord's nearest
// to Discord's Mod View: the settings opened there, searched for them.
func (c *chatView) openModView(guildID discord.GuildID, id discord.UserID) {
	c.openGuildSettings(guildID)
	if !c.gset.open {
		return
	}
	c.showGuildPage(gsMembers)
	c.gset.lists.memberSearch.SetText(id.String())
}

// bannerButton is a round button over the banner, as Discord's: 32 wide,
// black at half, with a faint white edge.
func (c *chatView) bannerButton(gtx layout.Context, p *profileView, click *widget.Clickable, w layout.Widget) layout.Dimensions {
	return click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		pointer.CursorPointer.Add(gtx.Ops)
		s := gtx.Constraints.Max.X
		a := uint8(0x85)
		if click.Hovered() {
			a = 0x9a
		}
		// Black over a light banner shows lighter in Gio's blending than
		// in Discord's: more of it, to look as dark.
		if _, light := p.profileThemed(); light {
			a = 0xcc
			if click.Hovered() {
				a = 0xdd
			}
		}
		r := image.Rect(0, 0, s, s)
		paint.FillShape(gtx.Ops, withAlpha(rgb(0x000000), a), clip.Ellipse(r).Op(gtx.Ops))
		paint.FillShape(gtx.Ops, withAlpha(rgb(0xffffff), 0x18), clip.Stroke{Path: clip.Ellipse(image.Rect(0, 0, s, s)).Path(gtx.Ops), Width: 1}.Op())
		gtx.Constraints = layout.Exact(image.Pt(s, s))
		return layout.Center.Layout(gtx, w)
	})
}

// layoutStatusBubble is the custom status as Discord's thought bubble:
// rounded by 16, 8 by 12 inside, two lines at most, with a big and a small
// round puff above its left; on the user's own card without one, a bubble
// to set it.
func (c *chatView) layoutStatusBubble(gtx layout.Context, p *profileView, cs *discord.Activity, look cardLook) layout.Dimensions {
	th := c.u.th
	text := colorText
	content := func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Top: unit.Dp(8), Bottom: unit.Dp(8), Left: unit.Dp(12), Right: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			if cs == nil {
				col := colorMuted
				if p.statusPrompt.Hovered() {
					col = colorText
				}
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return dcIconCirclePlus.Layout(gtx, 16, col) }),
					layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
					layout.Rigid(oneLine(italic(label(th, 14, col, "Today I learned…"))).Layout),
				)
			}
			var parts []layout.FlexChild
			txt := cs.State
			if e := cs.Emoji; e != nil {
				if e.ID.IsValid() {
					// An emoji alone is 32, with words 16 before them.
					size := unit.Dp(16)
					if txt == "" {
						size = 32
					}
					url := emojiURL(e.ID.String(), e.Animated, 64)
					parts = append(parts, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return c.u.picture(gtx, url, size, colorT{}, "", 0)
						})
					}))
				} else if e.Name != "" {
					txt = strings.TrimSpace(e.Name + " " + txt)
				}
			}
			if txt != "" {
				parts = append(parts, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					l := label(th, 14, text, txt)
					l.MaxLines = 2
					l.Truncator = "…"
					return l.Layout(gtx)
				}))
			}
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx, parts...)
		})
	}
	// Measured first: the bubble is as wide as its words, 42 at least.
	macro := op.Record(gtx.Ops)
	cgtx := gtx
	cgtx.Constraints.Min = image.Point{}
	dims := content(cgtx)
	call := macro.Stop()
	size := image.Pt(max(dims.Size.X, gtx.Dp(42)), dims.Size.Y)
	r := gtx.Dp(16)
	puff := func(x, y, d int) image.Rectangle { return image.Rect(x, y, x+d, y+d) }
	big, small := puff(gtx.Dp(10), -gtx.Dp(8), gtx.Dp(20)), puff(-gtx.Dp(3), -gtx.Dp(15), gtx.Dp(10))
	fill := func(sh clip.Op) { paint.FillShape(gtx.Ops, look.bubble, sh) }
	edge := func(p clip.PathSpec) {
		paint.FillShape(gtx.Ops, look.bubbleEdge, clip.Stroke{Path: p, Width: float32(max(gtx.Dp(1), 1))}.Op())
	}
	box := image.Rectangle{Max: size}
	fill(clip.UniformRRect(box, r).Op(gtx.Ops))
	edge(clip.UniformRRect(box, r).Path(gtx.Ops))
	for _, pr := range []image.Rectangle{big, small} {
		fill(clip.Ellipse(pr).Op(gtx.Ops))
		edge(clip.Ellipse(pr).Path(gtx.Ops))
	}
	// The bubble's inside over the puff, as Discord paints it above.
	fill(clip.UniformRRect(box.Inset(max(gtx.Dp(1), 1)), r-1).Op(gtx.Ops))
	if cs == nil {
		p.statusPrompt.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			pointer.CursorPointer.Add(gtx.Ops)
			call.Add(gtx.Ops)
			return layout.Dimensions{Size: size}
		})
	} else {
		call.Add(gtx.Ops)
	}
	return layout.Dimensions{Size: size}
}

// layoutPopoutNames is the display name, 20 semibold, and under it the
// username, the pronouns, the server tag and the badges, as Discord's.
func (c *chatView) layoutPopoutNames(gtx layout.Context, p *profileView, user discord.User, look cardLook) layout.Dimensions {
	th := c.u.th
	name := user.DisplayOrUsername()
	if p.guildID.IsValid() {
		name = c.memberName(p.guildID, user.ID, nil)
	}
	nameRow := func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims := styledName(gtx, bold(label(th, 20, colorHeader, name)), user, roleLook{})
						if p.fullBtn.Hovered() {
							// Underlined, as a link to the full profile.
							paint.FillShape(gtx.Ops, colorHeader, clip.Rect{Min: image.Pt(0, dims.Size.Y-gtx.Dp(2)), Max: image.Pt(dims.Size.X, dims.Size.Y-gtx.Dp(1))}.Op())
						}
						return dims
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
					layout.Rigid(c.linkcordBadge(user.ID, 20)),
				)
			}),
		)
	}
	var lines []layout.FlexChild
	lines = append(lines, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		// The name opens the full profile.
		return p.fullBtn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			pointer.CursorPointer.Add(gtx.Ops)
			return nameRow(gtx)
		})
	}))
	// The row under it wraps, its pieces 9.33 apart, 6 with pronouns.
	var row []layout.FlexChild
	gap := unit.Dp(9)
	pronouns := ""
	if d := p.data; d != nil {
		pronouns = d.UserProfile.Pronouns
		if gm := d.GuildMemberProfile; gm != nil && gm.Pronouns != "" {
			pronouns = gm.Pronouns
		}
		if pronouns != "" {
			gap = 6
		}
	}
	piece := func(w layout.Widget) {
		row = append(row, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Right: gap, Top: unit.Dp(1), Bottom: unit.Dp(1)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return centerIn(gtx, 24, w)
			})
		}))
	}
	piece(label(th, 14, colorHeader, user.Username).Layout)
	if pronouns != "" {
		piece(func(gtx layout.Context) layout.Dimensions {
			s := gtx.Dp(4)
			paint.FillShape(gtx.Ops, colorText, clip.Ellipse(image.Rect(gtx.Dp(1), 0, gtx.Dp(1)+s, s)).Op(gtx.Ops))
			return layout.Dimensions{Size: image.Pt(s+gtx.Dp(2), s)}
		})
		piece(oneLine(label(th, 14, colorHeader, pronouns)).Layout)
	}
	if d := p.data; d != nil {
		if pg := d.User.PrimaryGuild; pg != nil && pg.Enabled && pg.Tag != "" {
			piece(func(gtx layout.Context) layout.Dimensions {
				return c.profileTagPill(gtx, pg.GuildID, pg.Badge, pg.Tag, look)
			})
		}
		if len(d.Badges) > 0 {
			piece(func(gtx layout.Context) layout.Dimensions { return c.profileBadgePill(gtx, p, d.Badges, look) })
		}
	}
	lines = append(lines, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return wrapLayout(gtx, row) }))
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, lines...)
}

// profilePill is a rounded, outlined pill 24 high, as Discord's of the
// server tag and the badges on a profile.
func profilePill(gtx layout.Context, look cardLook, hovered bool, pad unit.Dp, w layout.Widget) layout.Dimensions {
	macro := op.Record(gtx.Ops)
	cgtx := gtx
	cgtx.Constraints.Min = image.Point{}
	dims := layout.Inset{Left: pad, Right: pad}.Layout(cgtx, func(gtx layout.Context) layout.Dimensions {
		return centerIn(gtx, 22, w)
	})
	call := macro.Stop()
	size := dims.Size
	r := gtx.Dp(8)
	bg := look.pill
	if hovered {
		bg = look.overlayHover
	}
	paint.FillShape(gtx.Ops, bg, clip.UniformRRect(image.Rectangle{Max: size}, r).Op(gtx.Ops))
	paint.FillShape(gtx.Ops, look.pillEdge, clip.Stroke{Path: clip.UniformRRect(image.Rectangle{Max: size}, r).Path(gtx.Ops), Width: 1}.Op())
	call.Add(gtx.Ops)
	return dims
}

// profileTagPill is the server tag as Discord's profile shows it: in a pill
// of its own, 8 to each side, which opens the server's card.
func (c *chatView) profileTagPill(gtx layout.Context, guildID discord.GuildID, badge, tag string, look cardLook) layout.Dimensions {
	th := c.u.th
	if c.tagClicks == nil {
		c.tagClicks = make(map[discord.GuildID]*widget.Clickable)
	}
	cl := clickOf(c.tagClicks, guildID)
	if cl.Clicked(gtx) {
		c.u.post(func() { c.openTagCard(guildID, badge, tag) })
	}
	return cl.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		pointer.CursorPointer.Add(gtx.Ops)
		return profilePill(gtx, look, cl.Hovered(), 8, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if badge == "" {
						return layout.Dimensions{}
					}
					url := "https://cdn.discordapp.com/guild-tag-badges/" + guildID.String() + "/" + badge + ".png"
					return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return c.u.picture(gtx, url, 14, colorT{}, "", 0)
					})
				}),
				layout.Rigid(label(th, 12, colorHeader, tag).Layout),
			)
		})
	})
}

// profileBadgePill is the badges, 20 each and 2 apart, in a pill 3 inside
// its ends, with Discord's "+N" for those that do not fit.
func (c *chatView) profileBadgePill(gtx layout.Context, p *profileView, badges []profileBadge, look cardLook) layout.Dimensions {
	th := c.u.th
	if p.moreBadges.Clicked(gtx) {
		p.allBadges = !p.allBadges
	}
	each, plus := gtx.Dp(22), gtx.Dp(24)
	avail := gtx.Constraints.Max.X - gtx.Dp(6) - gtx.Dp(10)
	shown := len(badges)
	if !p.allBadges {
		// As many as fit on the card's width, with room for "+N".
		for shown > 0 {
			w := shown * each
			if shown < len(badges) {
				w += plus
			}
			if w <= avail {
				break
			}
			shown--
		}
	}
	return profilePill(gtx, look, false, 3, func(gtx layout.Context) layout.Dimensions {
		var cells []layout.FlexChild
		for j, b := range badges[:shown] {
			cells = append(cells, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				left := unit.Dp(2)
				if j == 0 {
					left = 0
				}
				return layout.Inset{Left: left}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return c.layoutBadgeSize(gtx, p, b, 20)
				})
			}))
		}
		if rest := len(badges) - shown; rest > 0 {
			cells = append(cells, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return p.moreBadges.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						pointer.CursorPointer.Add(gtx.Ops)
						col := colorText
						if p.moreBadges.Hovered() {
							col = colorHeader
						}
						gtx.Constraints.Min.X = gtx.Dp(20)
						return layout.Center.Layout(gtx, label(th, 14, col, fmt.Sprintf("+%d", rest)).Layout)
					})
				})
			}))
		}
		if len(cells) == 0 {
			return layout.Dimensions{}
		}
		// Shown all, they wrap.
		if p.allBadges {
			return wrapLayout(gtx, cells)
		}
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx, cells...)
	})
}

// layoutBadgeSize is layoutBadge size wide.
func (c *chatView) layoutBadgeSize(gtx layout.Context, p *profileView, b profileBadge, size unit.Dp) layout.Dimensions {
	if p.badgeClicks == nil {
		p.badgeClicks = make(map[string]*widget.Clickable)
	}
	cl := clickOf(p.badgeClicks, b.ID)
	if cl.Clicked(gtx) {
		if p.openBadge == b.ID {
			p.openBadge = ""
		} else {
			p.openBadge = b.ID
		}
	}
	return cl.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		pointer.CursorPointer.Add(gtx.Ops)
		if b.Icon == "" {
			// A badge Linkcord has no picture of: Discord's empty circle.
			s := gtx.Dp(size)
			paint.FillShape(gtx.Ops, withAlpha(profileGray, 0x30), clip.Ellipse(image.Rect(0, 0, s, s)).Op(gtx.Ops))
			return layout.Dimensions{Size: image.Pt(s, s)}
		}
		return c.u.picture(gtx, "https://cdn.discordapp.com/badge-icons/"+b.Icon+".png", size, colorT{}, "", 0)
	})
}

// bioLines is how many lines of the bio the small card shows, as Discord's
// before its "View Full Bio".
const bioLines = 3

// layoutPopoutBio is the bio with Discord's formatting, as messages are:
// mentions, links, emoji and timestamps; three lines at most, with Discord's
// button to see the rest in the full profile.
func (c *chatView) layoutPopoutBio(gtx layout.Context, p *profileView, bio string) layout.Dimensions {
	th := c.u.th
	if p.bioMore.Clicked(gtx) {
		p.popout, p.panel = false, false
		p.scroll.Position = layout.Position{}
	}
	// Line by line, each with its own state: Gio's rich text leaves a
	// blank line's room at each line break of text not 16 high.
	lines := strings.Split(bio, "\n")
	for len(p.bioStates) < len(lines) {
		p.bioStates = append(p.bioStates, &richtextState{blocks: make(map[int]*richtext.InteractiveText)})
	}
	m := discord.Message{ChannelID: discord.ChannelID(p.user.ID), GuildID: p.guildID}
	lm := op.Record(gtx.Ops)
	lineH := label(th, 14, colorText, "Ag").Layout(gtx).Size.Y
	lm.Stop()
	macro := op.Record(gtx.Ops)
	var dims layout.Dimensions
	// limit is the foot of the third line, as Discord's three: a block
	// that wraps counts as many lines as it is high.
	limit, counted := 0, 0
	for i, line := range lines {
		t := op.Offset(image.Pt(0, dims.Size.Y)).Push(gtx.Ops)
		var d layout.Dimensions
		if strings.TrimSpace(line) == "" {
			d = layout.Dimensions{Size: image.Pt(0, lineH)}
		} else {
			lgtx := gtx
			lgtx.Constraints.Min = image.Point{}
			d = c.layoutRich(lgtx, p.bioStates[i], m, line, 14)
		}
		t.Pop()
		if counted < 3 {
			n := max((d.Size.Y+lineH/2)/lineH, 1)
			take := min(n, 3-counted)
			limit = dims.Size.Y + d.Size.Y*take/n
			counted += take
		}
		dims.Size.Y += d.Size.Y
		dims.Size.X = max(dims.Size.X, d.Size.X)
	}
	call := macro.Stop()
	// Three lines at most in the small cards, as Discord's.
	if p.full() || dims.Size.Y <= limit+gtx.Dp(2) {
		call.Add(gtx.Ops)
		return dims
	}
	st := clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, limit)}.Push(gtx.Ops)
	call.Add(gtx.Ops)
	st.Pop()
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: image.Pt(dims.Size.X, limit)}
		}),
		layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return profileSmallButton(gtx, th, c.cardLook(p), &p.bioMore, "View Full Bio")
		}),
	)
}

// profileSmallButton is Discord's small secondary button: 12 medium on the
// card's secondary color, 24 high.
func profileSmallButton(gtx layout.Context, th *material.Theme, look cardLook, click *widget.Clickable, txt string) layout.Dimensions {
	gtx.Constraints.Min = image.Point{}
	return click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		pointer.CursorPointer.Add(gtx.Ops)
		bg := look.button
		if click.Hovered() {
			bg = look.buttonHover
		}
		return rounded(gtx, bg, 8, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(5), Bottom: unit.Dp(5), Left: unit.Dp(10), Right: unit.Dp(10)}.Layout(gtx,
				medium(label(th, 12, colorHeader, txt)).Layout)
		})
	})
}

// profileGameIDs are the games of a profile's game widgets, each once, in
// their order, as Discord's Game Collection gathers them.
func profileGameIDs(d *profileData) []discord.AppID {
	var ids []discord.AppID
	for _, w := range gameWidgets(d.Widgets) {
		for _, g := range w.games {
			if !slices.Contains(ids, g.AppID) {
				ids = append(ids, g.AppID)
			}
		}
	}
	return ids
}

// layoutGameCollection is Discord's Game Collection card: its name on the
// left, and on the right the icons of the first four games that have one,
// 24 and 4 apart, the last dimmed under "+N" of the rest when there are
// more than four, which opens the full profile. A game whose icon is not
// known yet, or that has none, is left out, as Discord's.
func (c *chatView) layoutGameCollection(gtx layout.Context, p *profileView, games []discord.AppID, look cardLook) layout.Dimensions {
	th := c.u.th
	if p.gamesBtn.Clicked(gtx) {
		p.popout, p.panel = false, false
		p.scroll.Position = layout.Position{}
	}
	var shown []discord.AppID
	for _, id := range games {
		if _, icon, _ := c.appInfo(id); icon != "" && len(shown) < 4 {
			shown = append(shown, id)
		}
	}
	return p.gamesBtn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		pointer.CursorPointer.Add(gtx.Ops)
		bg := look.overlay
		if p.gamesBtn.Hovered() {
			bg = look.overlayHover
		}
		return rounded(gtx, bg, 8, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return layout.UniformInset(unit.Dp(8)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return centerIn(gtx, 24, medium(label(th, 12, colorHeader, "Game Collection")).Layout)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						var tiles []layout.FlexChild
						for i, id := range shown {
							count := i == len(shown)-1 && len(games) > 4
							tiles = append(tiles, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								left := unit.Dp(4)
								if i == 0 {
									left = 0
								}
								return layout.Inset{Left: left}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return c.gameTile(gtx, id, look, count, len(games)-len(shown))
								})
							}))
						}
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx, tiles...)
					}),
				)
			})
		})
	})
}

// gameTile is a game's icon on its 24 tile, rounded by 4; with count, dim
// under Discord's "+N" of the games not shown.
func (c *chatView) gameTile(gtx layout.Context, id discord.AppID, look cardLook, count bool, rest int) layout.Dimensions {
	s := gtx.Dp(24)
	r := image.Rectangle{Max: image.Pt(s, s)}
	rr := gtx.Dp(4)
	paint.FillShape(gtx.Ops, look.tile, clip.UniformRRect(r, rr).Op(gtx.Ops))
	name, url, _ := c.appInfo(id)
	if url != "" {
		macro := op.Record(gtx.Ops)
		c.u.picture(gtx, url, 24, colorT{}, name, rr)
		call := macro.Stop()
		if count {
			// Half seen, as Discord's.
			defer paint.PushOpacity(gtx.Ops, 0.5).Pop()
		}
		call.Add(gtx.Ops)
	}
	if count {
		paint.FillShape(gtx.Ops, withAlpha(rgb(0x000000), 0x99), clip.UniformRRect(r, rr).Op(gtx.Ops))
		cgtx := gtx
		cgtx.Constraints = layout.Exact(r.Max)
		layout.Center.Layout(cgtx, medium(label(c.u.th, 12, rgb(0xdbdee1), fmt.Sprintf("+%d", rest))).Layout)
	}
	return layout.Dimensions{Size: r.Max}
}

// activityHeader is the header of an activity's card, as Discord's: only
// "Playing" for a game, "Listening to Spotify" for music.
func activityHeader(a discord.Activity) string {
	switch a.Type {
	case discord.GameActivity:
		return "Playing"
	case discord.StreamingActivity:
		return "Streaming"
	case discord.ListeningActivity:
		if a.Details != "" {
			return "Listening to " + a.Name
		}
		return "Listening to"
	case discord.WatchingActivity:
		if a.Details != "" {
			return "Watching " + a.Name
		}
		return "Watching"
	case discord.CompetingActivity:
		if a.Details != "" {
			return "Competing in " + a.Name
		}
		return "Competing in"
	}
	return a.Name
}

// layoutPopoutActivity is the card of a game, music or stream as Discord's
// small profile shows it: "Playing" over it with a menu button, the
// picture 60 rounded by 8, the name 14 semibold, what it says 12, and the
// time played in green after a gamepad.
func (c *chatView) layoutPopoutActivity(gtx layout.Context, p *profileView, a discord.Activity, userID discord.UserID, look cardLook) layout.Dimensions {
	th := c.u.th
	var start, end time.Time
	if a.Timestamps != nil && a.Timestamps.Start > 0 {
		start = a.Timestamps.Start.Time()
		if a.Timestamps.End > a.Timestamps.Start {
			end = a.Timestamps.End.Time()
		}
		gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(time.Second)})
	}
	var img string
	if a.Assets != nil {
		img = activityImageURL(a, a.Assets.LargeImage)
	}
	if img == "" && a.Type == discord.GameActivity {
		img = c.appIconURL(a.AppID)
	}
	// A game without a picture, or before its icon arrives, has Discord's
	// gamepad on a tile, as the Activity cards of the members.
	gamepad := img == "" && a.Type == discord.GameActivity
	if p.activityMenus == nil {
		p.activityMenus = make(map[string]*widget.Clickable)
	}
	menuBtn := clickOf(p.activityMenus, a.Name)
	if menuBtn.Clicked(gtx) {
		name := a.Name
		c.openMenu(c.pointerAt, 200, func() []menuItem {
			return []menuItem{{text: "Copy Name", lead: menuIcon(iconCopy, colorMuted), act: func() { c.copyText = name }}}
		})
	}
	return rounded(gtx, look.overlay, 8, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return layout.UniformInset(unit.Dp(8)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			rows := []layout.FlexChild{
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(1, oneLine(medium(label(th, 12, colorHeader, activityHeader(a)))).Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return menuBtn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								pointer.CursorPointer.Add(gtx.Ops)
								col := colorMuted
								if menuBtn.Hovered() {
									col = colorHeader
								}
								return dcIconMore.Layout(gtx, 16, col)
							})
						}),
					)
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if gamepad {
								return layout.Inset{Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									s := gtx.Dp(60)
									paint.FillShape(gtx.Ops, look.tile, clip.UniformRRect(image.Rectangle{Max: image.Pt(s, s)}, gtx.Dp(8)).Op(gtx.Ops))
									gtx.Constraints = layout.Exact(image.Pt(s, s))
									return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return dcIconGameController.Layout(gtx, 32, colorMuted)
									})
								})
							}
							if img == "" {
								return layout.Dimensions{}
							}
							return layout.Inset{Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return c.u.picture(gtx, img, 60, look.tile, a.Name, gtx.Dp(8))
							})
						}),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							var lines []layout.FlexChild
							line := func(w layout.Widget) {
								if len(lines) > 0 {
									lines = append(lines, layout.Rigid(layout.Spacer{Height: unit.Dp(2)}.Layout))
								}
								lines = append(lines, layout.Rigid(w))
							}
							title, details := a.Name, a.Details
							if a.Type != discord.GameActivity && a.Details != "" {
								title, details = a.Details, ""
							}
							line(oneLine(bold(label(th, 14, colorHeader, title))).Layout)
							if details != "" {
								line(oneLine(label(th, 12, colorText, details)).Layout)
							}
							if a.State != "" {
								line(oneLine(label(th, 12, colorText, a.State)).Layout)
							}
							switch {
							case !end.IsZero() && a.Type == discord.ListeningActivity:
								line(func(gtx layout.Context) layout.Dimensions {
									return layout.Inset{Top: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return trackProgress(gtx, th, start, end, gtx.Now)
									})
								})
							case !start.IsZero():
								line(func(gtx layout.Context) layout.Dimensions {
									return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											switch a.Type {
											case discord.ListeningActivity:
												return icon(gtx, iconProfileMusic, 12, colorGreen)
											case discord.WatchingActivity:
												return icon(gtx, iconProfileTV, 12, colorGreen)
											}
											return dcIconGameController.Layout(gtx, 12, colorGreen)
										}),
										layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
										layout.Rigid(medium(label(th, 12, colorGreen, elapsed(start))).Layout),
									)
								})
							}
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx, lines...)
						}),
					)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return c.layoutActivityButtons(gtx, a, userID)
				}),
			}
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
		})
	})
}

// profileVoiceChannel is the voice channel the card says the user is in,
// by Discord's rule: none while they are offline or their profile is
// private; in a server, only one of that server, elsewhere one of any; only
// one the user may see; not while they stream, which their stream's card
// shows; and not while they run an Activity in it, whose card shows it
// (study, modules 343129 and 489379).
func (c *chatView) profileVoiceChannel(p *profileView, id discord.UserID) (discord.Channel, bool) {
	if c.profileOffline(p, id) || p.data != nil && p.data.Private {
		return discord.Channel{}, false
	}
	guilds := c.guildOrder
	if p.guildID.IsValid() {
		guilds = []discord.GuildID{p.guildID}
	}
	for _, g := range guilds {
		vs, err := c.st.Cabinet.VoiceState(g, id)
		if err != nil || !vs.ChannelID.IsValid() {
			continue
		}
		ch, err := c.st.Cabinet.Channel(vs.ChannelID)
		if err != nil {
			continue
		}
		if ch.Type != discord.DirectMessage && ch.Type != discord.GroupDM && !c.myPerms(ch.ID).Has(discord.PermissionViewChannel) {
			continue
		}
		if voiceSession(c.presence(p.guildID, id), *vs) {
			return discord.Channel{}, false
		}
		return *ch, true
	}
	return discord.Channel{}, false
}

// voiceSession reports whether pr has an Activity run in the voice session
// of vs, as Discord finds a voice activity: embedded, its session that of
// the voice state.
func voiceSession(pr *discord.Presence, vs discord.VoiceState) bool {
	if pr == nil || vs.SessionID == "" {
		return false
	}
	for _, a := range pr.Activities {
		if a.Flags&embeddedActivityFlag != 0 && a.SessionID == vs.SessionID {
			return true
		}
	}
	return false
}

// canEditRoles reports whether the user may give the member roles or take
// them away, as Discord's popout lets one with Manage Roles above them.
func (c *chatView) canEditRoles(guildID discord.GuildID, id discord.UserID) bool {
	if !guildID.IsValid() || len(c.givableRoles(guildID)) == 0 {
		return false
	}
	if !c.demo && !c.guildPerms(guildID).Has(discord.PermissionManageRoles) {
		return false
	}
	return id == c.me.ID || c.outranks(guildID, id) || c.demo
}

// layoutProfileRoles is the member's roles as Discord's pills: 22 high,
// rounded by 4, the role's dot then its name in 12 medium; to one who may
// change them, the dot of one they may take away turns to an × when
// hovered, and a + after them gives more.
func (c *chatView) layoutProfileRoles(gtx layout.Context, p *profileView, user discord.User, ids []discord.RoleID, look cardLook) layout.Dimensions {
	th := c.u.th
	guildID := p.guildID
	edit := c.canEditRoles(guildID, user.ID)
	var roles []discord.Role
	for _, id := range ids {
		if role, err := c.st.Cabinet.Role(guildID, id); err == nil {
			roles = append(roles, *role)
		}
	}
	slices.SortStableFunc(roles, func(a, b discord.Role) int {
		if a.Position != b.Position {
			return b.Position - a.Position
		}
		return cmp.Compare(a.ID, b.ID)
	})
	if p.roleClicks == nil {
		p.roleClicks = make(map[discord.RoleID]*widget.Clickable)
	}
	if p.roleAdd.Clicked(gtx) {
		c.openUserMenu(user.ID, guildID, 0)
		c.umenu.page = userMenuRoles
	}
	pill := func(gtx layout.Context, w layout.Widget) layout.Dimensions {
		return layout.Inset{Right: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			dims := rounded(gtx, look.rolePill, 4, func(gtx layout.Context) layout.Dimensions {
				return layout.UniformInset(unit.Dp(4)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return centerIn(gtx, 14, w)
				})
			})
			// A light profile's roles are outlined.
			if look.rolePillEdge.A != 0 {
				r := image.Rectangle{Max: dims.Size}
				paint.FillShape(gtx.Ops, look.rolePillEdge, clip.Stroke{Path: clip.UniformRRect(r, gtx.Dp(4)).Path(gtx.Ops), Width: 1}.Op())
			}
			return dims
		})
	}
	var children []layout.FlexChild
	for _, role := range roles {
		col := colorOffline
		if role.Color != 0 {
			col = rgb(uint32(role.Color))
		}
		removable := edit && c.canGiveRole(guildID, role)
		cl := clickOf(p.roleClicks, role.ID)
		if removable && cl.Clicked(gtx) {
			c.setRole(guildID, user.ID, role, false)
		}
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			content := func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if removable && cl.Hovered() {
							s := gtx.Dp(12)
							paint.FillShape(gtx.Ops, col, clip.Ellipse(image.Rect(0, 0, s, s)).Op(gtx.Ops))
							cgtx := gtx
							cgtx.Constraints = layout.Exact(image.Pt(s, s))
							return layout.Center.Layout(cgtx, func(gtx layout.Context) layout.Dimensions {
								return icon(gtx, iconClose, 10, rgb(0x000000))
							})
						}
						return dot(gtx, col, 12)
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, c.roleChipName(th, role))
					}),
				)
			}
			if !removable {
				return pill(gtx, content)
			}
			return cl.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				pointer.CursorPointer.Add(gtx.Ops)
				return pill(gtx, content)
			})
		}))
	}
	if edit {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return p.roleAdd.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				pointer.CursorPointer.Add(gtx.Ops)
				col := colorText
				if p.roleAdd.Hovered() {
					col = colorHeader
				}
				return pill(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(1), Right: unit.Dp(1)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return dcIconPlus.Layout(gtx, 14, col)
					})
				})
			})
		}))
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(medium(label(th, 12, colorHeader, "Roles")).Layout),
		layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return wrapLayout(gtx, children) }),
	)
}

// layoutMessageBox is the box at the foot of others' cards, as Discord's:
// "Message @name" and its emoji button, which open the conversation.
func (c *chatView) layoutMessageBox(gtx layout.Context, p *profileView, user discord.User, look cardLook) layout.Dimensions {
	th := c.u.th
	name := user.DisplayOrUsername()
	if p.guildID.IsValid() {
		name = c.memberName(p.guildID, user.ID, nil)
	}
	if p.emojiBtn.Clicked(gtx) {
		c.profile = nil
		c.openDM(p.user.ID)
	}
	return p.message.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		pointer.CursorPointer.Add(gtx.Ops)
		bg := look.field
		if p.message.Hovered() {
			bg = look.fieldHover
		}
		return roundedOutlined(gtx, bg, 8, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return layout.Inset{Left: unit.Dp(12), Right: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return centerIn(gtx, 40, func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(1, oneLine(label(th, 14, colorMuted, tr("Message @")+name)).Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return p.emojiBtn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								px := gtx.Dp(20)
								col := colorMuted
								if p.emojiBtn.Hovered() {
									col = colorHeader
								}
								emojiGlyph(gtx, col, colorT{}, px)
								return layout.Dimensions{Size: image.Pt(px, px)}
							})
						}),
					)
				})
			})
		})
	})
}

// selfPopoutAt is where the user's own card goes, w by h: as Discord's,
// 12 from the window's left over the servers, its foot just above the user
// panel; by the channels where they are moved.
func (c *chatView) selfPopoutAt(gtx layout.Context, w, h int) image.Point {
	if c.paneLayout().Channels == placeRight || c.userPanelTop() {
		return c.selfCardAt(gtx, w, h)
	}
	size := gtx.Constraints.Max
	x := min(gtx.Dp(12), max(size.X-w, 0))
	return image.Pt(x, max(c.panelTop(gtx)-gtx.Dp(8)-h, gtx.Dp(8)))
}
