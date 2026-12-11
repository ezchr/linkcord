package gui

import (
	"cmp"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/ayn2op/arikawa/v3/api"
	"github.com/ayn2op/arikawa/v3/discord"
	"github.com/ayn2op/arikawa/v3/utils/httputil"
)

// The popout of an Activity card, as Discord's (study, 9b3cd218fe829ac6.js:
// um opens it, uA picks it by the kind of entry, ch, cc and cs are its
// header and hero, co the emoji and the box to answer under them; CSS
// module 231188). It opens on the card's left, 8 from it, once the pointer
// has been on the card 100 ms or at a click, and closes 100 ms after the
// pointer has left both. It shows who did what over the picture of it, and
// answers the author with a direct message, or in the channel, carrying
// the entry as Discord's client does.

const (
	feedPopoutWidth = 348
	feedPopoutGap   = 8
	feedPopoutDelay = 100 * time.Millisecond
	// feedReplyMax is the longest answer Discord's box sends.
	feedReplyMax = 200
	// feedSentClose is how long "Message sent!" shows before the popout
	// closes, after an emoji.
	feedSentClose = 600 * time.Millisecond
)

// The colors of the popout, as Discord's dark theme: the text over the
// hero, white at 85% and 70%, and the lines and the box to write.
var (
	colorFeedOverlay     = rgb(0xdcdcdd)
	colorFeedOverlayDim  = rgb(0xb8b8ba)
	colorFeedPlaceholder = rgb(0x2e2e34)
)

// feedHover follows whether the pointer is over an area, and where in it.
type feedHover struct {
	on      bool
	at      image.Point
	pressed bool
}

func (h *feedHover) update(gtx layout.Context) {
	h.pressed = false
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: h, Kinds: pointer.Enter | pointer.Move | pointer.Leave | pointer.Cancel | pointer.Press | pointer.Drag})
		if !ok {
			break
		}
		e, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		h.on = e.Kind != pointer.Leave && e.Kind != pointer.Cancel
		h.at = e.Position.Round()
		if e.Kind == pointer.Press {
			h.pressed = true
		}
	}
}

// area has h follow the pointer over size, passing it on to what is under.
func (h *feedHover) area(gtx layout.Context, size image.Point) {
	defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
	defer pointer.PassOp{}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, h)
}

// feedPopout is the state of the popout of the Activity cards.
type feedPopout struct {
	cards map[string]*feedHover
	// over is the card under the pointer this frame, if overNow, and
	// prevOver the one of the frame before; overSince is when the pointer
	// came on it. overAt is the card's corner in the window, overSize its
	// size.
	over, prevOver string
	overNow        bool
	overSince      time.Time
	overEntry      feedEntry
	overCh         discord.Channel
	overAt         image.Point
	overSize       image.Point

	shown bool
	key   string
	entry feedEntry
	ch    discord.Channel
	at    image.Point
	size  image.Point
	// left is when the pointer left both the card and the popout.
	left time.Time
	pop  feedHover
	pick feedHover
	// solid takes the clicks on the popout, from what is under it.
	solid int
	// menu reports that the menu open was opened from it, which keeps it.
	menu bool
	// railY is how far down the popout the emoji are, for the picker
	// opened from them to show above.
	railY int

	reply     widget.Editor
	toChannel bool
	// sending is set while an answer goes; reacted is that it is an emoji,
	// which shows "Message sending..." under the popout, then "Message
	// sent!" from sentAt.
	sending, reacted, sent bool
	sendingAt, sentAt      time.Time
	err                    string

	clicks map[string]*widget.Clickable
	hovers map[string]*feedHover
	badges map[string]*feedHover
}

func (p *feedPopout) click(key string) *widget.Clickable {
	if p.clicks == nil {
		p.clicks = make(map[string]*widget.Clickable)
	}
	return clickOf(p.clicks, key)
}

func (p *feedPopout) hover(key string) *feedHover {
	if p.hovers == nil {
		p.hovers = make(map[string]*feedHover)
	}
	h := p.hovers[key]
	if h == nil {
		h = new(feedHover)
		p.hovers[key] = h
	}
	return h
}

// badgeHover is what follows the pointer over the badge of key.
func (p *feedPopout) badgeHover(key string) *feedHover {
	if p.badges == nil {
		p.badges = make(map[string]*feedHover)
	}
	h := p.badges[key]
	if h == nil {
		h = new(feedHover)
		p.badges[key] = h
	}
	return h
}

// cardHover is what follows the pointer over the card of key.
func (p *feedPopout) cardHover(key string) *feedHover {
	if p.cards == nil {
		p.cards = make(map[string]*feedHover)
	}
	h := p.cards[key]
	if h == nil {
		h = new(feedHover)
		p.cards[key] = h
	}
	return h
}

// noteFeedCard notes the card of e, at at in the window and size big, as
// under the pointer this frame.
func (c *chatView) noteFeedCard(key string, e feedEntry, ch discord.Channel, at, size image.Point, now time.Time) {
	p := &c.feedPop
	if p.prevOver != key {
		p.overSince = now
	}
	p.over, p.overNow = key, true
	p.overEntry, p.overCh, p.overAt, p.overSize = e, ch, at, size
}

// showFeedPopout opens the popout of the card noted under the pointer.
func (c *chatView) showFeedPopout() {
	p := &c.feedPop
	if p.shown && p.key == p.over {
		return
	}
	c.hideFeedPopout()
	p.shown, p.key, p.entry, p.ch = true, p.over, p.overEntry, p.overCh
	p.at, p.size = p.overAt, p.overSize
	p.left = time.Time{}
	p.reply = widget.Editor{SingleLine: true, Submit: true}
	p.toChannel, p.err = false, ""
	p.sending, p.reacted, p.sent = false, false, false
	clear(p.hovers)
}

// hideFeedPopout closes the popout, and the emoji picker it opened.
func (c *chatView) hideFeedPopout() {
	p := &c.feedPop
	if !p.shown {
		return
	}
	p.shown, p.menu = false, false
	if e := c.comp.emoji; e != nil && e.onPick != nil {
		c.comp.emoji = nil
	}
	p.pop, p.pick = feedHover{}, feedHover{}
}

// feedPickerOpen reports whether the emoji picker of the popout is open.
func (c *chatView) feedPickerOpen() bool {
	e := c.comp.emoji
	return e != nil && e.onPick != nil
}

