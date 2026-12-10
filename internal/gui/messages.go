package gui

import (
	"os"
	"fmt"
	"image"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/ayn2op/arikawa/v3/discord"
	"github.com/skratchdot/open-golang/open"
)

// groupWindow is how close in time messages of the same author must be to be
// shown under one name.
const groupWindow = 7 * time.Minute

func (c *chatView) layoutMessages(gtx layout.Context) layout.Dimensions {
	th := c.u.th
	// A call in its own window is shown there, and the chat in this one.
	if c.call.open && c.selChannel == nil {
		if c.u.popped() && !c.u.popout.drawing {
			return c.layoutPoppedCall(gtx)
		}
		return c.layoutCall(gtx)
	}
	if c.selChannel == nil {
		if !c.selGuild.IsValid() {
			switch c.friends.page {
			case homeFriends:
				return c.layoutFriends(gtx)
			case homeRequests:
				return c.layoutMessageRequests(gtx)
			}
		}
		return layout.Center.Layout(gtx, label(th, 16, colorMuted, "Choose a conversation or channel").Layout)
	}
	title := "# " + c.selChannel.Name
	if !c.selChannel.GuildID.IsValid() {
		title = "@ " + c.dmName(*c.selChannel)
	}
	if f := c.forumPanel; f.ID.IsValid() && isThread(c.selChannel.Type) && c.selChannel.ParentID == f.ID {
		if dims, ok := c.layoutForumWithPost(gtx); ok {
			return dims
		}
	}
	if isForum(c.selChannel.Type) && !c.selectedHidden() {
		// A forum lists its posts, and has nothing to type in.
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return c.chatHeader(gtx, c.selChannel.Name) }),
			layout.Flexed(1, c.layoutForum),
		)
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return c.chatHeader(gtx, title) }),
		layout.Rigid(c.layoutCallBanner),
		layout.Flexed(1, c.layoutHistory),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(16), Right: unit.Dp(16), Top: unit.Dp(4)}.Layout(gtx, c.layoutJumpBar)
		}),
		layout.Rigid(c.layoutComposer),
	)
}

// chatHeader is the bar above the messages: the channel or person, the
// topic, and the button that shows or hides the member list.
func (c *chatView) chatHeader(gtx layout.Context, title string) layout.Dimensions {
	return c.chatHeaderFor(gtx, title, c.selChannel)
}

// chatHeaderOf is the header of ch, which need not be the channel open: the
// forum beside one of its posts.
func (c *chatView) chatHeaderOf(gtx layout.Context, ch discord.Channel) layout.Dimensions {
	return c.chatHeaderFor(gtx, ch.Name, &ch)
}

func (c *chatView) chatHeaderFor(gtx layout.Context, title string, ch *discord.Channel) layout.Dimensions {
	th := c.u.th
	height := gtx.Dp(48)
	size := image.Pt(gtx.Constraints.Max.X, height)
	gtx.Constraints = layout.Exact(size)
	// A thin line under it, as Discord's.
	paint.FillShape(gtx.Ops, colorHairline(), clip.Rect{Min: image.Pt(0, height-1), Max: size}.Op())
	layout.Inset{Left: unit.Dp(16), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.Y = gtx.Constraints.Max.Y
				return vcenter(gtx, func(gtx layout.Context) layout.Dimensions {
					if isThread(ch.Type) {
						return c.layoutThreadTitle(gtx, *ch)
					}
					if name, ok := strings.CutPrefix(title, "# "); ok {
						// A server's channel: Discord's icon, then its name.
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions { return c.textChannelIcon(*ch).Layout(gtx, 24, colorChannel) }),
							layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
							layout.Rigid(oneLine(bold(label(th, 16, colorHeader, name))).Layout),
						)
					}
					if ch.Type != discord.DirectMessage {
						return oneLine(bold(label(th, 16, colorHeader, title))).Layout(gtx)
					}
					// Clicking the person opens their profile.
					return c.titleClick.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						pointer.CursorPointer.Add(gtx.Ops)
						return oneLine(bold(label(th, 16, colorHeader, title))).Layout(gtx)
					})
				})
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				topic := ch.Topic
				if isThread(ch.Type) {
					topic = threadStatus(*ch)
				}
				if topic == "" {
					return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, 0)}
				}
				return layout.Inset{Left: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min = gtx.Constraints.Max
					// A short line, centered, separates the title from the topic.
					h := gtx.Dp(24)
					y := (gtx.Constraints.Max.Y - h) / 2
					paint.FillShape(gtx.Ops, colorSelected, clip.Rect{Min: image.Pt(0, y), Max: image.Pt(gtx.Dp(1), y+h)}.Op())
					return layout.Inset{Left: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return vcenter(gtx, oneLine(label(th, 14, colorMuted, strings.ReplaceAll(topic, "\n", " "))).Layout)
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				// Direct messages and groups can be called, as on Discord.
				if ch.GuildID.IsValid() {
					return layout.Dimensions{}
				}
				return vcenter(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return iconButton(gtx, &c.callBtn, iconCall, colorMuted, colorHeader)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return iconButton(gtx, &c.videoCallBtn, iconCamera, colorMuted, colorHeader)
						}),
						layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout))
				})
			}),
			// In Discord's order: threads, the bell, pins, members, then the
			// search box, which is over the members when they show; and
			// Linkcord's first message.
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				// A post beside its forum has them in its own panel.
				if c.selChannel == nil || ch.ID != c.selChannel.ID {
					return layout.Dimensions{}
				}
				return vcenter(gtx, c.layoutThreadButtons)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return vcenter(gtx, c.layoutPinsButton)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if ch.Type != discord.GroupDM && !ch.GuildID.IsValid() {
					return layout.Dimensions{}
				}
				col := colorMuted
				if c.showMembers {
					col = colorHeader
				}
				return vcenter(gtx, func(gtx layout.Context) layout.Dimensions {
					return svgButton(gtx, &c.membersToggle, dcIconMembers, col, colorHeader)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				// To the first message of the channel.
				return vcenter(gtx, func(gtx layout.Context) layout.Dimensions {
					return iconButton(gtx, &c.firstBtn, iconFirstMessage, colorMuted, colorHeader)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if c.searchOverSide {
					return layout.Dimensions{}
				}
				return layout.Inset{Left: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return vcenter(gtx, c.layoutSearchBox)
				})
			}),
		)
	})
	return layout.Dimensions{Size: size}
}

func (c *chatView) layoutHistory(gtx layout.Context) layout.Dimensions {
	th := c.u.th
	switch {
	case c.selectedHidden():
		return c.layoutHiddenChannel(gtx)
	case c.loading:
		return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			s := gtx.Dp(32)
			gtx.Constraints = layout.Exact(image.Pt(s, s))
			return loader(th).Layout(gtx)
		})
	case c.loadErr != "":
		return layout.Center.Layout(gtx, label(th, 15, colorRed, c.loadErr).Layout)
	case len(c.messages) == 0:
		return layout.Center.Layout(gtx, label(th, 15, colorMuted, "No messages here yet. Say hello!").Layout)
	}
	// The first element is the top of the history: a spinner while older
	// messages load, or the start of the conversation.
	dims := chatListLayout(gtx, th, &c.messageList, len(c.messages)+1, func(gtx layout.Context, i int) layout.Dimensions {
		if i == 0 {
			return c.layoutHistoryTop(gtx)
		}
		if i == len(c.messages) {
			// Room between the newest message and the box to write.
			return layout.Inset{Bottom: unit.Dp(24)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return c.layoutMessage(gtx, i-1)
			})
		}
		return c.layoutMessage(gtx, i-1)
	})
	if pos := c.messageList.Position; pos.First == 0 {
		c.loadOlder()
	} else if c.detached && pos.First+pos.Count >= len(c.messages)+1 {
		// Past a jump, the messages after those shown load as they are
		// reached.
		c.loadNewer()
	}
	return dims
}

