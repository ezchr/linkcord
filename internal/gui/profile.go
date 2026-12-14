package gui

import (
	"cmp"
	"encoding/json"
	"fmt"
	"image"
	"io"
	"log/slog"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"gioui.org/f32"
	"gioui.org/io/clipboard"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/ayn2op/arikawa/v3/api"
	"github.com/ayn2op/arikawa/v3/discord"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

var (
	iconChevron = dcIconChevronRight
	iconCopy    = dcIconCopy
	iconQuit    = mustIcon(icons.ActionPowerSettingsNew)
	iconClose   = dcIconClose
	iconMembers = dcIconFriends
)

// profileData is what the profile endpoint returns that the card shows.
type profileData struct {
	// usedAt is when the profile was last opened (see trimProfiles).
	usedAt time.Time
	User   struct {
		discord.User
		PrimaryGuild *struct {
			GuildID discord.GuildID `json:"identity_guild_id"`
			Enabled bool            `json:"identity_enabled"`
			Tag     string          `json:"tag"`
			Badge   string          `json:"badge"`
		} `json:"primary_guild"`
	} `json:"user"`
	UserProfile struct {
		Bio         string `json:"bio"`
		Pronouns    string `json:"pronouns"`
		AccentColor *int   `json:"accent_color"`
		Banner      string `json:"banner"`
		// ThemeColors are the profile's two colors, top and bottom, which
		// its card fades between.
		ThemeColors []int `json:"theme_colors"`
		// ProfileEffect is the animation over the card, if any.
		ProfileEffect *struct {
			ID string `json:"id"`
		} `json:"profile_effect"`
		// Collectibles are what it wears, such as a frame.
		Collectibles []profileCollectible `json:"collectibles"`
	} `json:"user_profile"`
	Badges      []profileBadge `json:"badges"`
	GuildMember *struct {
		JoinedAt discord.Timestamp `json:"joined_at"`
	} `json:"guild_member"`
	GuildMemberProfile *struct {
		Bio           string `json:"bio"`
		Pronouns      string `json:"pronouns"`
		Banner        string `json:"banner"`
		ThemeColors   []int  `json:"theme_colors"`
		ProfileEffect *struct {
			ID string `json:"id"`
		} `json:"profile_effect"`
		Collectibles []profileCollectible `json:"collectibles"`
	} `json:"guild_member_profile"`
	// The servers and friends the user and the one shown have in common.
	MutualGuilds []struct {
		ID discord.GuildID `json:"id"`
	} `json:"mutual_guilds"`
	MutualFriends      []discord.User `json:"mutual_friends"`
	MutualFriendsCount int            `json:"mutual_friends_count"`
	// The accounts of other services linked to the profile, and its
	// widgets, of which those of games are shown.
	ConnectedAccounts []connectedAccount `json:"connected_accounts"`
	Widgets           []json.RawMessage  `json:"widgets"`
	// Private is whether the profile is private to the user, which shows
	// no voice channel.
	Private bool `json:"private"`
}

// themeColors are the two colors of the profile, top and bottom, as
// Discord shows them behind the text: under its overlay, black at 60%, or
// white at 60% for a light profile; false if it has none.
func (d *profileData) themeColors(guildID discord.GuildID) (top, bottom colorT, ok bool) {
	t, b, ok := d.themeFrame(guildID)
	if !ok {
		return
	}
	over := rgb(0x000000)
	if profileLight(t) {
		over = rgb(0xffffff)
	}
	return mixSRGB(t, over, 0.6), mixSRGB(b, over, 0.6), true
}

// themeFrame is the profile's two colors as they are, which frame its
// card as on Discord, where the card inside is darkened.
func (d *profileData) themeFrame(guildID discord.GuildID) (top, bottom colorT, ok bool) {
	if d == nil {
		return
	}
	colors := d.UserProfile.ThemeColors
	if gm := d.GuildMemberProfile; gm != nil && len(gm.ThemeColors) == 2 && guildID.IsValid() {
		colors = gm.ThemeColors
	}
	if len(colors) != 2 {
		return
	}
	return rgb(uint32(colors[0])), rgb(uint32(colors[1])), true
}

// statusChoices are the statuses the user can pick, as Discord offers them.
var statusChoices = []struct {
	status discord.Status
	desc   string
}{
	{discord.OnlineStatus, ""},
	{discord.IdleStatus, ""},
	{discord.DoNotDisturbStatus, "You will not receive desktop notifications."},
	{discord.InvisibleStatus, "You will appear offline."},
}

type profileView struct {
	user    discord.User
	guildID discord.GuildID
	self    bool
	// The actions of the user's own card, as Discord's.
	editBtn, switchBtn widget.Clickable
	// panel is the user's own card opened from the user panel: small, with
	// their actions in place of the full profile's sections.
	panel bool
	// tab is the full profile's tab beside the card, and tabs their clicks.
	tab     int
	tabs    [3]widget.Clickable
	tabList widget.List

	data    *profileData
	loading bool

	backdrop widget.Clickable
	// avatarBtn opens the avatar big in the viewer.
	avatarBtn widget.Clickable
	// badgeClicks are the badges, openBadge the one clicked open, and
	// badgeLink its link.
	badgeClicks map[string]*widget.Clickable
	openBadge   string
	badgeLink   widget.Clickable
	// moreBadges is Discord's "+N" after the badges that fit, which shows
	// the rest under them; allBadges is whether it does.
	moreBadges widget.Clickable
	allBadges  bool
	// statusPrompt is the user's own card's bubble to set a custom status,
	// where they have none, and badgesBtn and clipsBtn its actions.
	statusPrompt, badgesBtn, clipsBtn widget.Clickable
	// opened is when the card opened.
	opened time.Time
	// linkClicks are the accounts linked, which open their pages.
	linkClicks map[string]*widget.Clickable
	// bannerBtn shows the banner, bannerURL, big, as the avatar.
	bannerBtn        widget.Clickable
	bannerURL        string
	bannerW          int
	closeBtn         widget.Clickable
	message          widget.Clickable
	copyID           widget.Clickable
	logout           widget.Clickable
	quit             widget.Clickable
	statusBtn        widget.Clickable
	performanceBtn   widget.Clickable
	performanceError string
	statusMenu       bool
	statusOpts       [4]widget.Clickable
	copied           bool
	// joinVoice joins the voice channel they are in, and watchStream
	// watches their stream.
	joinVoice, watchStream widget.Clickable
	// saveBanner saves the banner to the downloads.
	saveBanner widget.Clickable
	// friend adds, accepts or removes them as a friend, unblock unblocks
	// them, more opens the menu of the user, and modView shows them to
	// moderate.
	friend, unblock, more, modView widget.Clickable
	// The lists of servers and friends in common, shown when clicked.
	mutualGuildsBtn, mutualFriendsBtn widget.Clickable
	showGuilds, showFriends           bool
	mutualClicks                      map[discord.Snowflake]*widget.Clickable
	scroll                            widget.List
	bio                               widget.Selectable
	// popout is Discord's small profile, by what was clicked at anchor:
	// beside the member list when fromSide, else beside the pointer. Its
	// name, fullBtn, opens the full profile in the middle.
	popout   bool
	anchor   image.Point
	fromSide bool
	fullBtn  widget.Clickable
	// bioStates keep the bio's formatted lines, and bioMore is Discord's
	// "View Full Bio" under a long one.
	bioStates []*richtextState
	bioMore   widget.Clickable
	// gamesBtn is the Game Collection card, which opens the full profile.
	gamesBtn widget.Clickable
	// activityMenus are the menu buttons of the activities' cards, by
	// name.
	activityMenus map[string]*widget.Clickable
	// roleClicks take a role away, roleAdd gives one, to one who may.
	roleClicks map[discord.RoleID]*widget.Clickable
	roleAdd    widget.Clickable
	// emojiBtn is the emoji button of the box to message them.
	emojiBtn widget.Clickable
	// frameShown is whether the window is high enough for the card's
	// profile frame.
	frameShown bool
	// editing shows the Edit Profile window, as Discord's, with editor
	// its state.
	editing bool
	editor  profileEditor
}

// openProfile shows the card of user, as a member of guildID if valid.
func (c *chatView) openProfile(user discord.User, guildID discord.GuildID) {
	p := &profileView{user: user, guildID: guildID, self: user.ID == c.me.ID, loading: true, opened: time.Now()}
	p.scroll.Axis = layout.Vertical
	// Others' profiles open small, by where they were clicked, as on
	// Discord; the user's own opens by the user panel.
	// The user's own, from the user panel, is Discord's small card with
	// their actions.
	p.panel = p.self
	if !p.self {
		p.popout = true
		p.anchor = c.pointerAt
		p.fromSide = p.anchor.In(c.cols.side)
	}
	c.profile = p

	key := profileKey{user.ID, guildID}
	if c.demo {
		p.loading = false
		p.data = c.demoProfile(user)
		return
	}
	if data, ok := c.profiles[key]; ok {
		data.usedAt = time.Now()
		p.data, p.loading = data, false
		return
	}
	go func() {
		mutual := strconv.FormatBool(user.ID != c.me.ID)
		q := url.Values{
			"with_mutual_guilds":        {mutual},
			"with_mutual_friends":       {mutual},
			"with_mutual_friends_count": {mutual},
		}
		if guildID.IsValid() {
			q.Set("guild_id", guildID.String())
		}
		data, err := c.st.Client.RequestJSON[*profileData]("GET", api.EndpointUsers+user.ID.String()+"/profile?"+q.Encode())
		c.u.post(func() {
			p.loading = false
			if err != nil {
				slog.Warn("failed to load profile", "err", err, "user_id", user.ID)
				return
			}
			data.usedAt = time.Now()
			c.profiles[key] = data
			c.trimProfiles()
			p.data = data
			noteProfileExtras(data)
		})
	}()
}

// demoProfile is a profile for the demo, with theme colors and what is in
// common, to show them.
func (c *chatView) demoProfile(user discord.User) *profileData {
	d := &profileData{}
	d.User.User = user
	d.UserProfile.Bio = "Just a **demo** profile, made <t:1700000000:R>.\nOnline from <t:1700000000:t> most days.\nSays hi to <@" + user.ID.String() + ">.\nAnd a fourth line, which the small card leaves for View Full Bio."
	d.ConnectedAccounts = []connectedAccount{
		{Type: "github", ID: "1", Name: user.Username, Verified: true},
		{Type: "youtube", ID: "UC1", Name: user.Username + " plays", Verified: true},
		{Type: "steam", ID: "7656", Name: user.Username},
		{Type: "xbox", ID: "2", Name: user.Username + "4664"},
	}
	d.UserProfile.ThemeColors = []int{0xc4163d, 0x3b3b3b}
	switch user.Username {
	case "carla", "demo_user":
		// Light colors, which Discord shows in its light theme.
		d.UserProfile.ThemeColors = []int{0xf9d7e5, 0xbfe3ff}
		if user.ID == c.me.ID {
			d.UserProfile.ThemeColors = []int{0xfff1b8, 0xffc4a3}
		}
	case "ana":
		// A profile frame.
		d.UserProfile.Collectibles = []profileCollectible{{SKU: discord.Snowflake(1000000000000000300), Type: collectibleFrame}}
	}
	// Games in widgets, more than the Game Collection shows.
	d.Widgets = []json.RawMessage{
		json.RawMessage(`{"data":{"type":"favorite_games","games":[{"game_id":"356875570916753438"}]}}`),
		json.RawMessage(`{"data":{"type":"played_games","games":[{"game_id":"432980957394370572"},{"game_id":"363445589247131668"},{"game_id":"401518684763586560"},{"game_id":"356869127241072640"},{"game_id":"359509387670192128"}]}}`),
	}
	d.Badges = []profileBadge{
		{ID: "hypesquad_house_3", Description: "HypeSquad Balance", Icon: "3aa41de486fa12454c3761e8e223442e", Link: "https://discord.com/settings/hypesquad-online"},
		{ID: "legacy_username", Description: "Originally known as " + user.Username + "#0001", Icon: "6de6d34650760ba5551a79732e98ed60"},
	}
	// The user's own has more than fit, to show Discord's "+N".
	if user.ID == c.me.ID {
		for _, id := range []string{"premium", "guild_booster_lvl3", "active_developer", "quest_completed", "early_supporter", "bug_hunter_level_1", "partner", "hypesquad"} {
			d.Badges = append(d.Badges, profileBadge{ID: id, Description: id})
		}
	}
	if guilds, _ := c.st.Cabinet.Guilds(); len(guilds) > 0 {
		for _, g := range guilds[:min(len(guilds), 3)] {
			d.MutualGuilds = append(d.MutualGuilds, struct {
				ID discord.GuildID `json:"id"`
			}{g.ID})
		}
	}
	for _, r := range c.relationships() {
		if r.Type == discord.FriendRelationship && r.UserID != user.ID && len(d.MutualFriends) < 4 {
			d.MutualFriends = append(d.MutualFriends, r.User)
		}
	}
	d.MutualFriendsCount = len(d.MutualFriends)
	return d
}

// profileCacheMax is how many profiles opened stay in memory, the user's own
// besides: one opened again after it was let go is asked for again. Kept
// for the whole session, every card opened in an evening stayed.
const profileCacheMax = 16

// trimProfiles lets go of the profiles opened longest ago past
// profileCacheMax.
func (c *chatView) trimProfiles() {
	for len(c.profiles) > profileCacheMax {
		var oldest profileKey
		var at time.Time
		found := false
		for k, d := range c.profiles {
			if k.user == c.me.ID {
				continue
			}
			if !found || d.usedAt.Before(at) {
				oldest, at, found = k, d.usedAt, true
			}
		}
		if !found {
			return
		}
		delete(c.profiles, oldest)
	}
}

type profileKey struct {
	user  discord.UserID
	guild discord.GuildID
}

func (c *chatView) updateProfile(gtx layout.Context) {
	p := c.profile
	if p.backdrop.Clicked(gtx) || p.closeBtn.Clicked(gtx) {
		if c.keepProfileEditor(p) {
			return
		}
		c.profile = nil
		return
	}
	if p.fullBtn.Clicked(gtx) && (p.popout || p.panel) {
		p.popout, p.panel = false, false
		p.scroll.Position = layout.Position{}
	}
	if p.avatarBtn.Clicked(gtx) {
		c.openAvatar(p.user, p.guildID)
	}
	if p.bannerBtn.Clicked(gtx) && p.bannerURL != "" {
		// Discord's banners are 680×240 at their smallest.
		big := bannerBig(p.bannerURL)
		c.openViewer("", big, 2048, 723, big, p.bannerURL, p.bannerW)
	}
	if p.saveBanner.Clicked(gtx) && p.bannerURL != "" {
		c.saveFile(bannerBig(p.bannerURL), "")
	}
	if p.copyID.Clicked(gtx) {
		gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(p.user.ID.String()))})
		p.copied = true
	}
	if p.statusBtn.Clicked(gtx) {
		p.statusMenu = !p.statusMenu
	}
	if p.statusPrompt.Clicked(gtx) {
		c.profile = nil
		c.openSettings()
		c.showSettingsPage(pageProfiles)
		return
	}
	if p.badgesBtn.Clicked(gtx) {
		p.allBadges = !p.allBadges
	}
	if p.clipsBtn.Clicked(gtx) {
		c.profile = nil
		c.openClips()
		return
	}
	if p.editBtn.Clicked(gtx) {
		c.editProfile(p)
	}
	if p.switchBtn.Clicked(gtx) {
		c.openSwitchAccount()
	}
	if p.self && p.performanceBtn.Clicked(gtx) {
		p.performanceError = ""
		if err := c.u.setPerformanceMode(!c.u.images.lowPower); err != nil {
			p.performanceError = "Could not save Performance Mode"
			slog.Warn("could not save performance mode", "err", err)
		}
	}
	for i := range p.statusOpts {
		if p.statusOpts[i].Clicked(gtx) {
			c.setStatus(statusChoices[i].status)
			p.statusMenu = false
		}
	}
	if p.quit.Clicked(gtx) {
		c.profile = nil
		c.u.quit()
		return
	}
	if p.logout.Clicked(gtx) {
		c.profile = nil
		c.u.logout("")
		return
	}
	if p.message.Clicked(gtx) {
		c.profile = nil
		c.openDM(p.user.ID)
	}
	if p.friend.Clicked(gtx) {
		user := p.user
		switch c.relationship(user.ID) {
		case discord.FriendRelationship:
			c.prompt("Remove '"+user.DisplayOrUsername()+"'", "Remove Friend", true,
				[]string{"Are you sure you want to remove " + user.DisplayOrUsername() + " from your friends?"}, nil,
				func([]string) { c.setFriend(user, false) })
		case discord.SentFriendRequest:
			c.setFriend(user, false)
		default:
			c.setFriend(user, true)
		}
	}
	if p.unblock.Clicked(gtx) {
		c.setBlocked(p.user, false)
	}
	if p.more.Clicked(gtx) {
		c.openUserMenu(p.user.ID, p.guildID, 0)
	}
	if p.modView.Clicked(gtx) && c.canModView(p.guildID, p.user.ID) {
		c.openModView(p.guildID, p.user.ID)
		return
	}
	if p.watchStream.Clicked(gtx) {
		if ch, ok := c.profileVoiceChannel(p, p.user.ID); ok {
			if vs, err := c.st.Cabinet.VoiceState(ch.GuildID, p.user.ID); err == nil {
				c.profile = nil
				c.startWatching(*vs)
				return
			}
		}
	}
	if p.joinVoice.Clicked(gtx) {
		if ch, ok := c.profileVoiceChannel(p, p.user.ID); ok {
			c.profile = nil
			c.joinVoice(ch)
			c.openCall(ch)
			return
		}
	}
	if p.mutualGuildsBtn.Clicked(gtx) {
		p.showGuilds, p.showFriends = !p.showGuilds, false
	}
	if p.mutualFriendsBtn.Clicked(gtx) {
		p.showFriends, p.showGuilds = !p.showFriends, false
	}
	if d := p.data; d != nil {
		for _, g := range d.MutualGuilds {
			if click := p.mutualClicks[discord.Snowflake(g.ID)]; click != nil && click.Clicked(gtx) {
				c.profile = nil
				c.selectGuild(g.ID)
				return
			}
		}
		for _, f := range d.MutualFriends {
			if click := p.mutualClicks[discord.Snowflake(f.ID)]; click != nil && click.Clicked(gtx) {
				c.openProfile(f, discord.NullGuildID)
				return
			}
		}
	}
}