// layoutFeedPopout opens, closes and draws the popout of the Activity
// cards, as Discord's: beside the card hovered 100 ms, until the pointer
// has been off it and off the card 100 ms.
func (c *chatView) layoutFeedPopout(gtx layout.Context) {
	p := &c.feedPop
	now := gtx.Now
	if now.IsZero() {
		now = time.Now()
	}
	overNow := p.overNow
	p.overNow = false
	p.prevOver = ""
	if overNow {
		p.prevOver = p.over
	}
	if p.shown && (c.selChannel == nil || c.selChannel.ID != p.ch.ID || c.settings.open || c.viewerOnly) {
		c.hideFeedPopout()
	}
	p.pop.update(gtx)
	p.pick.update(gtx)
	// The button of the picker is followed here, before its press is
	// told from one elsewhere on the popout.
	p.hover("react").update(gtx)
	if overNow && (!p.shown || p.key != p.over) && !c.viewerOnly {
		if at := p.overSince.Add(feedPopoutDelay); now.Before(at) {
			gtx.Execute(op.InvalidateCmd{At: at})
		} else {
			c.showFeedPopout()
		}
	}
	if !p.shown {
		return
	}
	if p.sent && !now.Before(p.sentAt.Add(feedSentClose)) {
		c.hideFeedPopout()
		return
	}
	onCard := overNow && p.over == p.key
	if onCard {
		// Where the card is now, as the list scrolls.
		p.at, p.size = p.overAt, p.overSize
	}
	picker := c.feedPickerOpen()
	if !picker {
		p.pick = feedHover{}
	}
	if !c.menu.open {
		p.menu = false
	}
	if onCard || p.pop.on || (picker && p.pick.on) || p.menu || p.sending || p.sent {
		p.left = time.Time{}
	} else {
		if p.left.IsZero() {
			p.left = now
		}
		at := p.left.Add(feedPopoutDelay)
		if !now.Before(at) {
			c.hideFeedPopout()
			return
		}
		gtx.Execute(op.InvalidateCmd{At: at})
	}
	// A click on the popout closes its picker, as Discord's.
	if picker && p.pop.pressed && !p.hover("react").on {
		c.comp.emoji = nil
		picker = false
	}

	w := gtx.Dp(feedPopoutWidth)
	cgtx := gtx
	cgtx.Constraints = layout.Constraints{Min: image.Pt(w, 0), Max: image.Pt(w, gtx.Constraints.Max.Y)}
	macro := op.Record(gtx.Ops)
	dims := c.layoutFeedPopoutBody(cgtx, now)
	call := macro.Stop()

	// On the card's left, 8 from it, its top at the card's; on its right
	// where the window has no room, and moved in to stay in the window.
	win := gtx.Constraints.Max
	gap, margin := gtx.Dp(feedPopoutGap), gtx.Dp(8)
	x := p.at.X - gap - dims.Size.X
	if x < margin {
		x = p.at.X + p.size.X + gap
	}
	x = max(min(x, win.X-margin-dims.Size.X), margin)
	y := max(min(p.at.Y, win.Y-margin-dims.Size.Y), margin)
	t := op.Offset(image.Pt(x, y)).Push(gtx.Ops)
	feedShadow(gtx, dims.Size, gtx.Dp(12))
	solid(gtx, &p.solid, dims)
	call.Add(gtx.Ops)
	p.pop.area(gtx, dims.Size)
	t.Pop()

	c.layoutFeedToast(gtx, image.Pt(x, y), dims.Size, now)

	if picker && c.feedPickerOpen() {
		pw, ph := min(gtx.Dp(460), win.X-2*margin), min(gtx.Dp(440), win.Y-2*margin)
		pgtx := gtx
		pgtx.Constraints = layout.Exact(image.Pt(pw, ph))
		pm := op.Record(gtx.Ops)
		pd := c.layoutEmojiPicker(pgtx)
		pcall := pm.Stop()
		if c.comp.emoji == nil {
			return
		}
		// Above the button that opened it, their right sides lined up;
		// beside the popout, on its left, where there is no room above,
		// so as not to cover the box to write.
		right := x + dims.Size.X - gtx.Dp(28)
		top := y + p.railY - gtx.Dp(8) - pd.Size.Y
		left := right - pd.Size.X
		if top < margin {
			top = y + p.railY - gtx.Dp(16)
			left = x - gap - pd.Size.X
			if left < margin {
				left = x + dims.Size.X + gap
			}
		}
		px := max(min(left, win.X-margin-pd.Size.X), margin)
		py := max(min(top, win.Y-margin-pd.Size.Y), margin)
		pt := op.Offset(image.Pt(px, py)).Push(gtx.Ops)
		solid(gtx, c.comp.emoji, pd)
		pcall.Add(gtx.Ops)
		p.pick.area(gtx, pd.Size)
		pt.Pop()
	}
}

// feedShadow is Discord's drop-shadow of the popout: black at 32%, 8 down,
// blurred 8, drawn as rings fading out.
func feedShadow(gtx layout.Context, size image.Point, radius int) {
	blur := gtx.Dp(8)
	dy := gtx.Dp(8)
	for i := blur; i > 0; i -= max(1, blur/4) {
		a := uint8(0x52 * (blur - i + 1) / (blur + 1) / 4)
		r := image.Rectangle{Min: image.Pt(-i, dy-i), Max: image.Pt(size.X+i, size.Y+dy+i)}
		paint.FillShape(gtx.Ops, color.NRGBA{A: a}, clip.UniformRRect(r, radius+i).Op(gtx.Ops))
	}
}

// layoutFeedToast is "Message sending..." and then "Message sent!" under
// the popout at at, size big, after an emoji, as Discord's: shown 200 ms
// after it starts, rising 16 into place.
func (c *chatView) layoutFeedToast(gtx layout.Context, at, size image.Point, now time.Time) {
	p := &c.feedPop
	if !p.reacted || (!p.sending && !p.sent) {
		return
	}
	since := now.Sub(p.sendingAt) - 200*time.Millisecond
	if since < 0 {
		gtx.Execute(op.InvalidateCmd{At: p.sendingAt.Add(200 * time.Millisecond)})
		return
	}
	k := min(float32(since)/float32(150*time.Millisecond), 1)
	if k < 1 {
		gtx.Execute(op.InvalidateCmd{})
	}
	th := c.u.th
	text, success := "Message sending...", false
	if p.sent {
		text, success = "Message sent!", true
	}
	tgtx := gtx
	tgtx.Constraints = layout.Constraints{Max: image.Pt(size.X, gtx.Dp(200))}
	macro := op.Record(gtx.Ops)
	dims := layout.UniformInset(unit.Dp(12)).Layout(tgtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if !success {
					return layout.Dimensions{}
				}
				return layout.Inset{Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return dcIconCircleCheck.Layout(gtx, 20, colorGreen)
				})
			}),
			layout.Rigid(oneLine(label(th, 16, colorHeader, text)).Layout),
		)
	})
	call := macro.Stop()
	// Its bottom 80 below the popout's, as Discord's, centered under it.
	x := at.X + (size.X-dims.Size.X)/2
	y := at.Y + size.Y + gtx.Dp(80) - dims.Size.Y + int(float32(gtx.Dp(16))*(1-k))
	defer op.Offset(image.Pt(x, y)).Push(gtx.Ops).Pop()
	defer paint.PushOpacity(gtx.Ops, k).Pop()
	r := image.Rectangle{Max: dims.Size}
	bg, edge := colorCard, colorHairline()
	if success {
		bg, edge = mixSRGB(colorSidebar, colorGreen, 0.12), mixSRGB(colorSidebar, colorGreen, 0.4)
	}
	paint.FillShape(gtx.Ops, edge, clip.UniformRRect(r, gtx.Dp(12)).Op(gtx.Ops))
	inner := image.Rectangle{Min: image.Pt(1, 1), Max: dims.Size.Sub(image.Pt(1, 1))}
	paint.FillShape(gtx.Ops, bg, clip.UniformRRect(inner, gtx.Dp(12)-1).Op(gtx.Ops))
	call.Add(gtx.Ops)
}

