package gui

import (
	"image"
	"slices"
	"strings"
	"time"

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
	"github.com/ayn2op/arikawa/v3/gateway"
	"github.com/ayn2op/arikawa/v3/utils/httputil"
)

var (
	iconMenuBoost    = dcIconBoost
	iconMenuInvite   = dcIconInvite
	iconMenuSettings = dcIconServerSettings
	iconMenuChannel  = dcIconCirclePlus
	iconMenuCategory = dcIconCreateCategory
	iconMenuThreads  = dcIconThreads
	iconMenuNotify   = dcIconNotifications
	iconMenuPrivacy  = dcIconPrivacy
	iconMenuEdit     = dcIconPencil
	iconMenuHide     = dcIconHideMuted
	iconMenuLeave    = dcIconLeave
	iconMenuDown     = dcIconChevronDown
)

// The pages of the server's menu.
const (
	guildMenuMain = iota
	guildMenuNotify
	guildMenuPrivacy
	guildMenuThreads
)

// guildMenu is the menu that opens from the server's name, over its
// channels, as Discord's.
type guildMenu struct {
	// headerH is how high the server's header was drawn.
	headerH int
	// iconCol is the color of the header's invite button: white over the
	// banner.
	iconCol colorT
	btn widget.Clickable
	// invite is the header's button that copies an invite, as Discord's.
	invite  widget.Clickable
	guildID discord.GuildID
	page    int
	// open reports whether the menu open is this one.
	open bool
	// tags are the tags of the servers, found among their members, nil
	// where none was.
	tags map[discord.GuildID]*discord.PrimaryGuild
	// settings are the notification settings changed here, shown before
	// Discord says so.
	settings map[discord.GuildID]gateway.UserGuildSetting
}

// layoutGuildHeader is the server's name at the top of its channels, which
// opens its menu.
func (c *chatView) layoutGuildHeader(gtx layout.Context, title string) layout.Dimensions {
	th := c.u.th
	gm := &c.gmenu
	if gm.open && !c.menu.open {
		gm.open = false
	}
	if gm.btn.Clicked(gtx) {
		if gm.open {
			c.closeMenu()
			gm.open = false
		} else {
			c.openGuildMenu(c.selGuild, c.cols.channels.Min.Add(image.Pt(gtx.Dp(8), max(gm.headerH, gtx.Dp(48))+gtx.Dp(4))))
		}
	}
	if gm.invite.Clicked(gtx) {
		if ch, ok := c.inviteChannel(c.selGuild); ok {
			c.copyInvite(ch)
		}
	}
	height := gtx.Dp(48)
	// Over a banner the name is white and the header clear, until the
	// channels scroll it away, as on Discord.
	shown := float32(0)
	if c.guildBannerURL() != "" {
		shown = c.bannerShown(gtx)
	}
	gm.headerH = height
	size := image.Pt(gtx.Constraints.Max.X, height)
	gtx.Constraints = layout.Exact(size)
	nameCol, iconCol := colorHeader, colorMuted
	if shown > 0 {
		nameCol, iconCol = rgb(0xffffff), rgb(0xffffff)
	}
	gm.iconCol = iconCol
	dims := gm.btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		pointer.CursorPointer.Add(gtx.Ops)
		if gm.btn.Hovered() || gm.open {
			paint.FillShape(gtx.Ops, withAlpha(colorHover, 0x80), clip.Rect{Max: size}.Op())
		}
		// A thin line under it, as Discord's; over the banner only as its
		// glass comes in.
		line := colorHairline()
		if shown > 0 {
			line.A = uint8(float32(line.A) * min((1-shown)*6, 1))
		}
		paint.FillShape(gtx.Ops, line, clip.Rect{Min: image.Pt(0, height-1), Max: size}.Op())
		// As Discord's: the name with its arrow right after it.
		layout.Inset{Left: unit.Dp(16), Right: unit.Dp(48)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return vcenter(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						gtx.Constraints.Max.X = max(gtx.Constraints.Max.X-gtx.Dp(22), 0)
						return oneLine(bold(label(th, 16, nameCol, title))).Layout(gtx)
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						ic := iconMenuDown
						if gm.open {
							ic = iconClose
						}
						return icon(gtx, ic, 18, nameCol)
					}),
				)
			})
		})
		return layout.Dimensions{Size: size}
	})
	// The invite at the right, over the header's click.
	if _, ok := c.inviteChannel(c.selGuild); ok {
		b := gtx.Dp(32)
		t := op.Offset(image.Pt(size.X-b-gtx.Dp(8), (gtx.Dp(48)-b)/2)).Push(gtx.Ops)
		svgButton(gtx, &gm.invite, dcIconInvitePeople, gm.iconCol, colorHeader)
		t.Pop()
	}
	return dims
}

