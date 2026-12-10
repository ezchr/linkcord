package gui

import (
	"log/slog"
	"image"
	"time"

	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget"
	"github.com/ayn2op/arikawa/v3/api"
	"github.com/ayn2op/arikawa/v3/discord"
	"github.com/ezchr/linkcord/internal/golive"
)

// streamPreview is the picture Discord keeps of a stream, refreshed every
// few minutes, as it last said.
type streamPreview struct {
	url    string
	asked  time.Time
	asking bool
}

// previewFor is the URL of the preview of the stream key; "" until Discord
// gave one.
func (c *chatView) previewFor(key string) string {
	if c.previews == nil {
		c.previews = make(map[string]*streamPreview)
	}
	p := c.previews[key]
	if p == nil {
		p = new(streamPreview)
		c.previews[key] = p
	}
	// Asked once, and again each time the user joins a call
	// (forgetPreviews), as the user wants: not on a timer.
	// One that failed, as before Discord made the first, is asked for again
	// after a while.
	if !p.asking && (p.asked.IsZero() || p.url == "" && time.Since(p.asked) > 20*time.Second) && !c.demo {
		p.asking, p.asked = true, time.Now()
		go func() {
			res, err := c.st.Client.RequestJSON[struct {
				URL string `json:"url"`
			}]("GET", api.Endpoint+"streams/"+key+"/preview")
			c.u.post(func() {
				p.asking = false
				if err == nil {
					p.url = res.URL
				} else {
					slog.Info("no stream preview", "key", key, "err", err)
				}
			})
		}()
	}
	return p.url
}

// streamKeyOf is the key of the stream of vs's user.
func (c *chatView) streamKeyOf(vs discord.VoiceState) string {
	guildID := vs.GuildID
	if ch, err := c.st.Cabinet.Channel(vs.ChannelID); err == nil {
		guildID = ch.GuildID
	}
	return golive.StreamKey(guildID, vs.ChannelID, vs.UserID)
}

// layoutPreviewPicture is a stream's preview, 16:9, w wide, or a dark box
// saying so while there is none.
func (c *chatView) layoutPreviewPicture(gtx layout.Context, key string, w int) layout.Dimensions {
	h := w * 9 / 16
	size := image.Pt(w, h)
	r := gtx.Dp(6)
	st := clip.UniformRRect(image.Rectangle{Max: size}, r).Push(gtx.Ops)
	paint.FillShape(gtx.Ops, colorServers, clip.Rect{Max: size}.Op())
	c.previewPx = w
	if url := c.previewFor(key); url != "" {
		if img := c.u.images.frame(gtx, url, w); img != nil {
			igtx := gtx
			igtx.Constraints = layout.Exact(size)
			widget.Image{Src: *img, Fit: widget.Cover}.Layout(igtx)
		}
	} else {
		lgtx := gtx
		lgtx.Constraints = layout.Exact(size)
		layout.Center.Layout(lgtx, label(c.u.th, 13, colorMuted, "No preview yet").Layout)
	}
	st.Pop()
	return layout.Dimensions{Size: size}
}

// forgetPreviews has each stream's preview asked for anew, as when the user
// joins a call.
func (c *chatView) forgetPreviews() {
	for _, p := range c.previews {
		if !p.asking {
			p.asked = time.Time{}
		}
	}
}

// streamCardClick is the click of the card of id's stream.
func (cv *callView) streamCardClick(id discord.UserID) *widget.Clickable {
	if cv.streamCards == nil {
		cv.streamCards = make(map[discord.UserID]*widget.Clickable)
	}
	return clickOf(cv.streamCards, id)
}

// layoutStreamTile is the card of what vs's user streams, beside their own,
// as on Discord: the stream once watched; until then its preview, darkened,
// under a button to watch it.
func (c *chatView) layoutStreamTile(gtx layout.Context, guildID discord.GuildID, vs discord.VoiceState, big bool) layout.Dimensions {
	size := gtx.Constraints.Max
	radius := gtx.Dp(8)
	cl := c.call.streamCardClick(vs.UserID)
	cl.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		pointer.CursorPointer.Add(gtx.Ops)
		return layout.Dimensions{Size: size}
	})
	name := c.memberName(guildID, vs.UserID, vs.Member)
	menu := func() {
		if rightClicked(gtx, c.rightTag("stream"+vs.UserID.String()), size) {
			c.openUserMenu(vs.UserID, guildID, vs.ChannelID)
		}
	}
	rr := clip.UniformRRect(image.Rectangle{Max: size}, radius)
	paint.FillShape(gtx.Ops, rgb(0x000000), rr.Op(gtx.Ops))
	if vs.UserID == c.me.ID {
		if img := c.u.streamPreview(); img != nil {
			c.layoutStreamCard(gtx, img, size, radius)
			// The preview is made as wide as the card, and shown as it is.
			if s := c.u.voice.stream; s != nil {
				s.SetPreviewWidth(size.X)
			}
			// A new preview redraws the window (golive.Params.OnPreview);
			// this only keeps a card whose stream went quiet up to date.
			gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(time.Second)})
		}
		c.layoutCardName(gtx, vs, name, size, true, c.call.pointerIn)
		menu()
		// Who watches: how many on a small card; on a big one their faces
		// at the top right, and their names under the pointer.
		if big {
			c.layoutViewerFaces(gtx, guildID, size)
		} else {
			pad := gtx.Dp(8)
			t := op.Offset(image.Pt(pad, pad)).Push(gtx.Ops)
			c.layoutViewers(gtx, guildID)
			t.Pop()
		}
		return layout.Dimensions{Size: size}
	}
	shown, btn := c.layoutWatchedCard(gtx, vs, size, radius, size.Y/2-gtx.Dp(16))
	if shown {
		// Each picture of the stream redraws the window as it comes
		// (OnFrame); this only keeps a still one up to date.
		gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(time.Second)})
		c.layoutCardName(gtx, vs, name, size, true, c.call.pointerIn)
		menu()
		return layout.Dimensions{Size: size}
	}
	// Not watched: Discord's preview of it, darkened, under the button.
	st := rr.Push(gtx.Ops)
	if url := c.previewFor(c.streamKeyOf(vs)); url != "" {
		if img := c.u.images.frame(gtx, url, size.X); img != nil {
			igtx := gtx
			igtx.Constraints = layout.Exact(size)
			widget.Image{Src: *img, Fit: widget.Cover}.Layout(igtx)
		}
	}
	paint.FillShape(gtx.Ops, withAlpha(rgb(0x000000), 0x99), clip.Rect{Max: size}.Op())
	st.Pop()
	if btn != nil {
		btn()
	}
	c.layoutCardName(gtx, vs, name, size, true, c.call.pointerIn)
	menu()
	return layout.Dimensions{Size: size}
}
