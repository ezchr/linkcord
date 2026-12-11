package gui

import (
	"encoding/json"
	"math/rand/v2"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ayn2op/arikawa/v3/api"
	"github.com/ayn2op/arikawa/v3/discord"
	"github.com/ayn2op/arikawa/v3/gateway"
	"github.com/ayn2op/arikawa/v3/utils/ws"
)

// Discord's "recent activity": the feed its client asks of
// /content-inventory/users/@me, what the people the user knows played,
// listened to and watched, which the member list shows at its top as the
// Activity section (study, site-pretty/js 9b3cd218fe829ac6.js, uG, and the
// ContentInventoryManager of web.5233bd6fd7ed31db.js).

// The kinds of entry, as Discord's ContentInventoryEntryType.
const (
	feedPlayedGame       = 1
	feedWatchedMedia     = 2
	feedTopGame          = 3
	feedListenedSession  = 5
	feedTopArtist        = 6
	feedLaunchedActivity = 8
)

// The traits of an entry, as Discord's ContentInventoryTraitType.
const (
	traitFirstTime      = 1
	traitDuration       = 2
	traitIsLive         = 3
	traitAggregateRange = 4
	traitResurrected    = 5
	traitMarathon       = 6
	traitStreakDays     = 8
	traitTrending       = 9
	traitAggregateCount = 12
)

// rangeWeek is the AGGREGATE_RANGE of "this week", the only one shown.
const rangeWeek = 1

// feedShownKinds are the kinds the member list shows.
var feedShownKinds = map[int]bool{
	feedPlayedGame: true, feedWatchedMedia: true, feedTopGame: true,
	feedTopArtist: true, feedListenedSession: true, feedLaunchedActivity: true,
}

// flexInt is a number Discord sends bare or, as protobuf's 64-bit ones,
// quoted.
type flexInt int64

func (n *flexInt) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "" || s == "null" {
		*n = 0
		return nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return nil
	}
	*n = flexInt(v)
	return nil
}

// contentFeed is the answer of /content-inventory/users/@me.
type contentFeed struct {
	RequestID string `json:"request_id"`
	Entries   []struct {
		Content feedEntry `json:"content"`
	} `json:"entries"`
	RefreshToken string `json:"refresh_token"`
	// WaitMs is how long before it may be asked again.
	WaitMs *flexInt `json:"wait_ms_until_next_fetch"`
	// RefreshStaleAfterMs, when set, has it asked again only when the
	// gateway says it is stale.
	RefreshStaleAfterMs *flexInt `json:"refresh_stale_inbox_after_ms"`
}

// feedEntry is one thing someone did.
type feedEntry struct {
	ID           discord.Snowflake `json:"id"`
	OriginalID   discord.Snowflake `json:"original_id,omitempty"`
	AuthorID     discord.UserID    `json:"author_id"`
	AuthorType   int               `json:"author_type"`
	ContentType  int               `json:"content_type"`
	ChannelID    discord.ChannelID `json:"channel_id,omitempty"`
	Participants []discord.UserID  `json:"participants,omitempty"`
	ExpiresAt    string            `json:"expires_at,omitempty"`
	Traits       []feedTrait       `json:"traits,omitempty"`
	Extra        feedExtra         `json:"extra"`
	// raw is the entry as Discord sent it, which a reply to it carries
	// back, as Discord's client does.
	raw json.RawMessage
}

func (e *feedEntry) UnmarshalJSON(b []byte) error {
	type plain feedEntry
	if err := json.Unmarshal(b, (*plain)(e)); err != nil {
		return err
	}
	e.raw = append(json.RawMessage(nil), b...)
	return nil
}

type feedTrait struct {
	Type                  int     `json:"type"`
	FirstTime             bool    `json:"first_time"`
	DurationSeconds       flexInt `json:"duration_seconds"`
	IsLive                bool    `json:"is_live"`
	Range                 int     `json:"range"`
	ResurrectedLastPlayed string  `json:"resurrected_last_played"`
	Marathon              bool    `json:"marathon"`
	StreakCountDays       flexInt `json:"streak_count_days"`
	Trending              int     `json:"trending"`
	Count                 flexInt `json:"count"`
}

type feedMedia struct {
	Title       string  `json:"title"`
	ImageURL    string  `json:"image_url"`
	ParentTitle string  `json:"parent_title"`
	Provider    flexInt `json:"provider"`
	Artists     []struct {
		Name string `json:"name"`
	} `json:"artists"`
}

