package gui

import (
	"image"
	"strconv"
	"strings"
	"time"

	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"github.com/ayn2op/arikawa/v3/discord"
)

// As Discord's stream preview popout: shown 150 ms after the pointer comes
// onto the row of who streams (its 100 ms, and 50 more before it opens),
// and gone 175 ms after the pointer left the row and the card.
const (
	liveShowDelay = 150 * time.Millisecond
	liveHideDelay = 175 * time.Millisecond
)

// liveHover is the card of a stream, Discord's stream preview popout, beside
// the row of who streams in the channel list.
type liveHover struct {
	// vs is the stream shown, while shown, in the server guild.
	vs    discord.VoiceState
	guild discord.GuildID
	shown bool
	// origin is the top left of the row of the stream shown, in the
	// window, and rowW its width.
	origin image.Point
	rowW   int
	// over is the row of who streams under the pointer, as the rows found
	// it this frame (overNow), since overSince.
	over      discord.VoiceState
	overGuild discord.GuildID
	overAt    image.Point
	overW     int
	overSince time.Time
	overNow   bool
	// left is when the pointer left the row and the card; zero while on
	// either.
	left   time.Time
	onCard bool
	// quiet is who was clicked: their card does not open again until the
	// pointer leaves their row.
	quiet discord.UserID
	// watch is the button, preview the picture, which watch the stream.
	watch, preview widget.Clickable
	card           bool
	// rows follow the pointer over the rows of who streams, to know where
	// those rows are.
	rows map[discord.UserID]*liveRow
	// pending is a stream to watch once the voice channel joined for it is
	// joined, until pendingUntil.
	pending      discord.VoiceState
	pendingUntil time.Time
}

// liveRow is where the pointer was last in a row of who streams.
type liveRow struct{ at image.Point }

func (h *liveHover) hide() {
	h.shown, h.onCard, h.left = false, false, time.Time{}
}

// liveAction is what the card's button does, or why it does nothing.
type liveAction int

const (
	liveWatch liveAction = iota
	liveSelf
	liveWatching
	liveFull
	liveNoPermission
)

func (a liveAction) String() string {
	switch a {
	case liveSelf:
		return "You're Streaming!"
	case liveWatching:
		return "Watching Stream"
	case liveFull:
		return "Channel is full"
	case liveNoPermission:
		return "No permission"
	}
	return "Watch Stream"
}

// liveActionOf is what watching vs's stream from the channel list would do.
func (c *chatView) liveActionOf(vs discord.VoiceState) liveAction {
	switch {
	case vs.UserID == c.me.ID:
		return liveSelf
	case c.watching(vs.UserID):
		return liveWatching
	case c.u.voiceChannel() == vs.ChannelID || c.demo:
		return liveWatch
	}
	if !c.can(vs.ChannelID, discord.PermissionConnect) {
		return liveNoPermission
	}
	ch, err := c.st.Cabinet.Channel(vs.ChannelID)
	if err == nil && ch.VoiceUserLimit > 0 && !c.can(ch.ID, discord.PermissionMoveMembers) {
		states, _ := c.st.Cabinet.VoiceStates(ch.GuildID)
		n := 0
		for _, s := range states {
			if s.ChannelID == ch.ID {
				n++
			}
		}
		if n >= int(ch.VoiceUserLimit) {
			return liveFull
		}
	}
	return liveWatch
}

