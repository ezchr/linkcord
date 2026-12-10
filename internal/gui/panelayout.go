package gui

import (
	"image"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget/material"
)

// paneLayout is where the user put each bar of the window: the server list
// left, right, top or bottom; the channels left or right; the members right
// or left; the user panel at the bottom or the top of the channels. Empty is
// the default, as on Discord.
type paneLayout struct {
	Servers   string `json:"servers,omitempty"`
	Channels  string `json:"channels,omitempty"`
	Members   string `json:"members,omitempty"`
	UserPanel string `json:"userPanel,omitempty"`
}

const (
	placeLeft   = "left"
	placeRight  = "right"
	placeTop    = "top"
	placeBottom = "bottom"
)

// normal is l with every place known, the default for those that are not.
func (l paneLayout) normal() paneLayout {
	pick := func(v, def string, ok ...string) string {
		for _, o := range ok {
			if v == o {
				return v
			}
		}
		return def
	}
	return paneLayout{
		Servers:   pick(l.Servers, placeLeft, placeLeft, placeRight, placeTop, placeBottom),
		Channels:  pick(l.Channels, placeLeft, placeLeft, placeRight),
		Members:   pick(l.Members, placeRight, placeLeft, placeRight),
		UserPanel: pick(l.UserPanel, placeBottom, placeBottom, placeTop),
	}
}

// saved is l as kept in the settings: the default places left out.
func (l paneLayout) saved() paneLayout {
	l = l.normal()
	def := paneLayout{}.normal()
	if l.Servers == def.Servers {
		l.Servers = ""
	}
	if l.Channels == def.Channels {
		l.Channels = ""
	}
	if l.Members == def.Members {
		l.Members = ""
	}
	if l.UserPanel == def.UserPanel {
		l.UserPanel = ""
	}
	return l
}

// serversAcross reports whether the server list is a strip across the
// window, at its top or bottom.
func (l paneLayout) serversAcross() bool {
	l = l.normal()
	return l.Servers == placeTop || l.Servers == placeBottom
}

type paneKind int

const (
	paneServers paneKind = iota
	paneChannels
	paneChat
	// paneSide is the member list, or the results of a search in its place.
	paneSide
)

// columnOrder is the columns from left to right. The server list is the
// outermost on its side, then the channels, then the members, by the chat.
// side is whether the member list shows.
func columnOrder(l paneLayout, side bool) []paneKind {
	l = l.normal()
	var left, right []paneKind
	add := func(k paneKind, place string) {
		if place == placeLeft {
			left = append(left, k)
		} else {
			// The right side is listed from the chat outwards, and turned.
			right = append([]paneKind{k}, right...)
		}
	}
	if !l.serversAcross() {
		add(paneServers, l.Servers)
	}
	add(paneChannels, l.Channels)
	if side {
		add(paneSide, l.Members)
	}
	out := append(left, paneChat)
	return append(out, right...)
}

// paneRects are where each column is in the window. A column not shown is
// empty.
type paneRects struct {
	servers, channels, chat, side image.Rectangle
}

// placePanes lays the columns out in area: the server list serverW wide, or
// tall as a strip across, the channels channelW and the side sideW wide, the
// chat the rest.
func placePanes(l paneLayout, area image.Rectangle, serverW, channelW, sideW int, side bool) paneRects {
	l = l.normal()
	var r paneRects
	row := area
	if l.serversAcross() {
		h := min(serverW, area.Dy())
		if l.Servers == placeTop {
			r.servers = image.Rect(area.Min.X, area.Min.Y, area.Max.X, area.Min.Y+h)
			row.Min.Y += h
		} else {
			r.servers = image.Rect(area.Min.X, area.Max.Y-h, area.Max.X, area.Max.Y)
			row.Max.Y -= h
		}
	}
	widths := map[paneKind]int{paneServers: serverW, paneChannels: channelW, paneSide: sideW}
	order := columnOrder(l, side)
	fixed := 0
	for _, k := range order {
		fixed += widths[k]
	}
	widths[paneChat] = max(row.Dx()-fixed, 0)
	x := row.Min.X
	for _, k := range order {
		w := min(widths[k], max(row.Max.X-x, 0))
		rect := image.Rect(x, row.Min.Y, x+w, row.Max.Y)
		switch k {
		case paneServers:
			r.servers = rect
		case paneChannels:
			r.channels = rect
		case paneChat:
			r.chat = rect
		case paneSide:
			r.side = rect
		}
		x += w
	}
	return r
}

