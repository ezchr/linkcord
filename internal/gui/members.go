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
	"github.com/ayn2op/arikawa/v3/discord"
	"github.com/ayn2op/arikawa/v3/gateway"
	"github.com/ayn2op/ningen/v3/states/member"
)

// memberRow is a line of the member list: the title of a group, or a member.
type memberRow struct {
	group string
	// groupLook is the icon of a group's role, shown before its name.
	groupLook roleLook
	// member is nil for group titles.
	member *discord.Member
	// presence is the one the member list came with, if any.
	presence *discord.Presence
}

// membersShown reports whether the selected channel has a member list:
// server channels other than threads, and group messages.
func (c *chatView) membersShown() bool {
	ch := c.selChannel
	if ch == nil || !c.showMembers {
		return false
	}
	switch ch.Type {
	case discord.GroupDM:
		return true
	case discord.GuildText, discord.GuildAnnouncement:
		return true
	}
	if isForum(ch.Type) {
		// Forums too, as on Discord.
		return true
	}
	// A thread lists who is in it.
	return isThread(ch.Type)
}

// requestMembers asks the gateway for the member list of the selected
// channel up to chunk, which arrives as GuildMemberListUpdate events.
func (c *chatView) requestMembers(chunk int) {
	ch := c.selChannel
	if c.demo || ch == nil || !ch.GuildID.IsValid() || chunk <= c.memberChunk && chunk != 0 {
		return
	}
	if isThread(ch.Type) {
		// Who is in a thread is asked of its own.
		if chunk == 0 {
			c.fetchThreadMembers(*ch)
		}
		return
	}
	c.memberChunk = max(c.memberChunk, chunk)
	guildID, chID := ch.GuildID, ch.ID
	go c.st.MemberState.RequestMemberList(guildID, chID, chunk)
}

// rebuildMembers recomputes the member list of the selected channel.
func (c *chatView) rebuildMembers() {
	c.memberRows = c.memberRows[:0]
	ch := c.selChannel
	if ch == nil {
		return
	}
	if ch.Type == discord.GroupDM {
		users := slices.Clone(ch.DMRecipients)
		users = append(users, c.me)
		slices.SortFunc(users, func(a, b discord.User) int {
			return cmp.Or(
				cmp.Compare(statusRank(c.status(discord.NullGuildID, a.ID)), statusRank(c.status(discord.NullGuildID, b.ID))),
				strings.Compare(strings.ToLower(a.DisplayOrUsername()), strings.ToLower(b.DisplayOrUsername())),
			)
		})
		c.memberRows = append(c.memberRows, memberRow{group: fmt.Sprintf("%s — %d", tr("Members"), len(users))})
		for _, u := range users {
			c.memberRows = append(c.memberRows, memberRow{member: &discord.Member{User: u}})
		}
		return
	}
	if !ch.GuildID.IsValid() {
		return
	}
	if c.demo {
		c.demoMembers(ch.GuildID)
		return
	}
	if isThread(ch.Type) {
		c.threadMemberRows(*ch)
		return
	}
	list, err := c.st.MemberState.GetMemberList(ch.GuildID, ch.ID)
	if err != nil {
		// The list has yet to arrive.
		return
	}
	// The groups inside the items often come without their count, which the
	// list keeps apart.
	counts := make(map[string]uint64)
	list.ViewGroups(func(groups []gateway.GuildMemberListGroup) {
		for _, g := range groups {
			counts[g.ID] = g.Count
		}
	})
	list.ViewItems(func(items []gateway.GuildMemberListOpItem) {
		for _, item := range items {
			switch {
			case item.Group != nil:
				g := *item.Group
				if g.Count == 0 {
					g.Count = counts[g.ID]
				}
				c.memberRows = append(c.memberRows, memberRow{group: c.groupName(ch.GuildID, g), groupLook: c.groupLook(ch.GuildID, g.ID)})
			case item.Member != nil:
				m := item.Member.Member
				p := item.Member.Presence
				c.memberRows = append(c.memberRows, memberRow{member: &m, presence: &p})
			}
		}
	})
}

