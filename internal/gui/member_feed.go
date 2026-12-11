package gui

import (
	"cmp"
	"fmt"
	"image"
	"math"
	"regexp"
	"strings"
	"time"

	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"github.com/ayn2op/arikawa/v3/discord"
)

// The Activity section at the top of a server's member list, as Discord's
// (study, 9b3cd218fe829ac6.js: o9 the header, um and uc the cards, uG which
// picks them; 83727b5750f71aea.js and 868065 the cards' parts; 506326 their
// badges): "Activity — N" with a gear and an arrow, then a card for each of
// the first three entries of the feed, or all once opened.

// feedCollapsed is how many cards show until the section is opened.
const feedCollapsed = 3

// feedRow is a row of the Activity section: its header, or the card of an
// entry.
type feedRow struct {
	header bool
	entry  feedEntry
}

// memberFeedRows are the rows of the Activity section of the member list of
// ch, none if it has none.
func (c *chatView) memberFeedRows(ch *discord.Channel, now time.Time) []feedRow {
	if !c.feedShown(ch) {
		return nil
	}
	c.tickFeed(now)
	entries := c.cachedFeedEntries(ch, now)
	if len(entries) == 0 {
		return nil
	}
	rows := []feedRow{{header: true}}
	if c.feed.store.Hidden {
		return rows
	}
	n := len(entries)
	if !c.feed.expanded {
		n = min(n, feedCollapsed)
	}
	for _, e := range entries[:n] {
		rows = append(rows, feedRow{entry: e})
	}
	return rows
}

// cachedFeedEntries are feedEntries, worked out at most every second, as
// they look up every author and the muted conversations.
func (c *chatView) cachedFeedEntries(ch *discord.Channel, now time.Time) []feedEntry {
	f := &c.feed
	if f.cacheCh != ch.ID || f.cacheFeed != f.feed || f.cacheHidden != f.store.Hidden || now.Sub(f.cacheAt) >= time.Second || now.Before(f.cacheAt) {
		f.cache = c.feedEntries(ch, now)
		f.cacheCh, f.cacheFeed, f.cacheHidden, f.cacheAt = ch.ID, f.feed, f.store.Hidden, now
	}
	return f.cache
}

// feedCount is how many entries the section has, shown in its header.
func (c *chatView) feedCount(ch *discord.Channel, now time.Time) int {
	return len(c.cachedFeedEntries(ch, now))
}

func (c *chatView) feedClick(key string) *widget.Clickable {
	if c.feedClicks == nil {
		c.feedClicks = make(map[string]*widget.Clickable)
	}
	return clickOf(c.feedClicks, key)
}

// layoutFeedHeader is "Activity — N", the gear of its settings, and the
// arrow that opens it, closes it, or, when the cards are hidden, shows them
// again. The header is clickable only when there is more to show or the
// cards are hidden; a right click opens the settings.
func (c *chatView) layoutFeedHeader(gtx layout.Context, ch *discord.Channel, count int, first bool) layout.Dimensions {
	th := c.u.th
	f := &c.feed
	hidden := f.store.Hidden
	clickable := hidden || count > feedCollapsed
	head := c.feedClick("header")
	gear := c.feedClick("gear")
	// A click on the gear is the gear's alone, not the header's under it.
	gearClicked, headClicked := gear.Clicked(gtx), head.Clicked(gtx)
	if gearClicked {
		c.openFeedSettings()
	} else if headClicked && clickable {
		if hidden {
			c.toggleFeedHidden()
		} else {
			f.expanded = !f.expanded
		}
	}
	top := unit.Dp(20)
	if first {
		top = 16
	}
	return layout.Inset{Left: unit.Dp(16), Right: unit.Dp(8), Top: top, Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		row := func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			dims := layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(oneLine(label(th, 14, colorMuted, fmt.Sprintf("%s — %d", tr("Activity"), count))).Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return gear.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						pointer.CursorPointer.Add(gtx.Ops)
						col := colorChannel
						if gear.Hovered() {
							col = colorText
						}
						return layout.UniformInset(unit.Dp(6)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return actIconSettings.Layout(gtx, 12, col)
						})
					})
				}),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return layout.Dimensions{Size: image.Pt(gtx.Constraints.Min.X, 0)}
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if !clickable {
						return layout.Dimensions{}
					}
					ic := actIconChevronRight
					switch {
					case hidden:
						ic = actIconChevronUp
					case f.expanded:
						ic = actIconChevronDown
					}
					return ic.Layout(gtx, 16, colorMuted)
				}),
			)
			if rightClicked(gtx, c.rightTag("feedheader"), dims.Size) {
				c.openFeedSettings()
			}
			return dims
		}
		if !clickable {
			return row(gtx)
		}
		return head.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			pointer.CursorPointer.Add(gtx.Ops)
			return row(gtx)
		})
	})
}