func (c *chatView) layoutHistoryTop(gtx layout.Context) layout.Dimensions {
	th := c.u.th
	return layout.UniformInset(unit.Dp(16)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		if !c.noOlder {
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				s := gtx.Dp(24)
				gtx.Constraints = layout.Exact(image.Pt(s, s))
				return loader(th).Layout(gtx)
			})
		}
		txt := "This is the beginning of #" + c.selChannel.Name + "."
		if isThread(c.selChannel.Type) {
			txt = "This is the beginning of the thread " + c.selChannel.Name + "."
		}
		if !c.selChannel.GuildID.IsValid() {
			txt = "This is the beginning of your conversation with " + c.dmName(*c.selChannel) + "."
		}
		return label(th, 14, colorMuted, txt).Layout(gtx)
	})
}

// grouped reports whether message i continues the previous one, so it is
// shown without the author's name and avatar.
func (c *chatView) grouped(i int) bool {
	if i == 0 {
		return false
	}
	m, prev := c.messages[i], c.messages[i-1]
	// A message only this user sees keeps its header, as in Discord.
	if isEphemeral(m) || isEphemeral(prev) {
		return false
	}
	return m.Author.ID == prev.Author.ID &&
		isRegular(m) && isRegular(prev) && m.ReferencedMessage == nil && !isCommandReply(m) &&
		m.Timestamp.Time().Sub(prev.Timestamp.Time()) < groupWindow
}

// layoutEphemeralNote is the line under a message only this user sees, with
// the link that dismisses it, as Discord has.
func (c *chatView) layoutEphemeralNote(gtx layout.Context, m discord.Message) layout.Dimensions {
	th := c.u.th
	cl := c.linkClick(fmt.Sprintf("dismiss:%d", m.ID))
	if cl.Clicked(gtx) {
		c.dismissMessage(m.ID)
	}
	return layout.Inset{Top: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return icon(gtx, iconVisible, 16, colorMuted) }),
			layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
			layout.Rigid(label(th, 12, colorMuted, "Only you can see this · ").Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return cl.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					pointer.CursorPointer.Add(gtx.Ops)
					dims := label(th, 12, colorLink, "Dismiss message").Layout(gtx)
					if cl.Hovered() {
						paint.FillShape(gtx.Ops, colorLink, clip.Rect{Min: image.Pt(0, dims.Size.Y-gtx.Dp(1)), Max: dims.Size}.Op())
					}
					return dims
				})
			}),
		)
	})
}

func isRegular(m discord.Message) bool {
	switch m.Type {
	case discord.DefaultMessage, discord.InlinedReplyMessage,
		// A bot's reply to a slash command or a context-menu command is a
		// message like any other, with its embeds and components, as in
		// Discord; it only adds a line naming the command above it.
		discord.ChatInputCommandMessage, discord.ContextMenuCommand:
		return true
	}
	return false
}

// isCommandReply is a bot's reply to a command someone used: it shows who used
// which command above the bot's message, and never joins the message before.
func isCommandReply(m discord.Message) bool {
	return (m.Type == discord.ChatInputCommandMessage || m.Type == discord.ContextMenuCommand) && m.Interaction != nil
}

func (c *chatView) layoutMessage(gtx layout.Context, i int) layout.Dimensions {
	// The messages may have changed during the frame, under the list that
	// counted them before.
	if i < 0 || i >= len(c.messages) {
		return layout.Dimensions{}
	}
	if len(c.echoes) > 0 && c.isEcho(c.messages[i].ID) {
		defer paint.PushOpacity(gtx.Ops, 0.5).Pop()
	}
	if !c.firstUnread(i) {
		return c.layoutMessageOnly(gtx, i)
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(c.layoutNewLine),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return c.layoutMessageOnly(gtx, i) }))
}

// firstUnread reports whether message i is the first of those unread when
// the channel was opened, which a red line marks, as in Discord.
func (c *chatView) firstUnread(i int) bool {
	if !c.unreadFrom.IsValid() || c.messages[i].ID <= c.unreadFrom || c.messages[i].Author.ID == c.me.ID {
		return false
	}
	return i == 0 || c.messages[i-1].ID <= c.unreadFrom
}

// layoutNewLine is the red line with "NEW" at its end, as Discord's: a line
// of 1 across, 16 in from the left and 14 from the right, and at its end a
// red tag 13 high, pointed on its left, saying it in white.
func (c *chatView) layoutNewLine(gtx layout.Context) layout.Dimensions {
	return layout.Inset{Left: unit.Dp(16), Right: unit.Dp(14), Top: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		w, h := gtx.Constraints.Max.X, gtx.Dp(13)
		paint.FillShape(gtx.Ops, colorRed, clip.Rect(image.Rect(0, h/2, w, h/2+gtx.Dp(1))).Op())

		lgtx := gtx
		lgtx.Constraints.Min = image.Point{}
		macro := op.Record(gtx.Ops)
		txt := label(c.u.th, 10, rgb(0xffffff), strings.ToUpper(tr("NEW")))
		txt.Font.Weight = font.Bold
		td := txt.Layout(lgtx)
		text := macro.Stop()

		body := td.Size.X + gtx.Dp(5)
		capW := float32(gtx.Dp(8))
		x := float32(w - body)
		fh := float32(h)
		r := gtx.Dp(4)
		paint.FillShape(gtx.Ops, colorRed, clip.RRect{Rect: image.Rect(w-body, 0, w, h), NE: r, SE: r}.Op(gtx.Ops))
		// The point, as Discord's cap: from the body's corners, rounding
		// slightly, to a tip at the middle of its left.
		var p clip.Path
		p.Begin(gtx.Ops)
		p.MoveTo(f32.Pt(x+0.5, 0))
		p.LineTo(f32.Pt(x-capW*0.3, 0))
		p.QuadTo(f32.Pt(x-capW*0.45, 0), f32.Pt(x-capW*0.55, fh*0.08))
		p.LineTo(f32.Pt(x-capW, fh/2))
		p.LineTo(f32.Pt(x-capW*0.55, fh*0.92))
		p.QuadTo(f32.Pt(x-capW*0.45, fh), f32.Pt(x-capW*0.3, fh))
		p.LineTo(f32.Pt(x+0.5, fh))
		p.Close()
		paint.FillShape(gtx.Ops, colorRed, clip.Outline{Path: p.End()}.Op())

		t := op.Offset(image.Pt(w-body+gtx.Dp(1), (h-td.Size.Y)/2)).Push(gtx.Ops)
		text.Add(gtx.Ops)
		t.Pop()
		return layout.Dimensions{Size: image.Pt(w, h)}
	})
}