// A server's banner is drawn as Discord's: 130 dp high at the top of its
// channels, under their header, which is clear over it. The channels start
// below it, and as they scroll the banner rolls up from its bottom and
// fades, gone once they have scrolled 88 dp.
const (
	guildBannerH    = 130
	guildBannerFade = 88
	// guildBannerRoll is how far its bottom rises while it fades.
	guildBannerRoll = 90
)

// guildBannerURL is the banner of the server shown, or "" when it has none.
// The user panel moved to the top goes between the header and the
// channels, where the banner would be, so it hides the banner.
func (c *chatView) guildBannerURL() string {
	if c.userPanelTop() {
		return ""
	}
	g, ok := c.guildView(c.selGuild)
	if !ok || g.Banner == "" {
		return ""
	}
	// Built once for each banner, not each frame.
	if b := &c.banner; b.guild != g.ID || b.hash != g.Banner {
		*b = cachedBanner{guild: g.ID, hash: g.Banner, url: g.BannerURLWithType(discord.WebPImage) + "?size=480"}
	}
	return c.banner.url
}

// cachedBanner is the banner URL of a server with the banner hash.
type cachedBanner struct {
	guild discord.GuildID
	hash  discord.Hash
	url   string
}

// bannerShown is how much of the server's banner shows: 1 with its
// channels at the top, 0 once they are scrolled 88 dp, as on Discord.
func (c *chatView) bannerShown(gtx layout.Context) float32 {
	if c.channelList.Position.First > 0 {
		return 0
	}
	return min(max(1-float32(c.channelList.Position.Offset)/float32(gtx.Dp(guildBannerFade)), 0), 1)
}

// layoutGuildBanner draws the server's banner over the top of its channels,
// w wide, for their header to be drawn over it.
func (c *chatView) layoutGuildBanner(gtx layout.Context, w int) {
	banner := c.guildBannerURL()
	if banner == "" {
		return
	}
	shown := c.bannerShown(gtx)
	if shown <= 0 {
		return
	}
	h, header := gtx.Dp(guildBannerH), gtx.Dp(48)
	visible := h - int((1-shown)*float32(gtx.Dp(guildBannerRoll)))
	st := clip.Rect{Max: image.Pt(w, visible)}.Push(gtx.Ops)
	fade := paint.PushOpacity(gtx.Ops, shown)
	paint.FillShape(gtx.Ops, colorSelected, clip.Rect{Max: image.Pt(w, h)}.Op())
	if img := c.u.images.frame(gtx, banner, w); img != nil {
		igtx := gtx
		igtx.Constraints = layout.Exact(image.Pt(w, h))
		widget.Image{Src: *img, Fit: widget.Cover, Position: layout.Center}.Layout(igtx)
	}
	// Dark behind the name, for it to read over any picture: Discord's
	// blurred black ellipse at 52%, darkest at the top.
	dark := clip.Rect{Max: image.Pt(w, 2*header)}.Push(gtx.Ops)
	paint.LinearGradientOp{
		Stop1: f32.Pt(0, 0), Color1: withAlpha(rgb(0x000000), 0x85),
		Stop2: f32.Pt(0, float32(2*header)), Color2: withAlpha(rgb(0x000000), 0),
	}.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	dark.Pop()
	fade.Pop()
	// As the channels start to scroll, a glass comes in behind the name,
	// whole after a sixth of the way.
	if glass := min((1-shown)*6, 1); glass > 0 {
		col := colorChannels
		col.A = uint8(float32(0xd8) * glass)
		paint.FillShape(gtx.Ops, col, clip.Rect{Max: image.Pt(w, header)}.Op())
	}
	st.Pop()
}