// layout returns the bars' places the user chose.
func (c *chatView) paneLayout() paneLayout { return c.u.appearance.Layout.normal() }

// serversAcross reports whether the server list is a strip across.
func (c *chatView) serversAcross() bool { return c.u.appearance.Layout.serversAcross() }

// across turns r, a rectangle of the server column, into the strip across:
// what is down the column goes along the strip.
func (c *chatView) across(r image.Rectangle) image.Rectangle {
	if !c.serversAcross() {
		return r
	}
	return image.Rect(r.Min.Y, r.Min.X, r.Max.Y, r.Max.X)
}

// along is the coordinate of p along the server list: down the column, or
// along the strip.
func (c *chatView) along(p f32.Point) float32 {
	if c.serversAcross() {
		return p.X
	}
	return p.Y
}

// updateGuildWheel scrolls the server strip with the wheel turned up and
// down: Gio scrolls a list across only with a sideways wheel, or with
// Shift. It takes what the list leaves, so it goes before the list. It also
// notes whether the pointer is over the strip, for its bar to show.
func (c *chatView) updateGuildWheel(gtx layout.Context) {
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &c.guildWheel, Kinds: pointer.Scroll | pointer.Enter | pointer.Leave, ScrollY: pointer.ScrollRange{Min: -1 << 20, Max: 1 << 20}})
		if !ok {
			break
		}
		e, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		switch e.Kind {
		case pointer.Enter:
			c.guildStripHover = true
		case pointer.Leave, pointer.Cancel:
			c.guildStripHover = false
		case pointer.Scroll:
			c.guildList.Position.Offset += int(e.Scroll.Y)
			c.guildList.Position.BeforeEnd = true
		}
	}
}

// guildWheelArea takes the wheel over the strip, over the servers: under
// them, the list's own sideways handler took the wheel and did nothing.
func (c *chatView) guildWheelArea(gtx layout.Context, size image.Point) {
	defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
	// Clicks go on to the servers and the bar under it.
	defer pointer.PassOp{}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, &c.guildWheel)
}

// updateGuildHover notes whether the pointer is over the strip down the
// side, whose list takes the wheel itself.
func (c *chatView) updateGuildHover(gtx layout.Context) {
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &c.guildHover, Kinds: pointer.Enter | pointer.Leave})
		if !ok {
			break
		}
		if e, ok := ev.(pointer.Event); ok {
			c.guildStripHover = e.Kind == pointer.Enter
		}
	}
}

// guildHoverArea watches the pointer over the strip down the side, letting
// everything through.
func (c *chatView) guildHoverArea(gtx layout.Context, size image.Point) {
	defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
	defer pointer.PassOp{}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, &c.guildHover)
}