// openFeedSettings opens the settings of the Activity section, as
// Discord's MemberListContentSettingsMenu.
func (c *chatView) openFeedSettings() {
	c.openMenu(c.pointerAt, 220, func() []menuItem {
		return []menuItem{
			{key: "feedabout", text: "About Recent Activity", lead: func(gtx layout.Context) layout.Dimensions {
				return actIconInfo.Layout(gtx, 18, colorMuted)
			}, act: c.openFeedAbout},
			{key: "feedhide", text: "Hide Activity Cards", check: checked(c.feed.store.Hidden), lead: func(gtx layout.Context) layout.Dimensions {
				return actIconEyeSlash.Layout(gtx, 18, colorMuted)
			}, act: c.toggleFeedHidden},
		}
	})
}

// feedBadge is a line of the details of a card: a glyph and its text.
type feedBadge struct {
	icon *svgIcon
	text string
	// iconGreen and textGreen color them as what goes on now.
	iconGreen, textGreen bool
	// timer redraws it every second.
	timer bool
	// tip, if any, is said over it under the pointer.
	tip string
}

// feedCard is what a card shows: the title in bold, the details under it
// and a picture at the right; none is false for a card Discord leaves
// empty, as a top game of another range than the week.
type feedCard struct {
	title  string
	image  string
	badges []feedBadge
	none   bool
}

var episodeRe = regexp.MustCompile(`\w+ (\d+), \w+ (\d+)`)

// feedTimeText is the time of an entry, as Discord's: for how long it has
// gone on, while it does, from the activity's start, else how long ago.
func feedTimeText(e *feedEntry, act *discord.Activity, now time.Time) (string, bool) {
	if act != nil {
		start := time.Time{}
		if act.Timestamps != nil && act.Timestamps.Start > 0 {
			start = act.Timestamps.Start.Time()
		} else if act.CreatedAt > 0 {
			start = act.CreatedAt.Time()
		}
		if !start.IsZero() {
			return elapsedAt(start, now), true
		}
	}
	if e.live() {
		return elapsedAt(e.ID.Time(), now), true
	}
	return agoShort(now.Sub(e.ID.Time())), false
}

// elapsedAt is how long since t at now, as m:ss or h:mm:ss.
func elapsedAt(t, now time.Time) string {
	d := max(now.Sub(t), 0)
	s := int(d / time.Second)
	h, m := s/3600, s/60%60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s%60)
	}
	return fmt.Sprintf("%d:%02d", m, s%60)
}

// agoShort is how long ago, as Discord's short form: 5m ago, 3h ago.
func agoShort(d time.Duration) string {
	s := d.Seconds()
	round := func(x float64) int { return int(math.Round(x)) }
	switch a := math.Abs(s); {
	case a < 60:
		return fmt.Sprintf("%ds ago", int(s))
	case a < 3600:
		return fmt.Sprintf("%dm ago", round(s/60))
	case a < 12*3600:
		return fmt.Sprintf("%dh ago", round(s/3600))
	case a < 9*86400:
		return fmt.Sprintf("%dd ago", round(s/86400))
	case a < 28*86400:
		return fmt.Sprintf("%dw ago", round(s/(7*86400)))
	}
	return fmt.Sprintf("%dmo ago", round(s/(30*86400)))
}

// buildFeedCard works out a card. act is the author's activity the entry
// is, if live; voice is the voice channel shown, if any; streaming whether
// the author streams there.
func buildFeedCard(e *feedEntry, act *discord.Activity, voice *discord.Channel, streaming bool, now time.Time) feedCard {
	return buildFeedCardAt(e, act, voice, streaming, now, false)
}