func (c *chatView) layoutMessageOnly(gtx layout.Context, i int) layout.Dimensions {
	if c.blockedHidden(i) {
		// The first of a run of them says how many, the rest hide.
		if i > 0 && c.blockedHidden(i-1) {
			return layout.Dimensions{}
		}
		return c.layoutBlockedRun(gtx, i)
	}
	// The chat's text is as big as chosen.
	gtx.Metric.PxPerSp *= c.u.app.chatScale()
	th := c.u.th
	m := c.messages[i]
	if text, ok := c.localEdits[m.ID]; ok {
		m.Content = text
	}
	switch m.Type {
	case discord.ThreadCreatedMessage:
		return c.layoutThreadCreated(gtx, m)
	case discord.ThreadStarterMessage:
		return c.layoutThreadStarter(gtx, m)
	}
	if !isRegular(m) {
		col := colorMuted
		if isBoost(m) {
			col = colorBoost
		}
		return layout.Inset{Left: unit.Dp(72), Right: unit.Dp(16), Top: unit.Dp(8), Bottom: unit.Dp(4)}.Layout(gtx,
			label(th, 14, col, c.systemText(m)).Layout)
	}
	grouped := c.grouped(i)
	top := c.u.app.groupGap()
	if grouped {
		top = 2
	}
	guildID := c.selChannel.GuildID
	name := c.authorName(guildID, m)
	nameColor := colorHeader
	look := c.memberRoleLook(guildID, m.Author.ID)
	if look.colored() {
		nameColor = rgb(uint32(look.color))
	}

	// The gap above stays outside, so that the highlight under the pointer
	// covers only the message.
	return layout.Inset{Top: top - 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		dims := c.layoutWithActions(gtx, m, func(gtx layout.Context) layout.Dimensions {
			return c.layoutMessageBody(gtx, m, grouped, name, nameColor, look)
		})
		// A double click on a message answers it.
		if c.doubleClicked(gtx, c.rightTag("reply"+m.ID.String()), dims.Size) && !c.msel.on {
			c.startReply(m)
		}
		// A right click opens its menu, after the text selected opened its
		// own, which it takes the place of.
		if rightClicked(gtx, c.rightTag("menu"+m.ID.String()), dims.Size) {
			c.u.post(func() { c.openMessageMenu(m) })
		}
		return dims
	})
}

// doubleClicked reports whether the area of size at the origin was double
// clicked with the main button, and has it watched for the next frame.
// Clicks still reach what is under it, as text, which a double click
// selects a word of.
func (c *chatView) doubleClicked(gtx layout.Context, tag event.Tag, size image.Point) bool {
	clicked := false
	for {
		e, ok := gtx.Event(pointer.Filter{Target: tag, Kinds: pointer.Press})
		if !ok {
			break
		}
		pe, ok := e.(pointer.Event)
		if !ok || !pe.Buttons.Contain(pointer.ButtonPrimary) {
			continue
		}
		if c.pressTag == tag && pe.Time-c.pressAt < doubleClick {
			clicked, c.pressTag = true, nil
		} else {
			c.pressTag, c.pressAt = tag, pe.Time
		}
	}
	defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
	defer pointer.PassOp{}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, tag)
	return clicked
}

func (c *chatView) layoutMessageBody(gtx layout.Context, m discord.Message, grouped bool, name string, nameColor colorT, look roleLook) layout.Dimensions {
	th := c.u.th
	guildID := c.selChannel.GuildID
	// One that mentions the user too: its gold ends right under the text, as
	// on Discord.
	return layout.Inset{Left: unit.Dp(16), Right: unit.Dp(16), Top: 2, Bottom: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Alignment: layout.Start}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if grouped {
					// Under the pointer, the time where the avatar would be,
					// small, as Discord shows it.
					w := gtx.Dp(40)
					if c.act.hover != m.ID && c.act.barOver != m.ID {
						return layout.Dimensions{Size: image.Pt(w, 0)}
					}
					// 56 wide as Discord's, into the margin at its left, for
					// "12:05 PM" to fit.
					extra := gtx.Dp(16)
					t := op.Offset(image.Pt(-extra, 0)).Push(gtx.Ops)
					lgtx := gtx
					lgtx.Constraints.Min.X, lgtx.Constraints.Max.X = w+extra, w+extra
					dims := layout.Inset{Top: unit.Dp(4)}.Layout(lgtx, func(gtx layout.Context) layout.Dimensions {
						l := oneLine(label(th, 11, colorMuted, clockTime(m.Timestamp.Time().Local())))
						l.Alignment = text.End
						return l.Layout(gtx)
					})
					t.Pop()
					return layout.Dimensions{Size: image.Pt(w, dims.Size.Y)}
				}
				pic := func(gtx layout.Context) layout.Dimensions {
					return c.msgClick(m.ID, 0).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						pointer.CursorPointer.Add(gtx.Ops)
						return c.u.picture(gtx, c.authorAvatarURL(guildID, m.Author), 40, colorFor(uint64(m.Author.ID)), name, -1)
					})
				}
				// Replies show the replied message above the avatar's row, and
				// command replies the command that was used.
				if m.ReferencedMessage != nil || isCommandReply(m) {
					return layout.Inset{Top: unit.Dp(22)}.Layout(gtx, pic)
				}
				return pic(gtx)
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(16)}.Layout),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				var children []layout.FlexChild
				if isCommandReply(m) && !grouped {
					children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						dims := c.layoutCommandUsed(gtx, m)
						replySpine(gtx, dims.Size.Y-gtx.Dp(4))
						return dims
					}))
				}
				if ref := m.ReferencedMessage; ref != nil && !grouped {
					children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						// A click on the quote goes to the message it quotes.
						cl := c.msgClick(m.ID, 10)
						if cl.Clicked(gtx) {
							// After the frame: the jump changes the messages
							// the list is being drawn from.
							id := ref.ID
							c.u.post(func() { c.jumpToMessage(id) })
						}
						dims := cl.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							pointer.CursorPointer.Add(gtx.Ops)
							return c.layoutReply(gtx, *ref, cl.Hovered())
						})
						// The click area clips what it holds, and the line
						// reaches out to the avatar, left of it.
						replySpine(gtx, dims.Size.Y-gtx.Dp(4))
						return dims
					}))
				}
				if !grouped {
					children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						// The marks after the name are centered on its line,
						// as on Discord, and the time on its baseline.
						var line layout.Dimensions
						mid := func(w layout.Widget) layout.FlexChild {
							return layout.Rigid(func(gtx layout.Context) layout.Dimensions { return onLine(gtx, line, w) })
						}
						// The time goes on the name's baseline 8 dp after the
						// marks, or, as on Discord, whole on the next line
						// when the column is too narrow for it there.
						tm := op.Record(gtx.Ops)
						tgtx := gtx
						tgtx.Constraints.Min = image.Point{}
						td := oneLine(label(th, 12, colorMuted, messageTime(m.Timestamp.Time()))).Layout(tgtx)
						timeCall := tm.Stop()
						rm := op.Record(gtx.Ops)
						// Only as wide as what it holds, to see whether the
						// time fits after it.
						rgtx := gtx
						rgtx.Constraints.Min.X = 0
						row := layout.Flex{Alignment: layout.Baseline}.Layout(rgtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								cl := c.msgClick(m.ID, 1)
								line = cl.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									pointer.CursorPointer.Add(gtx.Ops)
									dims := styledName(gtx, oneLine(medium(label(th, 16, nameColor, name))), m.Author, look)
									if cl.Hovered() {
										// Underline the name like a link.
										paint.FillShape(gtx.Ops, nameColor, clip.Rect{Min: image.Pt(0, dims.Size.Y-gtx.Dp(2)), Max: image.Pt(dims.Size.X, dims.Size.Y-gtx.Dp(1))}.Op())
									}
									return dims
								})
								return line
							}),
							mid(func(gtx layout.Context) layout.Dimensions {
								if !look.hasIcon() {
									return layout.Dimensions{}
								}
								return layout.Inset{Left: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return c.roleIcon(gtx, look, 18)
								})
							}),
							mid(func(gtx layout.Context) layout.Dimensions {
								if !m.Author.Bot {
									return layout.Dimensions{}
								}
								return layout.Inset{Left: unit.Dp(4)}.Layout(gtx, botTag(th, m.Author))
							}),
							mid(func(gtx layout.Context) layout.Dimensions {
								pg := m.Author.PrimaryGuild
								if pg == nil || !pg.Enabled || pg.Tag == "" {
									return layout.Dimensions{}
								}
								return layout.Inset{Left: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return c.guildTag(gtx, pg.GuildID, pg.Badge, pg.Tag)
								})
							}),
							mid(func(gtx layout.Context) layout.Dimensions {
								return c.layoutStaffTag(gtx, guildID, m.Author.ID)
							}),
							mid(c.linkcordBadge(m.Author.ID, 16)),
							mid(func(gtx layout.Context) layout.Dimensions {
								return c.layoutPlatforms(gtx, c.presence(guildID, m.Author.ID))
							}),
							mid(func(gtx layout.Context) layout.Dimensions {
								return c.layoutTimeoutMark(gtx, c.timeoutUntil(guildID, m.Author.ID))
							}),
						)
						rowCall := rm.Stop()
						rowCall.Add(gtx.Ops)
						gap := gtx.Dp(8)
						size := row.Size
						var at image.Point
						if row.Size.X+gap+td.Size.X <= gtx.Constraints.Max.X {
							// On the name's baseline.
							at = image.Pt(row.Size.X+gap, (row.Size.Y-row.Baseline)-(td.Size.Y-td.Baseline))
							size.X = at.X + td.Size.X
							size.Y = max(size.Y, at.Y+td.Size.Y)
						} else {
							at = image.Pt(0, row.Size.Y)
							size.X = max(size.X, td.Size.X)
							size.Y += td.Size.Y
						}
						t := op.Offset(at).Push(gtx.Ops)
						timeCall.Add(gtx.Ops)
						t.Pop()
						return layout.Dimensions{Size: size, Baseline: row.Baseline + size.Y - row.Size.Y}
					}))
				}
				if c.act.editing == m.ID {
					children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return c.layoutEditor(gtx, m)
					}))
				} else if m.Content != "" {
					children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if m.EditedTimestamp.IsValid() {
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions { return c.layoutEditHistory(gtx, m) }),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions { return c.layoutContent(gtx, m) }),
							)
						}
						return c.layoutContent(gtx, m)
					}))
					children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return c.layoutTranslation(gtx, m)
					}))
				}
				if fwd := forwardedSnapshot(m); fwd != nil {
					children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return c.layoutForwarded(gtx, m, *fwd)
					}))
				}
				children = append(children, c.mediaChildren(m)...)
				if len(m.Reactions) > 0 {
					children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return c.layoutReactions(gtx, m)
					}))
				}
				if m.Thread != nil && !isThread(c.selChannel.Type) {
					children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return c.layoutThreadCard(gtx, m)
					}))
				}
				if isEphemeral(m) {
					children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return c.layoutEphemeralNote(gtx, m)
					}))
				}
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if !c.deleted.has(m.ID) {
					return layout.Dimensions{}
				}
				return c.layoutDeletedSign(gtx, m.ID)
			}),
		)
	})
}