// demoMembers groups the members of the demo as Discord does: by their
// highest hoisted role while online, then the offline ones.
func (c *chatView) demoMembers(guildID discord.GuildID) {
	members, _ := c.st.Cabinet.Members(guildID)
	groups := make(map[string][]discord.Member)
	var order []discord.Role
	for _, m := range members {
		key := "online"
		if s := c.status(guildID, m.User.ID); s == discord.OfflineStatus || s == discord.InvisibleStatus {
			key = "offline"
		} else {
			var best *discord.Role
			for _, id := range m.RoleIDs {
				if r, err := c.st.Cabinet.Role(guildID, id); err == nil && r.Hoist && (best == nil || r.Position > best.Position) {
					best = r
				}
			}
			if best != nil {
				key = best.ID.String()
				if !slices.ContainsFunc(order, func(r discord.Role) bool { return r.ID == best.ID }) {
					order = append(order, *best)
				}
			}
		}
		groups[key] = append(groups[key], m)
	}
	slices.SortFunc(order, func(a, b discord.Role) int { return cmp.Compare(b.Position, a.Position) })
	keys := make([]string, 0, len(order)+2)
	for _, r := range order {
		keys = append(keys, r.ID.String())
	}
	keys = append(keys, "online", "offline")
	for _, k := range keys {
		ms := groups[k]
		if len(ms) == 0 {
			continue
		}
		slices.SortFunc(ms, func(a, b discord.Member) int {
			return strings.Compare(strings.ToLower(cmp.Or(a.Nick, a.User.DisplayOrUsername())), strings.ToLower(cmp.Or(b.Nick, b.User.DisplayOrUsername())))
		})
		c.memberRows = append(c.memberRows, memberRow{group: c.groupName(guildID, gateway.GuildMemberListGroup{ID: k, Count: uint64(len(ms))}), groupLook: c.groupLook(guildID, k)})
		for i := range ms {
			c.memberRows = append(c.memberRows, memberRow{member: &ms[i]})
		}
	}
}

// groupName is the title of a group of the member list, its role's name as
// written, as Discord shows it, and how many are in it.
func (c *chatView) groupName(guildID discord.GuildID, g gateway.GuildMemberListGroup) string {
	name := tr("Members")
	switch g.ID {
	case "online":
		name = tr("Online")
	case "offline":
		name = tr("Offline")
	default:
		if id, err := discord.ParseSnowflake(g.ID); err == nil {
			if role, err := c.st.Cabinet.Role(guildID, discord.RoleID(id)); err == nil {
				name = role.Name
			}
		}
	}
	return fmt.Sprintf("%s — %d", name, g.Count)
}

// groupLook is the icon of the role of a group of the member list, if any.
func (c *chatView) groupLook(guildID discord.GuildID, groupID string) roleLook {
	id, err := discord.ParseSnowflake(groupID)
	if err != nil {
		return roleLook{}
	}
	role, err := c.st.Cabinet.Role(guildID, discord.RoleID(id))
	if err != nil {
		return roleLook{}
	}
	return roleLook{iconRole: role.ID, icon: role.Icon, emoji: role.UnicodeEmoji}
}