// buildFeedCardAt works out a card, or with popout the badges of the
// entry's popout, which Discord words and colors apart (506326, its
// locations CARD and POPOUT): there what goes on now is not green, the
// voice channel is left out, the tooltips of the card are said in full, and
// the weekly ones say what they are.
func buildFeedCardAt(e *feedEntry, act *discord.Activity, voice *discord.Channel, streaming bool, now time.Time, popout bool) feedCard {
	var card feedCard
	x := e.Extra
	green := e.liveNow(now) && !popout
	timeBadge := func(icon *svgIcon, greenOK bool) feedBadge {
		t, timer := feedTimeText(e, act, now)
		return feedBadge{icon: icon, text: t, iconGreen: green && greenOK, textGreen: green && greenOK, timer: timer || e.live()}
	}
	// The badges of a game, as Discord's, in its order.
	gameBadges := func(all bool) []feedBadge {
		ic := dcIconGameController
		switch {
		case streaming:
			ic = dcIconScreenArrow
		case e.ContentType == feedLaunchedActivity:
			ic = actIconApps
		}
		bs := []feedBadge{timeBadge(ic, true)}
		if act != nil {
			if t := partyText(act); t != "" {
				bs = append(bs, feedBadge{icon: actIconGroup, text: t})
			}
		}
		if voice != nil && !popout {
			bs = append(bs, feedBadge{icon: actIconVoiceNormal, text: voice.Name})
		}
		if x.ApplicationID.IsValid() && int(now.Sub(x.ApplicationID.Time()).Hours()/24) <= 7 {
			bs = append(bs, feedBadge{icon: actIconStarShooting, text: "New Release"})
		}
		if all {
			if t := e.trait(traitFirstTime); t != nil && t.FirstTime {
				bs = append(bs, feedBadge{icon: actIconNewUser, text: "New Player", iconGreen: !popout})
			}
			if t := e.trait(traitStreakDays); t != nil && t.StreakCountDays >= 3 && now.Sub(e.ID.Time()) <= 48*time.Hour {
				b := feedBadge{icon: actIconFlash, text: fmt.Sprintf("%dx Streak", t.StreakCountDays)}
				if !popout {
					b.tip = fmt.Sprintf("Played %d days in a row", t.StreakCountDays)
				}
				bs = append(bs, b)
			}
		}
		if t := e.trait(traitTrending); t != nil && t.Trending != 0 {
			bs = append(bs, feedBadge{icon: actIconFire, text: "Trending"})
		}
		if all {
			if t := e.trait(traitResurrected); t != nil && t.ResurrectedLastPlayed != "" {
				// The card says it returns and when in its tooltip; the
				// popout says when.
				b := feedBadge{icon: actIconRetry, text: "Returning"}
				if last, err := time.Parse(time.RFC3339, t.ResurrectedLastPlayed); err == nil {
					if popout {
						b.text = returningText(last, now)
					} else {
						b.tip = returningText(last, now)
					}
				}
				bs = append(bs, b)
			}
		}
		if t := e.trait(traitMarathon); t != nil && t.Marathon {
			if d := e.trait(traitDuration); d != nil {
				if h := int(math.Round(float64(d.DurationSeconds) / 3600)); h > 0 {
					b := feedBadge{icon: actIconTimer, text: fmt.Sprintf("%dh Marathon", h)}
					if !popout && !e.live() {
						b.tip = fmt.Sprintf("Played for %dh", h)
					}
					bs = append(bs, b)
				}
			}
		}
		return bs
	}
	weekly := func() bool {
		t := e.trait(traitAggregateRange)
		return t != nil && t.Range == rangeWeek
	}
	switch e.ContentType {
	case feedPlayedGame:
		card.title = x.GameName
		card.badges = gameBadges(true)
	case feedLaunchedActivity:
		card.title = x.ActivityName
		card.badges = gameBadges(false)
	case feedTopGame:
		if !weekly() {
			return feedCard{none: true}
		}
		card.title = x.GameName
		if d := e.trait(traitDuration); d != nil {
			h := int(math.Round(float64(d.DurationSeconds) / 3600))
			text := fmt.Sprintf("Most played: %dh", h)
			if popout {
				text = fmt.Sprintf("Most played — %dh this week", h)
			}
			card.badges = []feedBadge{{icon: actIconTrophy, text: text}}
		}
	case feedTopArtist:
		if !weekly() {
			return feedCard{none: true}
		}
		if x.Artist != nil {
			card.title = x.Artist.Name
		}
		if t := e.trait(traitAggregateCount); t != nil {
			text := fmt.Sprintf("%d tracks this week", t.Count)
			if popout {
				text = fmt.Sprintf("Top Artist — %d tracks this week", t.Count)
			}
			card.badges = []feedBadge{{icon: actIconTrophy, text: text}}
		}
		if x.Media != nil {
			card.image = x.Media.ImageURL
		}
	case feedListenedSession:
		if act == nil || len(x.Entries) == 0 {
			return feedCard{none: true}
		}
		m := x.Entries[0].Media
		artist := act.State
		if artist == "" && len(m.Artists) > 0 {
			artist = m.Artists[0].Name
		}
		card.title = strings.ReplaceAll(cmp.Or(artist, m.Title), "; ", ", ")
		// The popout of a song has no badges, its time is on its bar.
		if !popout {
			card.badges = []feedBadge{timeBadge(actIconMusic, true)}
		}
		card.image = m.ImageURL
	case feedWatchedMedia:
		card.title = x.MediaTitle
		card.badges = []feedBadge{timeBadge(actIconTv, false)}
		if m := episodeRe.FindStringSubmatch(x.MediaAssetsLargeText); m != nil {
			card.badges = append(card.badges, feedBadge{icon: actIconTopics, text: "S" + m[1] + "E" + m[2]})
		}
		if x.MediaAssetsLargeImage != "" {
			card.image = activityImageURL(discord.Activity{AppID: x.ApplicationID}, x.MediaAssetsLargeImage)
		}
	}
	// The activity's own picture comes first.
	if act != nil && act.Assets != nil && act.Assets.LargeImage != "" {
		if u := activityImageURL(*act, act.Assets.LargeImage); u != "" {
			card.image = u
		}
	}
	return card
}