// feedHero is what the popout of an entry shows, as Discord's ch for its
// kind: who did it ("played", "is listening to"), the title and subtitle,
// the badges, and the picture.
type feedHero struct {
	// verb follows the names, live is that it goes on.
	verb  string
	title string
	sub   string
	// image is the picture, small the one in its corner; cover is that it
	// is a game's cover, which keeps its own shape.
	image, small string
	cover        bool
	badges       []feedBadge
	// seek is the song played, whose progress shows under it.
	seek *discord.Activity
	none bool
}

// feedHeroOf works out the popout of e. act is the author's activity the
// entry is, if live.
func (c *chatView) feedHeroOf(e *feedEntry, act *discord.Activity, voice *discord.Channel, streaming bool, now time.Time) feedHero {
	var h feedHero
	x := e.Extra
	card := buildFeedCardAt(e, act, voice, streaming, now, true)
	if card.none {
		return feedHero{none: true}
	}
	h.badges = card.badges
	live := e.live()
	details, appName := "", x.GameName
	if act != nil {
		details = act.Details
		appName = cmp.Or(act.Name, x.GameName)
	}
	verb := func(past, now string) string {
		if live {
			return now
		}
		return past
	}
	cover := false
	switch e.ContentType {
	case feedPlayedGame:
		h.verb = verb("played", "is playing")
		if streaming {
			h.verb = "is streaming"
		}
		h.title, h.sub = appName, details
		cover = true
	case feedLaunchedActivity:
		h.verb = verb("played", "is playing")
		h.title, h.sub = x.ActivityName, details
	case feedTopGame:
		h.verb = "played"
		h.title, h.sub = appName, details
		cover = true
	case feedTopArtist:
		h.verb = "listened to"
		if x.Media != nil {
			h.title = x.Media.ParentTitle
		}
		if x.Artist != nil {
			h.sub = x.Artist.Name
		}
		// Without the album, the artist is the title, as on the card.
		if h.title == "" {
			h.title, h.sub = cmp.Or(h.sub, card.title), ""
		}
	case feedListenedSession:
		h.verb = verb("listened to", "is listening to")
		m := x.Entries[0].Media
		h.title = cmp.Or(act.Details, m.Title)
		artist := act.State
		if artist == "" {
			var names []string
			for _, a := range m.Artists {
				names = append(names, a.Name)
			}
			artist = strings.Join(names, ", ")
		}
		h.sub = strings.ReplaceAll(artist, "; ", ", ")
		if t := act.Timestamps; t != nil && t.Start > 0 && t.End > t.Start {
			h.seek = act
		}
	case feedWatchedMedia:
		h.verb = verb("watched", "is watching")
		h.title, h.sub = x.MediaTitle, x.MediaSubtitle
	}
	// The picture, as Discord's nO: the activity's, or its game's icon;
	// else the song's, show's or album's; else the game's cover; else its
	// icon.
	app := x.ApplicationID
	if act != nil {
		if act.AppID.IsValid() {
			app = act.AppID
		}
		if a := act.Assets; a != nil {
			if a.LargeImage != "" {
				h.image = activityImageURL(*act, a.LargeImage)
			}
			if a.SmallImage != "" && !strings.HasPrefix(a.LargeImage, "spotify:") {
				h.small = activityImageURL(*act, a.SmallImage)
			}
		}
		if h.image == "" {
			h.image = c.appIconURL(app)
		}
	}
	if h.image == "" {
		switch e.ContentType {
		case feedListenedSession:
			h.image = x.Entries[0].Media.ImageURL
		case feedWatchedMedia:
			if x.MediaAssetsLargeImage != "" {
				h.image = activityImageURL(discord.Activity{AppID: x.ApplicationID}, x.MediaAssetsLargeImage)
			}
		case feedTopArtist:
			if x.Media != nil {
				h.image = x.Media.ImageURL
			}
		}
	}
	if h.image == "" && cover {
		if u := c.gameCoverURL(x.ApplicationID); u != "" {
			h.image, h.cover = u, true
		}
	}
	if h.image == "" {
		h.image = c.appIconURL(x.ApplicationID)
	}
	return h
}

// layoutFeedPopoutBody is the popout of c.feedPop's entry, 348 wide:
// who did it and the hero, then the emoji and the box to answer them.
func (c *chatView) layoutFeedPopoutBody(gtx layout.Context, now time.Time) layout.Dimensions {
	p := &c.feedPop
	e := &p.entry
	guildID := p.ch.GuildID
	act := matchActivity(e, now, c.presence(guildID, e.AuthorID))
	voice, streaming := c.feedVoice(guildID, e)
	hero := c.feedHeroOf(e, act, voice, streaming, now)
	if hero.none {
		return layout.Dimensions{}
	}
	for _, b := range hero.badges {
		if b.timer {
			gtx.Execute(op.InvalidateCmd{At: now.Truncate(time.Second).Add(time.Second)})
			break
		}
	}
	if hero.seek != nil {
		gtx.Execute(op.InvalidateCmd{At: now.Truncate(time.Second).Add(time.Second)})
	}
	return rounded(gtx, colorCard, 12, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		var top int
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				dims := layout.UniformInset(unit.Dp(16)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return c.layoutFeedPopoutHeader(gtx, hero)
						}),
						layout.Rigid(layout.Spacer{Height: unit.Dp(16)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return c.layoutFeedHero(gtx, &hero, now)
						}),
					)
				})
				top = dims.Size.Y
				return dims
			}),
			// The line between, 16 in from the sides.
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				inset := gtx.Dp(16)
				w := gtx.Constraints.Max.X - 2*inset
				r := image.Rect(inset, 0, inset+w, 1)
				paint.FillShape(gtx.Ops, mixSRGB(colorCard, rgb(0x9a9aa3), 0.12), clip.Rect(r).Op())
				return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, 0)}
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				p.railY = top + gtx.Dp(16)
				return layout.UniformInset(unit.Dp(16)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return c.layoutFeedInteractions(gtx)
				})
			}),
		)
	})
}