// layoutGuildStripBar is the scroll bar of the strip of n entries, size
// big: down its right edge on the side, along its top when the strip is at
// the bottom of the window, along its bottom when at the top, clear of the
// icons and of the pills at the window's edge. It is Gio's, so the thumb
// drags from where it was taken and a press on the track centers the strip
// there. As Discord's thin, fading bar it shows only while the pointer is
// over the strip, while it is dragged, and while a server in the strip has
// the focus, the last press having been on it; and then it is a 4 dp
// thumb with no track.
func (c *chatView) layoutGuildStripBar(gtx layout.Context, size image.Point, n int) {
	across := c.serversAcross()
	length := size.Y
	if across {
		length = size.X
	}
	start, end := stripViewport(c.guildList.Position, n, length)
	if start <= 0 && end >= 1 {
		// All of it shows.
		return
	}
	sb := material.Scrollbar(c.u.th, &c.guildList.Scrollbar)
	sb.Track.Color = colorT{}
	sb.Indicator.MinorWidth = unit.Dp(4)
	sb.Indicator.CornerRadius = unit.Dp(2)
	sb.Indicator.MajorMinLen = unit.Dp(32)
	sb.Indicator.Color = colorT{}
	sb.Indicator.HoverColor = withAlpha(colorText, 0x90)
	if c.guildStripHover || c.guildStripFocus || c.guildList.Scrollbar.Dragging() {
		sb.Indicator.Color = withAlpha(colorText, 0x50)
		if c.guildList.Scrollbar.Dragging() {
			sb.Indicator.Color = sb.Indicator.HoverColor
		}
	}
	w := gtx.Dp(sb.Width())
	bgtx := gtx
	var at image.Point
	axis := layout.Vertical
	if across {
		axis = layout.Horizontal
		at.Y = size.Y - w
		if c.paneLayout().Servers == placeBottom {
			at.Y = 0
		}
		bgtx.Constraints = layout.Exact(image.Pt(size.X, w))
	} else {
		at.X = size.X - w
		bgtx.Constraints = layout.Exact(image.Pt(w, size.Y))
	}
	t := op.Offset(at).Push(gtx.Ops)
	sb.Layout(bgtx, axis, start, end)
	t.Pop()
	if d := c.guildList.ScrollDistance(); d != 0 {
		// The list was laid out before the bar moved it: the next frame
		// shows it moved.
		c.guildList.List.ScrollBy(d * float32(n))
		gtx.Execute(op.InvalidateCmd{})
	}
}

// stripViewport is the part of the strip shown, as fractions of its length
// from start to end, as Gio's bars reckon it: the length is estimated from
// the entries laid out, and the estimate's error is shared between the two
// ends by how far each is from its own, for the thumb to meet each end of
// the track at the ends of the strip.
func stripViewport(pos layout.Position, n, size int) (start, end float32) {
	if n <= 0 || pos.Length <= 0 {
		return 0, 1
	}
	length := float32(pos.Length)
	each := length / float32(n)
	clamp := func(v float32) float32 { return min(max(v, 0), 1) }
	start = clamp((float32(pos.First)*each + float32(pos.Offset)) / length)
	end = clamp((float32(pos.First+pos.Count)*each + float32(pos.OffsetLast)) / length)
	shown := end - start
	if shown < 1 {
		e := float32(size)/length - shown
		start -= start / (1 - shown) * e
		end += (1 - end) / (1 - shown) * e
	}
	return clamp(start), clamp(end)
}

// layoutPane lays out w in the rectangle r of the window, filled with bg.
func layoutPane(gtx layout.Context, r image.Rectangle, bg colorT, w layout.Widget) {
	if r.Empty() {
		return
	}
	defer op.Offset(r.Min).Push(gtx.Ops).Pop()
	gtx.Constraints = layout.Exact(r.Size())
	pane(gtx, bg, r.Dx(), w)
}

// userPanelTop reports whether the user panel is at the top of the
// channels.
func (c *chatView) userPanelTop() bool { return c.paneLayout().UserPanel == placeTop }

// layoutPanelCard is the user panel floating as a card, rounded and
// outlined, as Discord's.
func (c *chatView) layoutPanelCard(gtx layout.Context) layout.Dimensions {
	macro := op.Record(gtx.Ops)
	dims := c.layoutUserPanel(gtx)
	call := macro.Stop()
	c.voiceLog.panelH, c.voiceLog.panelW = dims.Size.Y, dims.Size.X
	rr := clip.UniformRRect(image.Rectangle{Max: dims.Size}, gtx.Dp(8))
	paint.FillShape(gtx.Ops, colorPanel, rr.Op(gtx.Ops))
	st := rr.Push(gtx.Ops)
	call.Add(gtx.Ops)
	st.Pop()
	hairline(gtx, dims.Size, gtx.Dp(8))
	return dims
}