// returningText is how long the game had not been played, last played at
// last, as Discord's "Returning after 3 months", in days under a month.
func returningText(last, now time.Time) string {
	months := 0
	for last.AddDate(0, months+1, 0).Before(now) || last.AddDate(0, months+1, 0).Equal(now) {
		months++
	}
	plural := func(n int, one string) string {
		if n == 1 {
			return "1 " + one
		}
		return fmt.Sprintf("%d %ss", n, one)
	}
	if months > 0 {
		return "Returning after " + plural(months, "month")
	}
	days := int(now.Sub(last).Hours() / 24)
	if days <= 0 {
		return "Returning after"
	}
	return "Returning after " + plural(days, "day")
}

// partyText is the state of an activity with the size of its party, as
// "In a match (2 of 4)".
func partyText(a *discord.Activity) string {
	size := ""
	if p := a.Party; p != nil {
		switch {
		case p.Size[0] > 0 && p.Size[1] > 0:
			size = fmt.Sprintf("%d of %d", p.Size[0], p.Size[1])
		case p.Size[0] > 0:
			size = fmt.Sprint(p.Size[0])
		}
	}
	switch {
	case a.State != "" && size != "":
		return a.State + " (" + size + ")"
	case a.State != "":
		return a.State
	}
	return size
}

// feedVoice is the voice channel a live entry's author is in, shown on its
// card when the user can see and join it, and whether they stream there.
func (c *chatView) feedVoice(guildID discord.GuildID, e *feedEntry) (*discord.Channel, bool) {
	if !e.live() || e.AuthorType != 1 || !guildID.IsValid() {
		return nil, false
	}
	vs, err := c.st.Cabinet.VoiceState(guildID, e.AuthorID)
	if err != nil || !vs.ChannelID.IsValid() || e.ChannelID.IsValid() && e.ChannelID != vs.ChannelID {
		return nil, false
	}
	ch, err := c.st.Cabinet.Channel(vs.ChannelID)
	if err != nil || !c.can(ch.ID, discord.PermissionConnect|discord.PermissionViewChannel) {
		return nil, false
	}
	return ch, vs.SelfStream
}

