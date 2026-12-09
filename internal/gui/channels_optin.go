package gui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"github.com/ayn2op/arikawa/v3/discord"
	"github.com/ayn2op/arikawa/v3/gateway"
)

// Channels & Roles, as Discord's: in a community server the user can list
// only the channels they follow. The server's settings carry the switch
// (OPT_IN_CHANNELS_ON) and each channel's whether it is followed
// (OPT_IN_ENABLED); a channel is listed when it, or its category, is.
const (
	guildOptInChannelsOn = 1 << 14
	channelOptInEnabled  = 1 << 12
)

// channelsRolesRowID is the row at the top of the channels that opens
// Browse Channels.
const channelsRolesRowID = discord.ChannelID(6)

// optInOn reports whether guildID lists only the channels followed.
func (c *chatView) optInOn(guildID discord.GuildID) bool {
	g, err := c.st.Cabinet.Guild(guildID)
	if err != nil || !slices.Contains(g.Features, discord.GuildFeature("COMMUNITY")) {
		return false
	}
	return c.guildSetting(guildID).Flags&guildOptInChannelsOn != 0
}

// followed are the channels of guildID the user follows.
func (c *chatView) followed(guildID discord.GuildID) map[discord.ChannelID]bool {
	out := map[discord.ChannelID]bool{}
	for _, o := range c.guildSetting(guildID).ChannelOverrides {
		if o.Flags&channelOptInEnabled != 0 {
			out[o.ChannelID] = true
		}
	}
	return out
}

// isFollowed reports whether ch is listed: followed, or in a category that
// is.
func isFollowed(f map[discord.ChannelID]bool, ch discord.Channel) bool {
	return f[ch.ID] || ch.ParentID.IsValid() && f[ch.ParentID]
}

// setFollowed follows, or stops following, the channels ids of guildID,
// turning the server's list to the followed channels if it was not yet,
// as Discord does on the first one.
func (c *chatView) setFollowed(guildID discord.GuildID, ids []discord.ChannelID, on bool) {
	overrides := map[string]any{}
	setting := c.guildSetting(guildID)
	for _, id := range ids {
		flags := 0
		for _, o := range setting.ChannelOverrides {
			if o.ChannelID == id {
				flags = o.Flags
			}
		}
		if on {
			flags |= channelOptInEnabled
		} else {
			flags &^= channelOptInEnabled
		}
		overrides[id.String()] = map[string]any{"flags": flags}
	}
	body := map[string]any{"channel_overrides": overrides}
	turnOn := on && setting.Flags&guildOptInChannelsOn == 0
	if turnOn {
		body["flags"] = setting.Flags | guildOptInChannelsOn
	}
	c.patchGuildSetting(guildID, func(s *gateway.UserGuildSetting) {
		if turnOn {
			s.Flags |= guildOptInChannelsOn
		}
		for _, id := range ids {
			i := slices.IndexFunc(s.ChannelOverrides, func(o gateway.UserChannelOverride) bool { return o.ChannelID == id })
			if i < 0 {
				s.ChannelOverrides = append(s.ChannelOverrides, gateway.UserChannelOverride{ChannelID: id, Notifications: gateway.GuildDefaults})
				i = len(s.ChannelOverrides) - 1
			}
			if on {
				s.ChannelOverrides[i].Flags |= channelOptInEnabled
			} else {
				s.ChannelOverrides[i].Flags &^= channelOptInEnabled
			}
		}
	}, body)
	c.menu.stay = false
	c.rebuildRows()
}

// setShowAll lists all the channels of guildID, or only those followed, as
// Discord's Show All Channels.
func (c *chatView) setShowAll(guildID discord.GuildID, all bool) {
	flags := c.guildSetting(guildID).Flags
	if all {
		flags &^= guildOptInChannelsOn
	} else {
		flags |= guildOptInChannelsOn
	}
	c.patchGuildSetting(guildID, func(s *gateway.UserGuildSetting) { s.Flags = flags }, map[string]any{"flags": flags})
	c.rebuildRows()
}

// browseChannels is the state of the Browse Channels window.
type browseChannels struct {
	search  widget.Editor
	list    widget.List
	clicks  map[discord.ChannelID]*widget.Clickable
	cats    map[discord.ChannelID]*widget.Clickable
	showAll widget.Clickable
}