type feedExtra struct {
	GameName              string        `json:"game_name"`
	ApplicationID         discord.AppID `json:"application_id"`
	ActivityName          string        `json:"activity_name"`
	MediaTitle            string        `json:"media_title"`
	MediaSubtitle         string        `json:"media_subtitle"`
	MediaAssetsLargeImage string        `json:"media_assets_large_image"`
	MediaAssetsLargeText  string        `json:"media_assets_large_text"`
	Artist                *struct {
		Name string `json:"name"`
	} `json:"artist"`
	Media   *feedMedia `json:"media"`
	Entries []struct {
		Media feedMedia `json:"media"`
	} `json:"entries"`
}

func (e *feedEntry) trait(t int) *feedTrait {
	for i := range e.Traits {
		if e.Traits[i].Type == t {
			return &e.Traits[i]
		}
	}
	return nil
}

// live reports whether it goes on now.
func (e *feedEntry) live() bool {
	t := e.trait(traitIsLive)
	return t != nil && t.IsLive
}

// expired reports whether its time to be shown is over.
func (e *feedEntry) expired(now time.Time) bool {
	if e.ExpiresAt == "" {
		return false
	}
	t, err := time.Parse(time.RFC3339, e.ExpiresAt)
	return err == nil && t.Before(now)
}

// liveNow is live and not expired, which shows green.
func (e *feedEntry) liveNow(now time.Time) bool { return e.live() && !e.expired(now) }

// key tells entries apart, as Discord keys its rows.
func (e *feedEntry) key() string {
	k := e.ID.String()
	if e.OriginalID.IsValid() {
		k += "-" + e.OriginalID.String()
	}
	return k
}

// spotify reports whether a listening entry is Spotify's.
func (e *feedEntry) spotify() bool {
	switch e.ContentType {
	case feedListenedSession:
		return len(e.Extra.Entries) > 0 && e.Extra.Entries[0].Media.Provider == 1
	case feedTopArtist:
		return e.Extra.Media != nil && e.Extra.Media.Provider == 1
	}
	return false
}

// matchActivity is the activity of the author's presence that a live entry
// is, as Discord's ContentInventoryActivityStore finds it: a game by its
// application or name, Spotify by its party.
func matchActivity(e *feedEntry, now time.Time, p *discord.Presence) *discord.Activity {
	if p == nil || e.expired(now) || !e.live() || e.AuthorType != 1 {
		return nil
	}
	for i, a := range p.Activities {
		switch {
		case a.Type == discord.GameActivity && e.Extra.ApplicationID.IsValid():
			x := e.Extra
			if a.AppID.IsValid() && a.AppID == x.ApplicationID || x.GameName != "" && a.Name == x.GameName || x.ActivityName != "" && a.Name == x.ActivityName {
				return &p.Activities[i]
			}
		case a.Type == discord.ListeningActivity && e.ContentType == feedListenedSession:
			if e.spotify() && a.Party != nil && strings.HasPrefix(a.Party.ID, "spotify:") {
				return &p.Activities[i]
			}
		}
	}
	return nil
}

// feedStore is what Discord keeps of the feed between runs, as its
// ContentInventoryPersistedStore: whether the cards are hidden, and when
// each was first seen.
type feedStore struct {
	Hidden      bool       `json:"hidden"`
	Impressions [][2]int64 `json:"itemImpressions"`
}

// feedStorePath is where feedStore is kept, beside the settings.
func feedStorePath() string {
	return filepath.Join(filepath.Dir(logPath()), "content_inventory.json")
}

// Impressions older than a month are forgotten, at most 2048 kept, and an
// entry first seen three days ago is shown no more.
const (
	impressionForget = 30 * 24 * time.Hour
	impressionMax    = 2048
	impressionCap    = 3 * 24 * time.Hour
)

// capped are the entries seen first long enough ago to show no more.
func (s *feedStore) capped(now time.Time) map[discord.Snowflake]bool {
	out := make(map[discord.Snowflake]bool)
	for _, im := range s.Impressions {
		if now.Sub(time.UnixMilli(im[1])) > impressionCap {
			out[discord.Snowflake(im[0])] = true
		}
	}
	return out
}

// seen notes the entries ids as seen now, those not seen before; it
// reports whether anything changed.
func (s *feedStore) seen(ids []discord.Snowflake, now time.Time) bool {
	had := make(map[discord.Snowflake]bool, len(s.Impressions))
	for _, im := range s.Impressions {
		had[discord.Snowflake(im[0])] = true
	}
	changed := false
	for _, id := range ids {
		if !had[id] {
			s.Impressions = append(s.Impressions, [2]int64{int64(id), now.UnixMilli()})
			had[id] = true
			changed = true
		}
	}
	i := 0
	for i < len(s.Impressions) && now.Sub(time.UnixMilli(s.Impressions[i][1])) > impressionForget {
		i++
	}
	if i > 0 {
		s.Impressions, changed = s.Impressions[i:], true
	}
	if len(s.Impressions) > impressionMax {
		s.Impressions, changed = s.Impressions[len(s.Impressions)-impressionMax:], true
	}
	return changed
}