// layoutFeedPopoutHeader is the top of the popout: the faces of those in
// the entry, "Name played", the names opening their profiles, and the
// button of the author's menu.
func (c *chatView) layoutFeedPopoutHeader(gtx layout.Context, hero feedHero) layout.Dimensions {
	th := c.u.th
	p := &c.feedPop
	e := &p.entry
	guildID := p.ch.GuildID
	author := c.feedUser(guildID, e.AuthorID)
	people := []discord.User{author}
	for _, id := range e.Participants {
		if id != e.AuthorID {
			people = append(people, c.feedUser(guildID, id))
		}
	}
	others := len(people) - 1
	name := func(u discord.User) string { return c.memberName(guildID, u.ID, nil) }
	nameLink := func(i int) layout.FlexChild {
		u := people[i]
		cl := p.click(fmt.Sprintf("name%d", i))
		if cl.Clicked(gtx) {
			c.hideFeedPopout()
			c.openProfile(u, guildID)
		}
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return cl.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				pointer.CursorPointer.Add(gtx.Ops)
				gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(150))
				dims := oneLine(medium(label(th, 14, colorHeader, name(u)))).Layout(gtx)
				if cl.Hovered() {
					underline(gtx, dims, colorHeader)
				}
				return dims
			})
		})
	}
	plain := func(s string) layout.FlexChild {
		return layout.Rigid(oneLine(medium(label(th, 14, colorMuted, s))).Layout)
	}
	verb := hero.verb
	if others > 0 {
		verb = pluralVerb(verb)
	}
	words := []layout.FlexChild{nameLink(0)}
	switch {
	case others == 1:
		words = append(words, plain(" and "), nameLink(1))
	case others > 1:
		words = append(words, plain(" and "), layout.Rigid(oneLine(medium(label(th, 14, colorHeader, fmt.Sprint(others)))).Layout), plain(" others"))
	}
	words = append(words, layout.Flexed(1, oneLine(medium(label(th, 14, colorMuted, " "+verb))).Layout))

	more := p.click("more")
	if more.Clicked(gtx) {
		c.openUserMenu(e.AuthorID, guildID, p.ch.ID)
		p.menu = true
	}
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			faces := people[:min(len(people), 3)]
			px := gtx.Dp(24)
			step := px - gtx.Dp(6)
			for i := len(faces) - 1; i >= 0; i-- {
				u := faces[i]
				t := op.Offset(image.Pt(i*step, 0)).Push(gtx.Ops)
				if i > 0 {
					// A ring of the popout's color parts the faces.
					ring := image.Rectangle{Min: image.Pt(-gtx.Dp(2), -gtx.Dp(2)), Max: image.Pt(px+gtx.Dp(2), px+gtx.Dp(2))}
					paint.FillShape(gtx.Ops, colorCard, clip.Ellipse(ring).Op(gtx.Ops))
				}
				url := cdnSize(u.AvatarURLWithType(discord.PNGImage))
				if m, err := c.st.Cabinet.Member(guildID, u.ID); err == nil && m.Avatar != "" {
					url = cdnSize(m.AvatarURLWithType(discord.PNGImage, guildID))
				}
				c.u.picture(gtx, url, 24, colorFor(uint64(u.ID)), u.DisplayOrUsername(), -1)
				t.Pop()
			}
			return layout.Dimensions{Size: image.Pt(px+(len(faces)-1)*step, px)}
		}),
		layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx, words...)
		}),
		layout.Rigid(layout.Spacer{Width: unit.Dp(16)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return more.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				pointer.CursorPointer.Add(gtx.Ops)
				col := colorMuted
				if more.Hovered() {
					col = colorHeader
				}
				dims := dcIconMore.Layout(gtx, 16, col)
				if more.Hovered() {
					c.feedTip(gtx, dims.Size, "More")
				}
				return dims
			})
		}),
	)
}

// pluralVerb is the verb said of several, as Discord's strings: "is
// playing" for one, "are playing" for more.
func pluralVerb(v string) string {
	if rest, ok := strings.CutPrefix(v, "is "); ok {
		return "are " + rest
	}
	return v
}

// underline draws a line under text laid out dims big.
func underline(gtx layout.Context, dims layout.Dimensions, col colorT) {
	y := dims.Baseline
	if y <= 0 || y > dims.Size.Y {
		y = dims.Size.Y - gtx.Dp(2)
	} else {
		y = dims.Size.Y - dims.Baseline + gtx.Dp(1)
	}
	r := image.Rect(0, y, dims.Size.X, y+max(1, gtx.Dp(1)))
	paint.FillShape(gtx.Ops, col, clip.Rect(r).Op())
}

// layoutFeedHero is the hero of the popout: on the colors of its picture,
// the picture, 72 wide, and beside it the title, the subtitle and the
// badges; under them the progress of a song.
func (c *chatView) layoutFeedHero(gtx layout.Context, h *feedHero, now time.Time) layout.Dimensions {
	th := c.u.th
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	macro := op.Record(gtx.Ops)
	dims := layout.UniformInset(unit.Dp(8)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return c.layoutFeedThumb(gtx, h)
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(16)}.Layout),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								l := medium(label(th, 16, colorFeedOverlay, h.title))
								l.MaxLines, l.Truncator = 3, "…"
								return l.Layout(gtx)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								if h.sub == "" {
									return layout.Dimensions{}
								}
								return label(th, 14, colorFeedOverlayDim, h.sub).Layout(gtx)
							}),
							layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return c.layoutFeedPopoutBadges(gtx, h.badges)
							}),
						)
					}),
				)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if h.seek == nil {
					return layout.Dimensions{}
				}
				return layout.Inset{Top: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return c.layoutFeedSeek(gtx, h.seek, now)
				})
			}),
		)
	})
	call := macro.Stop()
	r := image.Rectangle{Max: dims.Size}
	rr := clip.UniformRRect(r, gtx.Dp(8))
	paint.FillShape(gtx.Ops, colorServers, rr.Op(gtx.Ops))
	// On the two first colors of the picture, as Discord's, at 45°.
	if cols, ok := c.heroColors(h.image, c.feedThumbPx(gtx, h)); ok {
		st := rr.Push(gtx.Ops)
		half := float32(dims.Size.X+dims.Size.Y) / 4
		cx, cy := float32(dims.Size.X)/2, float32(dims.Size.Y)/2
		paint.LinearGradientOp{
			Stop1: f32.Pt(cx-half, cy+half), Color1: cols[0],
			Stop2: f32.Pt(cx+half, cy-half), Color2: cols[1],
		}.Add(gtx.Ops)
		paint.PaintOp{}.Add(gtx.Ops)
		st.Pop()
	}
	call.Add(gtx.Ops)
	return dims
}

// feedThumbPx is the size the picture of the hero is loaded at.
func (c *chatView) feedThumbPx(gtx layout.Context, h *feedHero) int {
	if h.cover {
		return gtx.Dp(144)
	}
	return gtx.Dp(72)
}

