package gui

import (
	"testing"

	"github.com/ayn2op/arikawa/v3/discord"
)

// guildAllocsFixture is a server with 200 channels, roles and members, as
// the per-frame lookups of the server column and the channel list see it.
func guildAllocsFixture(t testing.TB) (*chatView, discord.GuildID, discord.Channel) {
	const guild = discord.GuildID(1)
	st := newState("fixture")
	c := &chatView{u: &ui{}, st: st, me: discord.User{ID: 10}}
	st.Cabinet.GuildSet(&discord.Guild{ID: guild, OwnerID: 10, Name: "Server", Banner: "abc",
		RulesChannelID: 1000, Features: make([]discord.GuildFeature, 8), Roles: make([]discord.Role, 50)}, false)
	st.Cabinet.RoleSet(guild, &discord.Role{ID: discord.RoleID(guild), Permissions: discord.PermissionViewChannel | discord.PermissionCreateInstantInvite}, false)
	st.Cabinet.MemberSet(guild, &discord.Member{User: discord.User{ID: 10}}, false)
	st.Cabinet.MemberSet(guild, &discord.Member{User: discord.User{ID: 11}}, false)
	var first discord.Channel
	for i := range 200 {
		ch := discord.Channel{ID: discord.ChannelID(1000 + i), GuildID: guild, Type: discord.GuildText, Name: "channel", Position: i, LastMessageID: discord.MessageID(5000 + i)}
		if i == 0 {
			first = ch
		}
		st.Cabinet.ChannelSet(&ch, false)
		st.ReadState.MarkUnread(ch.ID, discord.MessageID(5000+i), i%3)
	}
	return c, guild, first
}

// TestGuildLookupAllocs checks that what is asked of a server each frame
// copies nothing.
func TestGuildLookupAllocs(t *testing.T) {
	c, guild, ch := guildAllocsFixture(t)
	c.guildUnreadNow(guild) // fills the permissions cache
	c.guildMentionsNow(guild)
	c.inviteChannel(guild)
	c.guildBannerURL()
	for _, tc := range []struct {
		name string
		f    func()
		max  float64
	}{
		{"guildKnown", func() { c.guildKnown(guild) }, 0},
		// The member is still copied by the store.
		{"staffRankOf", func() { c.staffRankOf(guild, 11) }, 1},
		{"textChannelIcon", func() { c.textChannelIcon(ch) }, 0},
		{"guildBannerURL", func() { c.guildBannerURL() }, 0},
		{"inviteChannel", func() { c.inviteChannel(guild) }, 0},
		{"guildUnreadNow", func() { c.guildUnreadNow(guild) }, 0},
		{"guildMentionsNow", func() { c.guildMentionsNow(guild) }, 0},
	} {
		n := testing.AllocsPerRun(100, tc.f)
		t.Logf("%s: %v allocs/op", tc.name, n)
		if n > tc.max {
			t.Errorf("%s: %v allocs, want at most %v", tc.name, n, tc.max)
		}
	}
}

func BenchmarkGuildLookups(b *testing.B) {
	c, guild, ch := guildAllocsFixture(b)
	b.ReportAllocs()
	for b.Loop() {
		c.guildKnown(guild)
		c.staffRankOf(guild, 11)
		c.textChannelIcon(ch)
		c.guildBannerURL()
		c.inviteChannel(guild)
		c.guildUnreadNow(guild)
		c.guildMentionsNow(guild)
	}
}