// voiceLogAt places the voice history by the user panel: above it, or
// below it when the panel is at the top. It returns the corner it hangs
// from, and whether that is its top.
func (c *chatView) voiceLogAt(gtx layout.Context) (image.Point, bool) {
	ch := c.channelsRect(gtx)
	x := ch.Min.X + gtx.Dp(8)
	if c.userPanelTop() {
		return image.Pt(x, ch.Min.Y+gtx.Dp(48)+c.voiceLog.panelH+gtx.Dp(6)), true
	}
	// A floating panel stands 8 above the bottom.
	return image.Pt(x, ch.Max.Y-c.voiceLog.panelH-gtx.Dp(6)-min(c.panelReserve, gtx.Dp(8))), false
}

// selfCardAt is where the user's own profile card goes, w by h: by the user
// panel, inside the window.
func (c *chatView) selfCardAt(gtx layout.Context, w, h int) image.Point {
	ch := c.channelsRect(gtx)
	size := gtx.Constraints.Max
	x := ch.Min.X + gtx.Dp(8)
	if c.paneLayout().Channels == placeRight {
		x = ch.Max.X - w - gtx.Dp(8)
	}
	x = min(max(x, gtx.Dp(8)), max(size.X-w-gtx.Dp(8), 0))
	if c.userPanelTop() {
		y := ch.Min.Y + gtx.Dp(48) + c.panelHeight(gtx) + gtx.Dp(8)
		return image.Pt(x, max(min(y, size.Y-h-gtx.Dp(8)), 0))
	}
	// 8 above the panel, as Discord's, however tall the game and the call
	// make the panel.
	return image.Pt(x, max(c.panelTop(gtx)-gtx.Dp(8)-h, 0))
}

// panelHeight is how tall the user panel was drawn, with the call and the
// game above it.
func (c *chatView) panelHeight(gtx layout.Context) int {
	if c.voiceLog.panelH > 0 {
		return c.voiceLog.panelH
	}
	return gtx.Dp(52)
}

// panelTop is the top of the user panel at the bottom: a floating one
// stands 8 above the bottom of the channels.
func (c *chatView) panelTop(gtx layout.Context) int {
	return c.channelsRect(gtx).Max.Y - c.panelHeight(gtx) - min(c.panelReserve, gtx.Dp(8))
}

// channelsRect is where the channels were laid out, or the whole window
// before they were.
func (c *chatView) channelsRect(gtx layout.Context) image.Rectangle {
	if c.cols.channels.Empty() {
		return image.Rectangle{Max: gtx.Constraints.Max}
	}
	return c.cols.channels
}

// drawBelow is drawAbove with p the top left corner of w.
func drawBelow(gtx, wgtx layout.Context, p image.Point, tag event.Tag, w layout.Widget) {
	macro := op.Record(gtx.Ops)
	dims := w(wgtx)
	call := macro.Stop()
	t := op.Offset(p).Push(gtx.Ops)
	solid(gtx, tag, dims)
	call.Add(gtx.Ops)
	t.Pop()
}

// layoutContainerCorner rounds the top left corner at o of the columns'
// container by 12, filling what is out of the curve with the frame's color,
// and outlines it with a thin line along its top to right and down its left
// to bottom.
func (c *chatView) layoutContainerCorner(gtx layout.Context, o image.Point, right, bottom int) {
	rad := gtx.Dp(12)
	if right-o.X < rad || bottom-o.Y < rad {
		return
	}
	x, y, r := float32(o.X), float32(o.Y), float32(rad)
	// A quarter circle as a cubic, as Gio's own rounded rectangles.
	const k = 0.5523
	var p clip.Path
	p.Begin(gtx.Ops)
	p.MoveTo(f32.Pt(x, y))
	p.LineTo(f32.Pt(x+r, y))
	p.CubeTo(f32.Pt(x+r-r*k, y), f32.Pt(x, y+r-r*k), f32.Pt(x, y+r))
	p.Close()
	paint.FillShape(gtx.Ops, c.paneFill(colorServers, paneAlphaServers), clip.Outline{Path: p.End()}.Op())

	col := colorEdge()
	paint.FillShape(gtx.Ops, col, clip.Rect{Min: image.Pt(o.X+rad, o.Y), Max: image.Pt(right, o.Y+1)}.Op())
	paint.FillShape(gtx.Ops, col, clip.Rect{Min: image.Pt(o.X, o.Y+rad), Max: image.Pt(o.X+1, bottom)}.Op())
	// The curve between them, through the middle of the lines' pixels.
	r2 := r - 0.5
	cx, cy := x+r, y+r
	p.Begin(gtx.Ops)
	p.MoveTo(f32.Pt(cx-r2, cy))
	p.CubeTo(f32.Pt(cx-r2, cy-r2*k), f32.Pt(cx-r2*k, cy-r2), f32.Pt(cx, cy-r2))
	paint.FillShape(gtx.Ops, col, clip.Stroke{Path: p.End(), Width: 1}.Op())
}