// memberFeed is the state of the feed and of the member list's Activity.
type memberFeed struct {
	feed    *contentFeed
	loaded  bool
	store   feedStore
	expires time.Time
	// fetching is set while it is being asked; next is when it may be
	// asked again, fails how many times in a row it failed.
	fetching bool
	next     time.Time
	fails    int
	// staleAt, when set, is when the gateway said to ask again.
	staleAt time.Time
	watched bool
	// expanded shows all the cards, not three.
	expanded bool
	// session is the channel the cards were last shown for, since when and
	// until when, and the entries seen, for their impressions.
	session     discord.ChannelID
	sessionFrom time.Time
	sessionLast time.Time
	sessionSeen []discord.Snowflake
	sessionOK   bool
	// cache is feedEntries for cacheCh, worked out at cacheAt.
	cache       []feedEntry
	cacheCh     discord.ChannelID
	cacheAt     time.Time
	cacheFeed   *contentFeed
	cacheHidden bool
	// members are the authors already asked of the gateway.
	asked map[discord.UserID]bool
}

// inboxStaleEvent is the gateway's word that the feed should be asked again.
type inboxStaleEvent struct {
	RefreshAfterMs *flexInt `json:"refresh_after_ms"`
}

func (*inboxStaleEvent) Op() ws.OpCode           { return 0 }
func (*inboxStaleEvent) EventType() ws.EventType { return "CONTENT_INVENTORY_INBOX_STALE" }

func init() {
	// Before any gateway is made, as each copies the registry.
	gateway.OpUnmarshalers.Add(func() ws.Event { return new(inboxStaleEvent) })
}

// loadFeedStore reads what was kept of the feed, once.
func (c *chatView) loadFeedStore() {
	f := &c.feed
	if f.loaded {
		return
	}
	f.loaded = true
	if c.demo {
		return
	}
	if data, err := os.ReadFile(feedStorePath()); err == nil {
		json.Unmarshal(data, &f.store)
	}
}

// saveFeedStore writes what is kept of the feed, never in the demo.
func (c *chatView) saveFeedStore() {
	if c.demo {
		return
	}
	data, err := json.Marshal(c.feed.store)
	if err != nil {
		return
	}
	go os.WriteFile(feedStorePath(), data, 0o600)
}

// toggleFeedHidden hides the Activity cards, or shows them again, as
// Discord's Hide Activity Cards.
func (c *chatView) toggleFeedHidden() {
	c.loadFeedStore()
	c.feed.store.Hidden = !c.feed.store.Hidden
	c.saveFeedStore()
	c.feed.next = time.Time{}
}

// feedIdleMax is how long the user may be away before the feed is no longer
// asked for, as Discord's ContentInventoryManager.
const feedIdleMax = 15 * time.Minute

// wakeFeedAt redraws the window at t, when the feed may be asked again, as
// Discord's client sets a timer for it.
func (c *chatView) wakeFeedAt(t time.Time) {
	if d := time.Until(t); d > 0 {
		time.AfterFunc(d+50*time.Millisecond, c.u.win.Invalidate)
	}
}