// trackLiveRow follows the pointer over r, the row of someone in voice laid
// out size big, for the card of their stream to open beside it.
func (c *chatView) trackLiveRow(gtx layout.Context, r channelRow, size image.Point, hovered bool) {
	if !r.live {
		return
	}
	h := &c.live
	if h.rows == nil {
		h.rows = make(map[discord.UserID]*liveRow)
	}
	lr := h.rows[r.user]
	if lr == nil {
		lr = new(liveRow)
		h.rows[r.user] = lr
	}
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: lr, Kinds: pointer.Enter | pointer.Move | pointer.Leave})
		if !ok {
			break
		}
		if e, ok := ev.(pointer.Event); ok {
			lr.at = e.Position.Round()
		}
	}
	area := clip.Rect{Max: size}.Push(gtx.Ops)
	pass := pointer.PassOp{}.Push(gtx.Ops)
	event.Op(gtx.Ops, lr)
	pass.Pop()
	area.Pop()
	vs := r.vs
	if !vs.GuildID.IsValid() {
		vs.GuildID = r.ch.GuildID
	}
	if !hovered {
		if h.quiet == r.user {
			h.quiet = 0
		}
		// Shown in the list: its preview is loaded now, to be there at
		// once when hovered.
		if url := c.previewFor(c.streamKeyOf(vs)); url != "" && c.previewPx > 0 {
			c.u.images.get(url, c.previewPx)
		}
		return
	}
	if h.quiet == r.user {
		return
	}
	if !h.overNow && h.over.UserID != r.user {
		h.overSince = gtx.Now
	}
	h.over, h.overGuild, h.overNow = vs, r.ch.GuildID, true
	// The pointer in the window, less where it is in the row.
	h.overAt, h.overW = c.pointerAt.Sub(lr.at), size.X
}

// voiceRowClicked is a click on id's row in the channel list, clicked n
// times in a row: their profile, as Discord; clicked twice on who
// streams, their stream.
func (c *chatView) voiceRowClicked(id discord.UserID, n int) {
	for _, r := range c.rows {
		if r.kind != rowVoiceMember || r.user != id {
			continue
		}
		h := &c.live
		if h.vs.UserID == id {
			h.hide()
		}
		h.quiet = id
		if n >= 2 {
			if r.live {
				c.profile = nil
				vs := r.vs
				if !vs.GuildID.IsValid() {
					vs.GuildID = r.ch.GuildID
				}
				c.watchFromList(vs)
			}
			return
		}
		c.openProfile(c.voiceUser(r), r.ch.GuildID)
		return
	}
}

// watchFromList watches vs's stream from the channel list: in its channel at
// once, else once that is joined; then the call shows with the stream big.
func (c *chatView) watchFromList(vs discord.VoiceState) {
	h := &c.live
	h.hide()
	ch, err := c.st.Cabinet.Channel(vs.ChannelID)
	if err != nil {
		return
	}
	if c.u.voiceChannel() == vs.ChannelID {
		c.watchInCall(*ch, vs)
		return
	}
	if err := c.joinable(*ch); err != nil {
		// Says why.
		c.joinVoice(*ch)
		return
	}
	c.joinVoice(*ch)
	h.pending, h.pendingUntil = vs, time.Now().Add(20*time.Second)
}

// watchInCall watches vs's stream, unless watched or the user's own, and
// shows the call with it big.
func (c *chatView) watchInCall(ch discord.Channel, vs discord.VoiceState) {
	if vs.UserID != c.me.ID && !c.watching(vs.UserID) {
		c.startWatching(vs)
	}
	c.openCall(ch)
	c.call.focus, c.call.focusStream = vs.UserID, true
}

// updatePendingWatch watches the stream waited for once its channel is
// joined.
func (c *chatView) updatePendingWatch(gtx layout.Context) {
	h := &c.live
	vs := h.pending
	if !vs.UserID.IsValid() {
		return
	}
	if gtx.Now.After(h.pendingUntil) {
		h.pending = discord.VoiceState{}
		return
	}
	if st := c.u.voiceStatus(); !st.Joined || st.ChannelID != vs.ChannelID {
		gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(100 * time.Millisecond)})
		return
	}
	h.pending = discord.VoiceState{}
	ch, err := c.st.Cabinet.Channel(vs.ChannelID)
	if err != nil {
		return
	}
	// The stream as it is now: it may have ended meanwhile.
	if cur, err := c.st.Cabinet.VoiceState(ch.GuildID, vs.UserID); err == nil {
		if cur.ChannelID != ch.ID || !cur.SelfStream {
			return
		}
		vs = *cur
	}
	c.watchInCall(*ch, vs)
}