// mediaChildren lays out what a message carries besides its text: files,
// stickers and embeds.
func (c *chatView) mediaChildren(m discord.Message) []layout.FlexChild {
	var children []layout.FlexChild
	if m.Poll != nil {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return c.layoutPoll(gtx, m)
		}))
	}
	// Messages laid out with components show their files inside them.
	if m.Flags&discord.IsComponentsV2 == 0 {
		for _, a := range m.Attachments {
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return c.layoutAttachment(gtx, a)
			}))
		}
	}
	for _, s := range m.Stickers {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return c.layoutSticker(gtx, s)
		}))
	}
	for _, e := range m.Embeds {
		e := discordEmbed(e)
		if p, ok := embedPreview(e); ok && mediaOnlyEmbed(e) {
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if p.video {
					return c.layoutVideo(gtx, p)
				}
				return c.layoutMedia(gtx, p.proxy, p.original, p.width, p.height, p.openURL)
			}))
			continue
		}
		// An embed is left out only when it has nothing to show: one with
		// only fields, an author, a footer or a thumbnail is drawn, as in
		// Discord.
		if embedEmpty(e) {
			continue
		}
		ei := len(children)
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return c.layoutEmbed(gtx, m, ei, e)
		}))
	}
	if len(m.Components) > 0 {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return c.layoutComponents(gtx, m)
		}))
	}
	children = append(children, c.inviteChildren(m)...)
	return children
}

// authorAvatarURL is the avatar of a message author: the one they use in the
// server, if any, or their own.
func (c *chatView) authorAvatarURL(guildID discord.GuildID, u discord.User) string {
	if guildID.IsValid() {
		if m, err := c.st.Cabinet.Member(guildID, u.ID); err == nil && m.Avatar != "" {
			return cdnSize(m.AvatarURLWithType(discord.PNGImage, guildID))
		}
	}
	return cdnSize(u.AvatarURLWithType(discord.PNGImage))
}

// blockedHidden reports whether message i is by someone the user blocked,
// and was not asked to show.
func (c *chatView) blockedHidden(i int) bool {
	m := c.messages[i]
	return !c.shownBlocked[m.ID] && m.Author.ID != c.me.ID && c.relationship(m.Author.ID) == discord.BlockedRelationship
}

// layoutBlockedRun is the line in place of the blocked messages from i on,
// which shows them when clicked, as Discord's.
func (c *chatView) layoutBlockedRun(gtx layout.Context, i int) layout.Dimensions {
	th := c.u.th
	n := 0
	for j := i; j < len(c.messages) && c.blockedHidden(j); j++ {
		n++
	}
	click := c.msgClick(c.messages[i].ID, 10)
	if click.Clicked(gtx) {
		if c.shownBlocked == nil {
			c.shownBlocked = make(map[discord.MessageID]bool)
		}
		for j := i; j < i+n; j++ {
			c.shownBlocked[c.messages[j].ID] = true
		}
	}
	text := "1 Blocked Message"
	if n > 1 {
		text = fmt.Sprintf("%d Blocked Messages", n)
	}
	return layout.Inset{Left: unit.Dp(16), Right: unit.Dp(16), Top: unit.Dp(8), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return icon(gtx, iconMenuPrivacy, 18, colorMuted) }),
			layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
			layout.Rigid(label(th, 14, colorMuted, text+" — ").Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					pointer.CursorPointer.Add(gtx.Ops)
					return label(th, 14, colorLink, "Show messages").Layout(gtx)
				})
			}),
		)
	})
}

func (c *chatView) selectable(id discord.MessageID) *widget.Selectable {
	s, ok := c.selectables[id]
	if !ok {
		s = new(widget.Selectable)
		c.selectables[id] = s
	}
	return s
}

// layoutReply is the line above a reply that quotes the message it answers,
// as on Discord: the author's avatar, their name in their role's style, their
// server tag, and the start of the message, which brightens under the
// pointer. replySpine joins it to the avatar below.
func (c *chatView) layoutReply(gtx layout.Context, ref discord.Message, hovered bool) layout.Dimensions {
	guildID := c.selChannel.GuildID
	name := c.authorName(guildID, ref)
	look := c.memberRoleLook(guildID, ref.Author.ID)
	nameColor := colorHeader
	if look.colored() {
		nameColor = rgb(uint32(look.color))
	}
	// Discord shows the name and the tag at 64% and brightens the text
	// under the pointer.
	nameColor = withAlpha(nameColor, 0xa3)
	textColor := colorText
	if hovered {
		textColor = colorHeader
	}
	// 18 high and 4 above the message, as Discord's: the 22 the avatar
	// below is lowered by, so the line from it ends just above it.
	return layout.Inset{Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return centerIn(gtx, 18, func(gtx layout.Context) layout.Dimensions {
			return c.layoutReplyLine(gtx, ref, name, look, nameColor, textColor)
		})
	})
}

