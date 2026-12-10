package gui

import (
	"testing"

	"github.com/ayn2op/arikawa/v3/discord"
)

// TestFriendAcceptedText checks the line a DM shows when a friend request
// is accepted: always naming the other person, as Discord does, with the
// request's note when it had one.
func TestFriendAcceptedText(t *testing.T) {
	ch := &discord.Channel{Type: discord.DirectMessage, DMRecipients: []discord.User{{ID: 200, Username: "panco"}}}
	c := &chatView{st: newState("fixture"), me: discord.User{ID: 100}, selChannel: ch}
	for _, tc := range []struct {
		author discord.UserID
		note   string
		want   string
	}{
		{100, "", "✓ You accepted panco's friend request."},
		{100, "hi", "✓ You accepted panco's friend request. They said: hi"},
		{200, "", "✓ panco accepted your friend request."},
		{200, "hey", "✓ panco accepted your friend request. You said: hey"},
	} {
		m := discord.Message{Type: friendRequestAcceptedMessage, Author: discord.User{ID: tc.author}, Content: tc.note}
		if got := c.systemText(m); got != tc.want {
			t.Errorf("author %v note %q: %q, want %q", tc.author, tc.note, got, tc.want)
		}
	}
}
