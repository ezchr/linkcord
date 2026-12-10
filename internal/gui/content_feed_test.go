package gui

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/ayn2op/arikawa/v3/discord"
)

func TestContentFeedDecode(t *testing.T) {
	data := `{"request_id":"r1","refresh_token":"tok","wait_ms_until_next_fetch":"60000","entries":[{"content":{
		"id":"1300000000000000000","author_id":"42","author_type":1,"content_type":6,
		"participants":["42"],"expires_at":"2030-01-01T00:00:00Z",
		"traits":[{"type":4,"range":1},{"type":12,"count":"13"}],
		"extra":{"artist":{"name":"Someone"},"media":{"image_url":"https://i.scdn.co/x","provider":1}}}}]}`
	var feed contentFeed
	if err := json.Unmarshal([]byte(data), &feed); err != nil {
		t.Fatal(err)
	}
	if feed.WaitMs == nil || *feed.WaitMs != 60000 || len(feed.Entries) != 1 {
		t.Fatalf("feed = %+v", feed)
	}
	e := feed.Entries[0].Content
	if e.AuthorID != 42 || e.ContentType != feedTopArtist || e.expired(time.Now()) {
		t.Fatalf("entry = %+v", e)
	}
	card := buildFeedCard(&e, nil, nil, false, time.Now())
	if card.title != "Someone" || card.image != "https://i.scdn.co/x" || len(card.badges) != 1 || card.badges[0].text != "13 tracks this week" {
		t.Fatalf("card = %+v", card)
	}
	// Discord shows only this week's tops.
	e.Traits[0].Range = 0
	if !buildFeedCard(&e, nil, nil, false, time.Now()).none {
		t.Fatal("a top of another range is shown")
	}
}

func TestFeedGameCard(t *testing.T) {
	now := time.Now()
	e := feedEntry{ID: discord.NewSnowflake(now.Add(-25 * time.Minute)), AuthorType: 1, ContentType: feedPlayedGame,
		Traits: []feedTrait{{Type: traitIsLive, IsLive: true}}, Extra: feedExtra{GameName: "ROBLOX", ApplicationID: 363445589247131668}}
	p := &discord.Presence{Activities: []discord.Activity{{Type: discord.GameActivity, Name: "Roblox", AppID: 363445589247131668, State: "Lv.60 | America",
		Timestamps: &discord.ActivityTimestamps{Start: discord.UnixMsTimestamp(now.Add(-61 * time.Minute).UnixMilli())}}}}
	act := matchActivity(&e, now, p)
	if act == nil {
		t.Fatal("the game is not matched by its application")
	}
	voice := &discord.Channel{Name: "Lobby"}
	card := buildFeedCard(&e, act, voice, false, now)
	if card.title != "ROBLOX" || len(card.badges) < 3 {
		t.Fatalf("card = %+v", card)
	}
	b := card.badges
	if b[0].icon != dcIconGameController || b[0].text != "1:01:00" || !b[0].iconGreen || !b[0].textGreen {
		t.Errorf("time badge = %+v", b[0])
	}
	if b[1].icon != actIconGroup || b[1].text != "Lv.60 | America" {
		t.Errorf("state badge = %+v", b[1])
	}
	if b[2].icon != actIconVoiceNormal || b[2].text != "Lobby" {
		t.Errorf("voice badge = %+v", b[2])
	}
	// Over, it says how long ago, not green.
	e.Traits = nil
	card = buildFeedCard(&e, nil, nil, false, now)
	if card.badges[0].text != "25m ago" || card.badges[0].iconGreen {
		t.Errorf("ended = %+v", card.badges[0])
	}
}

func TestFeedTimes(t *testing.T) {
	for d, want := range map[time.Duration]string{
		30 * time.Second: "30s ago", 5 * time.Minute: "5m ago", 3 * time.Hour: "3h ago",
		13 * time.Hour: "1d ago", 10 * 24 * time.Hour: "1w ago", 40 * 24 * time.Hour: "1mo ago",
	} {
		if got := agoShort(d); got != want {
			t.Errorf("agoShort(%v) = %q, want %q", d, got, want)
		}
	}
	now := time.Now()
	if got := elapsedAt(now.Add(-65*time.Second), now); got != "1:05" {
		t.Errorf("elapsedAt = %q", got)
	}
	if got := partyText(&discord.Activity{State: "In a match", Party: &discord.ActivityParty{Size: [2]int{2, 4}}}); got != "In a match (2 of 4)" {
		t.Errorf("partyText = %q", got)
	}
}

func TestFeedImpressions(t *testing.T) {
	var s feedStore
	now := time.Now()
	if !s.seen([]discord.Snowflake{1, 2}, now.Add(-4*24*time.Hour)) {
		t.Fatal("nothing noted")
	}
	if s.seen([]discord.Snowflake{1}, now) {
		t.Fatal("an entry seen before is noted again")
	}
	s.seen([]discord.Snowflake{3}, now)
	capped := s.capped(now)
	if !capped[1] || !capped[2] || capped[3] {
		t.Fatalf("capped = %v", capped)
	}
	// A month later they are forgotten.
	s.seen(nil, now.Add(31*24*time.Hour))
	if len(s.Impressions) != 0 {
		t.Fatalf("impressions = %v", s.Impressions)
	}
}

func TestMemberSubtext(t *testing.T) {
	p := &discord.Presence{Activities: []discord.Activity{
		{Type: discord.CustomActivity, Emoji: &discord.Emoji{Name: "🍗"}},
		{Type: discord.GameActivity, Name: "ROBLOX"},
	}}
	s, ok := buildMemberSubtext(p, false, nil, false)
	if !ok || s.icon != dcIconGameController || s.text != "ROBLOX" || !s.dot || s.custom == nil {
		t.Fatalf("subtext = %+v", s)
	}
	// A bot's game has no glyph; its voice channel does.
	s, _ = buildMemberSubtext(p, false, nil, true)
	if s.icon != nil {
		t.Errorf("bot game icon = %v", s.icon)
	}
	s, _ = buildMemberSubtext(&discord.Presence{}, false, &discord.Channel{Type: discord.GuildVoice}, true)
	if s.icon != dcIconVoice {
		t.Errorf("bot voice icon = %v", s.icon)
	}
}