// layoutBrowseChannels is Discord's Browse Channels: every channel the user
// can see, by category, each with a box to follow it, and a switch to
// follow a whole category.
func (c *chatView) layoutBrowseChannels(gtx layout.Context, guild *discord.Guild) layout.Dimensions {
	th := c.u.th
	b := &c.guild.browse
	b.list.Axis = layout.Vertical
	b.search.SingleLine = true
	if b.clicks == nil {
		b.clicks = map[discord.ChannelID]*widget.Clickable{}
		b.cats = map[discord.ChannelID]*widget.Clickable{}
	}
	gid := guild.ID
	on := c.optInOn(gid)
	if b.showAll.Clicked(gtx) {
		c.setShowAll(gid, on)
		on = !on
	}
	f := c.followed(gid)
	channels, _ := c.st.Cabinet.Channels(gid)
	q := strings.ToLower(strings.TrimSpace(b.search.Text()))
	var cats []discord.Channel
	byCat := map[discord.ChannelID][]discord.Channel{}
	for _, ch := range channels {
		switch {
		case ch.Type == discord.GuildCategory:
			cats = append(cats, ch)
		case isThread(ch.Type), !isTextual(ch.Type) && !isVoice(ch.Type) && !isForum(ch.Type):
		case !c.can(ch.ID, discord.PermissionViewChannel):
		case q != "" && !strings.Contains(strings.ToLower(ch.Name), q):
		default:
			byCat[ch.ParentID] = append(byCat[ch.ParentID], ch)
		}
	}
	slices.SortFunc(cats, func(a, b discord.Channel) int { return cmp.Or(cmp.Compare(a.Position, b.Position), cmp.Compare(a.ID, b.ID)) })
	cats = append([]discord.Channel{{}}, cats...) // the channels in no category first
	for _, chs := range byCat {
		slices.SortFunc(chs, func(a, b discord.Channel) int { return cmp.Or(cmp.Compare(a.Position, b.Position), cmp.Compare(a.ID, b.ID)) })
	}
	// The clicks, before the rows are laid out.
	for id, cl := range b.clicks {
		if cl.Clicked(gtx) {
			ch, err := c.st.Cabinet.Channel(id)
			if err == nil {
				c.setFollowed(gid, []discord.ChannelID{id}, !f[id])
				f = c.followed(gid)
				_ = ch
			}
		}
	}
	for id, cl := range b.cats {
		if cl.Clicked(gtx) {
			// The category's switch follows it as a whole; its channels
			// followed one by one stay so.
			c.setFollowed(gid, []discord.ChannelID{id}, !f[id])
			f = c.followed(gid)
		}
	}

	type row struct {
		cat bool
		ch  discord.Channel
	}
	var rows []row
	count := 0
	for _, cat := range cats {
		chs := byCat[cat.ID]
		if len(chs) == 0 {
			continue
		}
		if cat.ID.IsValid() {
			rows = append(rows, row{cat: true, ch: cat})
		}
		for _, ch := range chs {
			rows = append(rows, row{ch: ch})
			count++
		}
	}
	header := func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, bold(label(th, 20, colorHeader, fmt.Sprintf(tr("Browse Channels · %d"), count))).Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return b.showAll.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							pointer.CursorPointer.Add(gtx.Ops)
							return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
								layout.Rigid(label(th, 14, colorText, "Show All Channels").Layout),
								layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions { return switchToggle(gtx, !on) }),
							)
						})
					}),
				)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return textField(gtx, th, &b.search, "Search Channels") }),
			layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
		)
	}
	gtx.Constraints.Min.Y = gtx.Constraints.Max.Y
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(header),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return listLayout(gtx, th, &b.list, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
				r := rows[i]
				if r.cat {
					cl := clickOf(b.cats, r.ch.ID)
					return layout.Inset{Top: unit.Dp(16), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Flexed(1, bold(label(th, 16, colorHeader, strings.ToUpper(r.ch.Name))).Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return cl.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									pointer.CursorPointer.Add(gtx.Ops)
									return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
										layout.Rigid(label(th, 14, colorText, "Follow Category").Layout),
										layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
										layout.Rigid(func(gtx layout.Context) layout.Dimensions { return switchToggle(gtx, f[r.ch.ID]) }),
									)
								})
							}),
						)
					})
				}
				ch := r.ch
				cl := clickOf(b.clicks, ch.ID)
				byCategory := ch.ParentID.IsValid() && f[ch.ParentID]
				return layout.Inset{Bottom: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return rowItem(gtx, cl, func(gtx layout.Context, hovered bool) layout.Dimensions {
						return layout.Inset{Top: unit.Dp(8), Bottom: unit.Dp(8), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									ic := c.textChannelIcon(ch)
									if isVoice(ch.Type) {
										ic = dcIconVoice
									}
									return ic.Layout(gtx, 20, colorMuted)
								}),
								layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
										layout.Rigid(oneLine(medium(label(th, 16, colorHeader, ch.Name))).Layout),
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											if ch.Topic == "" {
												return layout.Dimensions{}
											}
											return oneLine(label(th, 13, colorMuted, ch.Topic)).Layout(gtx)
										}),
									)
								}),
								layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									// Followed by its category, the box shows it,
									// dimmed: a click follows it on its own.
									if byCategory && !f[ch.ID] {
										d := checkBox(gtx, true, hovered)
										paint.FillShape(gtx.Ops, withAlpha(colorChat, 0x80), clip.Rect{Max: d.Size}.Op())
										return d
									}
									return checkBox(gtx, f[ch.ID], hovered)
								}),
							)
						})
					}, false)
				})
			})
		}),
	)
}