// layoutCommandUsed is the line above an app's answer to a command, as
// Discord's: who used it, with their avatar, name in their role's color and
// server tag, "used", and the command as a mention.
func (c *chatView) layoutCommandUsed(gtx layout.Context, m discord.Message) layout.Dimensions {
	th := c.u.th
	guildID := c.selChannel.GuildID
	in := m.Interaction
	who := c.knownName(guildID, in.User.ID, nil)
	if who == "" {
		who = in.User.DisplayOrUsername()
	}
	look := c.memberRoleLook(guildID, in.User.ID)
	nameColor := colorHeader
	if look.colored() {
		nameColor = rgb(uint32(look.color))
	}
	nameColor = withAlpha(nameColor, 0xa3)
	cmd := "/" + in.Name
	if m.Type == discord.ContextMenuCommand {
		cmd = in.Name
	}
	return layout.Inset{Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return centerIn(gtx, 18, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return c.u.picture(gtx, c.authorAvatarURL(guildID, in.User), 16, colorFor(uint64(in.User.ID)), who, -1)
				}),
				layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return styledName(gtx, oneLine(medium(label(th, 14, nameColor, who))), in.User, look)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					pg := in.User.PrimaryGuild
					if pg == nil || !pg.Enabled || pg.Tag == "" {
						return layout.Dimensions{}
					}
					return layout.Inset{Left: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						defer paint.PushOpacity(gtx.Ops, 0.64).Pop()
						return c.guildTagChip(gtx, pg.GuildID, pg.Badge, pg.Tag)
					})
				}),
				layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
				layout.Rigid(oneLine(label(th, 14, colorMuted, tr("used"))).Layout),
				layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return rounded(gtx, colorMentionB, 3, func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Left: unit.Dp(2), Right: unit.Dp(2)}.Layout(gtx, oneLine(medium(label(th, 14, colorMention, cmd))).Layout)
					})
				}),
			)
		})
	})
}

// layoutReplyLine is what the quote of a reply shows, in a line.
func (c *chatView) layoutReplyLine(gtx layout.Context, ref discord.Message, name string, look roleLook, nameColor, textColor colorT) layout.Dimensions {
	th := c.u.th
	guildID := c.selChannel.GuildID
	snippet := strings.ReplaceAll(c.renderContent(ref), "\n", " ")
	if snippet == "" && len(ref.Attachments) > 0 {
		snippet = "Click to see attachment"
	}
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return c.u.picture(gtx, c.authorAvatarURL(guildID, ref.Author), 16, colorFor(uint64(ref.Author.ID)), name, -1)
		}),
		layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return styledName(gtx, oneLine(bold(label(th, 14, nameColor, "@"+name))), ref.Author, look)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			pg := ref.Author.PrimaryGuild
			if pg == nil || !pg.Enabled || pg.Tag == "" {
				return layout.Dimensions{}
			}
			return layout.Inset{Left: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				defer paint.PushOpacity(gtx.Ops, 0.64).Pop()
				return c.guildTagChip(gtx, pg.GuildID, pg.Badge, pg.Tag)
			})
		}),
		layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
		layout.Flexed(1, oneLine(label(th, 14, textColor, snippet)).Layout),
	)
}

// replySpine draws the curved line that joins a reply's quote to the avatar
// under it: from the avatar's middle, 36 dp left of the quote, up to the
// middle of the quote's line of height h, and right to the quote.
func replySpine(gtx layout.Context, h int) {
	w := float32(gtx.Dp(2))
	r := float32(gtx.Dp(6))
	x0 := float32(-gtx.Dp(36)) + w/2
	x1 := float32(-gtx.Dp(4))
	mid := float32(h)/2 + w/2
	bottom := float32(h + gtx.Dp(4) - gtx.Dp(2))
	var p clip.Path
	p.Begin(gtx.Ops)
	p.MoveTo(f32.Pt(x0, bottom))
	p.LineTo(f32.Pt(x0, mid+r))
	p.QuadTo(f32.Pt(x0, mid), f32.Pt(x0+r, mid))
	p.LineTo(f32.Pt(x1, mid))
	// The muted gray, half seen, is Discord's gray of the line on any theme.
	paint.FillShape(gtx.Ops, withAlpha(colorMuted, 0x80), clip.Stroke{Path: p.End(), Width: w}.Op())
}

// darker dims a color a little, for quoted text.
func darker(c colorT) colorT {
	c.R, c.G, c.B = uint8(int(c.R)*80/100), uint8(int(c.G)*80/100), uint8(int(c.B)*80/100)
	return c
}

func (c *chatView) linkClick(url string) *widget.Clickable {
	cl, ok := c.linkClicks[url]
	if !ok {
		cl = new(widget.Clickable)
		c.linkClicks[url] = cl
	}
	return cl
}

// openLink opens url in the default browser.
func openLink(url string) {
	// The render tests click without a browser to open.
	if os.Getenv("LINKCORD_RENDER") != "" {
		return
	}
	go open.Run(url)
}

// isImage reports whether an attachment is a picture that can be shown.
func isImage(a discord.Attachment) bool {
	if strings.HasPrefix(a.ContentType, "image/") {
		return true
	}
	switch strings.ToLower(path.Ext(a.Filename)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp":
		return true
	}
	return false
}

// mediaURL asks the media proxy of Discord for a picture resized to w×h
// pixels, which downloads much less than the original.
func mediaURL(proxy, original string, w, h int) string {
	u := proxy
	if parsed, err := url.Parse(original); err == nil && (strings.EqualFold(path.Ext(parsed.Path), ".gif") || parsed.Fragment == gifVideoFragment) {
		// Static proxy renditions must not replace the animated original.
		u = original
	}
	if u == "" {
		u = original
	}
	if u == "" {
		return ""
	}
	parsed, err := url.Parse(u)
	if err != nil || !discordMediaHost(parsed.Hostname()) {
		return u
	}
	q := parsed.Query()
	if strings.EqualFold(path.Ext(parsed.Path), ".gif") {
		q.Del("format")
		q.Set("animated", "true")
	}
	q.Set("width", strconv.Itoa(max(w, 1)))
	q.Set("height", strconv.Itoa(max(h, 1)))
	parsed.RawQuery = q.Encode()
	return parsed.String()
}

