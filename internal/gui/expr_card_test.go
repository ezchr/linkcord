package gui

import (
	"testing"

	"github.com/ayn2op/arikawa/v3/discord"
)

// TestExprDescription checks the line an emoji's or a sticker's card shows,
// as Discord writes it to someone with Nitro.
func TestExprDescription(t *testing.T) {
	c := &chatView{st: newState("fixture"), selChannel: &discord.Channel{GuildID: 5}}
	for _, tc := range []struct {
		card exprCard
		want string
	}{
		{exprCard{kind: exprUnicode}, "A default emoji. You can use this emoji everywhere on Discord."},
		{exprCard{kind: exprEmoji, loading: true}, "Loading…"},
		{exprCard{kind: exprEmoji, guildID: 9, guild: &exprGuild{ID: 9, discoverable: true}}, "Want to use this emoji everywhere? Join the server."},
		{exprCard{kind: exprEmoji, guildID: 9, guild: &exprGuild{ID: 9}}, "This emoji is from a server that is either invite-only or unavailable."},
		{exprCard{kind: exprEmoji}, "This emoji is from a server that is either invite-only or unavailable."},
		{exprCard{kind: exprEmoji, app: "Bot"}, "This emoji is from the Bot app."},
		{exprCard{kind: exprSticker, pack: "Wumpus Beyond"}, "This is a Wumpus Beyond sticker."},
		{exprCard{kind: exprSticker, pack: "Discord", packGone: true}, "This is a Discord sticker. They are no longer available."},
		{exprCard{kind: exprSticker, guildID: 9, guild: &exprGuild{ID: 9, discoverable: true}}, "Want to use this sticker everywhere? Join the server."},
	} {
		if got := c.exprDescription(&tc.card); got != tc.want {
			t.Errorf("%+v: %q, want %q", tc.card, got, tc.want)
		}
	}
	if got := emojiShortcode("🙏"); got != ":pray:" {
		t.Errorf("🙏 is %q, want :pray:", got)
	}
}