// layoutFeedCard is the card of an entry: the author's picture and name,
// the title, two lines of details at most, side by side, and the picture.
// Hovered 100 ms or clicked, it opens its popout, as Discord's; it looks
// hovered while that shows.
func (c *chatView) layoutFeedCard(gtx layout.Context, ch *discord.Channel, e feedEntry, now time.Time) layout.Dimensions {
	th := c.u.th
	guildID := ch.GuildID
	act := matchActivity(&e, now, c.presence(guildID, e.AuthorID))
	voice, streaming := c.feedVoice(guildID, &e)
	card := buildFeedCard(&e, act, voice, streaming, now)
	author := c.feedUser(guildID, e.AuthorID)
	key := e.key()
	click := c.feedClick("card" + key)
	hv := c.feedPop.cardHover(key)
	hv.update(gtx)
	// Discord's row is 72 high, card or not.
	if card.none {
		return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, gtx.Dp(72))}
	}
	if click.Clicked(gtx) && author.ID.IsValid() {
		// The card is under the pointer: it opens at once.
		c.noteFeedCard(key, e, *ch, c.pointerAt.Sub(hv.at), c.feedPop.overSize, now)
		c.showFeedPopout()
	}
	for _, b := range card.badges {
		if b.timer {
			gtx.Execute(op.InvalidateCmd{At: now.Truncate(time.Second).Add(time.Second)})
			break
		}
	}
	return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		dims := click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			pointer.CursorPointer.Add(gtx.Ops)
			hovered := click.Hovered() || c.feedPop.shown && c.feedPop.key == key
			bg := colorCard
			if hovered {
				bg = mixSRGB(colorCard, colorText, 0.06)
			}
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return roundedOutlined(gtx, bg, 8, func(gtx layout.Context) layout.Dimensions {
				return layout.UniformInset(unit.Dp(8)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return c.layoutFeedAuthor(gtx, guildID, e, author)
								}),
								layout.Rigid(layout.Spacer{Height: unit.Dp(2)}.Layout),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									col := colorText
									if hovered {
										col = colorHeader
									}
									return oneLine(medium(label(th, 14, col, card.title))).Layout(gtx)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return c.layoutFeedBadges(gtx, key, card.badges)
								}),
							)
						}),
						layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return c.layoutFeedPicture(gtx, card.image, e, act)
						}),
					)
				})
			})
		})
		hv.area(gtx, dims.Size)
		if hv.on {
			// Where the card is in the window: where the pointer is, less
			// where it is on the card.
			c.noteFeedCard(key, e, *ch, c.pointerAt.Sub(hv.at), dims.Size, now)
		}
		return dims
	})
}

// feedUser is the author of an entry, as the cache knows them.
func (c *chatView) feedUser(guildID discord.GuildID, id discord.UserID) discord.User {
	if m, err := c.st.Cabinet.Member(guildID, id); err == nil && m.User.ID.IsValid() {
		return m.User
	}
	if u, err := c.st.Cabinet.User(id); err == nil {
		return *u
	}
	return discord.User{ID: id}
}