// tickFeed asks for the feed when Discord's client would: once, then when
// the last answer says, while the window has the focus, not while the
// cards are hidden, not after the user has been away 15 minutes, and with
// growing waits after it failed.
func (c *chatView) tickFeed(now time.Time) {
	f := &c.feed
	c.loadFeedStore()
	if c.demo {
		if f.feed == nil {
			f.feed = demoFeed(c)
		}
		return
	}
	if !f.watched && c.st != nil {
		f.watched = true
		c.st.AddHandler(func(ev *inboxStaleEvent) {
			c.u.post(func() {
				if f.feed == nil || f.feed.RefreshStaleAfterMs == nil {
					return
				}
				wait := time.Duration(*f.feed.RefreshStaleAfterMs) * time.Millisecond
				if ev.RefreshAfterMs != nil {
					wait = time.Duration(*ev.RefreshAfterMs) * time.Millisecond
				}
				f.staleAt = time.Now().Add(wait)
				f.next = time.Time{}
				c.wakeFeedAt(f.staleAt)
				c.u.win.Invalidate()
			})
		})
	}
	if f.fetching || now.Before(f.next) || !c.u.focused {
		return
	}
	// As Discord's: not once the user has been away over a quarter of an
	// hour; the window redraws when they are back.
	if c.idle && now.Sub(c.idleSince) > feedIdleMax {
		return
	}
	if f.store.Hidden && f.feed != nil {
		return
	}
	if f.feed != nil {
		if f.feed.RefreshStaleAfterMs != nil {
			if f.staleAt.IsZero() || now.Before(f.staleAt) {
				return
			}
		} else if now.Before(f.expires) {
			return
		}
	}
	f.fetching = true
	token := ""
	if f.feed != nil {
		token = f.feed.RefreshToken
	}
	go func() {
		q := url.Values{}
		if token != "" {
			q.Set("refresh_token", token)
		}
		q.Set("for_game_profile", "false")
		q.Set("feature", "inbox")
		feed, err := c.st.Client.RequestJSON[contentFeed]("GET", api.Endpoint+"content-inventory/users/@me?"+q.Encode())
		c.u.post(func() {
			f.fetching = false
			now := time.Now()
			if err != nil {
				// As Discord: a minute, doubled each time, four times,
				// then the feed is let go.
				if f.fails < 4 {
					f.next = now.Add(time.Minute<<f.fails + time.Duration(rand.Float64()*float64(f.fails+1)*float64(2*time.Minute)))
					f.fails++
				} else {
					f.feed, f.fails = nil, 0
					f.next = now.Add(15 * time.Minute)
				}
				c.wakeFeedAt(f.next)
				return
			}
			f.feed, f.fails, f.staleAt = &feed, 0, time.Time{}
			f.expires = now
			if feed.WaitMs != nil {
				f.expires = now.Add(time.Duration(*feed.WaitMs) * time.Millisecond)
			}
			f.next = f.expires
			if feed.RefreshStaleAfterMs == nil {
				c.wakeFeedAt(f.next)
			}
			c.u.win.Invalidate()
		})
	}()
}

// feedShown reports whether the member list of ch has the Activity
// section, as Discord's: a server's text channel, not a forum, in a server
// that has it on, or of fewer than ten thousand members if it says nothing.
func (c *chatView) feedShown(ch *discord.Channel) bool {
	if ch == nil || !ch.GuildID.IsValid() || isForum(ch.Type) || isThread(ch.Type) {
		return false
	}
	g, err := c.st.Cabinet.Guild(ch.GuildID)
	if err != nil {
		return false
	}
	for _, ft := range g.Features {
		switch ft {
		case "ACTIVITY_FEED_ENABLED_BY_USER":
			return true
		case "ACTIVITY_FEED_DISABLED_BY_USER":
			return false
		}
	}
	if c.demo {
		return true
	}
	list, err := c.st.MemberState.GetMemberList(ch.GuildID, ch.ID)
	if err != nil {
		return false
	}
	n := list.MemberCount()
	return n > 0 && n < 10000
}

// feedEntries are the entries the member list of ch shows, in the feed's
// order, as Discord picks them: of the kinds it shows, not over, with no one
// in it whose messages the user muted, a listening one only while it plays,
// a live one only of someone online, by members of the server who can see
// the channel, and not one first seen more than three days ago unless live.
func (c *chatView) feedEntries(ch *discord.Channel, now time.Time) []feedEntry {
	f := &c.feed
	if f.feed == nil {
		return nil
	}
	guildID := ch.GuildID
	g, gerr := c.st.Cabinet.Guild(guildID)
	roles, _ := c.st.Cabinet.Roles(guildID)
	mutedDM := c.mutedDMUsers()
	capped := f.store.capped(now)
	var out []feedEntry
	for _, it := range f.feed.Entries {
		e := it.Content
		if !feedShownKinds[e.ContentType] || e.expired(now) {
			continue
		}
		muted := false
		for _, p := range e.Participants {
			if mutedDM[p] {
				muted = true
			}
		}
		if muted {
			continue
		}
		if e.ContentType == feedListenedSession && matchActivity(&e, now, c.presence(guildID, e.AuthorID)) == nil {
			continue
		}
		if e.live() {
			if s := c.status(guildID, e.AuthorID); s == discord.OfflineStatus || s == discord.InvisibleStatus {
				continue
			}
		}
		if !c.demo {
			m, err := c.st.Cabinet.Member(guildID, e.AuthorID)
			if err != nil {
				// Discord asks for the members it does not know.
				if f.asked == nil {
					f.asked = make(map[discord.UserID]bool)
				}
				if !f.asked[e.AuthorID] {
					f.asked[e.AuthorID] = true
					c.st.MemberState.RequestMember(guildID, e.AuthorID)
				}
				continue
			}
			if gerr != nil || !discord.CalcOverrides(*g, *ch, *m, roles).Has(discord.PermissionViewChannel) {
				continue
			}
		}
		if !e.live() && capped[e.ID] {
			continue
		}
		out = append(out, e)
	}
	return out
}