// connectedAt is when vs's user came into their channel, if Discord said.
func connectedAt(vs discord.VoiceState) (time.Time, bool) {
	n, err := strconv.ParseFloat(strings.Trim(string(vs.ConnectedAt), `"`), 64)
	switch {
	case err != nil || n <= 0:
		return time.Time{}, false
	case n > 1e12:
		return time.UnixMilli(int64(n)), true
	}
	return time.Unix(int64(n), 0), true
}

// clockText is d as a clock: 4:05, or 1:04:05 past an hour.
func clockText(d time.Duration) string {
	d = max(d, 0)
	h, m, s := int(d.Hours()), int(d.Minutes())%60, int(d.Seconds())%60
	if h > 0 {
		return strconv.Itoa(h) + ":" + pad2(m) + ":" + pad2(s)
	}
	return strconv.Itoa(m) + ":" + pad2(s)
}

func pad2(n int) string {
	if n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

// whiteOver is bg under white of alpha a, as a color.
func whiteOver(bg colorT, a uint8) colorT {
	mix := func(v uint8) uint8 { return uint8((int(v)*(255-int(a)) + 255*int(a) + 127) / 255) }
	return colorT{R: mix(bg.R), G: mix(bg.G), B: mix(bg.B), A: 0xff}
}

// layoutLiveHover draws the card of the stream whose streamer's row is
// hovered, beside the row, as Discord's stream preview popout.
func (c *chatView) layoutLiveHover(gtx layout.Context) {
	h := &c.live
	c.updatePendingWatch(gtx)
	now := gtx.Now
	overNow := h.overNow
	h.overNow = false
	if !overNow {
		h.over = discord.VoiceState{}
	}
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &h.card, Kinds: pointer.Enter | pointer.Move | pointer.Leave})
		if !ok {
			break
		}
		if e, ok := ev.(pointer.Event); ok {
			h.onCard = h.shown && e.Kind != pointer.Leave
		}
	}
	// Another's row hovered long enough opens their card.
	if overNow && (!h.shown || h.vs.UserID != h.over.UserID) {
		if at := h.overSince.Add(liveShowDelay); now.Before(at) {
			gtx.Execute(op.InvalidateCmd{At: at})
		} else {
			if h.vs.UserID != h.over.UserID || !h.shown {
				c.trackStreamPreview(h.over.UserID)
				h.watch, h.preview = widget.Clickable{}, widget.Clickable{}
				h.onCard = false
			}
			h.vs, h.guild, h.shown, h.left = h.over, h.overGuild, true, time.Time{}
		}
	}
	if !h.shown {
		return
	}
	onRow := overNow && h.over.UserID == h.vs.UserID
	if onRow {
		// Where the row is now, as the list scrolls.
		h.origin, h.rowW = h.overAt, h.overW
	}
	// The stream as it is now; gone once it ends.
	if vs, err := c.st.Cabinet.VoiceState(h.guild, h.vs.UserID); err == nil {
		if !vs.SelfStream || vs.ChannelID != h.vs.ChannelID {
			h.hide()
			return
		}
		h.vs = *vs
		if !h.vs.GuildID.IsValid() {
			h.vs.GuildID = h.guild
		}
	}
	if onRow || h.onCard || h.watch.Pressed() || h.preview.Pressed() {
		h.left = time.Time{}
	} else {
		if h.left.IsZero() {
			h.left = now
		}
		at := h.left.Add(liveHideDelay)
		if !now.Before(at) {
			h.hide()
			return
		}
		gtx.Execute(op.InvalidateCmd{At: at})
	}
	act := c.liveActionOf(h.vs)
	watch := false
	if h.watch.Clicked(gtx) {
		watch = true
	}
	if h.preview.Clicked(gtx) {
		watch = true
	}
	if watch && act == liveWatch {
		c.watchFromList(h.vs)
		return
	}

	w := gtx.Dp(280)
	cgtx := gtx
	cgtx.Constraints = layout.Constraints{Min: image.Pt(w, 0), Max: image.Pt(w, gtx.Constraints.Max.Y)}
	macro := op.Record(gtx.Ops)
	dims := c.layoutStreamPopout(cgtx, act)
	call := macro.Stop()

	// Right of the row, 17 from it, top aligned; on its left where the
	// window has no room, and moved in to stay in the window.
	win := gtx.Constraints.Max
	gap, margin := gtx.Dp(17), gtx.Dp(8)
	x := h.origin.X + h.rowW + gap
	if x+dims.Size.X > win.X-margin {
		x = h.origin.X - gap - dims.Size.X
	}
	x = max(min(x, win.X-margin-dims.Size.X), margin)
	y := max(min(h.origin.Y, win.Y-margin-dims.Size.Y), margin)
	t := op.Offset(image.Pt(x, y)).Push(gtx.Ops)
	solid(gtx, h, dims)
	call.Add(gtx.Ops)
	// Over what is drawn, passing the pointer on, to know it is on the
	// card.
	area := clip.Rect{Max: dims.Size}.Push(gtx.Ops)
	pass := pointer.PassOp{}.Push(gtx.Ops)
	event.Op(gtx.Ops, &h.card)
	pass.Pop()
	area.Pop()
	t.Pop()
}