// layoutFeedThumb is the picture of the hero: 72 square, rounded by 4, or
// a game's cover 72 wide in its own shape, with the small picture in its
// corner, as Discord's.
func (c *chatView) layoutFeedThumb(gtx layout.Context, h *feedHero) layout.Dimensions {
	px := gtx.Dp(72)
	radius := gtx.Dp(4)
	var dims layout.Dimensions
	if img := c.u.images.frame(gtx, h.image, c.feedThumbPx(gtx, h)); h.image != "" && img != nil {
		size := image.Pt(px, px)
		if s := img.Size(); h.cover && s.X > 0 {
			size.Y = min(px*s.Y/s.X, 2*px)
		}
		st := clip.UniformRRect(image.Rectangle{Max: size}, radius).Push(gtx.Ops)
		igtx := gtx
		igtx.Constraints = layout.Exact(size)
		widget.Image{Src: *img, Fit: widget.Cover}.Layout(igtx)
		st.Pop()
		dims = layout.Dimensions{Size: size}
	} else {
		r := image.Rectangle{Max: image.Pt(px, px)}
		paint.FillShape(gtx.Ops, colorFeedPlaceholder, clip.UniformRRect(r, radius).Op(gtx.Ops))
		t := op.Offset(image.Pt((px-gtx.Dp(40))/2, (px-gtx.Dp(40))/2)).Push(gtx.Ops)
		dcIconGameController.Layout(gtx, 40, colorMuted)
		t.Pop()
		dims = layout.Dimensions{Size: r.Max}
	}
	if h.small != "" {
		s := gtx.Dp(32)
		t := op.Offset(dims.Size.Sub(image.Pt(s-gtx.Dp(4), s-gtx.Dp(4)))).Push(gtx.Ops)
		ring := image.Rectangle{Min: image.Pt(-gtx.Dp(3), -gtx.Dp(3)), Max: image.Pt(s+gtx.Dp(3), s+gtx.Dp(3))}
		paint.FillShape(gtx.Ops, colorServers, clip.Ellipse(ring).Op(gtx.Ops))
		if img := c.u.images.frame(gtx, h.small, s); img != nil {
			st := clip.Ellipse(image.Rectangle{Max: image.Pt(s, s)}).Push(gtx.Ops)
			igtx := gtx
			igtx.Constraints = layout.Exact(image.Pt(s, s))
			widget.Image{Src: *img, Fit: widget.Cover}.Layout(igtx)
			st.Pop()
		}
		t.Pop()
	}
	return dims
}

// layoutFeedPopoutBadges is the badges of the popout, all of them, wrapped
// 8 apart and 4 between rows, in the hero's lighter text.
func (c *chatView) layoutFeedPopoutBadges(gtx layout.Context, badges []feedBadge) layout.Dimensions {
	th := c.u.th
	var children []layout.FlexChild
	for i, b := range badges {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			right := unit.Dp(8)
			if i == len(badges)-1 {
				right = 0
			}
			return layout.Inset{Right: right, Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return b.icon.Layout(gtx, 12, colorFeedOverlayDim) }),
					layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
					layout.Rigid(oneLine(label(th, 12, colorFeedOverlayDim, b.text)).Layout),
				)
			})
		}))
	}
	if len(children) == 0 {
		return layout.Dimensions{}
	}
	return wrapLayout(gtx, children)
}

// layoutFeedSeek is the progress of the song a, as Discord's under the
// song's popout: how far, a bar, and how long.
func (c *chatView) layoutFeedSeek(gtx layout.Context, a *discord.Activity, now time.Time) layout.Dimensions {
	th := c.u.th
	start, end := a.Timestamps.Start.Time(), a.Timestamps.End.Time()
	total := end.Sub(start)
	done := min(max(now.Sub(start), 0), total)
	frac := float32(done) / float32(max(total, 1))
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(label(th, 12, colorFeedOverlayDim, clockText(done)).Layout),
		layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			w, h := gtx.Constraints.Max.X, gtx.Dp(4)
			r := image.Rectangle{Max: image.Pt(w, h)}
			paint.FillShape(gtx.Ops, withAlpha(colorText, 0x33), clip.UniformRRect(r, h/2).Op(gtx.Ops))
			r.Max.X = int(float32(w) * frac)
			paint.FillShape(gtx.Ops, colorFeedOverlay, clip.UniformRRect(r, h/2).Op(gtx.Ops))
			return layout.Dimensions{Size: image.Pt(w, h)}
		}),
		layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
		layout.Rigid(label(th, 12, colorFeedOverlayDim, clockText(total)).Layout),
	)
}

// feedEmoji are the five emoji offered under the popout: those the user
// uses most, as Discord's, then its first defaults.
func (c *chatView) feedEmoji() []emojiUse {
	uses := make([]emojiUse, 0, len(c.u.app.EmojiUse))
	for _, u := range c.u.app.EmojiUse {
		// A server's emoji goes in a direct message with Nitro only.
		if strings.HasPrefix(u.Text, "<") && c.me.Nitro == discord.NoUserNitro {
			continue
		}
		uses = append(uses, u)
	}
	sortEmojiUses(uses)
	have := map[string]bool{}
	var out []emojiUse
	for _, u := range uses {
		if len(out) == 5 {
			break
		}
		out, have[u.Text] = append(out, u), true
	}
	for _, d := range []emojiUse{{Text: "👍", Name: "thumbsup"}, {Text: "👀", Name: "eyes"}, {Text: "😆", Name: "laughing"}, {Text: "🍉", Name: "watermelon"}, {Text: "🍴", Name: "fork_and_knife"}, {Text: "😋", Name: "yum"}} {
		if len(out) == 5 {
			break
		}
		if !have[d.Text] {
			out = append(out, d)
		}
	}
	return out
}