// openGuildMenu opens the menu of the server guildID at pos.
func (c *chatView) openGuildMenu(guildID discord.GuildID, pos image.Point) {
	gm := &c.gmenu
	gm.guildID, gm.page = guildID, guildMenuMain
	c.findGuildTag(guildID)
	c.openMenu(pos, 250, c.guildMenuItems)
	gm.open = true
}

// guildPerms is what the user may do in the server as a whole, from their
// roles, without the overwrites of any channel.
func (c *chatView) guildPerms(guildID discord.GuildID) discord.Permissions {
	if c.demo {
		return allPermissions
	}
	g, err := c.st.Cabinet.Guild(guildID)
	if err != nil {
		return 0
	}
	if g.OwnerID == c.me.ID {
		return allPermissions
	}
	var p discord.Permissions
	if r, err := c.st.Cabinet.Role(guildID, discord.RoleID(guildID)); err == nil {
		p |= r.Permissions
	}
	m, err := c.st.Cabinet.Member(guildID, c.me.ID)
	if err == nil {
		for _, id := range m.RoleIDs {
			if r, err := c.st.Cabinet.Role(guildID, id); err == nil {
				p |= r.Permissions
			}
		}
		// A timeout, the rules screening and the server's two-factor rule
		// take away what roles give, as for a channel.
		p = restrictPerms(*g, *m, c.me.ID, c.me.MFA, p, time.Now())
	}
	if p.Has(discord.PermissionAdministrator) {
		return allPermissions
	}
	return p
}

// findGuildTag looks for the server's tag on the user and its members, once.
func (c *chatView) findGuildTag(guildID discord.GuildID) {
	gm := &c.gmenu
	if gm.tags == nil {
		gm.tags = map[discord.GuildID]*discord.PrimaryGuild{}
	}
	if _, ok := gm.tags[guildID]; ok {
		return
	}
	var tag *discord.PrimaryGuild
	if pg := c.me.PrimaryGuild; pg != nil && pg.GuildID == guildID && pg.Tag != "" {
		tag = pg
	} else if members, err := c.st.Cabinet.Members(guildID); err == nil {
		for _, m := range members {
			if pg := m.User.PrimaryGuild; pg != nil && pg.GuildID == guildID && pg.Tag != "" {
				tag = pg
				break
			}
		}
	}
	gm.tags[guildID] = tag
}

// guildSetting is the user's notification settings for the server.
func (c *chatView) guildSetting(guildID discord.GuildID) gateway.UserGuildSetting {
	if s, ok := c.gmenu.settings[guildID]; ok {
		return s
	}
	if c.st.MutedState == nil {
		return gateway.UserGuildSetting{GuildID: guildID}
	}
	return c.st.MutedState.GuildSettings(guildID)
}

// patchGuildSetting changes the user's notification settings for the
// server: change applies it to what is shown, body to what Discord keeps.
func (c *chatView) patchGuildSetting(guildID discord.GuildID, change func(*gateway.UserGuildSetting), body map[string]any) {
	gm := &c.gmenu
	if gm.settings == nil {
		gm.settings = map[discord.GuildID]gateway.UserGuildSetting{}
	}
	s := c.guildSetting(guildID)
	old := s
	change(&s)
	gm.settings[guildID] = s
	c.trackGuildNotify(guildID, old, s)
	c.menu.stay = true
	if c.demo {
		return
	}
	go func() {
		err := c.st.Client.FastRequest("PATCH", api.EndpointMe+"/guilds/"+guildID.String()+"/settings", httputil.WithJSONBody(body))
		if err != nil {
			c.u.post(func() { c.u.voiceFailed("Could not change the notification settings", err) })
		}
	}()
}