// layoutMedia shows a picture of w×h pixels at most 550×350, which opens
// openURL in the browser when clicked.
func (c *chatView) layoutMedia(gtx layout.Context, proxy, original string, w, h int, openURL string) layout.Dimensions {
	// As wide as the message allows, up to Discord's 550×350, so that wide
	// screenshots can be read.
	maxW, maxH := min(gtx.Constraints.Max.X, gtx.Dp(550)), gtx.Dp(350)
	if w <= 0 || h <= 0 {
		w, h = 400, 300
	}
	dw, dh := gtx.Dp(unit.Dp(w)), gtx.Dp(unit.Dp(h))
	if dw > maxW {
		dw, dh = maxW, dh*maxW/dw
	}
	if dh > maxH {
		dw, dh = dw*maxH/dh, maxH
	}
	dw, dh = max(dw, 1), max(dh, 1)
	size := image.Pt(dw, dh)
	source := mediaURL(proxy, original, dw, dh)
	if c.u.images.failed(source, max(dw, dh)) {
		return c.layoutMediaFallback(gtx, "Image", "Could not load · click to open", openURL)
	}
	cl := c.linkClick("media:" + openURL)
	if cl.Clicked(gtx) {
		c.openViewer(proxy, original, w, h, openURL, mediaURL(proxy, original, dw, dh), max(dw, dh))
	}
	return layout.Inset{Top: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return cl.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			pointer.CursorPointer.Add(gtx.Ops)
			r := image.Rectangle{Max: size}
			defer clip.UniformRRect(r, gtx.Dp(8)).Push(gtx.Ops).Pop()
			img := c.u.images.frame(gtx, mediaURL(proxy, original, dw, dh), max(dw, dh))
			if img == nil {
				paint.FillShape(gtx.Ops, colorCard, clip.Rect(r).Op())
				return layout.Dimensions{Size: size}
			}
			gtx.Constraints = layout.Exact(size)
			d := widget.Image{Src: *img, Fit: widget.Cover}.Layout(gtx)
			c.mediaDragArea(gtx, openURL, size)
			return d
		})
	})
}

func (c *chatView) layoutAttachment(gtx layout.Context, a discord.Attachment) layout.Dimensions {
	if isVoiceMessage(a) {
		return c.layoutVoiceMessage(gtx, a)
	}
	if isAudioAttachment(a) {
		return c.layoutAudioAttachment(gtx, a)
	}
	if isImage(a) {
		c.noteMediaBytes(string(a.URL), a.Size)
		return c.layoutMedia(gtx, string(a.Proxy), string(a.URL), int(a.Width), int(a.Height), string(a.URL))
	}
	if isVideo(a) {
		return c.layoutVideo(gtx, mediaPreview{
			proxy: videoPosterURL(string(a.Proxy)), openURL: string(a.URL), playURL: string(a.URL),
			width: int(a.Width), height: int(a.Height), video: true,
			title: a.Filename + " · " + formatSize(a.Size),
		})
	}
	th := c.u.th
	cl := c.linkClick(string(a.URL))
	// A text file opens to read in Linkcord; its download button saves it.
	text := isTextAttachment(a)
	dl := c.linkClick("dl:" + string(a.URL))
	if cl.Clicked(gtx) {
		if text {
			c.openTextViewer(string(a.URL), a.Filename)
		} else {
			c.saveFile(string(a.URL), a.Filename)
		}
	}
	if dl.Clicked(gtx) {
		c.saveFile(string(a.URL), a.Filename)
	}
	// What a click does, and how far a download is.
	status := formatSize(a.Size) + " · click to download"
	if text {
		status = formatSize(a.Size) + " · click to read"
	}
	statusColor := colorMuted
	if d := c.downloads[string(a.URL)]; d != nil {
		got, total, _, err, done := d.state()
		switch {
		case done && err != nil:
			status, statusColor = "Download failed · click to retry", colorRed
		case done:
			status = "Saved to Downloads · click to show"
		case total > 0:
			status = fmt.Sprintf("Downloading… %d%%", got*100/total)
		default:
			status = "Downloading… " + formatSize(uint64(got))
		}
	}
	return layout.Inset{Top: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(420))
		return cl.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			pointer.CursorPointer.Add(gtx.Ops)
			bg := colorCard
			if cl.Hovered() {
				bg = colorSelected
			}
			return rounded(gtx, bg, 6, func(gtx layout.Context) layout.Dimensions {
				return layout.UniformInset(unit.Dp(10)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions { return icon(gtx, iconAttach, 20, colorMuted) }),
						layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
								layout.Rigid(oneLine(label(th, 14, colorLink, a.Filename)).Layout),
								layout.Rigid(label(th, 12, statusColor, status).Layout),
							)
						}),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return layout.E.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								ic := iconDownload
								if d := c.downloads[string(a.URL)]; d != nil {
									if _, _, _, err, done := d.state(); done && err == nil {
										ic = iconDone
									}
								}
								return layout.Inset{Left: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									if text {
										return iconButton(gtx, dl, ic, colorText, colorHeader)
									}
									return icon(gtx, ic, 22, colorText)
								})
							})
						}),
					)
				})
			})
		})
	})
}

// layoutEmbed lays out a rich preview of a link or a bot's card: its author,
// title, formatted description, fields, picture and footer, with its color
// on the left. idx tells it from the other embeds of message m.
func (c *chatView) layoutEmbed(gtx layout.Context, m discord.Message, idx int, e discord.Embed) layout.Dimensions {
	th := c.u.th
	bar := colorSelected
	if e.Color != 0 && e.Color != discord.NullColor {
		bar = rgb(uint32(e.Color))
	}
	key := fmt.Sprintf("e%d", idx)
	cl := c.linkClick("embed:" + string(e.URL) + e.Title)
	if e.URL != "" && cl.Clicked(gtx) {
		openLink(string(e.URL))
	}
	var authorClick *widget.Clickable
	if e.Author != nil && e.Author.URL != "" {
		authorClick = c.linkClick("embed-author:" + string(e.Author.URL))
		if authorClick.Clicked(gtx) {
			openLink(string(e.Author.URL))
		}
	}
	// The small picture shows only where the embed has no media, as on
	// Discord.
	media, ok := embedPreview(e)
	hasMedia := ok && media.video || e.Image != nil
	media.video = ok && media.video
	thumb := e.Thumbnail
	if hasMedia {
		thumb = nil
	}
	var providerClick *widget.Clickable
	if p := e.Provider; p != nil && p.URL != "" {
		providerClick = c.linkClick("embed-provider:" + string(p.URL))
		if providerClick.Clicked(gtx) {
			openLink(string(p.URL))
		}
	}
	body := func(gtx layout.Context) layout.Dimensions {
		var children []layout.FlexChild
		gap := func() {
			if len(children) > 0 {
				children = append(children, layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout))
			}
		}
		// The site it is from, first, as Discord's.
		if p := e.Provider; p != nil && p.Name != "" {
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				l := oneLine(medium(label(th, 12, colorText, p.Name)))
				if providerClick == nil {
					return l.Layout(gtx)
				}
				return providerClick.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					pointer.CursorPointer.Add(gtx.Ops)
					if providerClick.Hovered() {
						l.Color = colorHeader
					}
					return l.Layout(gtx)
				})
			}))
		}
		if a := e.Author; a != nil && a.Name != "" {
			gap()
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				row := func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if a.Icon == "" {
								return layout.Dimensions{}
							}
							return layout.Inset{Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return c.u.picture(gtx, string(firstURL(a.ProxyIcon, a.Icon)), 24, colorPanel, "", -1)
							})
						}),
						layout.Flexed(1, oneLine(bold(label(th, 14, colorHeader, a.Name))).Layout),
					)
				}
				if authorClick == nil {
					return row(gtx)
				}
				return authorClick.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					pointer.CursorPointer.Add(gtx.Ops)
					return row(gtx)
				})
			}))
		}
		if e.Title != "" {
			gap()
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				col := colorHeader
				if e.URL != "" {
					col = colorLink
				}
				return cl.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					if e.URL != "" {
						pointer.CursorPointer.Add(gtx.Ops)
					}
					return bold(label(th, 16, col, e.Title)).Layout(gtx)
				})
			}))
		}
		if e.Description != "" {
			gap()
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return c.layoutText(gtx, m, key+"/d", e.Description, 14)
			}))
		}
		if len(e.Fields) > 0 {
			gap()
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return c.layoutEmbedFields(gtx, m, key, e.Fields)
			}))
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	}
	return layout.Inset{Top: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(520))
		return rounded(gtx, colorCard, 4, func(gtx layout.Context) layout.Dimensions {
			dims := layout.Inset{Left: unit.Dp(14), Right: unit.Dp(12), Top: unit.Dp(10), Bottom: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				var rows []layout.FlexChild
				// The small picture sits at the right of the text.
				rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if thumb == nil {
						return body(gtx)
					}
					return layout.Flex{Alignment: layout.Start}.Layout(gtx,
						layout.Flexed(1, body),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Left: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								px := gtx.Dp(80)
								item := discord.UnfurledMediaitem{URL: string(thumb.URL), ProxyURL: string(thumb.Proxy), Width: int(thumb.Width), Height: int(thumb.Height)}
								return c.layoutMediaItem(gtx, item, px, px)
							})
						}),
					)
				}))
				if hasMedia {
					// The picture or the video, large under the text.
					rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Top: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							if media.video {
								return c.layoutVideo(gtx, media)
							}
							img := e.Image
							return c.layoutMedia(gtx, string(img.Proxy), string(img.URL), int(img.Width), int(img.Height), string(img.URL))
						})
					}))
				}
				if f := e.Footer; f != nil && (f.Text != "" || e.Timestamp.IsValid()) {
					rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						txt := f.Text
						if e.Timestamp.IsValid() {
							if txt != "" {
								txt += " • "
							}
							txt += formatTime(e.Timestamp.Time())
						}
						return layout.Inset{Top: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									if f.Icon == "" {
										return layout.Dimensions{}
									}
									return layout.Inset{Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return c.u.picture(gtx, string(firstURL(f.ProxyIcon, f.Icon)), 20, colorPanel, "", -1)
									})
								}),
								layout.Flexed(1, label(th, 12, colorMuted, txt).Layout),
							)
						})
					}))
				}
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
			})
			paint.FillShape(gtx.Ops, bar, clip.UniformRRect(image.Rect(0, 0, gtx.Dp(4), dims.Size.Y), gtx.Dp(2)).Op(gtx.Ops))
			return dims
		})
	})
}

