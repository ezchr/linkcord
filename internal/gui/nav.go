package gui

import (
	"image"

	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"github.com/ayn2op/arikawa/v3/discord"
)

// Back and forward through the channels opened, as the arrows at the left
// of Discord's title bar and its Alt+Left and Alt+Right.

// navHistoryMax is how many channels are kept to go back to.
const navHistoryMax = 100

type navHistory struct {
	// places are the channels opened, the oldest first, and at the one
	// open now; moving is set while going back or forward, for that not to
	// be kept as a new place.
	places []discord.ChannelID
	at     int
	moving bool

	backBtn, forwardBtn widget.Clickable
}

// note keeps ch as the place open, dropping those gone back from.
func (n *navHistory) note(ch discord.ChannelID) {
	if n.moving || !ch.IsValid() {
		return
	}
	if len(n.places) > 0 && n.places[n.at] == ch {
		return
	}
	if len(n.places) > 0 {
		n.places = n.places[:n.at+1]
	}
	n.places = append(n.places, ch)
	if len(n.places) > navHistoryMax {
		n.places = n.places[len(n.places)-navHistoryMax:]
	}
	n.at = len(n.places) - 1
}

func (n *navHistory) canBack() bool    { return n.at > 0 && len(n.places) > 0 }
func (n *navHistory) canForward() bool { return n.at < len(n.places)-1 }

// navigate goes step places back (negative) or forward, past channels
// that are gone.
func (c *chatView) navigate(step int) {
	n := &c.nav
	for i := n.at + step; i >= 0 && i < len(n.places); i += step {
		ch, err := c.st.Cabinet.Channel(n.places[i])
		if err != nil {
			continue
		}
		n.at = i
		n.moving = true
		if ch.GuildID.IsValid() {
			c.selectGuildIfNot(ch.GuildID)
		} else if c.selGuild.IsValid() {
			c.selectGuild(0)
		}
		c.selectChannel(*ch)
		c.rebuildRows()
		n.moving = false
		return
	}
}

// updateNavKeys goes back and forward with Discord's keys.
func (c *chatView) updateNavKeys(gtx layout.Context) {
	for {
		ev, ok := gtx.Event(
			key.Filter{Name: key.NameLeftArrow, Required: key.ModAlt},
			key.Filter{Name: key.NameRightArrow, Required: key.ModAlt},
		)
		if !ok {
			break
		}
		if e, ok := ev.(key.Event); ok && e.State == key.Press {
			if e.Name == key.NameLeftArrow {
				c.navigate(-1)
			} else {
				c.navigate(1)
			}
		}
	}
}

// layoutNavButtons are the two arrows, faint where there is nowhere to go.
func (c *chatView) layoutNavButtons(gtx layout.Context) layout.Dimensions {
	n := &c.nav
	if n.backBtn.Clicked(gtx) && n.canBack() {
		c.navigate(-1)
	}
	if n.forwardBtn.Clicked(gtx) && n.canForward() {
		c.navigate(1)
	}
	btn := func(gtx layout.Context, cl *widget.Clickable, ic *svgIcon, on bool) layout.Dimensions {
		side := gtx.Dp(24)
		return cl.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			col := withAlpha(colorMuted, 0x60)
			if on {
				pointer.CursorPointer.Add(gtx.Ops)
				col = colorMuted
				if cl.Hovered() {
					col = colorHeader
					paint.FillShape(gtx.Ops, colorHover, clip.UniformRRect(image.Rectangle{Max: image.Pt(side, side)}, gtx.Dp(4)).Op(gtx.Ops))
				}
			}
			px := gtx.Dp(18)
			t := op.Offset(image.Pt((side-px)/2, (side-px)/2)).Push(gtx.Ops)
			ic.Layout(gtx, 18, col)
			t.Pop()
			return layout.Dimensions{Size: image.Pt(side, side)}
		})
	}
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return btn(gtx, &n.backBtn, dcIconArrowLeft, n.canBack()) }),
		layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return btn(gtx, &n.forwardBtn, dcIconArrowRight, n.canForward())
		}),
	)
}