// layoutFeedInteractions is the bottom of the popout: the emoji that
// answer at a click and the button of the picker, then the box to write.
func (c *chatView) layoutFeedInteractions(gtx layout.Context) layout.Dimensions {
	th := c.u.th
	p := &c.feedPop
	e := &p.entry
	guildID := p.ch.GuildID
	emoji := c.feedEmoji()
	for i, u := range emoji {
		if p.click(fmt.Sprintf("emoji%d", i)).Clicked(gtx) && !p.sending {
			c.noteEmojiUse(&emojiCell{text: u.Text, name: u.Name, url: u.URL})
			c.sendFeedReply(u.Text, true)
		}
	}
	react := p.click("react")
	if react.Clicked(gtx) && !p.sending {
		if c.feedPickerOpen() {
			c.comp.emoji = nil
		} else {
			pk := newEmojiPicker()
			pk.onPick = func(cl *emojiCell) {
				if c.feedPop.shown && !c.feedPop.sending {
					c.sendFeedReply(cl.text, true)
				}
			}
			c.comp.emoji, c.comp.mentionOn = pk, false
		}
	}
	// The box sends to the author, or, switched, in the channel, where
	// the entry may be shown and the user may write.
	canChannel := (p.ch.Type == discord.GuildText || p.ch.Type == discord.GuildAnnouncement) && (c.demo || c.can(p.ch.ID, discord.PermissionSendMessages))
	if !canChannel {
		p.toChannel = false
	}
	toggle := p.click("toChannel")
	if toggle.Clicked(gtx) {
		p.toChannel = !p.toChannel
	}
	for {
		ev, ok := p.reply.Update(gtx)
		if !ok {
			break
		}
		if s, ok := ev.(widget.SubmitEvent); ok && !p.sending {
			text := strings.TrimSpace(s.Text)
			if text != "" && utf8.RuneCountInString(text) <= feedReplyMax {
				c.sendFeedReply(text, false)
			}
		}
	}
	hint := "Message @" + c.memberName(guildID, e.AuthorID, nil)
	if p.toChannel {
		hint = "Message #" + p.ch.Name
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		// The emoji, spread across, 12 in from the sides.
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(12), Right: unit.Dp(12), Bottom: unit.Dp(16)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				var row []layout.FlexChild
				for i, u := range emoji {
					cl := p.click(fmt.Sprintf("emoji%d", i))
					row = append(row, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return cl.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							pointer.CursorPointer.Add(gtx.Ops)
							box := gtx.Dp(24)
							size := unit.Dp(24)
							if cl.Hovered() {
								// It grows by 14% under the pointer, as Discord's.
								size = unit.Dp(27)
							}
							off := (box - gtx.Dp(size)) / 2
							t := op.Offset(image.Pt(off, off)).Push(gtx.Ops)
							c.layoutEmoji(gtx, emojiOfCell(&emojiCell{text: u.Text}), size)
							t.Pop()
							dims := layout.Dimensions{Size: image.Pt(box, box)}
							if cl.Hovered() {
								c.feedTip(gtx, dims.Size, "Reply with :"+u.Name+":")
							}
							return dims
						})
					}), layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layout.Dimensions{Size: image.Pt(gtx.Constraints.Min.X, 0)}
					}))
				}
				row = append(row, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					hv := p.hover("react")
					dims := react.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						pointer.CursorPointer.Add(gtx.Ops)
						col := colorMuted
						if react.Hovered() || c.feedPickerOpen() {
							col = colorHeader
						}
						return dcIconAddReaction.Layout(gtx, 24, col)
					})
					hv.area(gtx, dims.Size)
					if react.Hovered() && !c.feedPickerOpen() {
						c.feedTip(gtx, dims.Size, "Add Reaction")
					}
					return dims
				}))
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx, row...)
			})
		}),
		layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			box := func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				gtx.Constraints.Min.Y = gtx.Dp(36)
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if !canChannel {
							return layout.Dimensions{Size: image.Pt(gtx.Dp(12), 0)}
						}
						return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return toggle.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								pointer.CursorPointer.Add(gtx.Ops)
								col := colorMuted
								if toggle.Hovered() {
									col = colorHeader
								}
								ic := dcIconAt
								tip := "Switch to channel message"
								if p.toChannel {
									ic, tip = dcIconText, "Switch to direct message"
								}
								dims := ic.Layout(gtx, 20, col)
								if toggle.Hovered() {
									c.feedTip(gtx, dims.Size, tip)
								}
								return dims
							})
						})
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Right: unit.Dp(12), Top: unit.Dp(8), Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							ed := material.Editor(th, &p.reply, tr(hint))
							ed.HintColor = colorMuted
							ed.Color = colorText
							ed.TextSize = 14
							ed.SelectionColor = withAlpha(colorAccent, 0x60)
							return ed.Layout(gtx)
						})
					}),
				)
			}
			dims := rounded(gtx, mixSRGB(colorCard, rgb(0x000000), 0.12), 8, box)
			hairline(gtx, dims.Size, gtx.Dp(8))
			return dims
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if p.err == "" {
				return layout.Dimensions{}
			}
			return layout.Inset{Top: unit.Dp(8)}.Layout(gtx, label(th, 12, colorRed, p.err).Layout)
		}),
	)
}

// feedTip says text over a thing laid out size big, as Discord's tooltips:
// above it, centered, on the darkest color, with a point down to it.
func (c *chatView) feedTip(gtx layout.Context, size image.Point, text string) {
	th := c.u.th
	macro := op.Record(gtx.Ops)
	tgtx := gtx
	tgtx.Constraints = layout.Constraints{Max: image.Pt(gtx.Dp(300), gtx.Dp(200))}
	tip := rounded(tgtx, colorMenu, 8, func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Left: unit.Dp(12), Right: unit.Dp(12), Top: unit.Dp(8), Bottom: unit.Dp(8)}.Layout(gtx,
			medium(label(th, 14, colorText, text)).Layout)
	})
	// The point under it.
	pt := gtx.Dp(5)
	var path clip.Path
	path.Begin(gtx.Ops)
	cx := float32(tip.Size.X) / 2
	path.MoveTo(f32.Pt(cx-float32(pt), float32(tip.Size.Y)))
	path.LineTo(f32.Pt(cx+float32(pt), float32(tip.Size.Y)))
	path.LineTo(f32.Pt(cx, float32(tip.Size.Y+pt)))
	path.Close()
	paint.FillShape(gtx.Ops, colorMenu, clip.Outline{Path: path.End()}.Op())
	call := macro.Stop()
	off := image.Pt((size.X-tip.Size.X)/2, -tip.Size.Y-pt-gtx.Dp(4))
	t := op.Offset(off).Push(gtx.Ops)
	op.Defer(gtx.Ops, call)
	t.Pop()
}

// sendFeedReply answers the author of the popout's entry with text, an
// emoji if reacted, as Discord's client does: in a direct message, or in
// the channel when switched to it, carrying the entry as
// content_inventory_entry. Once sent, the popout closes; after an emoji,
// "Message sent!" shows first, for 600 ms.
func (c *chatView) sendFeedReply(text string, reacted bool) {
	p := &c.feedPop
	e := p.entry
	toChannel, chID := p.toChannel, p.ch.ID
	p.sending, p.reacted, p.sent, p.err = true, reacted, false, ""
	p.sendingAt = time.Now()
	c.comp.emoji = nil
	done := func(err error) {
		if !p.shown || p.entry.key() != e.key() {
			return
		}
		p.sending = false
		if err != nil {
			p.reacted = false
			p.err = "Could not send the message: " + err.Error()
			c.u.win.Invalidate()
			return
		}
		p.reply.SetText("")
		if reacted {
			p.sent, p.sentAt = true, time.Now()
			c.u.win.Invalidate()
			return
		}
		c.hideFeedPopout()
		c.u.win.Invalidate()
	}
	if c.demo {
		// The demo sends nothing; it shows what would happen.
		time.AfterFunc(400*time.Millisecond, func() { c.u.post(func() { done(nil) }) })
		return
	}
	go func() {
		target := chID
		if !toChannel {
			dm, err := c.st.CreatePrivateChannel(e.AuthorID)
			if err != nil {
				c.u.post(func() { done(err) })
				return
			}
			target = dm.ID
		}
		body := map[string]any{"content": text, "nonce": newNonce(), "tts": false, "flags": 0}
		if len(e.raw) > 0 {
			body["content_inventory_entry"] = map[string]any{"unverified_content": e.raw}
		}
		err := c.st.Client.FastRequest("POST", api.EndpointChannels+target.String()+"/messages", httputil.WithJSONBody(body))
		c.u.post(func() { done(err) })
	}()
}