// layoutStreamPopout is the card of the stream c.live shows, as Discord's:
// who streams, and how long they have been in the channel, over the
// stream's preview and the button to watch it.
func (c *chatView) layoutStreamPopout(gtx layout.Context, act liveAction) layout.Dimensions {
	h := &c.live
	th := c.u.th
	vs := h.vs
	w := gtx.Constraints.Max.X
	headerBg := whiteOver(colorCard, 0x0a)
	name := c.memberName(h.guild, vs.UserID, vs.Member)
	user := c.voiceUser(channelRow{ch: discord.Channel{GuildID: h.guild}, user: vs.UserID, label: name})
	since, timed := connectedAt(vs)

	macro := op.Record(gtx.Ops)
	content := layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		// The header: who streams, on a lighter band.
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Background{}.Layout(gtx,
				func(gtx layout.Context) layout.Dimensions {
					size := gtx.Constraints.Min
					paint.FillShape(gtx.Ops, headerBg, clip.Rect{Max: size}.Op())
					return layout.Dimensions{Size: size}
				},
				func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					return layout.Inset{Top: unit.Dp(12), Bottom: unit.Dp(12), Left: unit.Dp(16), Right: unit.Dp(16)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return c.avatarStatus(gtx, user, h.guild, 32, headerBg)
							}),
							layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								rows := []layout.FlexChild{
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										m := discord.Member{User: user}
										return c.layoutMemberName(gtx, &m, h.guild, medium(label(th, 14, colorHeader, name)), roleLook{})
									}),
								}
								if timed {
									gtx.Execute(op.InvalidateCmd{At: gtx.Now.Truncate(time.Second).Add(time.Second)})
									rows = append(rows, layout.Rigid(label(th, 12, colorPositive, clockText(gtx.Now.Sub(since))).Layout))
								}
								return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
							}),
						)
					})
				},
			)
		}),
		// The stream: its preview, and the button.
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.UniformInset(unit.Dp(16)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Flexed(1, oneLine(medium(label(th, 12, colorMuted, "Streaming Now"))).Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions { return livePill(gtx, th) }),
						)
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return c.layoutPopoutPreview(gtx, act)
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return c.layoutLiveButton(gtx, act)
					}),
				)
			})
		}),
	)
	call := macro.Stop()

	size := image.Pt(w, content.Size.Y)
	radius := gtx.Dp(12)
	rr := clip.UniformRRect(image.Rectangle{Max: size}, radius)
	paint.FillShape(gtx.Ops, colorCard, rr.Op(gtx.Ops))
	st := rr.Push(gtx.Ops)
	call.Add(gtx.Ops)
	st.Pop()
	// A line of 12% white just inside the edge: twice as wide on it, cut
	// to the card.
	border := clip.Stroke{Path: rr.Path(gtx.Ops), Width: float32(2 * max(gtx.Dp(1), 1))}.Op()
	st = rr.Push(gtx.Ops)
	paint.FillShape(gtx.Ops, withAlpha(rgb(0xffffff), 0x1f), border)
	st.Pop()
	return layout.Dimensions{Size: size}
}