func (c *chatView) layoutMembers(gtx layout.Context) layout.Dimensions {
	th := c.u.th
	// A click earlier in the frame, as on a voice channel, may have closed
	// the channel the pane was laid out for.
	if c.selChannel == nil {
		return layout.Dimensions{Size: gtx.Constraints.Min}
	}
	guildID := c.selChannel.GuildID
	if len(c.memberRows) == 0 {
		return layout.UniformInset(unit.Dp(16)).Layout(gtx, label(th, 13, colorMuted, "Loading members…").Layout)
	}
	// As Discord's: the Activity section first, in the same list.
	ch := c.selChannel
	now := gtx.Now
	if now.IsZero() {
		now = time.Now()
	}
	feedRows := c.memberFeedRows(ch, now)
	nf := len(feedRows)
	var feedSeen []discord.Snowflake
	dims := listLayout(gtx, th, &c.memberList, nf+len(c.memberRows), func(gtx layout.Context, i int) layout.Dimensions {
		if i < nf {
			fr := feedRows[i]
			if fr.header {
				return c.layoutFeedHeader(gtx, ch, c.feedCount(ch, now), i == 0)
			}
			feedSeen = append(feedSeen, fr.entry.ID)
			return c.layoutFeedCard(gtx, ch, fr.entry, now)
		}
		i -= nf
		r := c.memberRows[i]
		if r.member == nil {
			top := unit.Dp(20)
			if i == 0 && nf == 0 {
				top = 16
			}
			// As Discord's: the role's icon, then its name as written.
			return layout.Inset{Left: unit.Dp(16), Right: unit.Dp(8), Top: top, Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if !r.groupLook.hasIcon() {
							return layout.Dimensions{}
						}
						return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return c.roleIcon(gtx, r.groupLook, 16)
						})
					}),
					layout.Flexed(1, oneLine(label(th, 14, colorMuted, r.group)).Layout),
				)
			})
		}
		m := r.member
		status := c.status(guildID, m.User.ID)
		presence := c.presence(guildID, m.User.ID)
		if presence == nil {
			presence = r.presence
			if presence != nil && presence.Status != "" && m.User.ID != c.me.ID {
				status = presence.Status
			}
		}
		name := cmp.Or(m.Nick, m.User.DisplayOrUsername())
		nameColor := colorText
		look := c.memberRoleLook(guildID, m.User.ID)
		if look.colored() {
			nameColor = rgb(uint32(look.color))
		}
		offline := status == discord.OfflineStatus || status == discord.InvisibleStatus
		return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(1)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return c.memberItem(gtx, m, func(gtx layout.Context, hovered bool) layout.Dimensions {
				// Who is offline is dimmed whole, picture too, as Discord.
				if offline && !hovered {
					defer paint.PushOpacity(gtx.Ops, 0.3).Pop()
				}
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						url := cdnSize(m.User.AvatarURLWithType(discord.PNGImage))
						if guildID.IsValid() && m.Avatar != "" {
							url = cdnSize(m.AvatarURLWithType(discord.PNGImage, guildID))
						}
						bg := colorSidebar
						if hovered {
							bg = colorHover
						}
						dims := c.u.picture(gtx, url, 32, colorFor(uint64(m.User.ID)), name, -1)
						// The frame goes over the picture and the status over
						// both, as in Discord.
						// The frame moves only under the pointer, as on
						// Discord: a list of moving frames keeps redrawing.
						if d := m.User.AvatarDecoration; d != nil && d.Asset != "" {
							c.u.decoration(gtx, d.URL(hovered && !c.u.images.lowPower), dims.Size.X)
						}
						statusDot(gtx, status, dims.Size.X, bg)
						return dims
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(12)}.Layout),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						col := nameColor
						rows := []layout.FlexChild{layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							until := time.Time{}
							if !c.u.app.NoModInfo {
								until = memberTimeout(m)
							}
							// The crown, platforms and timeout go right after the name,
							// which leaves them the room they take.
							return nameWithMarks(gtx, func(gtx layout.Context) layout.Dimensions {
								return c.layoutMemberName(gtx, m, guildID, label(th, 16, col, name), look)
							}, func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
									layout.Rigid(func(gtx layout.Context) layout.Dimensions { return c.layoutStaffTag(gtx, guildID, m.User.ID) }),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions { return c.layoutPlatforms(gtx, presence) }),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions { return c.layoutTimeoutMark(gtx, until) }),
								)
							})
						})}
						if !offline {
							// As Discord's: what they do, then their custom status.
							if sub, ok := c.memberSubtext(guildID, m.User, presence); ok {
								rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return c.layoutMemberSubtext(gtx, sub)
								}))
							}
						}
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
					}),
				)
			})
		})
	})
	if nf > 0 {
		c.noteFeedShown(ch.ID, now, feedSeen, true)
	}
	// Ask for the members below the ones shown before they are reached.
	pos := c.memberList.Position
	c.requestMembers(member.ChunkFromIndex(max(pos.First+pos.Count-nf, 0)) + 1)
	return dims
}

// memberItem is a line of the member list: the member's nameplate behind it,
// if they have one, under the color of the hover.
func (c *chatView) memberItem(gtx layout.Context, m *discord.Member, w func(gtx layout.Context, hovered bool) layout.Dimensions) layout.Dimensions {
	click := c.userClick(m.User.ID)
	return click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		pointer.CursorPointer.Add(gtx.Ops)
		hovered := click.Hovered()
		return layout.Background{}.Layout(gtx,
			func(gtx layout.Context) layout.Dimensions {
				size := image.Pt(gtx.Constraints.Max.X, gtx.Constraints.Min.Y)
				rr := clip.UniformRRect(image.Rectangle{Max: size}, gtx.Dp(8))
				if col := m.User.Collectibles; col != nil && col.Nameplate != nil && col.Nameplate.Asset != "" {
					// One size for every width: the image is loaded once and
					// scaled, so that resizing the pane does not reload it.
					// It moves under the pointer, as on Discord, from the
					// still picture until the moving one is ready.
					var img *paint.ImageOp
					if hovered && !c.u.images.lowPower {
						img = c.u.images.frame(gtx, col.Nameplate.VideoURL()+"#"+gifVideoFragment, gtx.Dp(480))
					}
					if img == nil {
						img = c.u.images.frame(gtx, col.Nameplate.URL(), gtx.Dp(480))
					}
					if img != nil {
						st := rr.Push(gtx.Ops)
						igtx := gtx
						igtx.Constraints = layout.Exact(size)
						widget.Image{Src: *img, Fit: widget.Cover, Position: layout.E}.Layout(igtx)
						st.Pop()
					}
				}
				if hovered {
					paint.FillShape(gtx.Ops, withAlpha(colorHover, 0xb0), rr.Op(gtx.Ops))
				}
				// A right click opens the user's menu, as on Discord.
				if rightClicked(gtx, c.rightTag("member"+m.User.ID.String()), size) {
					var chID discord.ChannelID
					if ch := c.selChannel; ch != nil {
						chID = ch.ID
					}
					c.openUserMenu(m.User.ID, c.selGuild, chID)
				}
				return layout.Dimensions{Size: size}
			},
			func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return layout.Inset{Top: unit.Dp(6), Bottom: unit.Dp(6), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return w(gtx, hovered)
				})
			},
		)
	})
}