// Game covers, as Discord shows in the popout of a game with no picture of
// its own: the application's game, from /applications/public, and its
// cover, from /games, both as Discord's client asks.

type gameCover struct {
	once sync.Once
	done atomic.Bool
	url  string
}

var gameCovers sync.Map // discord.AppID → *gameCover

// gameApplicationType is Discord's ApplicationType GAME.
const gameApplicationType = 5

// gameCoverURL is the cover of the game of app, "" while it is asked or if
// it has none.
func (c *chatView) gameCoverURL(app discord.AppID) string {
	if c.demo || !app.IsValid() || c.st == nil {
		return ""
	}
	v, _ := gameCovers.LoadOrStore(app, new(gameCover))
	g := v.(*gameCover)
	g.once.Do(func() {
		go func() {
			defer func() {
				g.done.Store(true)
				c.u.win.Invalidate()
			}()
			type appInfo struct {
				ID          discord.AppID `json:"id"`
				Type        int           `json:"type"`
				LinkedGames []struct {
					ID          discord.Snowflake `json:"id"`
					Application *struct {
						Type int `json:"type"`
					} `json:"application"`
				} `json:"linked_games"`
			}
			apps, err := c.st.Client.RequestJSON[[]appInfo]("GET", api.Endpoint+"applications/public?application_ids="+app.String())
			if err != nil || len(apps) == 0 {
				return
			}
			// The application's canonical game, as Discord's
			// getCanonicalGameId: itself if a game, else the game linked.
			var game discord.Snowflake
			if apps[0].Type == gameApplicationType {
				game = discord.Snowflake(apps[0].ID)
			} else {
				for _, l := range apps[0].LinkedGames {
					if l.Application != nil && l.Application.Type == gameApplicationType {
						game = l.ID
						break
					}
				}
			}
			if !game.IsValid() {
				return
			}
			raw, err := c.st.Client.RequestJSON[json.RawMessage]("GET", api.Endpoint+"games?game_ids="+game.String())
			if err != nil {
				return
			}
			g.url = gameCoverOf(raw, game)
		}()
	})
	if !g.done.Load() {
		return ""
	}
	return g.url
}

// gameCoverOf is the URL of the cover of game in Discord's answer of
// /games, a list of games or a map of them, as getCoverURL makes it.
func gameCoverOf(raw json.RawMessage, game discord.Snowflake) string {
	type gameInfo struct {
		ID    discord.Snowflake `json:"id"`
		Media *struct {
			Cover *struct {
				Type  string `json:"type"`
				Value string `json:"value"`
			} `json:"cover"`
		} `json:"media"`
	}
	var list []gameInfo
	if json.Unmarshal(raw, &list) != nil {
		var byID map[string]gameInfo
		if json.Unmarshal(raw, &byID) != nil {
			return ""
		}
		for _, g := range byID {
			list = append(list, g)
		}
	}
	for _, g := range list {
		if g.ID.IsValid() && g.ID != game || g.Media == nil || g.Media.Cover == nil || g.Media.Cover.Value == "" {
			continue
		}
		switch cv := g.Media.Cover; cv.Type {
		case "hash":
			return "https://cdn.discordapp.com/app-icons/" + game.String() + "/" + cv.Value + ".png?size=128&keep_aspect_ratio=true"
		case "url":
			return cv.Value
		}
	}
	return ""
}

// The colors of the hero, as Discord's: the two first of its picture's
// palette, darkened until dark enough for the white text.

type heroPalette struct {
	started atomic.Bool
	done    atomic.Bool
	cols    [2]colorT
	ok      bool
}

var heroPalettes sync.Map // url → *heroPalette

// heroColors are the colors of the hero of the picture at url, loaded px
// big, once it has loaded and they are worked out.
func (c *chatView) heroColors(url string, px int) ([2]colorT, bool) {
	if url == "" || c.u.images == nil {
		return [2]colorT{}, false
	}
	v, _ := heroPalettes.LoadOrStore(url, new(heroPalette))
	hp := v.(*heroPalette)
	if hp.done.Load() {
		return hp.cols, hp.ok
	}
	im := c.u.images
	key := imageKey(px, url)
	im.mu.Lock()
	e, ok := im.entries[key]
	ready := ok && e.state == imageReady
	im.mu.Unlock()
	if !ready || !hp.started.CompareAndSwap(false, true) {
		return [2]colorT{}, false
	}
	go func() {
		im.decode <- struct{}{}
		img, err := im.fromDisk(stillKey(key, url))
		if err != nil {
			if frames, _, err := im.animFromDisk(key, px); err == nil && len(frames) > 0 {
				img = frames[0]
			}
		}
		<-im.decode
		if img != nil {
			hp.cols, hp.ok = heroPaletteOf(img)
		}
		hp.done.Store(true)
		c.u.win.Invalidate()
	}()
	return [2]colorT{}, false
}

// heroPaletteOf is the two first colors of img's palette, each darkened as
// Discord's: by half a step at a time, at most seven, until its darkness is
// 0.725 or more.
func heroPaletteOf(img image.Image) ([2]colorT, bool) {
	b := img.Bounds()
	w, n := b.Dx(), b.Dx()*b.Dy()
	if w == 0 {
		return [2]colorT{}, false
	}
	pixels := make([][3]uint8, 0, n/paletteStep+1)
	for i := 0; i < n; i += paletteStep {
		c := color.NRGBAModel.Convert(img.At(b.Min.X+i%w, b.Min.Y+i/w)).(color.NRGBA)
		if c.A < 125 || (c.R > 250 && c.G > 250 && c.B > 250) {
			continue
		}
		pixels = append(pixels, [3]uint8{c.R, c.G, c.B})
	}
	pal := quantize(pixels, paletteColors)
	if len(pal) == 0 {
		return [2]colorT{}, false
	}
	if len(pal) == 1 {
		pal = append(pal, pal[0])
	}
	var out [2]colorT
	for i := range out {
		col := colorT{R: uint8(pal[i][0]), G: uint8(pal[i][1]), B: uint8(pal[i][2]), A: 0xff}
		for k := 1; k < 8 && darkness(col) < 0.725; k++ {
			col = darkenLab(col, 0.5)
		}
		out[i] = col
	}
	return out, true
}

// darkness is how dark c looks, as Discord's: 1 less its luma.
func darkness(c colorT) float64 {
	return 1 - (0.299*float64(c.R)+0.587*float64(c.G)+0.114*float64(c.B))/255
}