func menuIcon(ic *svgIcon, col colorT) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions { return icon(gtx, ic, 18, col) }
}

// dcMenuIcon is one of Discord's icons at the left of a menu item.
func dcMenuIcon(ic *svgIcon, col colorT) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions { return ic.Layout(gtx, 18, col) }
}

// guildMenuItems are the server menu's lines, on the page shown.
func (c *chatView) guildMenuItems() []menuItem {
	gm := &c.gmenu
	guildID := gm.guildID
	g, err := c.st.Cabinet.Guild(guildID)
	if err != nil {
		return []menuItem{{title: true, text: "This server is not loaded"}}
	}
	page := func(p int) func() {
		return func() {
			gm.page = p
			c.menu.stay = true
			c.menu.list.Position = layout.Position{}
		}
	}
	back := menuItem{key: "back", text: "Back", back: true, act: page(guildMenuMain)}
	switch gm.page {
	case guildMenuNotify:
		return append([]menuItem{back}, c.guildNotifyItems(guildID)...)
	case guildMenuPrivacy:
		return append([]menuItem{back}, c.guildPrivacyItems(guildID)...)
	case guildMenuThreads:
		return append([]menuItem{back}, c.guildThreadItems(guildID)...)
	}

	perms := c.guildPerms(guildID)
	items := []menuItem{
		{text: "Server Boost", lead: dcMenuIcon(dcIconBoost, colorText), act: func() {
			c.selectGuildIfNot(guildID)
			c.openGuildInfo(boostsRowID)
		}},
	}
	if tag := gm.tags[guildID]; tag != nil {
		wearing := c.me.PrimaryGuild != nil && c.me.PrimaryGuild.GuildID == guildID && c.me.PrimaryGuild.Enabled
		items = append(items, menuItem{key: "tag", text: "Server Tag", check: checked(wearing), lead: func(gtx layout.Context) layout.Dimensions {
			return c.guildTag(gtx, guildID, tag.Badge, tag.Tag)
		}, act: func() { c.wearGuildTag(guildID, *tag, !wearing) }})
	}
	items = append(items, menuItem{sep: true})
	if ch, ok := c.inviteChannel(guildID); ok {
		items = append(items, menuItem{text: "Invite to Server", lead: dcMenuIcon(dcIconInvitePeople, colorText), act: func() { c.copyInvite(ch) }})
	}
	if perms.Has(discord.PermissionManageGuild) || perms.Has(discord.PermissionManageRoles) || perms.Has(discord.PermissionBanMembers) {
		items = append(items, menuItem{text: "Server Settings", lead: dcMenuIcon(dcIconServerSettings, colorText), act: func() { c.openGuildSettings(guildID) }})
	}
	if perms.Has(discord.PermissionManageChannels) {
		items = append(items,
			menuItem{text: "Create a Channel", lead: dcMenuIcon(dcIconCreateChannelCircle, colorText), act: func() { c.openCreateChannel(guildID, false) }},
			menuItem{text: "Create Category", lead: dcMenuIcon(dcIconCreateCategory, colorText), act: func() { c.openCreateChannel(guildID, true) }},
		)
	}
	items = append(items,
		menuItem{text: "Active Threads", sub: true, lead: menuIcon(iconMenuThreads, colorText), act: page(guildMenuThreads)},
		menuItem{sep: true},
		menuItem{text: "Notification Settings", sub: true, lead: dcMenuIcon(dcIconNotifications, colorText), act: page(guildMenuNotify)},
		menuItem{text: "Privacy Settings", sub: true, lead: dcMenuIcon(dcIconPrivacy, colorText), act: func() {
			if !c.settings.acct.loaded {
				c.loadAccount()
			}
			page(guildMenuPrivacy)()
		}},
		menuItem{sep: true},
		menuItem{text: "Edit Server Profile", lead: dcMenuIcon(dcIconEditProfile, colorText), act: func() { c.openServerProfile(guildID) }},
		menuItem{text: "Hide Muted Channels", check: checked(c.u.app.hidesMuted(guildID)), lead: dcMenuIcon(dcIconHideMuted, colorText), act: func() {
			c.u.app.setHideMuted(guildID, !c.u.app.hidesMuted(guildID))
			c.u.saveAppSettings()
			c.rebuildRows()
			c.menu.stay = true
		}},
	)
	// A community server lists only the channels followed, unless all are
	// shown, as Discord's Show All Channels.
	if slices.Contains(g.Features, discord.GuildFeature("COMMUNITY")) {
		items = append(items, menuItem{text: "Show All Channels", check: checked(!c.optInOn(guildID)), lead: dcMenuIcon(dcIconHideMuted, colorText), act: func() {
			c.setShowAll(guildID, c.optInOn(guildID))
			c.menu.stay = true
		}})
	}
	if g.OwnerID != c.me.ID {
		items = append(items, menuItem{sep: true}, menuItem{text: "Leave Server", col: colorRed, lead: dcMenuIcon(dcIconLeave, colorRed), act: func() { c.askLeaveGuild(guildID, g.Name) }})
	}
	items = append(items, menuItem{sep: true}, menuItem{text: "Copy Server ID", lead: menuIcon(iconCopy, colorText), act: func() { c.copyText = guildID.String() }})
	return items
}