// layoutMemberName is the name of a member, cut short to leave room for the
// tag of the server they wear and the gem of those who boost the server.
func (c *chatView) layoutMemberName(gtx layout.Context, m *discord.Member, guildID discord.GuildID, name material.LabelStyle, look roleLook) layout.Dimensions {
	// As on Discord, no role icon here: it is the chat's. Each mark has
	// its place after the name and, where not all fit, a rank: Discord's
	// own first, the server tag before Linkcord's logo.
	type mark struct {
		w    layout.Widget
		rank int
	}
	var marks []mark
	// Bots are marked as in the chat, and who uses Linkcord with its logo.
	if m.User.Bot {
		marks = append(marks, mark{botTag(c.u.th, m.User), 0})
	}
	if pg := m.User.PrimaryGuild; pg != nil && pg.Enabled && pg.Tag != "" {
		marks = append(marks, mark{func(gtx layout.Context) layout.Dimensions {
			return c.guildTag(gtx, pg.GuildID, pg.Badge, pg.Tag)
		}, 1})
	}
	if c.u.linkcordUsers[m.User.ID] {
		marks = append(marks, mark{func(gtx layout.Context) layout.Dimensions { return linkcordLogo(gtx, 14) }, 3})
	}
	if guildID.IsValid() && m.BoostedSince.IsValid() {
		marks = append(marks, mark{func(gtx layout.Context) layout.Dimensions {
			return boostGem(gtx, 14, colorBoost)
		}, 2})
	}
	gap := gtx.Dp(6)
	// The name keeps some room, or all it needs if less: in a narrow place,
	// as the user's own panel, the marks after it took it all, and the name
	// was gone. Marks that do not fit then are left out.
	nm := op.Record(gtx.Ops)
	fgtx := gtx
	fgtx.Constraints.Min = image.Point{}
	// The tag and marks before more of the name, as Discord cuts the name
	// short first: the name keeps a quarter, 48 at least.
	keep := min(styledName(fgtx, oneLine(name), m.User, look).Size.X, max(gtx.Constraints.Max.X/4, gtx.Dp(48)))
	nm.Stop()
	// What follows the name is measured first, so that the name gets the
	// rest; the marks are let in by rank and drawn in their places.
	mcalls := make([]op.CallOp, len(marks))
	msizes := make([]image.Point, len(marks))
	for i, mk := range marks {
		macro := op.Record(gtx.Ops)
		agtx := gtx
		agtx.Constraints.Min = image.Point{}
		msizes[i] = mk.w(agtx).Size
		mcalls[i] = macro.Stop()
	}
	fits := make([]bool, len(marks))
	used := 0
	for rank := 0; rank <= 3; rank++ {
		for i, mk := range marks {
			if mk.rank != rank || used+gap+msizes[i].X > gtx.Constraints.Max.X-keep {
				continue
			}
			fits[i] = true
			used += gap + msizes[i].X
		}
	}
	var calls []op.CallOp
	var sizes []image.Point
	for i := range marks {
		if fits[i] {
			calls = append(calls, mcalls[i])
			sizes = append(sizes, msizes[i])
		}
	}
	ngtx := gtx
	ngtx.Constraints.Min = image.Point{}
	ngtx.Constraints.Max.X = max(gtx.Constraints.Max.X-used, 0)
	macro := op.Record(gtx.Ops)
	ndims := styledName(ngtx, oneLine(name), m.User, look)
	nameCall := macro.Stop()
	height := ndims.Size.Y
	for _, s := range sizes {
		height = max(height, s.Y)
	}
	t := op.Offset(image.Pt(0, (height-ndims.Size.Y)/2)).Push(gtx.Ops)
	nameCall.Add(gtx.Ops)
	t.Pop()
	x := ndims.Size.X
	for i, call := range calls {
		x += gap
		t := op.Offset(image.Pt(x, (height-sizes[i].Y)/2)).Push(gtx.Ops)
		call.Add(gtx.Ops)
		t.Pop()
		x += sizes[i].X
	}
	return layout.Dimensions{Size: image.Pt(x, height)}
}

// inVoice reports whether the user is in a voice channel of guildID.
func (c *chatView) inVoice(guildID discord.GuildID, id discord.UserID) bool {
	if !guildID.IsValid() {
		return false
	}
	vs, err := c.st.Cabinet.VoiceState(guildID, id)
	return err == nil && vs.ChannelID.IsValid()
}