// darkenLab darkens c by amount, as chroma.js does: 18 of Lab's lightness
// for each step.
func darkenLab(c colorT, amount float64) colorT {
	lin := func(v uint8) float64 {
		x := float64(v) / 255
		if x <= 0.04045 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	r, g, b := lin(c.R), lin(c.G), lin(c.B)
	x := (0.4124564*r + 0.3575761*g + 0.1804375*b) / 0.95047
	y := 0.2126729*r + 0.7151522*g + 0.0721750*b
	z := (0.0193339*r + 0.1191920*g + 0.9503041*b) / 1.08883
	f := func(t float64) float64 {
		if t > 0.008856452 {
			return math.Cbrt(t)
		}
		return t/0.12841855 + 0.137931034
	}
	fx, fy, fz := f(x), f(y), f(z)
	l, a, bb := 116*fy-16, 500*(fx-fy), 200*(fy-fz)
	l -= 18 * amount
	fy = (l + 16) / 116
	fx, fz = fy+a/500, fy-bb/200
	inv := func(t float64) float64 {
		if t > 0.206896552 {
			return t * t * t
		}
		return 0.12841855 * (t - 0.137931034)
	}
	x, y, z = inv(fx)*0.95047, inv(fy), inv(fz)*1.08883
	r = 3.2404542*x - 1.5371385*y - 0.4985314*z
	g = -0.9692660*x + 1.8760108*y + 0.0415560*z
	b = 0.0556434*x - 0.2040259*y + 1.0572252*z
	enc := func(v float64) uint8 {
		if v <= 0.0031308 {
			v *= 12.92
		} else {
			v = 1.055*math.Pow(v, 1/2.4) - 0.055
		}
		return uint8(math.Round(max(0, min(1, v)) * 255))
	}
	return colorT{R: enc(r), G: enc(g), B: enc(b), A: 0xff}
}

// The About Recent Activity modal, as Discord's (643460): what the section
// is, what can be done with it, and the links to the privacy settings and
// to Discord's article.

// feedAboutURL is Discord's article on the Activity section.
func feedAboutURL() string {
	locale := "en-us"
	if uiLang == "es" {
		locale = "es"
	}
	return "https://support.discord.com/hc/" + locale + "/articles/22045487931799"
}

// feedAbout is the state of the modal.
type feedAbout struct {
	open                     bool
	focused                  bool
	close, backdrop, privacy widget.Clickable
	more                     widget.Clickable
	box                      int
}

// openFeedAbout opens About Recent Activity.
func (c *chatView) openFeedAbout() {
	c.closeMenu()
	c.feedAbout = feedAbout{open: true}
}

// layoutFeedAbout draws About Recent Activity over everything, as
// Discord's small modal: 400 wide, its title and subtitle, then what can be
// done; Escape, its X or a click beside it closes it.
func (c *chatView) layoutFeedAbout(gtx layout.Context) {
	a := &c.feedAbout
	if !a.open {
		return
	}
	th := c.u.th
	if !a.focused {
		gtx.Execute(key.FocusCmd{Tag: &a.box})
		a.focused = true
	}
	for {
		ev, ok := gtx.Event(key.Filter{Focus: &a.box, Name: key.NameEscape})
		if !ok {
			break
		}
		if e, ok := ev.(key.Event); ok && e.State == key.Press {
			a.open = false
			return
		}
	}
	if a.close.Clicked(gtx) || a.backdrop.Clicked(gtx) {
		a.open = false
		return
	}
	if a.privacy.Clicked(gtx) {
		// Linkcord's Activity Privacy is the Activity of Data & Privacy.
		a.open = false
		c.openSettings()
		c.showSettingsPage(pagePrivacy)
		return
	}
	if a.more.Clicked(gtx) {
		openLink(feedAboutURL())
	}

	size := gtx.Constraints.Max
	a.backdrop.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		paint.FillShape(gtx.Ops, withAlpha(rgb(0x000000), 0x99), clip.Rect{Max: size}.Op())
		return layout.Dimensions{Size: size}
	})
	w := min(gtx.Dp(400), size.X-gtx.Dp(48))
	cgtx := gtx
	cgtx.Constraints = layout.Constraints{Min: image.Pt(w, 0), Max: image.Pt(w, size.Y-gtx.Dp(48))}
	link := func(cl *widget.Clickable, text string) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return cl.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				pointer.CursorPointer.Add(gtx.Ops)
				dims := medium(label(th, 14, colorLink, text)).Layout(gtx)
				if cl.Hovered() {
					underline(gtx, dims, colorLink)
				}
				return dims
			})
		})
	}
	note := func(ic *svgIcon, body layout.Widget) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(16)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return ic.Layout(gtx, 20, colorChannel) }),
					layout.Rigid(layout.Spacer{Width: unit.Dp(12)}.Layout),
					layout.Flexed(1, body),
				)
			})
		})
	}
	text := func(s string) layout.Widget { return medium(label(th, 14, colorMuted, s)).Layout }
	macro := op.Record(gtx.Ops)
	dims := rounded(cgtx, colorCard, 12, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return layout.Inset{Top: unit.Dp(8), Bottom: unit.Dp(16)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				// The header: the title and the subtitle, the X at the right.
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Top: unit.Dp(16), Left: unit.Dp(24), Right: unit.Dp(16), Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{}.Layout(gtx,
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
									layout.Rigid(bold(label(th, 20, colorHeader, "About Recent Activity")).Layout),
									layout.Rigid(layout.Spacer{Height: unit.Dp(4)}.Layout),
									layout.Rigid(label(th, 16, colorMuted, "Keep up with what your friends are doing and easily start a conversation or join them!").Layout),
								)
							}),
							layout.Rigid(layout.Spacer{Width: unit.Dp(12)}.Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return a.close.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									pointer.CursorPointer.Add(gtx.Ops)
									col := colorMuted
									if a.close.Hovered() {
										col = colorHeader
									}
									return dcIconClose.Layout(gtx, 24, col)
								})
							}),
						)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Top: unit.Dp(16), Left: unit.Dp(24), Right: unit.Dp(24), Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(bold(label(th, 14, colorText, "What you can do")).Layout),
							note(dcIconFriends, text("See the activity of people you talk to most")),
							note(dcIconChat, text("Spark a conversation with a reply or emoji")),
							note(dcIconUserCircle, text("View and delete your past activity from your profile")),
							note(actIconSettings, func(gtx layout.Context) layout.Dimensions {
								return wrapLayout(gtx, []layout.FlexChild{
									layout.Rigid(text("Manage your ")),
									link(&a.privacy, "Activity Privacy"),
									layout.Rigid(text(" or ")),
									link(&a.more, "learn more"),
								})
							}),
						)
					})
				}),
			)
		})
	})
	hairline(gtx, dims.Size, gtx.Dp(12))
	call := macro.Stop()
	defer op.Offset(image.Pt((size.X-dims.Size.X)/2, (size.Y-dims.Size.Y)/2)).Push(gtx.Ops).Pop()
	solid(gtx, &a.box, dims)
	call.Add(gtx.Ops)
}