// mutedDMUsers are the people whose direct messages the user muted.
func (c *chatView) mutedDMUsers() map[discord.UserID]bool {
	out := make(map[discord.UserID]bool)
	chs, err := c.st.Cabinet.PrivateChannels()
	if err != nil {
		return out
	}
	for _, ch := range chs {
		if ch.Type == discord.DirectMessage && len(ch.DMRecipients) == 1 && c.channelMuted(ch.ID) {
			out[ch.DMRecipients[0].ID] = true
		}
	}
	return out
}

// noteFeedShown follows the cards shown in the member list of chID, and
// when they stop being shown, after three seconds or more, notes those
// seen, as Discord does when its list closes.
func (c *chatView) noteFeedShown(chID discord.ChannelID, now time.Time, seen []discord.Snowflake, ok bool) {
	f := &c.feed
	if f.session != chID || now.Sub(f.sessionLast) > time.Second {
		c.endFeedSession()
		f.session, f.sessionFrom, f.sessionSeen = chID, now, nil
	}
	f.sessionLast = now
	f.sessionOK = ok && !f.store.Hidden && c.u.focused
	for _, id := range seen {
		if !containsSnowflake(f.sessionSeen, id) {
			f.sessionSeen = append(f.sessionSeen, id)
		}
	}
}

// endFeedSession notes the impressions of the cards last shown.
func (c *chatView) endFeedSession() {
	f := &c.feed
	if f.session.IsValid() && f.sessionOK && f.sessionLast.Sub(f.sessionFrom) >= 3*time.Second && len(f.sessionSeen) > 0 {
		if f.store.seen(f.sessionSeen, f.sessionLast) {
			c.saveFeedStore()
		}
	}
	f.session, f.sessionSeen = 0, nil
}

func containsSnowflake(s []discord.Snowflake, id discord.Snowflake) bool {
	for _, x := range s {
		if x == id {
			return true
		}
	}
	return false
}

// demoFeed is the demo's feed: what its members played and listened to.
func demoFeed(c *chatView) *contentFeed {
	members, _ := c.st.Cabinet.Members(c.selGuild)
	byName := map[string]discord.UserID{}
	for _, m := range members {
		byName[m.User.Username] = m.User.ID
	}
	now := time.Now()
	live := []feedTrait{{Type: traitIsLive, IsLive: true}}
	var feed contentFeed
	add := func(e feedEntry, ago time.Duration) {
		e.ID = discord.NewSnowflake(now.Add(-ago))
		e.AuthorType = 1
		feed.Entries = append(feed.Entries, struct {
			Content feedEntry `json:"content"`
		}{e})
	}
	add(feedEntry{AuthorID: byName["beto"], ContentType: feedPlayedGame, Traits: live,
		Extra: feedExtra{GameName: "Counter-Strike", ApplicationID: 1158877933042143272}}, 25*time.Minute)
	add(feedEntry{AuthorID: byName["dani"], ContentType: feedTopArtist,
		Traits: []feedTrait{{Type: traitAggregateRange, Range: rangeWeek}, {Type: traitAggregateCount, Count: 13}},
		Extra: feedExtra{Artist: &struct {
			Name string `json:"name"`
		}{Name: "Sample artist"}, Media: &feedMedia{Provider: 1}}}, 2*time.Hour)
	add(feedEntry{AuthorID: byName["carla"], ContentType: feedTopGame,
		Traits: []feedTrait{{Type: traitAggregateRange, Range: rangeWeek}, {Type: traitDuration, DurationSeconds: 14 * 3600}},
		Extra:  feedExtra{GameName: "Minecraft"}}, 5*time.Hour)
	add(feedEntry{AuthorID: byName["elena"], ContentType: feedPlayedGame,
		Traits: []feedTrait{{Type: traitStreakDays, StreakCountDays: 4}, {Type: traitMarathon, Marathon: true}, {Type: traitDuration, DurationSeconds: 5 * 3600}},
		Extra:  feedExtra{GameName: "ROBLOX", ApplicationID: 363445589247131668}}, 3*time.Hour)
	return &feed
}