// firstURL returns a if it is set, else b, as for the proxied copy of an
// icon and the original.
func firstURL(a, b discord.URL) discord.URL {
	if a != "" {
		return a
	}
	return b
}

// layoutEmbedFields lays out the fields of an embed: those marked inline
// side by side, three to a row as Discord does, and the others on their own.
func (c *chatView) layoutEmbedFields(gtx layout.Context, m discord.Message, key string, fields []discord.EmbedField) layout.Dimensions {
	field := func(i int, f discord.EmbedField) layout.Widget {
		return func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Bottom: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return c.layoutText(gtx, m, fmt.Sprintf("%s/f%dn", key, i), "**"+f.Name+"**", 14)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return c.layoutText(gtx, m, fmt.Sprintf("%s/f%dv", key, i), f.Value, 14)
					}),
				)
			})
		}
	}
	var rows []layout.FlexChild
	for i := 0; i < len(fields); {
		if !fields[i].Inline {
			rows = append(rows, layout.Rigid(field(i, fields[i])))
			i++
			continue
		}
		var cols []layout.FlexChild
		for n := 0; n < 3 && i < len(fields) && fields[i].Inline; n++ {
			cols = append(cols, layout.Flexed(1, field(i, fields[i])))
			i++
		}
		for len(cols) < 3 {
			cols = append(cols, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return layout.Dimensions{} }))
		}
		rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Start}.Layout(gtx, cols...)
		}))
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
}

var (
	reUserMention    = regexp.MustCompile(`<@!?(\d+)>`)
	reRoleMention    = regexp.MustCompile(`<@&(\d+)>`)
	reChannelMention = regexp.MustCompile(`<#(\d+)>`)
	reCustomEmoji    = regexp.MustCompile(`<a?:(\w+):\d+>`)
	reTimestamp      = regexp.MustCompile(`<t:(-?\d+)(?::[tTdDfFR])?>`)
)

// renderContent turns the markup of Discord in the content of m into text.
func (c *chatView) renderContent(m discord.Message) string {
	s := m.Content
	if s == "" {
		return ""
	}
	guildID := m.GuildID
	if !guildID.IsValid() && c.selChannel != nil {
		guildID = c.selChannel.GuildID
	}
	s = reUserMention.ReplaceAllStringFunc(s, func(match string) string {
		id, _ := discord.ParseSnowflake(reUserMention.FindStringSubmatch(match)[1])
		return "@" + c.mentionName(guildID, discord.UserID(id), m)
	})
	s = reRoleMention.ReplaceAllStringFunc(s, func(match string) string {
		id, _ := discord.ParseSnowflake(reRoleMention.FindStringSubmatch(match)[1])
		if r, err := c.st.Cabinet.Role(guildID, discord.RoleID(id)); err == nil {
			return "@" + r.Name
		}
		return "@role"
	})
	s = reChannelMention.ReplaceAllStringFunc(s, func(match string) string {
		id, _ := discord.ParseSnowflake(reChannelMention.FindStringSubmatch(match)[1])
		if ch, err := c.st.Cabinet.Channel(discord.ChannelID(id)); err == nil {
			return "#" + ch.Name
		}
		return "#channel"
	})
	s = reCustomEmoji.ReplaceAllString(s, ":$1:")
	s = reTimestamp.ReplaceAllStringFunc(s, func(match string) string {
		sec, err := strconv.ParseInt(reTimestamp.FindStringSubmatch(match)[1], 10, 64)
		if err != nil {
			return match
		}
		return discordTimestamp(time.Unix(sec, 0), timestampStyle(match))
	})
	return s
}

// systemText describes messages that Discord sends on its own.
func (c *chatView) systemText(m discord.Message) string {
	name := c.authorName(c.selChannel.GuildID, m)
	switch m.Type {
	case discord.GuildMemberJoinMessage:
		return "→ " + name + " joined the server."
	case discord.ChannelPinnedMessage:
		return "📌 " + name + " pinned a message in this channel."
	case discord.CallMessage:
		return "📞 " + name + " started a call."
	case discord.RecipientAddMessage:
		return "→ " + name + " added someone to the group."
	case discord.RecipientRemoveMessage:
		return "← " + name + " left the group."
	case discord.ChannelNameChangeMessage:
		return name + " changed the channel name: " + m.Content
	case discord.NitroBoostMessage, discord.NitroTier1Message, discord.NitroTier2Message, discord.NitroTier3Message:
		return c.boostText(name, m)
	case discord.ChannelFollowAddMessage:
		return "→ " + name + tr(" added ") + m.Content + tr(" to this channel. Its most important updates will show up here.")
	case friendRequestAcceptedMessage:
		return c.friendAcceptedText(m)
	}
	if m.Content != "" {
		return name + ": " + c.renderContent(m)
	}
	return name + " performed an action Linkcord cannot display yet."
}

// friendRequestAcceptedMessage is the message a DM gets when one of the two
// accepts the other's friend request, which Discord's API documentation
// does not list (see discord-study, docs/02-messages-and-notifications.md).
const friendRequestAcceptedMessage discord.MessageType = 67