// setStatus changes the status of the user, keeping their custom status.
func (c *chatView) setStatus(s discord.Status) {
	// Shown at once: Discord does not tell the user their own presence.
	c.myStatus = s
	c.setMyPresence(s, nil)
	go func() {
		if err := c.st.SetStatus(s, nil); err != nil {
			slog.Error("failed to set status", "err", err)
		}
		c.u.win.Invalidate()
	}()
}

// openDM opens the direct messages with a user, creating them if needed.
func (c *chatView) openDM(userID discord.UserID) {
	go func() {
		ch, err := c.st.CreatePrivateChannel(userID)
		if err != nil {
			slog.Error("failed to open direct message", "err", err)
			return
		}
		c.u.post(func() {
			if c.closed {
				return
			}
			if c.selGuild.IsValid() {
				c.selectGuild(discord.NullGuildID)
			}
			c.rebuildRows()
			c.selectChannel(*ch)
		})
	}()
}

// layoutProfile lays out the open profile card over the chat: above the user
// panel for the user's own, in the middle for others.
func (c *chatView) layoutProfile(gtx layout.Context) layout.Dimensions {
	c.updateProfile(gtx)
	p := c.profile
	if p == nil {
		return layout.Dimensions{}
	}
	// A profile with its own colors is drawn in them, its menus and the
	// Edit Profile window too, as Discord's theme takes them all.
	defer c.useProfileColors(p)()
	size := gtx.Constraints.Max
	// Clicking outside the card closes it.
	p.backdrop.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		if !p.self && !p.popout {
			paint.FillShape(gtx.Ops, withAlpha(rgb(0x000000), 0x99), clip.Rect{Max: size}.Op())
		}
		return layout.Dimensions{Size: size}
	})

	margin := gtx.Dp(12)
	p.frameShown = frameShown(gtx, p, size.Y)
	if p.editing {
		c.layoutProfileEditor(gtx, p, size)
		return layout.Dimensions{Size: size}
	}
	if p.full() {
		c.layoutFullProfile(gtx, p, size)
		return layout.Dimensions{Size: size}
	}
	cardW := min(gtx.Dp(340), size.X-2*margin)
	// The small card, and the user's own, are Discord's 300 wide, 304
	// with a theme's frame round it.
	if p.popout || p.panel {
		w := gtx.Dp(300)
		if _, _, framed := p.data.themeFrame(p.guildID); framed {
			w += 2 * gtx.Dp(2)
		}
		cardW = min(w, size.X-2*margin)
	}
	// Others' are at most 20 short of the window, the user's own 124, as
	// Discord's.
	bottom := size.Y - gtx.Dp(10)
	top := gtx.Dp(10)
	if p.self && !c.userPanelTop() {
		bottom = c.panelTop(gtx) - gtx.Dp(8)
		top = max(bottom-(size.Y-gtx.Dp(124)), gtx.Dp(8))
	}
	cgtx := gtx
	cgtx.Constraints = layout.Constraints{Min: image.Pt(cardW, 0), Max: image.Pt(cardW, max(bottom-top, 0))}
	macro := op.Record(gtx.Ops)
	dims := c.layoutCard(cgtx, p)
	call := macro.Stop()

	pos := image.Pt((size.X-cardW)/2, (size.Y-dims.Size.Y)/2)
	switch {
	case p.self:
		// By the user panel.
		pos = c.selfPopoutAt(gtx, cardW, dims.Size.Y)
	case p.popout:
		// Left of the member list, or right of what was clicked, or
		// left of it where there is no room, its top by the click.
		gap := gtx.Dp(8)
		x := p.anchor.X + gap*2
		if p.fromSide {
			x = c.cols.side.Min.X - cardW - gap
		} else if x+cardW > size.X-margin {
			x = p.anchor.X - cardW - gap*2
		}
		y := p.anchor.Y - gtx.Dp(24)
		pos = image.Pt(min(max(x, margin), max(size.X-cardW-margin, margin)), min(max(y, margin), max(size.Y-dims.Size.Y-margin, margin)))
	}
	t := op.Offset(pos).Push(gtx.Ops)
	call.Add(gtx.Ops)
	t.Pop()

	if p.self && p.statusMenu {
		mgtx := gtx
		mgtx.Constraints = layout.Constraints{Min: image.Pt(gtx.Dp(300), 0), Max: image.Pt(gtx.Dp(300), size.Y)}
		macro := op.Record(gtx.Ops)
		mdims := c.layoutStatusMenu(mgtx, p)
		call := macro.Stop()
		x := pos.X + cardW + gtx.Dp(8)
		if x+mdims.Size.X > size.X {
			x = size.X - mdims.Size.X - margin
		}
		t := op.Offset(image.Pt(x, max(pos.Y+dims.Size.Y-mdims.Size.Y-gtx.Dp(70), margin))).Push(gtx.Ops)
		call.Add(gtx.Ops)
		t.Pop()
	}
	return layout.Dimensions{Size: size}
}

