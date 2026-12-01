package gui

import (
	"fmt"
	"image"
	"math"

	"gioui.org/f32"

	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"github.com/ayn2op/arikawa/v3/api"
	"github.com/ayn2op/arikawa/v3/discord"
)

// pinGlyph is a pushpin, leaning as Discord's, drawn in px.
func pinGlyph(gtx layout.Context, fg, _ colorT, px int) {
	k := float32(px) / 24
	defer op.Affine(f32.Affine2D{}.Rotate(f32.Pt(12*k, 12*k), math.Pi/4)).Push(gtx.Ops).Pop()
	shape := func(pts ...f32.Point) {
		var p clip.Path
		p.Begin(gtx.Ops)
		p.MoveTo(pts[0].Mul(k))
		for _, q := range pts[1:] {
			p.LineTo(q.Mul(k))
		}
		p.Close()
		paint.FillShape(gtx.Ops, fg, clip.Outline{Path: p.End()}.Op())
	}
	// The cap, the body narrowing up to it, the collar and the needle.
	shape(f32.Pt(7.5, 2), f32.Pt(16.5, 2), f32.Pt(16.5, 4.5), f32.Pt(7.5, 4.5))
	shape(f32.Pt(9, 4.5), f32.Pt(15, 4.5), f32.Pt(16, 12), f32.Pt(8, 12))
	shape(f32.Pt(5, 12), f32.Pt(19, 12), f32.Pt(19, 14.5), f32.Pt(5, 14.5))
	shape(f32.Pt(11.2, 14.5), f32.Pt(12.8, 14.5), f32.Pt(12.4, 22.5), f32.Pt(11.6, 22.5))
}

// permissionPinMessages is Pin Messages, which Discord split from Manage
// Messages.
const permissionPinMessages discord.Permissions = 1 << 51

// pinsView is the list of the pinned messages of the open channel, opened
// from the header as on Discord.
type pinsView struct {
	btn, popup    widget.Clickable
	open, loading bool
	channel       discord.ChannelID
	msgs          []discord.Message
	err           string
	list          widget.List
	clicks        map[discord.MessageID]*widget.Clickable
	bg            int
}

// canPin reports whether the user may pin in the open channel: anyone in a
// direct message, else with Pin Messages or Manage Messages.
func (c *chatView) canPin() bool {
	ch := c.selChannel
	if ch == nil {
		return false
	}
	if !ch.GuildID.IsValid() {
		return true
	}
	return c.can(ch.ID, permissionPinMessages) || c.can(ch.ID, discord.PermissionManageMessages)
}

// togglePin pins m, or unpins it if pinned.
func (c *chatView) togglePin(m discord.Message) {
	method, done := "PUT", "Message pinned"
	if m.Pinned {
		method, done = "DELETE", "Message unpinned"
	}
	chID := m.ChannelID
	go func() {
		err := c.st.Client.FastRequest(method, api.EndpointChannels+chID.String()+"/messages/pins/"+m.ID.String())
		c.u.post(func() {
			if err != nil {
				c.showNotice("Could not pin: " + err.Error())
				return
			}
			c.showNotice(done)
			if i := c.messageIndex(m.ID); i >= 0 {
				c.messages[i].Pinned = !m.Pinned
			}
			if c.pins.open && c.pins.channel == chID {
				c.fetchPins(chID)
			}
		})
	}()
}

// fetchPins loads the pinned messages of chID, the newest first.
func (c *chatView) fetchPins(chID discord.ChannelID) {
	p := &c.pins
	p.loading, p.err, p.channel = true, "", chID
	go func() {
		res, err := c.st.Client.RequestJSON[struct {
			Items []struct {
				Message discord.Message `json:"message"`
			} `json:"items"`
		}]("GET", api.EndpointChannels+chID.String()+"/messages/pins?limit=50")
		c.u.post(func() {
			if p.channel != chID {
				return
			}
			p.loading = false
			if err != nil {
				p.err = "Could not load the pinned messages: " + err.Error()
				return
			}
			p.msgs = p.msgs[:0]
			for _, it := range res.Items {
				p.msgs = append(p.msgs, it.Message)
			}
		})
	}()
}

// layoutPinsButton is the header's button to the pinned messages.
func (c *chatView) layoutPinsButton(gtx layout.Context) layout.Dimensions {
	p := &c.pins
	ch := c.selChannel
	if ch == nil {
		return layout.Dimensions{}
	}
	if p.btn.Clicked(gtx) {
		p.open = !p.open
		if p.open {
			c.inbox.open = false
			p.msgs = nil
			p.list.Position = layout.Position{}
			c.fetchPins(ch.ID)
		}
	}
	if p.open && p.channel != ch.ID {
		p.open = false
	}
	col := colorMuted
	if p.open {
		col = colorHeader
	}
	_ = col
	return glyphButton(gtx, &p.btn, p.open, pinGlyph, colorChat)
}