// selectGuildIfNot shows the server, if another is shown.
func (c *chatView) selectGuildIfNot(guildID discord.GuildID) {
	if c.selGuild != guildID {
		c.selectGuild(guildID)
	}
}

// guildNotifyItems are the server's notification settings, as Discord's.
func (c *chatView) guildNotifyItems(guildID discord.GuildID) []menuItem {
	s := c.guildSetting(guildID)
	level := func(text string, n gateway.UserNotification) menuItem {
		return menuItem{key: "notify" + text, text: text, check: checked(s.Notifications == n), act: func() {
			c.patchGuildSetting(guildID, func(s *gateway.UserGuildSetting) { s.Notifications = n }, map[string]any{"message_notifications": n})
		}}
	}
	muteBody := map[string]any{"muted": !s.Muted}
	if !s.Muted {
		muteBody["mute_config"] = map[string]any{"selected_time_window": -1, "end_time": nil}
	}
	return []menuItem{
		{title: true, text: "Notification Settings"},
		{key: "mute", text: "Mute Server", check: checked(s.Muted), act: func() {
			c.patchGuildSetting(guildID, func(s *gateway.UserGuildSetting) { s.Muted = !s.Muted; s.MuteConfig = nil }, muteBody)
		}},
		{sep: true},
		level("All Messages", gateway.AllNotifications),
		level("Only @mentions", gateway.OnlyMentions),
		level("Nothing", gateway.NoNotifications),
		{sep: true},
		{key: "everyone", text: "Suppress @everyone and @here", check: checked(s.SuppressEveryone), act: func() {
			c.patchGuildSetting(guildID, func(s *gateway.UserGuildSetting) { s.SuppressEveryone = !s.SuppressEveryone }, map[string]any{"suppress_everyone": !s.SuppressEveryone})
		}},
		{key: "roles", text: "Suppress All Role @mentions", check: checked(s.SuppressRoles), act: func() {
			c.patchGuildSetting(guildID, func(s *gateway.UserGuildSetting) { s.SuppressRoles = !s.SuppressRoles }, map[string]any{"suppress_roles": !s.SuppressRoles})
		}},
	}
}

// guildPrivacyItems are whether members of the server may message the user.
func (c *chatView) guildPrivacyItems(guildID discord.GuildID) []menuItem {
	a := &c.settings.acct
	if !a.loaded {
		return []menuItem{{title: true, text: "Loading…"}}
	}
	allowed := !slices.Contains(a.settings.RestrictedGuilds, guildID)
	return []menuItem{
		{title: true, text: "Privacy Settings"},
		{key: "dms", text: "Direct Messages from Members", check: checked(allowed), act: func() {
			list := slices.DeleteFunc(slices.Clone(a.settings.RestrictedGuilds), func(id discord.GuildID) bool { return id == guildID })
			if allowed {
				list = append(list, guildID)
			}
			if list == nil {
				list = []discord.GuildID{}
			}
			a.settings.RestrictedGuilds = list
			c.patchSettings(map[string]any{"restricted_guilds": list})
			c.menu.stay = true
		}},
	}
}