// badgesShown is how many of n badges fit after what is lead wide on the
// card's line: Discord's six at most, with room for "+N" after them when
// some are left out.
func (c *chatView) badgesShown(gtx layout.Context, lead, n int) int {
	// Each badge 18 and 4 apart, on a pill 4 inside its ends, 6 after the
	// line's start.
	each, more, pill := gtx.Dp(22), gtx.Dp(26), gtx.Dp(14)
	shown := min(n, 6)
	for shown > 0 {
		w := lead + pill + shown*each
		if shown < n {
			w += more
		}
		if w <= gtx.Constraints.Max.X {
			break
		}
		shown--
	}
	return shown
}

// solid makes the area of dims take the pointer events, so that clicks on a
// popup do not reach the backdrop behind it.
func solid(gtx layout.Context, tag event.Tag, dims layout.Dimensions) {
	defer clip.Rect{Max: dims.Size}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, tag)
	for {
		if _, ok := gtx.Event(pointer.Filter{Target: tag, Kinds: pointer.Press | pointer.Release | pointer.Scroll}); !ok {
			break
		}
	}
}

func (c *chatView) layoutCard(gtx layout.Context, p *profileView) layout.Dimensions {
	th := c.u.th
	// A card in the profile's colors is framed in them as they are, 2
	// wide, as on Discord, and darkened inside.
	frameTop, frameBottom, framed := p.data.themeFrame(p.guildID)
	inset, radius := 0, gtx.Dp(8)
	if framed {
		inset = gtx.Dp(2)
	}
	cgtx := gtx
	cgtx.Constraints.Max = cgtx.Constraints.Max.Sub(image.Pt(2*inset, 2*inset))
	cgtx.Constraints.Min = image.Pt(max(cgtx.Constraints.Min.X-2*inset, 0), max(cgtx.Constraints.Min.Y-2*inset, 0))
	macro := op.Record(gtx.Ops)
	inner := func() layout.Dimensions {
		defer clip.UniformRRect(image.Rectangle{Max: cgtx.Constraints.Max}, radius-inset).Push(gtx.Ops).Pop()
		return listLayout(cgtx, th, &p.scroll, 1, func(gtx layout.Context, _ int) layout.Dimensions {
			if !p.full() {
				return c.layoutPopoutContent(gtx, p, inset)
			}
			return c.layoutCardContent(gtx, p)
		})
	}()
	call := macro.Stop()
	dims := layout.Dimensions{Size: inner.Size.Add(image.Pt(2*inset, 2*inset))}
	r := image.Rectangle{Max: dims.Size}
	// The small cards' profile frame, its layers behind the card first;
	// the full profile's is round its window.
	var frame *profileFrame
	if !p.full() && p.frameShown {
		frame = c.profileFrameOf(p)
	}
	c.layoutProfileFrame(gtx, frame, dims.Size, false)
	if framed {
		st := clip.UniformRRect(r, radius).Push(gtx.Ops)
		paint.LinearGradientOp{Stop1: f32.Pt(0, 0), Color1: frameTop, Stop2: f32.Pt(0, float32(r.Max.Y)), Color2: frameBottom}.Add(gtx.Ops)
		paint.PaintOp{}.Add(gtx.Ops)
		st.Pop()
	}
	ir := image.Rectangle{Min: image.Pt(inset, inset), Max: r.Max.Sub(image.Pt(inset, inset))}
	if top, bottom, ok := p.data.themeColors(p.guildID); ok {
		st := clip.UniformRRect(ir, radius-inset).Push(gtx.Ops)
		// As Discord's: the top color down to the banner's foot, then
		// fading to the bottom one.
		from := float32(0)
		if !p.full() {
			from = float32(min(gtx.Dp(105), r.Dx()*105/300))
		}
		paint.LinearGradientOp{Stop1: f32.Pt(0, from), Color1: top, Stop2: f32.Pt(0, float32(r.Max.Y)), Color2: bottom}.Add(gtx.Ops)
		paint.PaintOp{}.Add(gtx.Ops)
		st.Pop()
	} else if !p.full() {
		// Discord's popout is on --background-surface-high.
		paint.FillShape(gtx.Ops, colorCard, clip.UniformRRect(r, radius).Op(gtx.Ops))
		hairline(gtx, r.Max, radius)
	} else {
		paint.FillShape(gtx.Ops, colorPopup, clip.UniformRRect(r, radius).Op(gtx.Ops))
	}
	solid(gtx, p, dims)
	t := op.Offset(image.Pt(inset, inset)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	t.Pop()
	// The profile effect plays over the whole card, as on Discord.
	if d := p.data; d != nil {
		id := ""
		if d.UserProfile.ProfileEffect != nil {
			id = d.UserProfile.ProfileEffect.ID
		}
		if gm := d.GuildMemberProfile; gm != nil && gm.ProfileEffect != nil && p.guildID.IsValid() {
			id = gm.ProfileEffect.ID
		}
		if id != "" {
			c.layoutProfileEffect(gtx, c.profileEffect(id), dims.Size, p.opened)
		}
	}
	c.layoutProfileFrame(gtx, frame, dims.Size, true)
	return dims
}

func (c *chatView) layoutCardContent(gtx layout.Context, p *profileView) layout.Dimensions {
	th := c.u.th
	width := gtx.Constraints.Max.X
	user := p.user
	if p.data != nil && p.data.User.ID.IsValid() {
		user = p.data.User.User
	}
	presence := c.presence(p.guildID, user.ID)

	// The banner: the picture of the profile, or its accent color.
	bannerColor := colorFor(uint64(user.ID))
	if user.Accent != 0 {
		bannerColor = rgb(uint32(user.Accent))
	}
	var bannerURL string
	if d := p.data; d != nil {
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
			bannerURL = "https://cdn.discordapp.com/guilds/" + p.guildID.String() + "/users/" + user.ID.String() + "/banners/" + gm.Banner + ext(gm.Banner)
		} else if hash != "" {
			bannerURL = "https://cdn.discordapp.com/banners/" + user.ID.String() + "/" + hash + ext(hash)
		}
	}
	bannerH := gtx.Dp(64)
	if bannerURL != "" || p.popout {
		// The small profile's banner is as tall with a color only.
		bannerH = width * 10 / 28
	}

	ringColor := colorPopup
	if top, _, ok := p.data.themeColors(p.guildID); ok {
		ringColor = top
	}
	avatarSize := unit.Dp(80)
	avatarPx := gtx.Dp(avatarSize)
	ringPx := gtx.Dp(6)
	headerH := bannerH + avatarPx/2 + ringPx

	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			size := image.Pt(width, headerH)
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
				// And a button saves it, a Linkcord feature.
				if !c.u.app.NoBannerDownload {
					s := gtx.Dp(28)
					left := gtx.Dp(8)
					switch {
					case p.popout:
						// Left of the round buttons.
						left = gtx.Dp(92)
					case !p.self:
						left = gtx.Dp(44)
					}
					t := op.Offset(image.Pt(width-s-left, gtx.Dp(8))).Push(gtx.Ops)
					bgtx := gtx
					bgtx.Constraints = layout.Exact(image.Pt(s, s))
					p.saveBanner.Layout(bgtx, func(gtx layout.Context) layout.Dimensions {
						pointer.CursorPointer.Add(gtx.Ops)
						a := uint8(0x80)
						if p.saveBanner.Hovered() {
							a = 0xc0
						}
						paint.FillShape(gtx.Ops, withAlpha(rgb(0x000000), a), clip.Ellipse(image.Rect(0, 0, s, s)).Op(gtx.Ops))
						return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return icon(gtx, iconDownload, 18, colorHeader) })
					})
					t.Pop()
				}
			}
			// The avatar sits on the edge of the banner, in a ring of the
			// card's color.
			x, y := gtx.Dp(16), bannerH-avatarPx/2-ringPx
			ring := image.Rect(x, y, x+avatarPx+2*ringPx, y+avatarPx+2*ringPx)
			paint.FillShape(gtx.Ops, ringColor, clip.Ellipse(ring).Op(gtx.Ops))
			t := op.Offset(image.Pt(x+ringPx, y+ringPx)).Push(gtx.Ops)
			c.layoutCardAvatar(gtx, p, user, avatarSize, ringColor)
			// A click on the avatar shows it big, to look at or save.
			p.avatarBtn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				defer clip.Ellipse(image.Rect(0, 0, avatarPx, avatarPx)).Push(gtx.Ops).Pop()
				pointer.CursorPointer.Add(gtx.Ops)
				return layout.Dimensions{Size: image.Pt(avatarPx, avatarPx)}
			})
			t.Pop()

			if cs := customStatus(presence); cs != "" || p.self && p.panel {
				bx := x + avatarPx + 2*ringPx + gtx.Dp(8)
				bgtx := gtx
				bgtx.Constraints = layout.Constraints{Max: image.Pt(width-bx-gtx.Dp(12), gtx.Dp(60))}
				macro := op.Record(gtx.Ops)
				if cs != "" {
					rounded(bgtx, colorMenu, 10, func(gtx layout.Context) layout.Dimensions {
						return layout.UniformInset(unit.Dp(8)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							l := label(th, 13, colorText, cs)
							l.MaxLines = 2
							l.Truncator = "…"
							return l.Layout(gtx)
						})
					})
				} else {
					// As Discord's own card without one: a bubble to set it.
					p.statusPrompt.Layout(bgtx, func(gtx layout.Context) layout.Dimensions {
						pointer.CursorPointer.Add(gtx.Ops)
						bg, col := colorMenu, colorMuted
						if p.statusPrompt.Hovered() {
							bg, col = colorHover, colorText
						}
						return rounded(gtx, bg, 10, func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Top: unit.Dp(6), Bottom: unit.Dp(6), Left: unit.Dp(8), Right: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
									layout.Rigid(func(gtx layout.Context) layout.Dimensions { return dcIconCirclePlus.Layout(gtx, 16, col) }),
									layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
									layout.Rigid(oneLine(italic(label(th, 13, col, "Today I learned…"))).Layout),
								)
							})
						})
					})
				}
				call := macro.Stop()
				t := op.Offset(image.Pt(bx, bannerH+gtx.Dp(6))).Push(gtx.Ops)
				call.Add(gtx.Ops)
				t.Pop()
			}

			if p.popout {
				// Over the small profile's banner, round buttons as Discord's:
				// friends and more.
				s := gtx.Dp(32)
				x := width - s - gtx.Dp(12)
				round := func(click *widget.Clickable, ic *svgIcon, col colorT) {
					t := op.Offset(image.Pt(x, gtx.Dp(12))).Push(gtx.Ops)
					bgtx := gtx
					bgtx.Constraints = layout.Exact(image.Pt(s, s))
					click.Layout(bgtx, func(gtx layout.Context) layout.Dimensions {
						pointer.CursorPointer.Add(gtx.Ops)
						a := uint8(0x99)
						if click.Hovered() {
							a = 0xd0
						}
						paint.FillShape(gtx.Ops, withAlpha(rgb(0x000000), a), clip.Ellipse(image.Rect(0, 0, s, s)).Op(gtx.Ops))
						return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return icon(gtx, ic, 18, col) })
					})
					t.Pop()
					x -= s + gtx.Dp(8)
				}
				round(&p.more, iconMore, colorHeader)
				if rel := c.relationship(user.ID); rel != discord.BlockedRelationship && !user.Bot {
					ic, col := iconMenuInvite, colorHeader
					switch rel {
					case discord.FriendRelationship:
						ic, col = iconFriends, colorGreen
					case discord.SentFriendRequest:
						ic, col = iconPending, colorMuted
					case discord.IncomingFriendRequest:
						ic, col = iconCheck, colorGreen
					}
					round(&p.friend, ic, col)
				}
			} else if !p.self {
				// A round close button over the banner.
				s := gtx.Dp(28)
				t := op.Offset(image.Pt(width-s-gtx.Dp(8), gtx.Dp(8))).Push(gtx.Ops)
				bgtx := gtx
				bgtx.Constraints = layout.Exact(image.Pt(s, s))
				p.closeBtn.Layout(bgtx, func(gtx layout.Context) layout.Dimensions {
					pointer.CursorPointer.Add(gtx.Ops)
					a := uint8(0x80)
					if p.closeBtn.Hovered() {
						a = 0xc0
					}
					paint.FillShape(gtx.Ops, withAlpha(rgb(0x000000), a), clip.Ellipse(image.Rect(0, 0, s, s)).Op(gtx.Ops))
					return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return icon(gtx, iconClose, 18, colorHeader)
					})
				})
				t.Pop()
			}
			return layout.Dimensions{Size: size}
		}),
	}

	inset := layout.Inset{Left: unit.Dp(16), Right: unit.Dp(16)}
	section := func(w layout.Widget) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return inset.Layout(gtx, w)
		})
	}

	// Name, username, pronouns, tag and badges.
	name := user.DisplayOrUsername()
	if p.guildID.IsValid() {
		name = c.memberName(p.guildID, user.ID, nil)
	}
	children = append(children,
		layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
		section(func(gtx layout.Context) layout.Dimensions {
			nameRow := func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims := styledName(gtx, bold(label(th, 20, colorHeader, name)), user, roleLook{})
						if p.popout && p.fullBtn.Hovered() {
							// Underlined, as a link to the full profile.
							paint.FillShape(gtx.Ops, colorHeader, clip.Rect{Min: image.Pt(0, dims.Size.Y-gtx.Dp(2)), Max: image.Pt(dims.Size.X, dims.Size.Y-gtx.Dp(1))}.Op())
						}
						return dims
					}),
					layout.Rigid(c.linkcordBadge(user.ID, 20)),
				)
			}
			if !p.popout {
				return nameRow(gtx)
			}
			// The small profile's name opens the full one.
			return p.fullBtn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				pointer.CursorPointer.Add(gtx.Ops)
				return nameRow(gtx)
			})
		}),
		layout.Rigid(layout.Spacer{Height: unit.Dp(2)}.Layout),
		section(func(gtx layout.Context) layout.Dimensions {
			var row []layout.FlexChild
			row = append(row, layout.Rigid(label(th, 14, colorText, user.Username).Layout))
			if d := p.data; d != nil {
				pronouns := d.UserProfile.Pronouns
				if gm := d.GuildMemberProfile; gm != nil && gm.Pronouns != "" {
					pronouns = gm.Pronouns
				}
				if pronouns != "" {
					row = append(row, layout.Rigid(label(th, 14, colorMuted, " · "+pronouns).Layout))
				}
				if pg := d.User.PrimaryGuild; pg != nil && pg.Enabled && pg.Tag != "" {
					row = append(row, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Left: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return c.guildTag(gtx, pg.GuildID, pg.Badge, pg.Tag)
						})
					}))
				}
			}
			// The badges that fit after it, as Discord's at most six, and
			// "+N" for the rest.
			macro := op.Record(gtx.Ops)
			lgtx := gtx
			lgtx.Constraints.Min.X = 0
			lead := layout.Flex{Alignment: layout.Middle}.Layout(lgtx, row...)
			leadCall := macro.Stop()
			var badges []profileBadge
			if d := p.data; d != nil {
				badges = d.Badges
			}
			shown := c.badgesShown(gtx, lead.Size.X, len(badges))
			row = []layout.FlexChild{layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				leadCall.Add(gtx.Ops)
				return lead
			})}
			if p.moreBadges.Clicked(gtx) {
				p.allBadges = !p.allBadges
			}
			if len(badges) > 0 {
				// As Discord's, the badges on a darker pill of their own,
				// with "+N" at its end.
				row = append(row, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return rounded(gtx, withAlpha(rgb(0x000000), 0x40), 8, func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Top: unit.Dp(3), Bottom: unit.Dp(3), Left: unit.Dp(4), Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								var cells []layout.FlexChild
								for j, b := range badges[:shown] {
									cells = append(cells, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										left := unit.Dp(4)
										if j == 0 {
											left = 0
										}
										return layout.Inset{Left: left}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
											return c.layoutBadge(gtx, p, b)
										})
									}))
								}
								if rest := len(badges) - shown; rest > 0 {
									cells = append(cells, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										left := unit.Dp(4)
										if shown == 0 {
											left = 0
										}
										return layout.Inset{Left: left}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
											return p.moreBadges.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
												pointer.CursorPointer.Add(gtx.Ops)
												col := colorText
												if p.moreBadges.Hovered() || p.allBadges {
													col = colorHeader
												}
												return label(th, 14, col, fmt.Sprintf("+%d", rest)).Layout(gtx)
											})
										})
									}))
								}
								return layout.Flex{Alignment: layout.Middle}.Layout(gtx, cells...)
							})
						})
					})
				}))
			}
			dims := layout.Flex{Alignment: layout.Middle}.Layout(gtx, row...)
			if !p.allBadges || shown >= len(badges) {
				return dims
			}
			// The rest, in rows under them.
			rest := badges[shown:]
			per := max((gtx.Constraints.Max.X+gtx.Dp(4))/gtx.Dp(22), 1)
			var rows []layout.FlexChild
			rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return dims }))
			for i := 0; i < len(rest); i += per {
				line := rest[i:min(i+per, len(rest))]
				rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Top: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						var cells []layout.FlexChild
						for j, b := range line {
							cells = append(cells, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								left := unit.Dp(4)
								if j == 0 {
									left = 0
								}
								return layout.Inset{Left: left}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return c.layoutBadge(gtx, p, b)
								})
							}))
						}
						return layout.Flex{}.Layout(gtx, cells...)
					})
				}))
			}
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
		}),
	)
	// The badge clicked, with what it means.
	if d := p.data; d != nil && p.openBadge != "" {
		children = append(children, section(func(gtx layout.Context) layout.Dimensions {
			return c.layoutOpenBadge(gtx, p, d.Badges)
		}))
	}

	// Friends and servers in common, which open their lists.
	if d := p.data; d != nil && !p.self && !p.full() {
		if mutual := c.layoutMutuals(p, d); mutual != nil {
			children = append(children, layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout), section(mutual))
		}
	}

	// About me.
	if d := p.data; d != nil {
		bio := d.UserProfile.Bio
		if gm := d.GuildMemberProfile; gm != nil && gm.Bio != "" {
			bio = gm.Bio
		}
		if bio != "" {
			children = append(children,
				layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
				section(func(gtx layout.Context) layout.Dimensions {
					return c.layoutPopoutBio(gtx, p, strings.TrimSpace(bio))
				}),
			)
		}
	} else if p.loading {
		children = append(children,
			layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
			section(label(th, 13, colorMuted, "Loading profile…").Layout),
		)
	}

	// The user's own card has their actions in place of the rest, as
	// Discord's.
	if p.panel {
		children = append(children,
			layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
			section(func(gtx layout.Context) layout.Dimensions { return c.layoutSelfActions(gtx, p) }),
		)
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	}
	// The accounts linked, and the games of the profile's widgets, in the
	// full profile only, as on Discord.
	if d := p.data; d != nil && !p.popout {
		// In the full profile they come after Member Since and the
		// roles, as Discord's.
		if len(d.ConnectedAccounts) > 0 && !p.full() {
			children = append(children,
				layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
				section(func(gtx layout.Context) layout.Dimensions { return c.layoutConnections(gtx, p, d.ConnectedAccounts) }),
			)
		}
		// In the Edit Profile window they are the Board tab's.
		for _, w := range gameWidgets(d.Widgets) {
			if p.editing {
				break
			}
			children = append(children,
				layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
				section(func(gtx layout.Context) layout.Dimensions { return c.layoutProfileGames(gtx, w) }),
			)
		}
	}

	// Activities other than the custom status; in the full profile they are
	// the Activity tab's, beside the card.
	if presence != nil && !p.full() {
		for _, a := range latestActivities(presence.Activities) {
			if a.Type == discord.CustomActivity {
				continue
			}
			children = append(children,
				layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
				section(func(gtx layout.Context) layout.Dimensions { return c.layoutActivity(gtx, a, user.ID) }),
			)
		}
	}

	// The voice channel they are in, as Discord shows it.
	if card := c.layoutVoiceCard(p, user.ID); card != nil && !p.full() {
		children = append(children,
			layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
			section(card),
		)
	}

	// Since when, in the full profile.
	children = append(children,
		layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
		section(func(gtx layout.Context) layout.Dimensions {
			if p.popout {
				return layout.Dimensions{}
			}
			rows := []layout.FlexChild{
				layout.Rigid(bold(label(th, 12, colorText, "Member Since")).Layout),
				layout.Rigid(label(th, 13, colorText, formatDate(user.CreatedAt())).Layout),
			}
			if d := p.data; d != nil && d.GuildMember != nil && d.GuildMember.JoinedAt.IsValid() {
				gname := "the server"
				if g, err := c.st.Cabinet.Guild(p.guildID); err == nil {
					gname = g.Name
				}
				rows = append(rows,
					layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
					layout.Rigid(bold(label(th, 12, colorText, "Joined "+gname+" on")).Layout),
					layout.Rigid(label(th, 13, colorText, formatDate(d.GuildMember.JoinedAt.Time())).Layout),
				)
			}
			// A timeout, which Discord shows only to moderators.
			if until := c.timeoutUntil(p.guildID, user.ID); !until.IsZero() {
				rows = append(rows,
					layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
					layout.Rigid(bold(label(th, 12, colorRed, "Timed out")).Layout),
					layout.Rigid(label(th, 13, colorText, fmt.Sprintf(tr("Until %s (%s left)"), tr(formatTime(until)), formatLeft(until))).Layout),
				)
			}
			// What time it is for them, where the user said they live.
			if user.ID != c.me.ID && !user.Bot {
				rows = append(rows,
					layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return c.layoutLocalTime(gtx, user.ID) }),
				)
			}
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
		}),
	)

	// Roles in the server.
	if p.guildID.IsValid() {
		if m, err := c.st.Cabinet.Member(p.guildID, user.ID); err == nil && len(m.RoleIDs) > 0 {
			// The small profile shows the chips alone.
			if !p.popout {
				children = append(children,
					layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
					section(bold(label(th, 12, colorText, "Roles")).Layout),
				)
			}
			children = append(children,
				layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
				section(func(gtx layout.Context) layout.Dimensions { return c.layoutRoles(gtx, p.guildID, m.RoleIDs) }),
			)
		}
	}

	if d := p.data; d != nil && p.full() && len(d.ConnectedAccounts) > 0 {
		children = append(children,
			layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
			section(func(gtx layout.Context) layout.Dimensions { return c.layoutConnections(gtx, p, d.ConnectedAccounts) }),
		)
	}

	// Actions.
	children = append(children, layout.Rigid(layout.Spacer{Height: unit.Dp(14)}.Layout))
	if p.popout {
		// The small profile ends with a box to message them, as Discord's,
		// which opens the conversation.
		children = append(children, section(func(gtx layout.Context) layout.Dimensions {
			return p.message.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				pointer.CursorPointer.Add(gtx.Ops)
				bg := withAlpha(rgb(0x000000), 0x40)
				if p.message.Hovered() {
					bg = withAlpha(rgb(0x000000), 0x60)
				}
				return roundedOutlined(gtx, bg, 8, func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					return layout.Inset{Left: unit.Dp(12), Right: unit.Dp(12), Top: unit.Dp(12), Bottom: unit.Dp(12)}.Layout(gtx,
						oneLine(label(th, 14, colorMuted, tr("Message @")+user.Username)).Layout)
				})
			})
		}))
	} else if !p.self {
		rel := c.relationship(user.ID)
		children = append(children, section(func(gtx layout.Context) layout.Dimensions {
			main := func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				if rel == discord.BlockedRelationship {
					return button(gtx, th, &p.unblock, colorRed, "Unblock")
				}
				return button(gtx, th, &p.message, colorAccent, "Send message")
			}
			children := []layout.FlexChild{layout.Flexed(1, main)}
			if rel != discord.BlockedRelationship && !user.Bot {
				// Friends, as Discord's button: add, accept, pending or
				// friends.
				ic, col := iconMenuInvite, colorHeader
				switch rel {
				case discord.FriendRelationship:
					ic, col = iconFriends, colorGreen
				case discord.SentFriendRequest:
					ic, col = iconPending, colorMuted
				case discord.IncomingFriendRequest:
					ic, col = iconCheck, colorGreen
				}
				children = append(children, layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout), layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return iconBox(gtx, &p.friend, ic, col)
				}))
			}
			children = append(children, layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout), layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return iconBox(gtx, &p.more, iconMore, colorHeader)
			}))
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx, children...)
		}))
	}
	children = append(children, layout.Rigid(layout.Spacer{Height: unit.Dp(16)}.Layout))

	gtx.Constraints.Min.X = width
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