// layoutColumns lays out the server list, the channels, the chat and the
// members where the user put them, over the background picture if there is
// one, with the bar of a voice channel lost across the top.
func (c *chatView) layoutColumns(gtx layout.Context) {
	l := c.paneLayout()
	c.pictureShown = c.u.layoutBackground(gtx)
	size := gtx.Constraints.Max
	area := image.Rectangle{Max: size}
	if c.lostVoice.ch != nil {
		// The bar of a voice channel lost goes over the columns.
		lgtx := gtx
		lgtx.Constraints.Min = image.Pt(size.X, 0)
		area.Min.Y = min(c.layoutLostVoice(lgtx).Size.Y, size.Y)
	}
	serverW := min(gtx.Dp(72), size.X)
	besides := serverW
	if l.serversAcross() {
		serverW = min(gtx.Dp(72), area.Dy())
		besides = 0
	}
	channels, members, showMembers := c.paneWidths(gtx, size.X, besides)
	// The results of a search take the members' place.
	searching := c.search.open && c.selChannel != nil
	sideW := members
	if searching {
		showMembers = false
		sideW = min(gtx.Dp(420), max(size.X-besides-channels-gtx.Dp(320), gtx.Dp(260)))
	}
	r := placePanes(l, area, serverW, channels, sideW, searching || showMembers)
	// The chat's header goes on over the members at its right, with the
	// search box there, as Discord's.
	c.searchOverSide = (searching || showMembers) && c.selChannel != nil && !r.side.Empty() &&
		r.side.Min.X >= r.chat.Max.X && r.side.Min.Y == r.chat.Min.Y && r.side.Dx() >= gtx.Dp(160)
	sideHeader := image.Rectangle{}
	if c.searchOverSide {
		sideHeader = r.side
		sideHeader.Max.Y = min(sideHeader.Min.Y+gtx.Dp(48), r.side.Max.Y)
		r.side.Min.Y = sideHeader.Max.Y
	}
	c.cols = r
	c.comp.paneX, c.comp.paneW, c.comp.paneBottom = r.chat.Min.X, r.chat.Dx(), r.chat.Max.Y

	// The user panel floats over the bottom of the servers and the
	// channels, as on Discord, when they are side by side; it is laid out
	// first, for its height to be kept free under them, and drawn after.
	c.panelReserve = 0
	var card image.Rectangle
	var cardCall op.CallOp
	c.panelFloats = l.Servers == l.Channels && !l.serversAcross() && l.UserPanel == placeBottom && !r.servers.Empty() && !r.channels.Empty()
	if c.panelFloats {
		span := r.servers.Union(r.channels)
		m := gtx.Dp(8)
		w := max(span.Dx()-2*m, 0)
		pgtx := gtx
		pgtx.Constraints = layout.Constraints{Min: image.Pt(w, 0), Max: image.Pt(w, span.Dy())}
		macro := op.Record(gtx.Ops)
		dims := c.layoutPanelCard(pgtx)
		cardCall = macro.Stop()
		c.panelReserve = dims.Size.Y + 2*m
		card = image.Rect(span.Min.X+m, span.Max.Y-m-dims.Size.Y, span.Max.X-m, span.Max.Y-m)
	}

	layoutPane(gtx, r.servers, c.paneFill(colorServers, paneAlphaServers), func(gtx layout.Context) layout.Dimensions {
		size := gtx.Constraints.Max
		gtx.Constraints.Max.Y = max(size.Y-c.panelReserve, 0)
		gtx.Constraints.Min.Y = min(gtx.Constraints.Min.Y, gtx.Constraints.Max.Y)
		c.layoutGuilds(gtx)
		return layout.Dimensions{Size: size}
	})
	layoutPane(gtx, r.channels, c.paneFill(colorChannels, paneAlphaSidebar), c.layoutChannels)
	if c.panelReserve > 0 {
		t := op.Offset(card.Min).Push(gtx.Ops)
		cardCall.Add(gtx.Ops)
		t.Pop()
	}
	layoutPane(gtx, r.chat, c.paneFill(colorChat, paneAlphaChat), c.layoutMessages)
	if !sideHeader.Empty() {
		layoutPane(gtx, sideHeader, c.paneFill(colorChat, paneAlphaChat), func(gtx layout.Context) layout.Dimensions {
			size := gtx.Constraints.Max
			paint.FillShape(gtx.Ops, colorHairline(), clip.Rect{Min: image.Pt(0, size.Y-1), Max: size}.Op())
			layout.Inset{Left: unit.Dp(12), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.Y = size.Y
				return vcenter(gtx, c.layoutSearchBox)
			})
			return layout.Dimensions{Size: size}
		})
	}
	switch {
	case searching:
		layoutPane(gtx, r.side, c.paneFill(colorSidebar, paneAlphaSidebar), c.layoutSearchResults)
	case showMembers:
		layoutPane(gtx, r.side, c.paneFill(colorSidebar, paneAlphaSidebar), c.layoutMembers)
	}
	// Thin lines on both sides of the channels and beside the members, as
	// Discord's; those of the channels end above the floating user panel.
	edge := func(x int, col image.Rectangle) {
		if col.Empty() {
			return
		}
		// Fainter than the boxes' lines: they only part the columns.
		paint.FillShape(gtx.Ops, colorEdge(), clip.Rect{Min: image.Pt(x, col.Min.Y), Max: image.Pt(x+1, col.Max.Y)}.Op())
	}
	chans := r.channels
	chans.Max.Y -= c.panelReserve
	// As Discord's, the columns right of the server list are in a container
	// rounded by 12 at its top left and outlined at its top and left, over
	// the frame the server list shares with the title bar.
	cornered := !l.serversAcross() && l.Servers == placeLeft && !r.servers.Empty() && r.servers.Max.X < size.X
	if cornered {
		x0, y0 := r.servers.Max.X, area.Min.Y
		bottom := area.Max.Y
		if chans.Min.X == x0 {
			bottom = chans.Max.Y
		}
		c.layoutContainerCorner(gtx, image.Pt(x0, y0), size.X, bottom)
	}
	if !cornered || chans.Min.X != r.servers.Max.X {
		edge(chans.Min.X, chans)
	}
	edge(chans.Max.X-1, chans)
	if searching || showMembers {
		if l.Members == placeLeft {
			edge(r.side.Max.X-1, r.side)
		} else {
			edge(r.side.Min.X, r.side)
		}
	}

	// The edges to drag are between each column and the chat; the width
	// is measured from the column's outer edge.
	row := r.chat
	hgtx := gtx
	hgtx.Constraints.Max.Y = row.Dy()
	t := op.Offset(image.Pt(0, row.Min.Y)).Push(gtx.Ops)
	if l.Channels == placeRight {
		c.channelResize.origin = float32(r.channels.Max.X)
		c.channelResize.layout(hgtx, r.channels.Min.X)
	} else {
		c.channelResize.origin = float32(r.channels.Min.X)
		c.channelResize.layout(hgtx, r.channels.Max.X)
	}
	if showMembers {
		if l.Members == placeLeft {
			c.memberResize.origin = float32(r.side.Min.X)
			c.memberResize.layout(hgtx, r.side.Max.X)
		} else {
			c.memberResize.origin = float32(r.side.Max.X)
			c.memberResize.layout(hgtx, r.side.Min.X)
		}
	}
	t.Pop()
}