// guildThreadItems are the server's open threads the user can see.
func (c *chatView) guildThreadItems(guildID discord.GuildID) []menuItem {
	items := []menuItem{{title: true, text: "Active Threads"}}
	channels, _ := c.st.Cabinet.Channels(guildID)
	var threads []discord.Channel
	for _, ch := range channels {
		switch ch.Type {
		case discord.GuildPublicThread, discord.GuildPrivateThread, discord.GuildAnnouncementThread:
		default:
			continue
		}
		if ch.ThreadMetadata != nil && ch.ThreadMetadata.Archived || !c.can(ch.ParentID, discord.PermissionViewChannel) {
			continue
		}
		threads = append(threads, ch)
	}
	slices.SortFunc(threads, func(a, b discord.Channel) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	if len(threads) == 0 {
		return append(items, menuItem{key: "none", text: "No active threads", col: colorMuted})
	}
	for _, th := range threads[:min(len(threads), 50)] {
		th := th
		items = append(items, menuItem{key: "thread" + th.ID.String(), text: th.Name, lead: menuIcon(iconMenuThreads, colorMuted), act: func() {
			c.selectGuildIfNot(guildID)
			c.selectChannel(th)
		}})
	}
	return items
}

// wearGuildTag shows the server's tag beside the user's name, or stops.
func (c *chatView) wearGuildTag(guildID discord.GuildID, tag discord.PrimaryGuild, wear bool) {
	apply := func() {
		if wear {
			tag.Enabled = true
			tag.GuildID = guildID
			c.me.PrimaryGuild = &tag
		} else {
			c.me.PrimaryGuild = nil
		}
	}
	if c.demo {
		apply()
		return
	}
	body := map[string]any{"identity_guild_id": guildID.String(), "identity_enabled": true}
	if !wear {
		body = map[string]any{"identity_guild_id": nil, "identity_enabled": false}
	}
	go func() {
		err := c.st.Client.FastRequest("PUT", api.EndpointMe+"/clan", httputil.WithJSONBody(body))
		c.u.post(func() {
			if err != nil {
				c.u.voiceFailed("Could not change the server tag", err)
				return
			}
			apply()
		})
	}()
}

// askLeaveGuild asks whether to leave the server, and leaves it.
func (c *chatView) askLeaveGuild(guildID discord.GuildID, name string) {
	text := "Are you sure you want to leave " + name + "? You won't be able to rejoin this server unless you are re-invited."
	c.prompt("Leave '"+name+"'", "Leave Server", true, []string{text}, nil, func([]string) {
		if c.demo {
			c.u.voiceInfo("The demo does not leave servers")
			return
		}
		go func() {
			err := c.st.Client.FastRequest("DELETE", api.EndpointMe+"/guilds/"+guildID.String(), httputil.WithJSONBody(map[string]any{"lurking": false}))
			c.u.post(func() {
				if err != nil {
					c.u.voiceFailed("Could not leave the server", err)
					return
				}
				if c.selGuild == guildID {
					c.selectGuild(discord.NullGuildID)
				}
			})
		}()
	})
}

// hidesMuted reports whether the server's muted channels are hidden.
func (a appSettings) hidesMuted(guildID discord.GuildID) bool {
	return slices.Contains(a.HideMuted, guildID)
}

func (a *appSettings) setHideMuted(guildID discord.GuildID, hide bool) {
	a.HideMuted = slices.DeleteFunc(a.HideMuted, func(id discord.GuildID) bool { return id == guildID })
	if hide {
		a.HideMuted = append(a.HideMuted, guildID)
	}
}