// userVoiceChannel is the voice channel the user is in, in the server
// given, or else in any server known.
func (c *chatView) userVoiceChannel(guildID discord.GuildID, id discord.UserID) (discord.Channel, bool) {
	guilds := append([]discord.GuildID{guildID}, c.guildOrder...)
	for _, g := range guilds {
		if !g.IsValid() {
			continue
		}
		if vs, err := c.st.Cabinet.VoiceState(g, id); err == nil && vs.ChannelID.IsValid() {
			if ch, err := c.st.Cabinet.Channel(vs.ChannelID); err == nil {
				return *ch, true
			}
		}
	}
	return discord.Channel{}, false
}

// layoutVoiceCard is the card of the voice channel someone is in, with who
// is there and a button to join, or nil when they are in none known.
func (c *chatView) layoutVoiceCard(p *profileView, id discord.UserID) layout.Widget {
	ch, ok := c.profileVoiceChannel(p, id)
	if !ok {
		return nil
	}
	th := c.u.th
	gname := ""
	if g, err := c.st.Cabinet.Guild(ch.GuildID); err == nil {
		gname = g.Name
	}
	states, _ := c.st.Cabinet.VoiceStates(ch.GuildID)
	var there []discord.VoiceState
	for _, vs := range states {
		if vs.ChannelID == ch.ID {
			there = append(there, vs)
		}
	}
	// The same ones every frame, whoever the profile is of first: the voice
	// states come in no order, and the pictures changed each frame.
	slices.SortFunc(there, func(a, b discord.VoiceState) int {
		if (a.UserID == id) != (b.UserID == id) {
			if a.UserID == id {
				return -1
			}
			return 1
		}
		return cmp.Compare(a.UserID, b.UserID)
	})
	status := c.voiceStatuses[ch.ID]
	joined := c.u.voiceChannel() == ch.ID
	// Their stream, if they share their screen, as Discord shows it.
	var stream *discord.VoiceState
	game := ""
	if vs, err := c.st.Cabinet.VoiceState(ch.GuildID, id); err == nil && vs.SelfStream {
		stream = vs
		if pr := c.presence(ch.GuildID, id); pr != nil {
			for _, a := range pr.Activities {
				if a.Type == discord.GameActivity {
					game = a.Name
				}
			}
		}
	}
	return func(gtx layout.Context) layout.Dimensions {
		bg := colorMenu
		if themed, light := p.profileThemed(); light {
			bg = c.cardLook(p).overlay
		} else if themed {
			bg = withAlpha(rgb(0x000000), 0x66)
		}
		pad := unit.Dp(12)
		if !p.full() {
			// The small cards' are Discord's overlays.
			bg, pad = c.cardLook(p).overlay, 8
		}
		return rounded(gtx, bg, 8, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return layout.UniformInset(pad).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				title := "In voice channel"
				if stream != nil {
					title = "Streaming"
					if game != "" {
						title += " " + game
					}
				}
				rows := []layout.FlexChild{
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(bold(label(th, 12, colorText, title)).Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								if stream == nil {
									return layout.Dimensions{}
								}
								return layout.Inset{Left: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return liveBadge(gtx, th) })
							}),
						)
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
				}
				if stream != nil {
					key := c.streamKeyOf(*stream)
					rows = append(rows,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return c.layoutPreviewPicture(gtx, key, gtx.Constraints.Max.X)
						}),
						layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
					)
				}
				rows = append(rows,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							// Who is there, overlapping, in a box as Discord's.
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								size := gtx.Dp(60)
								paint.FillShape(gtx.Ops, colorServers, clip.UniformRRect(image.Rectangle{Max: image.Pt(size, size)}, gtx.Dp(8)).Op(gtx.Ops))
								n := min(len(there), 2)
								for i := 0; i < n; i++ {
									vs := there[i]
									s := 26
									t := offset(gtx, gtx.Dp(6)+i*gtx.Dp(22), gtx.Dp(6)+i*gtx.Dp(22))
									c.u.picture(gtx, c.voiceAvatarURL(ch.GuildID, vs), unit.Dp(s), colorFor(uint64(vs.UserID)), c.memberName(ch.GuildID, vs.UserID, vs.Member), -1)
									t.Pop()
								}
								return layout.Dimensions{Size: image.Pt(size, size)}
							}),
							layout.Rigid(layout.Spacer{Width: unit.Dp(10)}.Layout),
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								lines := []layout.FlexChild{
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
											layout.Rigid(func(gtx layout.Context) layout.Dimensions { return icon(gtx, iconVoice, 14, colorHeader) }),
											layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
											layout.Flexed(1, oneLine(bold(label(th, 14, colorHeader, ch.Name))).Layout),
										)
									}),
								}
								if gname != "" {
									lines = append(lines, layout.Rigid(oneLine(label(th, 12, colorText, "in "+gname)).Layout))
								}
								if status != "" {
									lines = append(lines, layout.Rigid(oneLine(label(th, 12, colorMuted, status)).Layout))
								}
								return layout.Flex{Axis: layout.Vertical}.Layout(gtx, lines...)
							}),
						)
					}),
				)
				switch {
				case joined && stream != nil && !c.watching(id):
					rows = append(rows,
						layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							gtx.Constraints.Min.X = gtx.Constraints.Max.X
							return button(gtx, th, &p.watchStream, colorGreenButton, "Watch Stream")
						}),
					)
				case !joined:
					rows = append(rows,
						layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							gtx.Constraints.Min.X = gtx.Constraints.Max.X
							return button(gtx, th, &p.joinVoice, colorSecondaryButton, "Join Voice Chat")
						}),
					)
				}
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
			})
		})
	}
}