// layoutPins draws the pinned messages under the header, at the right.
func (c *chatView) layoutPins(gtx layout.Context) {
	p := &c.pins
	if !p.open || c.viewerOnly {
		return
	}
	paneX, paneW := c.comp.paneX, c.comp.paneW
	if paneW <= 0 {
		paneX, paneW = 0, gtx.Constraints.Max.X
	}
	// A press below the header closes it; the header's buttons toggle it
	// themselves.
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &p.bg, Kinds: pointer.Press})
		if !ok {
			break
		}
		if e, ok := ev.(pointer.Event); ok && e.Position.Y >= float32(gtx.Dp(48)) {
			p.open = false
			return
		}
	}
	area := clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops)
	pass := pointer.PassOp{}.Push(gtx.Ops)
	event.Op(gtx.Ops, &p.bg)
	pass.Pop()
	area.Pop()
	if p.clicks == nil {
		p.clicks = map[discord.MessageID]*widget.Clickable{}
	}
	for _, m := range p.msgs {
		if cl := p.clicks[m.ID]; cl != nil && cl.Clicked(gtx) {
			p.open = false
			id := m.ID
			c.u.post(func() { c.jumpToMessage(id) })
			return
		}
	}
	margin := gtx.Dp(8)
	w := min(gtx.Dp(420), gtx.Constraints.Max.X-2*margin)
	h := min(gtx.Dp(560), gtx.Constraints.Max.Y-gtx.Dp(44)-margin)
	if w <= 0 || h <= 0 {
		return
	}
	x := max(paneX+paneW-w-margin, margin)
	pgtx := gtx
	pgtx.Constraints = layout.Exact(image.Pt(w, h))
	macro := op.Record(gtx.Ops)
	dims := rounded(pgtx, colorMenu, 8, c.layoutPinsPopup)
	call := macro.Stop()
	t := op.Offset(image.Pt(x, gtx.Dp(44))).Push(gtx.Ops)
	solid(gtx, &p.popup, dims)
	call.Add(gtx.Ops)
	t.Pop()
}

func (c *chatView) layoutPinsPopup(gtx layout.Context) layout.Dimensions {
	th := c.u.th
	p := &c.pins
	gtx.Constraints.Min = gtx.Constraints.Max
	p.list.Axis = layout.Vertical
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(16), Right: unit.Dp(12), Top: unit.Dp(12), Bottom: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						px := gtx.Dp(22)
						pinGlyph(gtx, colorHeader, colorMenu, px)
						return layout.Dimensions{Size: image.Pt(px, px)}
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
					layout.Flexed(1, oneLine(bold(label(th, 18, colorHeader, "Pinned Messages"))).Layout),
				)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			paint.FillShape(gtx.Ops, colorServers, clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, gtx.Dp(1))}.Op())
			return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, gtx.Dp(1))}
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			n := len(p.msgs)
			extra := 0
			if n == 0 || p.loading || p.err != "" {
				extra = 1
			}
			return listLayout(gtx, th, &p.list, n+extra, func(gtx layout.Context, i int) layout.Dimensions {
				if i == n {
					return layout.UniformInset(unit.Dp(16)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						switch {
						case p.err != "":
							return label(th, 14, colorRed, p.err).Layout(gtx)
						case p.loading:
							return label(th, 14, colorMuted, "Loading…").Layout(gtx)
						}
						return label(th, 14, colorMuted, "This channel has no pinned messages yet.").Layout(gtx)
					})
				}
				return c.layoutPinnedEntry(gtx, p.msgs[i])
			})
		}),
	)
}

// layoutPinnedEntry is one pinned message: who sent it, when, and its
// text. A click shows it in the channel.
func (c *chatView) layoutPinnedEntry(gtx layout.Context, m discord.Message) layout.Dimensions {
	th := c.u.th
	cl := clickOf(c.pins.clicks, m.ID)
	guildID := discord.NullGuildID
	if ch := c.selChannel; ch != nil {
		guildID = ch.GuildID
	}
	name := c.memberName(guildID, m.Author.ID, nil)
	if name == "" {
		name = m.Author.DisplayOrUsername()
	}
	text := searchMarkup.Replace(c.renderContent(m))
	if text == "" && len(m.Attachments) > 0 {
		text = fmt.Sprintf("%d attachment%s", len(m.Attachments), plural(len(m.Attachments)))
	}
	return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return cl.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			pointer.CursorPointer.Add(gtx.Ops)
			bg := colorChat
			if cl.Hovered() {
				bg = colorHover
			}
			return rounded(gtx, bg, 8, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return layout.UniformInset(unit.Dp(10)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Alignment: layout.Start}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return c.u.picture(gtx, c.authorAvatarURL(guildID, m.Author), 32, colorFor(uint64(m.Author.ID)), name, -1)
						}),
						layout.Rigid(layout.Spacer{Width: unit.Dp(10)}.Layout),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
										layout.Rigid(oneLine(bold(label(th, 15, colorHeader, name))).Layout),
										layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
										layout.Rigid(oneLine(label(th, 11, colorMuted, formatTime(m.Timestamp.Time()))).Layout),
									)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									l := label(th, 14, colorText, text)
									l.MaxLines, l.Truncator = 6, "…"
									return l.Layout(gtx)
								}),
							)
						}),
					)
				})
			})
		})
	})
}