// layoutFeedAuthor is the line at the top of a card: the faces of those in
// it, the author's in front, their name as the server shows it, and "+N"
// for the others.
func (c *chatView) layoutFeedAuthor(gtx layout.Context, guildID discord.GuildID, e feedEntry, author discord.User) layout.Dimensions {
	th := c.u.th
	faces := []discord.User{author}
	others := 0
	for _, p := range e.Participants {
		if p == e.AuthorID {
			continue
		}
		others++
		if len(faces) < 3 {
			faces = append(faces, c.feedUser(guildID, p))
		}
	}
	name := author.DisplayOrUsername()
	if m, err := c.st.Cabinet.Member(guildID, author.ID); err == nil && m.Nick != "" {
		name = m.Nick
	}
	look := c.memberRoleLook(guildID, author.ID)
	col := colorChannel
	if look.colored() {
		col = rgb(uint32(look.color))
	}
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			px := gtx.Dp(16)
			step := px - gtx.Dp(3)
			for i, u := range faces {
				t := op.Offset(image.Pt(i*step, 0)).Push(gtx.Ops)
				url := cdnSize(u.AvatarURLWithType(discord.PNGImage))
				if m, err := c.st.Cabinet.Member(guildID, u.ID); err == nil && m.Avatar != "" {
					url = cdnSize(m.AvatarURLWithType(discord.PNGImage, guildID))
				}
				c.u.picture(gtx, url, 16, colorFor(uint64(u.ID)), u.DisplayOrUsername(), -1)
				t.Pop()
			}
			return layout.Dimensions{Size: image.Pt(px+(len(faces)-1)*step, px)}
		}),
		layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Max.X = gtx.Constraints.Max.X * 85 / 100
					return styledName(gtx, oneLine(medium(label(th, 14, col, name))), author, look)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if others == 0 {
						return layout.Dimensions{}
					}
					return layout.Inset{Left: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return rounded(gtx, withAlpha(colorMuted, 0x1f), 8, func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Left: unit.Dp(4), Right: unit.Dp(4), Top: unit.Dp(1), Bottom: unit.Dp(1)}.Layout(gtx,
								medium(label(th, 10, colorText, fmt.Sprintf("+%d", others))).Layout)
						})
					})
				}),
			)
		}),
	)
}

// layoutFeedBadges is the details of the card of key: its first two
// badges side by side, 8 apart, the second cut short where they do not
// both fit. Those with a tip say it under the pointer.
func (c *chatView) layoutFeedBadges(gtx layout.Context, key string, badges []feedBadge) layout.Dimensions {
	th := c.u.th
	if len(badges) > 2 {
		badges = badges[:2]
	}
	one := func(i int, b feedBadge) layout.Widget {
		return func(gtx layout.Context) layout.Dimensions {
			ic, tx := colorMuted, colorMuted
			if b.iconGreen {
				ic = colorGreen
			}
			if b.textGreen {
				tx = colorGreen
			}
			dims := layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return b.icon.Layout(gtx, 12, ic) }),
				layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
				layout.Rigid(oneLine(label(th, 12, tx, b.text)).Layout),
			)
			if b.tip != "" {
				hv := c.feedPop.badgeHover(fmt.Sprintf("%s/%d", key, i))
				hv.update(gtx)
				hv.area(gtx, dims.Size)
				if hv.on {
					c.feedTip(gtx, dims.Size, b.tip)
				}
			}
			return dims
		}
	}
	// The first keeps the width it needs, the second the rest.
	var children []layout.FlexChild
	for i, b := range badges {
		if i > 0 {
			children = append(children, layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout), layout.Flexed(1, one(i, b)))
			continue
		}
		children = append(children, layout.Rigid(one(i, b)))
	}
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx, children...)
}

// layoutFeedPicture is the picture at the right of a card, 48 square with
// small rounded corners: the entry's, else its game's icon, else a glyph.
func (c *chatView) layoutFeedPicture(gtx layout.Context, url string, e feedEntry, act *discord.Activity) layout.Dimensions {
	px := gtx.Dp(48)
	if url == "" {
		app := e.Extra.ApplicationID
		if act != nil && act.AppID.IsValid() {
			app = act.AppID
		}
		url = c.appIconURL(app)
	}
	if url != "" {
		if img := c.u.images.frame(gtx, url, px); img != nil {
			r := image.Rectangle{Max: image.Pt(px, px)}
			defer clip.UniformRRect(r, gtx.Dp(4)).Push(gtx.Ops).Pop()
			gtx.Constraints = layout.Exact(r.Max)
			return widget.Image{Src: *img, Fit: widget.Cover}.Layout(gtx)
		}
	}
	r := image.Rectangle{Max: image.Pt(px, px)}
	paint.FillShape(gtx.Ops, withAlpha(colorMuted, 0x1f), clip.UniformRRect(r, gtx.Dp(4)).Op(gtx.Ops))
	t := op.Offset(image.Pt((px-gtx.Dp(28))/2, (px-gtx.Dp(28))/2)).Push(gtx.Ops)
	dcIconGameController.Layout(gtx, 28, colorMuted)
	t.Pop()
	return layout.Dimensions{Size: r.Max}
}