var (
	iconFriends = dcIconUserCheck
	iconPending = dcIconUserClock
)

// bannerBig is a banner's URL at its biggest: its URL already says a size,
// which a second would not replace.
func bannerBig(url string) string {
	base, _, _ := strings.Cut(url, "?")
	return base + "?size=2048"
}

// iconBox is a square button with an icon, as the buttons beside Send
// message.
func iconBox(gtx layout.Context, click *widget.Clickable, ic *svgIcon, col colorT) layout.Dimensions {
	return click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		pointer.CursorPointer.Add(gtx.Ops)
		bg := colorSelected
		if click.Hovered() {
			bg = colorHover
		}
		size := image.Pt(gtx.Dp(38), gtx.Dp(36))
		paint.FillShape(gtx.Ops, bg, clip.UniformRRect(image.Rectangle{Max: size}, gtx.Dp(6)).Op(gtx.Ops))
		gtx.Constraints = layout.Exact(size)
		return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return icon(gtx, ic, 20, col) })
	})
}

// layoutMutuals is the line of friends and servers in common, and the list
// of either when clicked, or nil when there are none.
func (c *chatView) layoutMutuals(p *profileView, d *profileData) layout.Widget {
	th := c.u.th
	friends := max(d.MutualFriendsCount, len(d.MutualFriends))
	guilds := len(d.MutualGuilds)
	if friends == 0 && guilds == 0 {
		return nil
	}
	if p.mutualClicks == nil {
		p.mutualClicks = map[discord.Snowflake]*widget.Clickable{}
	}
	link := func(click *widget.Clickable, txt string, lead layout.Widget) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				pointer.CursorPointer.Add(gtx.Ops)
				col := colorMuted
				if click.Hovered() {
					col = colorHeader
				}
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx, layout.Rigid(lead), layout.Rigid(label(th, 13, col, txt).Layout))
			})
		})
	}
	row := func(key discord.Snowflake, pic layout.Widget, name string) layout.FlexChild {
		click := p.mutualClicks[key]
		if click == nil {
			click = new(widget.Clickable)
			p.mutualClicks[key] = click
		}
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return rowItem(gtx, click, func(gtx layout.Context, hovered bool) layout.Dimensions {
				return layout.UniformInset(unit.Dp(4)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(pic),
						layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
						layout.Flexed(1, oneLine(label(th, 14, colorText, name)).Layout),
					)
				})
			}, false)
		})
	}
	return func(gtx layout.Context) layout.Dimensions {
		var line []layout.FlexChild
		if friends > 0 {
			// The first friends' avatars, overlapping, as in Discord.
			faces := func(gtx layout.Context) layout.Dimensions {
				n := min(len(d.MutualFriends), 3)
				if n == 0 {
					return layout.Dimensions{}
				}
				s, step := gtx.Dp(18), gtx.Dp(12)
				for i := n - 1; i >= 0; i-- {
					u := d.MutualFriends[i]
					t := op.Offset(image.Pt(i*step, 0)).Push(gtx.Ops)
					c.u.picture(gtx, cdnSize(u.AvatarURLWithType(discord.PNGImage)), 18, colorFor(uint64(u.ID)), u.DisplayOrUsername(), -1)
					t.Pop()
				}
				return layout.Dimensions{Size: image.Pt((n-1)*step+s+gtx.Dp(6), s)}
			}
			line = append(line, link(&p.mutualFriendsBtn, fmt.Sprintf("%d Mutual Friend%s", friends, plural(friends)), faces))
		}
		if friends > 0 && guilds > 0 {
			line = append(line, layout.Rigid(label(th, 13, colorMuted, " • ").Layout))
		}
		if guilds > 0 {
			line = append(line, link(&p.mutualGuildsBtn, fmt.Sprintf("%d Mutual Server%s", guilds, plural(guilds)), func(gtx layout.Context) layout.Dimensions {
				return layout.Dimensions{}
			}))
		}
		rows := []layout.FlexChild{layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx, line...)
		})}
		if p.showFriends {
			rows = append(rows, layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout))
			for _, u := range d.MutualFriends {
				u := u
				rows = append(rows, row(discord.Snowflake(u.ID), func(gtx layout.Context) layout.Dimensions {
					return c.u.picture(gtx, cdnSize(u.AvatarURLWithType(discord.PNGImage)), 28, colorFor(uint64(u.ID)), u.DisplayOrUsername(), -1)
				}, u.DisplayOrUsername()))
			}
		}
		if p.showGuilds {
			rows = append(rows, layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout))
			for _, mg := range d.MutualGuilds {
				g, err := c.st.Cabinet.Guild(mg.ID)
				if err != nil {
					continue
				}
				name, icon := g.Name, cdnSize(g.IconURLWithType(discord.PNGImage))
				rows = append(rows, row(discord.Snowflake(mg.ID), func(gtx layout.Context) layout.Dimensions {
					return c.u.picture(gtx, icon, 28, colorSidebar, name, gtx.Dp(8))
				}, name))
			}
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
	}
}