// layoutPopoutPreview is the preview of the stream of the card, 142 high,
// fitted inside, darkened under the pointer, where a click watches it.
func (c *chatView) layoutPopoutPreview(gtx layout.Context, act liveAction) layout.Dimensions {
	h := &c.live
	th := c.u.th
	size := image.Pt(gtx.Constraints.Max.X, gtx.Dp(142))
	rr := clip.UniformRRect(image.Rectangle{Max: size}, gtx.Dp(8))
	st := rr.Push(gtx.Ops)
	defer st.Pop()
	paint.FillShape(gtx.Ops, rgb(0x000000), clip.Rect{Max: size}.Op())
	c.previewPx = size.X
	sgtx := gtx
	sgtx.Constraints = layout.Exact(size)
	note := func(txt string) {
		layout.Center.Layout(sgtx, func(gtx layout.Context) layout.Dimensions {
			return layout.UniformInset(unit.Dp(16)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				l := medium(label(th, 14, colorText, txt))
				l.Alignment = text.Middle
				return l.Layout(gtx)
			})
		})
	}
	switch url := c.previewFor(c.streamKeyOf(h.vs)); {
	case act == liveNoPermission:
		note("No permission")
	case url == "":
		note("Stream just started. Get in here!")
	default:
		if img := c.u.images.frame(gtx, url, size.X); img != nil {
			widget.Image{Src: *img, Fit: widget.Contain, Position: layout.Center}.Layout(sgtx)
		}
	}
	if act != liveWatch {
		return layout.Dimensions{Size: size}
	}
	h.preview.Layout(sgtx, func(gtx layout.Context) layout.Dimensions {
		pointer.CursorPointer.Add(gtx.Ops)
		return layout.Dimensions{Size: size}
	})
	if h.preview.Hovered() {
		paint.FillShape(gtx.Ops, withAlpha(rgb(0x000000), 0x99), clip.Rect{Max: size}.Op())
	}
	return layout.Dimensions{Size: size}
}

// layoutLiveButton is the card's green button, as wide as the card: watching
// the stream, or, faded, why it cannot.
func (c *chatView) layoutLiveButton(gtx layout.Context, act liveAction) layout.Dimensions {
	h := &c.live
	th := c.u.th
	size := image.Pt(gtx.Constraints.Max.X, gtx.Dp(32))
	draw := func(gtx layout.Context, hovered bool) layout.Dimensions {
		bg := colorGreenButton
		if hovered {
			bg = lighten(bg)
		}
		paint.FillShape(gtx.Ops, bg, clip.UniformRRect(image.Rectangle{Max: size}, gtx.Dp(8)).Op(gtx.Ops))
		bgtx := gtx
		bgtx.Constraints = layout.Exact(size)
		layout.Center.Layout(bgtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min = image.Point{}
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return dcIconScreenArrow.Layout(gtx, 16, colorHeader)
				}),
				layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
				layout.Rigid(oneLine(medium(label(th, 14, colorHeader, act.String()))).Layout),
			)
		})
		return layout.Dimensions{Size: size}
	}
	if act != liveWatch {
		defer paint.PushOpacity(gtx.Ops, 0.5).Pop()
		return draw(gtx, false)
	}
	bgtx := gtx
	bgtx.Constraints = layout.Exact(size)
	return h.watch.Layout(bgtx, func(gtx layout.Context) layout.Dimensions {
		pointer.CursorPointer.Add(gtx.Ops)
		return draw(gtx, h.watch.Hovered())
	})
}
