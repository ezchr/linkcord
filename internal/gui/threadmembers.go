package gui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/ayn2op/arikawa/v3/api"
	"github.com/ayn2op/arikawa/v3/discord"
)

// threadMembers are who is in each thread, as Discord lists them beside it.
type threadMembers struct {
	byThread map[discord.ChannelID][]discord.Member
	asking   map[discord.ChannelID]bool
}

// fetchThreadMembers asks Discord who is in the thread ch.
func (c *chatView) fetchThreadMembers(ch discord.Channel) {
	t := &c.threadMembers
	if t.byThread == nil {
		t.byThread = map[discord.ChannelID][]discord.Member{}
		t.asking = map[discord.ChannelID]bool{}
	}
	if t.asking[ch.ID] {
		return
	}
	t.asking[ch.ID] = true
	go func() {
		res, err := c.st.Client.RequestJSON[[]struct {
			UserID discord.UserID  `json:"user_id"`
			Member *discord.Member `json:"member"`
		}]("GET", api.EndpointChannels+ch.ID.String()+"/thread-members?with_member=true&limit=100")
		c.u.post(func() {
			t.asking[ch.ID] = false
			if err != nil {
				return
			}
			var ms []discord.Member
			for _, r := range res {
				if r.Member != nil {
					ms = append(ms, *r.Member)
				} else if m, err := c.st.Cabinet.Member(ch.GuildID, r.UserID); err == nil {
					ms = append(ms, *m)
				}
			}
			t.byThread[ch.ID] = ms
			if c.selChannel != nil && c.selChannel.ID == ch.ID {
				c.rebuildMembers()
			}
		})
	}()
}

// threadMemberRows lists who is in the thread ch: online, then offline.
func (c *chatView) threadMemberRows(ch discord.Channel) {
	ms, ok := c.threadMembers.byThread[ch.ID]
	if !ok {
		return
	}
	var online, offline []discord.Member
	for _, m := range ms {
		if s := c.status(ch.GuildID, m.User.ID); s == discord.OfflineStatus || s == discord.InvisibleStatus || s == "" {
			offline = append(offline, m)
		} else {
			online = append(online, m)
		}
	}
	byName := func(a, b discord.Member) int {
		return strings.Compare(strings.ToLower(cmp.Or(a.Nick, a.User.DisplayOrUsername())), strings.ToLower(cmp.Or(b.Nick, b.User.DisplayOrUsername())))
	}
	for _, g := range []struct {
		name string
		ms   []discord.Member
	}{{tr("Online"), online}, {tr("Offline"), offline}} {
		if len(g.ms) == 0 {
			continue
		}
		slices.SortFunc(g.ms, byName)
		c.memberRows = append(c.memberRows, memberRow{group: fmt.Sprintf("%s — %d", g.name, len(g.ms))})
		for i := range g.ms {
			c.memberRows = append(c.memberRows, memberRow{member: &g.ms[i]})
		}
	}
}