// guildTag is the tag of a server that the user wears next to their name,
// which opens the server's card when clicked, as on Discord.
func (c *chatView) guildTag(gtx layout.Context, guildID discord.GuildID, badge, tag string) layout.Dimensions {
	if c.tagClicks == nil {
		c.tagClicks = make(map[discord.GuildID]*widget.Clickable)
	}
	cl := clickOf(c.tagClicks, guildID)
	if cl.Clicked(gtx) {
		c.u.post(func() { c.openTagCard(guildID, badge, tag) })
	}
	return cl.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		pointer.CursorPointer.Add(gtx.Ops)
		return c.guildTagChip(gtx, guildID, badge, tag)
	})
}

// guildTagChip is the look of a server tag.
func (c *chatView) guildTagChip(gtx layout.Context, guildID discord.GuildID, badge, tag string) layout.Dimensions {
	th := c.u.th
	// As Discord's chiplet: 16 high, 4 to each side, the badge 14 and 2
	// before the tag, on --background-mod-strong: the gray of its overlays
	// at 20%, see-through, lighter than what it is over.
	return rounded(gtx, withAlpha(rgb(0x9a9aa1), 0x33), 4, func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Left: unit.Dp(4), Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return centerIn(gtx, 16, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if badge == "" {
							return layout.Dimensions{}
						}
						url := "https://cdn.discordapp.com/guild-tag-badges/" + guildID.String() + "/" + badge + ".png"
						return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return c.u.picture(gtx, url, 14, colorT{}, "", 0)
						})
					}),
					// Discord's body-xs/semibold in text-default.
					layout.Rigid(bold(label(th, 12, colorText, tag)).Layout),
				)
			})
		})
	})
}

// layoutActivity is the card of a game, music or stream.
func (c *chatView) layoutActivity(gtx layout.Context, a discord.Activity, userID discord.UserID) layout.Dimensions {
	th := c.u.th
	var start, end time.Time
	if a.Timestamps != nil && a.Timestamps.Start > 0 {
		start = a.Timestamps.Start.Time()
		if a.Timestamps.End > a.Timestamps.Start {
			end = a.Timestamps.End.Time()
		}
		// Redraw every second for the time counter.
		gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(time.Second)})
	}
	var img string
	if a.Assets != nil {
		img = activityImageURL(a, a.Assets.LargeImage)
	}
	if img == "" && a.Type == discord.GameActivity {
		// A game without a picture of its own, as one Discord detects,
		// shows its application's icon.
		img = c.appIconURL(a.AppID)
	}
	// On a profile's colors the box lets them through.
	bg := colorMenu
	if p := c.profile; p != nil {
		if themed, light := p.profileThemed(); light {
			bg = c.cardLook(p).overlay
		} else if themed {
			bg = withAlpha(rgb(0x000000), 0x66)
		}
	}
	return rounded(gtx, bg, 8, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return layout.UniformInset(unit.Dp(12)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(oneLine(bold(label(th, 12, colorText, activityVerb(a)))).Layout),
				layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if img == "" {
								return layout.Dimensions{}
							}
							return layout.Inset{Right: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return c.u.picture(gtx, img, 60, colorSelected, a.Name, gtx.Dp(6))
							})
						}),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							var lines []layout.FlexChild
							title := a.Details
							if title == "" {
								title = a.Name
							}
							lines = append(lines, layout.Rigid(oneLine(bold(label(th, 14, colorHeader, title))).Layout))
							if a.State != "" {
								lines = append(lines, layout.Rigid(oneLine(label(th, 13, colorText, a.State)).Layout))
							}
							if a.Assets != nil && a.Assets.LargeText != "" && a.Assets.LargeText != a.State {
								lines = append(lines, layout.Rigid(oneLine(label(th, 13, colorText, a.Assets.LargeText)).Layout))
							}
							switch {
							case !end.IsZero():
								lines = append(lines, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return layout.Inset{Top: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return trackProgress(gtx, th, start, end, gtx.Now)
									})
								}))
							case !start.IsZero():
								lines = append(lines, layout.Rigid(label(th, 12, colorGreen, "⏱ "+elapsed(start)).Layout))
							}
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx, lines...)
						}),
					)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return c.layoutActivityButtons(gtx, a, userID)
				}),
			)
		})
	})
}