// friendAcceptedText is a friend request accepted, as Discord writes it: the
// one who did not accept is named, and the content is the note sent with
// the request, if any.
func (c *chatView) friendAcceptedText(m discord.Message) string {
	other := "User"
	if ch := c.selChannel; ch != nil && len(ch.DMRecipients) == 1 {
		other = c.dmName(*ch)
	}
	mine := m.Author.ID == c.me.ID
	note := m.Content
	switch {
	case mine && note != "":
		return "✓ " + fmt.Sprintf(tr("You accepted %s's friend request. They said: %s"), other, note)
	case mine:
		return "✓ " + fmt.Sprintf(tr("You accepted %s's friend request."), other)
	case note != "":
		return "✓ " + fmt.Sprintf(tr("%s accepted your friend request. You said: %s"), other, note)
	}
	return "✓ " + fmt.Sprintf(tr("%s accepted your friend request."), other)
}

// isBoost reports whether m is Discord's message of a member boosting the
// server.
func isBoost(m discord.Message) bool {
	switch m.Type {
	case discord.NitroBoostMessage, discord.NitroTier1Message, discord.NitroTier2Message, discord.NitroTier3Message:
		return true
	}
	return false
}

// boostText is Discord's line for a boost: who boosted, how many times (the
// content holds the count when more than one), and the level reached.
func (c *chatView) boostText(name string, m discord.Message) string {
	// Put together of translated parts: the whole is no text known.
	s := "◆ " + name + tr(" just boosted the server")
	if n, err := strconv.Atoi(strings.TrimSpace(m.Content)); err == nil && n > 1 {
		s += fmt.Sprintf(tr(" %d times"), n)
	}
	s += "!"
	level := 0
	switch m.Type {
	case discord.NitroTier1Message:
		level = 1
	case discord.NitroTier2Message:
		level = 2
	case discord.NitroTier3Message:
		level = 3
	}
	if level > 0 {
		server := tr("The server")
		if g, err := c.st.Cabinet.Guild(c.selChannel.GuildID); err == nil && g.Name != "" {
			server = g.Name
		}
		s += fmt.Sprintf(tr(" %s has achieved Level %d!"), server, level)
	}
	return s
}

// formatTime shows when a message was sent, as Discord does in Spanish.
// messageTime is the time beside a message's author: only the hour for a
// message of today, as Discord shows it, and formatTime's day otherwise.
func messageTime(t time.Time) string {
	t = t.Local()
	y1, m1, d1 := t.Date()
	y2, m2, d2 := time.Now().Date()
	if y1 == y2 && m1 == m2 && d1 == d2 {
		return clockTime(t)
	}
	return formatTime(t)
}

func formatTime(t time.Time) string {
	t = t.Local()
	now := time.Now()
	y1, m1, d1 := t.Date()
	y2, m2, d2 := now.Date()
	switch {
	case y1 == y2 && m1 == m2 && d1 == d2:
		return tr("today at") + " " + clockTime(t)
	case y1 == y2 && m1 == m2 && d1 == d2-1:
		return tr("yesterday at") + " " + clockTime(t)
	}
	return shortDate(t) + " " + clockTime(t)
}

func formatSize(n uint64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d bytes", n)
}

// botTag is the chip that marks apps and bots next to their name.
func botTag(th *material.Theme, u discord.User) layout.Widget {
	// A verified app has a check before APP, as on Discord.
	verified := (u.PublicFlags|u.Flags)&discord.VerifiedBot != 0
	return func(gtx layout.Context) layout.Dimensions {
		// As Discord's: 16 high, 4 to each side, rounded by 4, its text 12
		// and semibold.
		return rounded(gtx, colorAccent, 4, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(4), Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return centerIn(gtx, 16, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if !verified {
								return layout.Dimensions{}
							}
							return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return icon(gtx, iconCheck, 14, colorHeader)
							})
						}),
						layout.Rigid(bold(label(th, 12, colorHeader, "APP")).Layout),
					)
				})
			})
		})
	}
}

// onLine lays out w centered on the line of text line measured, with that
// line's height and baseline, for a row aligned on its baseline to keep
// icons in the middle of the text and not standing on its baseline.
func onLine(gtx layout.Context, line layout.Dimensions, w layout.Widget) layout.Dimensions {
	cgtx := gtx
	cgtx.Constraints.Min = image.Point{}
	macro := op.Record(gtx.Ops)
	d := w(cgtx)
	call := macro.Stop()
	if d.Size.X == 0 || line.Size.Y == 0 {
		call.Add(gtx.Ops)
		return d
	}
	t := op.Offset(image.Pt(0, (line.Size.Y-d.Size.Y)/2)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	t.Pop()
	return layout.Dimensions{Size: image.Pt(d.Size.X, line.Size.Y), Baseline: line.Baseline}
}

// offset moves what is drawn next by (x, y) until popped.
func offset(gtx layout.Context, x, y int) op.TransformStack {
	return op.Offset(image.Pt(x, y)).Push(gtx.Ops)
}

// listLayout lays out a list with a thin scrollbar that only shows over it.
// chatListLayout is the list of messages, with the scrollbar of Discord's
// chat: an 8 wide round thumb on a dark track beside the messages, in the
// colors of its Darker theme.
func chatListLayout(gtx layout.Context, th *material.Theme, l *widget.List, n int, w layout.ListElement) layout.Dimensions {
	ls := material.List(th, l)
	ls.AnchorStrategy = material.Occupy
	ls.Track.Color = rgb(0x0e0e10)
	ls.Track.MinorPadding, ls.Track.MajorPadding = 0, 0
	ls.Indicator.Color = rgb(0x5e616b)
	ls.Indicator.HoverColor = rgb(0x74777f)
	ls.Indicator.MinorWidth = unit.Dp(8)
	ls.Indicator.CornerRadius = unit.Dp(4)
	ls.Indicator.MajorMinLen = unit.Dp(40)
	return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return ls.Layout(gtx, n, w)
	})
}

func listLayout(gtx layout.Context, th *material.Theme, l *widget.List, n int, w layout.ListElement) layout.Dimensions {
	ls := material.List(th, l)
	ls.AnchorStrategy = material.Overlay
	ls.Indicator.Color = withAlpha(colorServers, 0xc0)
	ls.Indicator.HoverColor = colorServers
	ls.Indicator.MinorWidth = unit.Dp(6)
	return ls.Layout(gtx, n, w)
}

// embedEmpty is an embed with no part Linkcord can draw.
// discordEmbed is e as Discord's app takes it in: an article's or an
// image's thumbnail is its picture, shown large.
func discordEmbed(e discord.Embed) discord.Embed {
	if (e.Type == discord.ArticleEmbed || e.Type == discord.ImageEmbed) && e.Thumbnail != nil && e.Image == nil {
		t := *e.Thumbnail
		e.Image = &discord.EmbedImage{URL: t.URL, Proxy: t.Proxy, Width: t.Width, Height: t.Height}
		e.Thumbnail = nil
	}
	return e
}

// mediaOnlyEmbed reports whether e is only a picture or a video, shown
// without a card as Discord does: a GIF, or media with no title or author
// that is not a bot's embed.
func mediaOnlyEmbed(e discord.Embed) bool {
	if e.Type == discord.GIFVEmbed || e.Type == discord.ImageEmbed {
		return true
	}
	return e.Type != discord.NormalEmbed && e.Title == "" && (e.Author == nil || e.Author.Name == "")
}

func embedEmpty(e discord.Embed) bool {
	return e.Title == "" && e.Description == "" && e.Image == nil && len(e.Fields) == 0 &&
		(e.Author == nil || e.Author.Name == "") && (e.Footer == nil || e.Footer.Text == "") &&
		e.Thumbnail == nil && !e.Timestamp.IsValid()
}