// trackProgress is how far a song with an end is, as Discord shows it: the
// time played, a bar, and how long it is.
func trackProgress(gtx layout.Context, th *material.Theme, start, end, now time.Time) layout.Dimensions {
	total := end.Sub(start)
	played := min(max(now.Sub(start), 0), total)
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(label(th, 12, colorText, trackTime(played)).Layout),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				w, h := gtx.Constraints.Max.X, max(gtx.Dp(4), 2)
				bar := image.Rect(0, 0, w, h)
				paint.FillShape(gtx.Ops, withAlpha(colorHeader, 0x40), clip.UniformRRect(bar, h/2).Op(gtx.Ops))
				done := image.Rect(0, 0, int(float64(w)*float64(played)/float64(total)), h)
				paint.FillShape(gtx.Ops, colorHeader, clip.UniformRRect(done, h/2).Op(gtx.Ops))
				return layout.Dimensions{Size: image.Pt(w, h)}
			})
		}),
		layout.Rigid(label(th, 12, colorText, trackTime(total)).Layout),
	)
}

// trackTime is a length of a song as 03:41, or 1:03:41 past an hour.
func trackTime(d time.Duration) string {
	s := int(d / time.Second)
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%02d:%02d", s/60, s%60)
}

// layoutRoles shows the roles of a member as chips with their color.
func (c *chatView) layoutRoles(gtx layout.Context, guildID discord.GuildID, ids []discord.RoleID) layout.Dimensions {
	th := c.u.th
	var children []layout.FlexChild
	// The highest role first, as on Discord: by position, then the older
	// role first among equals.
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
	for _, role := range roles {
		col := colorOffline
		if role.Color != 0 {
			col = rgb(uint32(role.Color))
		}
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Right: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return rounded(gtx, colorMenu, 4, func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(8), Top: unit.Dp(3), Bottom: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions { return dot(gtx, col, 10) }),
							layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
							layout.Rigid(c.roleChipName(th, role)),
						)
					})
				})
			})
		}))
	}
	return wrapLayout(gtx, children)
}

// wrapLayout lays out children in rows, wrapping to the next row when one is
// full.
func wrapLayout(gtx layout.Context, children []layout.FlexChild) layout.Dimensions {
	maxW := gtx.Constraints.Max.X
	cgtx := gtx
	cgtx.Constraints.Min = image.Point{}
	x, y, rowH, width := 0, 0, 0, 0
	for _, child := range children {
		macro := op.Record(gtx.Ops)
		dims := layoutFlexChild(cgtx, child)
		call := macro.Stop()
		if x > 0 && x+dims.Size.X > maxW {
			x, y, rowH = 0, y+rowH, 0
		}
		t := op.Offset(image.Pt(x, y)).Push(gtx.Ops)
		call.Add(gtx.Ops)
		t.Pop()
		x += dims.Size.X
		rowH = max(rowH, dims.Size.Y)
		width = max(width, x)
	}
	return layout.Dimensions{Size: image.Pt(width, y+rowH)}
}

// layoutFlexChild lays out a rigid flex child on its own.
func layoutFlexChild(gtx layout.Context, child layout.FlexChild) layout.Dimensions {
	return layout.Flex{}.Layout(gtx, child)
}

// layoutSelfMenu is the menu of the user's own card: status, ID and logout.
func (c *chatView) layoutSelfMenu(gtx layout.Context, p *profileView) layout.Dimensions {
	th := c.u.th
	status := c.status(discord.NullGuildID, c.me.ID)
	item := func(click *widget.Clickable, lead func(gtx layout.Context) layout.Dimensions, txt string, col colorT, chevron bool) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return rowItem(gtx, click, func(gtx layout.Context, hovered bool) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(lead),
					layout.Rigid(layout.Spacer{Width: unit.Dp(10)}.Layout),
					layout.Flexed(1, label(th, 14, col, txt).Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if !chevron {
							return layout.Dimensions{}
						}
						return icon(gtx, iconChevron, 18, colorMuted)
					}),
				)
			}, click == &p.statusBtn && p.statusMenu)
		})
	}
	performanceText := "Performance Mode: Off"
	if c.u.images.lowPower {
		performanceText = "Performance Mode: On"
	}
	if p.performanceError != "" {
		performanceText = p.performanceError
	}
	copyTxt := "Copy user ID"
	if p.copied {
		copyTxt = "ID copied!"
	}
	return rounded(gtx, colorMenu, 8, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return layout.UniformInset(unit.Dp(6)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				item(&p.statusBtn, func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(4), Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return dot(gtx, statusColor(status), 10)
					})
				}, statusName(status), colorText, true),
				item(&p.performanceBtn, func(gtx layout.Context) layout.Dimensions {
					col := colorMuted
					if c.u.images.lowPower {
						col = colorText
					}
					return dot(gtx, col, 10)
				}, performanceText, colorText, false),
				layout.Rigid(label(th, 11, colorMuted, "On keeps animations still.").Layout),
				item(&p.copyID, func(gtx layout.Context) layout.Dimensions { return icon(gtx, iconCopy, 18, colorMuted) }, copyTxt, colorText, false),
				item(&p.quit, func(gtx layout.Context) layout.Dimensions { return icon(gtx, iconQuit, 18, colorMuted) }, "Quit "+appName, colorText, false),
				item(&p.logout, func(gtx layout.Context) layout.Dimensions { return icon(gtx, iconLogout, 18, colorRed) }, "Log out", colorRed, false),
			)
		})
	})
}

// layoutStatusMenu is the menu to pick a status, beside the user's card.
func (c *chatView) layoutStatusMenu(gtx layout.Context, p *profileView) layout.Dimensions {
	th := c.u.th
	macro := op.Record(gtx.Ops)
	dims := rounded(gtx, colorMenu, 8, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return layout.UniformInset(unit.Dp(6)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			var items []layout.FlexChild
			for i, choice := range statusChoices {
				items = append(items, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return rowItem(gtx, &p.statusOpts[i], func(gtx layout.Context, hovered bool) layout.Dimensions {
						return layout.Flex{Alignment: layout.Start}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return layout.Inset{Top: unit.Dp(4), Left: unit.Dp(2), Right: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									bg := colorMenu
									if p.statusOpts[i].Hovered() {
										bg = colorHover
									}
									return statusIcon(gtx, choice.status, gtx.Dp(12), bg)
								})
							}),
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								rows := []layout.FlexChild{layout.Rigid(label(th, 14, colorHeader, statusName(choice.status)).Layout)}
								if choice.desc != "" {
									rows = append(rows, layout.Rigid(label(th, 12, colorMuted, choice.desc).Layout))
								}
								return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
							}),
						)
					}, false)
				}))
			}
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, items...)
		})
	})
	call := macro.Stop()
	solid(gtx, &p.statusMenu, dims)
	call.Add(gtx.Ops)
	return dims
}

// formatDate is a date as Discord shows it in profiles, such as "12 Oct 2026".
func formatDate(t time.Time) string {
	months := [...]string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"}
	t = t.Local()
	return strconv.Itoa(t.Day()) + " " + months[t.Month()-1] + " " + strconv.Itoa(t.Year())
}

// openAvatar shows the avatar of user, as it shows in guildID, big in the
// viewer, from which it can be saved; an animated one moves.
func (c *chatView) openAvatar(user discord.User, guildID discord.GuildID) {
	hash, url := user.Avatar, user.AvatarURLWithType(discord.PNGImage)
	if guildID.IsValid() {
		if m, err := c.st.Cabinet.Member(guildID, user.ID); err == nil && m.Avatar != "" {
			hash, url = m.Avatar, m.AvatarURLWithType(discord.PNGImage, guildID)
		}
	}
	if hash == "" {
		// The default avatar is small, and no bigger exists.
		c.openViewer("", url, 256, 256, url, "", 0)
		return
	}
	if strings.HasPrefix(hash, "a_") {
		url = strings.TrimSuffix(url, ".png") + ".gif"
	}
	thumb := c.authorAvatarURL(guildID, user)
	c.openViewer("", url+"?size=1024", 1024, 1024, url+"?size=1024", thumb, 128)
}

// layoutSelfActions are the actions of the user's own card, as Discord's
// menus: Edit Profile, the status, Badges and Clips on one card, Switch
// Accounts and the ID on another, 12 apart. Each card is padded by 8, its
// rows 32 high with a line between them, 8 above and below it and 4 in
// from the sides; a row's icon and label are 16 and 14 medium, 8 apart,
// and a chevron ends the rows that open more.
func (c *chatView) layoutSelfActions(gtx layout.Context, p *profileView) layout.Dimensions {
	th := c.u.th
	look := c.cardLook(p)
	status := c.status(discord.NullGuildID, c.me.ID)
	type row struct {
		click   *widget.Clickable
		lead    layout.Widget
		txt     string
		sub     string
		chevron bool
		after   layout.Widget
	}
	item := func(r row) layout.Widget {
		return func(gtx layout.Context) layout.Dimensions {
			return r.click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				pointer.CursorPointer.Add(gtx.Ops)
				hovered := r.click.Hovered() || r.click == &p.statusBtn && p.statusMenu
				col := colorText
				if hovered {
					col = colorHeader
				}
				return layout.Background{}.Layout(gtx,
					func(gtx layout.Context) layout.Dimensions {
						size := image.Pt(gtx.Constraints.Max.X, gtx.Constraints.Min.Y)
						if hovered {
							paint.FillShape(gtx.Ops, look.overlayHover, clip.UniformRRect(image.Rectangle{Max: size}, gtx.Dp(8)).Op(gtx.Ops))
						}
						return layout.Dimensions{Size: size}
					},
					func(gtx layout.Context) layout.Dimensions {
						gtx.Constraints.Min.X = gtx.Constraints.Max.X
						return layout.Inset{Top: unit.Dp(8), Bottom: unit.Dp(8), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									gtx.Constraints = layout.Exact(image.Pt(gtx.Dp(16), gtx.Dp(16)))
									return layout.Center.Layout(gtx, r.lead)
								}),
								layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									lines := []layout.FlexChild{layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
											layout.Rigid(func(gtx layout.Context) layout.Dimensions {
												return centerIn(gtx, 16, oneLine(medium(label(th, 14, col, r.txt))).Layout)
											}),
											layout.Rigid(func(gtx layout.Context) layout.Dimensions {
												if r.after == nil {
													return layout.Dimensions{}
												}
												return layout.Inset{Left: unit.Dp(4)}.Layout(gtx, r.after)
											}),
										)
									})}
									if r.sub != "" {
										lines = append(lines, layout.Rigid(oneLine(medium(label(th, 12, colorMuted, r.sub))).Layout))
									}
									return layout.Flex{Axis: layout.Vertical}.Layout(gtx, lines...)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									if !r.chevron {
										return layout.Dimensions{}
									}
									return icon(gtx, iconChevron, 16, col)
								}),
							)
						})
					},
				)
			})
		}
	}
	group := func(rows ...row) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return rounded(gtx, look.overlay, 8, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return layout.UniformInset(unit.Dp(8)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					var children []layout.FlexChild
					for i, r := range rows {
						if i > 0 {
							children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return layout.Inset{Top: unit.Dp(8), Bottom: unit.Dp(8), Left: unit.Dp(4), Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									size := image.Pt(gtx.Constraints.Max.X, max(gtx.Dp(1), 1))
									paint.FillShape(gtx.Ops, look.rule, clip.Rect{Max: size}.Op())
									return layout.Dimensions{Size: size}
								})
							}))
						}
						children = append(children, layout.Rigid(item(r)))
					}
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
				})
			})
		})
	}
	copyTxt := "Copy User ID"
	if p.copied {
		copyTxt = "ID copied!"
	}
	svg := func(ic *svgIcon) layout.Widget {
		return func(gtx layout.Context) layout.Dimensions { return ic.Layout(gtx, 16, colorText) }
	}
	// Do Not Disturb has Discord's bell with a slash after it; Invisible
	// Linkcord's yellow mark, for the user not to forget it.
	var after layout.Widget
	switch status {
	case discord.DoNotDisturbStatus:
		after = func(gtx layout.Context) layout.Dimensions { return dcIconBellSlash.Layout(gtx, 12, colorMuted) }
	case discord.InvisibleStatus:
		after = func(gtx layout.Context) layout.Dimensions {
			s := gtx.Dp(14)
			paint.FillShape(gtx.Ops, colorYellow, clip.Ellipse(image.Rect(0, 0, s, s)).Op(gtx.Ops))
			gtx.Constraints = layout.Exact(image.Pt(s, s))
			return layout.Center.Layout(gtx, bold(label(th, 10, rgb(0x000000), "!")).Layout)
		}
	}
	// The status' row says the custom status under it, as Discord's.
	sub := customStatus(c.presence(discord.NullGuildID, c.me.ID))
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		group(
			row{click: &p.editBtn, lead: svg(dcIconPencil), txt: "Edit Profile"},
			row{click: &p.statusBtn, lead: func(gtx layout.Context) layout.Dimensions {
				return statusIcon(gtx, status, gtx.Dp(12), look.overlay)
			}, txt: statusName(status), sub: sub, chevron: true, after: after},
			row{click: &p.badgesBtn, lead: svg(dcIconRibbon), txt: "Badges"},
			row{click: &p.clipsBtn, lead: svg(dcIconClips), txt: "Clips", chevron: true},
		),
		layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
		group(
			row{click: &p.switchBtn, lead: svg(dcIconUserCircle), txt: "Switch Accounts", chevron: true},
			row{click: &p.copyID, lead: svg(dcIconID), txt: copyTxt},
		),
	)
}

// full reports whether p is the full profile, in the middle of the window.
func (p *profileView) full() bool { return !p.popout && !p.panel }

// layoutFullProfile is the full profile as Discord's: a window with the
// card on its left and, on its right, tabs of what they do, the friends and
// the servers in common.
func (c *chatView) layoutFullProfile(gtx layout.Context, p *profileView, size image.Point) {
	th := c.u.th
	margin := gtx.Dp(24)
	w := min(gtx.Dp(890), size.X-2*margin)
	h := min(gtx.Dp(760), size.Y-2*margin)
	if w <= 0 || h <= 0 {
		return
	}
	p.tabList.Axis = layout.Vertical
	for i := range p.tabs {
		if p.tabs[i].Clicked(gtx) {
			p.tab = i
			p.tabList.Position = layout.Position{}
		}
	}
	defer op.Offset(image.Pt((size.X-w)/2, (size.Y-h)/2)).Push(gtx.Ops).Pop()
	box := image.Rectangle{Max: image.Pt(w, h)}
	// The profile frame is round the whole window, as Discord's.
	var frame *profileFrame
	if p.frameShown {
		frame = c.profileFrameOf(p)
	}
	c.layoutProfileFrame(gtx, frame, box.Max, false)
	defer c.layoutProfileFrame(gtx, frame, box.Max, true)
	// A themed profile's window is in its colors, as Discord's.
	if !layoutThemedModal(gtx, p, box, gtx.Dp(12)) {
		paint.FillShape(gtx.Ops, colorPopup, clip.UniformRRect(box, gtx.Dp(12)).Op(gtx.Ops))
	}
	solid(gtx, &p.tab, layout.Dimensions{Size: box.Max})
	pad := gtx.Dp(12)
	cardW := min(gtx.Dp(400), w/2)
	cgtx := gtx
	cgtx.Constraints = layout.Exact(image.Pt(cardW, h-2*pad))
	t := op.Offset(image.Pt(pad, pad)).Push(gtx.Ops)
	c.layoutCard(cgtx, p)
	t.Pop()

	// The tabs, and what the one picked shows.
	d := p.data
	friends, guilds := 0, 0
	if d != nil {
		friends, guilds = max(d.MutualFriendsCount, len(d.MutualFriends)), len(d.MutualGuilds)
	}
	names := []string{"Activity", fmt.Sprintf("%d Mutual Friend%s", friends, plural(friends)), fmt.Sprintf("%d Mutual Server%s", guilds, plural(guilds))}
	if p.self {
		names = names[:1]
		p.tab = 0
	}
	x := pad + cardW + gtx.Dp(24)
	rw := w - x - gtx.Dp(24)
	if rw <= 0 {
		return
	}
	rgtx := gtx
	rgtx.Constraints = layout.Exact(image.Pt(rw, h-gtx.Dp(24)))
	t = op.Offset(image.Pt(x, gtx.Dp(24))).Push(gtx.Ops)
	defer t.Pop()
	var tabs []layout.FlexChild
	for i, name := range names {
		i, name := i, name
		tabs = append(tabs, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Right: unit.Dp(24)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return p.tabs[i].Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					pointer.CursorPointer.Add(gtx.Ops)
					col := colorMuted
					if p.tab == i || p.tabs[i].Hovered() {
						col = colorHeader
					}
					d := layout.Inset{Bottom: unit.Dp(10)}.Layout(gtx, bold(label(th, 15, col, name)).Layout)
					if p.tab == i {
						paint.FillShape(gtx.Ops, colorHeader, clip.Rect{Min: image.Pt(0, d.Size.Y-gtx.Dp(2)), Max: d.Size}.Op())
					}
					return d
				})
			})
		}))
	}
	var body layout.Widget
	switch p.tab {
	case 1:
		body = c.fullProfileList(p, true)
	case 2:
		body = c.fullProfileList(p, false)
	default:
		body = c.fullProfileActivity(p)
	}
	layout.Flex{Axis: layout.Vertical}.Layout(rgtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layout.Flex{}.Layout(gtx, tabs...) }),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			paint.FillShape(gtx.Ops, colorHairline(), clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, max(gtx.Dp(1), 1))}.Op())
			return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, gtx.Dp(16))}
		}),
		layout.Flexed(1, body),
	)
}

// fullProfileActivity is the Activity tab: what they play, listen to and
// stream, and the voice channel they are in.
func (c *chatView) fullProfileActivity(p *profileView) layout.Widget {
	th := c.u.th
	return func(gtx layout.Context) layout.Dimensions {
		var rows []layout.FlexChild
		if presence := c.presence(p.guildID, p.user.ID); presence != nil {
			for _, a := range latestActivities(presence.Activities) {
				if a.Type == discord.CustomActivity {
					continue
				}
				a := a
				rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Bottom: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return c.layoutActivity(gtx, a, p.user.ID) })
				}))
			}
		}
		if card := c.layoutVoiceCard(p, p.user.ID); card != nil {
			rows = append(rows, layout.Rigid(card))
		}
		if len(rows) == 0 {
			return label(th, 14, colorMuted, "Nothing to show right now.").Layout(gtx)
		}
		return listLayout(gtx, th, &p.tabList, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows[i])
		})
	}
}

// fullProfileList is the tab of the friends, or the servers, in common.
func (c *chatView) fullProfileList(p *profileView, friends bool) layout.Widget {
	th := c.u.th
	return func(gtx layout.Context) layout.Dimensions {
		d := p.data
		if d == nil {
			return label(th, 14, colorMuted, "Loading…").Layout(gtx)
		}
		if p.mutualClicks == nil {
			p.mutualClicks = map[discord.Snowflake]*widget.Clickable{}
		}
		type entry struct {
			key  discord.Snowflake
			pic  string
			name string
			rad  int
		}
		var list []entry
		if friends {
			for _, u := range d.MutualFriends {
				list = append(list, entry{discord.Snowflake(u.ID), cdnSize(u.AvatarURLWithType(discord.PNGImage)), u.DisplayOrUsername(), -1})
			}
		} else {
			for _, mg := range d.MutualGuilds {
				if g, err := c.st.Cabinet.Guild(mg.ID); err == nil {
					list = append(list, entry{discord.Snowflake(mg.ID), cdnSize(g.IconURLWithType(discord.PNGImage)), g.Name, gtx.Dp(12)})
				}
			}
		}
		if len(list) == 0 {
			return label(th, 14, colorMuted, "None in common.").Layout(gtx)
		}
		return listLayout(gtx, th, &p.tabList, len(list), func(gtx layout.Context, i int) layout.Dimensions {
			e := list[i]
			click := clickOf(p.mutualClicks, e.key)
			return rowItem(gtx, click, func(gtx layout.Context, hovered bool) layout.Dimensions {
				return layout.UniformInset(unit.Dp(8)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return c.u.picture(gtx, e.pic, 40, colorFor(uint64(e.key)), e.name, e.rad)
						}),
						layout.Rigid(layout.Spacer{Width: unit.Dp(12)}.Layout),
						layout.Flexed(1, oneLine(bold(label(th, 16, colorHeader, e.name))).Layout),
					)
				})
			}, false)
		})
	}
}
