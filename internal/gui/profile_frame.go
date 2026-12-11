package gui

import (
	"encoding/json"
	"image"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget"
	"github.com/ayn2op/arikawa/v3/api"
	"github.com/ayn2op/arikawa/v3/discord"
)

// Profile frames are the collectible borders some users wear round their
// profile card. A profile tells only the frame's SKU among its
// collectibles; what it is made of, its layers of pictures and how far
// they reach past the card, is in the frame's product, fetched once and
// kept on disk. Each layer is drawn as Discord's (study, module 744808 and
// the profileFrame_v8co33 styles): over the card, or behind it, scaled
// with the card from the frame's inner width.

// profileCollectible is a collectible a profile wears, by its SKU.
type profileCollectible struct {
	SkuID string `json:"sku_id"`
	Type  int    `json:"type"`
}

// collectibleFrame is the type of a profile frame among collectibles.
const collectibleFrame = 3

// profileFrame is a frame: its layers, the width of the card they are
// drawn for, and how far they reach above, below and to the sides of it.
type profileFrame struct {
	Layers             []frameLayer `json:"layers"`
	InnerWidth         float32      `json:"inner_width"`
	OverflowTop        float32      `json:"overflow_top"`
	OverflowBottom     float32      `json:"overflow_bottom"`
	OverflowHorizontal float32      `json:"overflow_horizontal"`
	sku                string
}

// frameLayer is a picture of a frame: a staple held to the card's top or
// bottom, a rail down its height, or a border repeated down it; in front
// of the card or behind it.
type frameLayer struct {
	ID         string `json:"id"`
	Type       string `json:"type"`
	Order      string `json:"order"`
	Anchor     string `json:"anchor"`
	Responsive bool   `json:"responsive"`
	// src is the layer's picture where it is not on Discord's servers,
	// as the demo's.
	src string
}

// frameSKU is the frame the profile wears, its server profile's in a
// server where it has one.
func (d *profileData) frameSKU(guildID discord.GuildID) string {
	if d == nil {
		return ""
	}
	find := func(cs []profileCollectible) string {
		for _, c := range cs {
			if c.Type == collectibleFrame && c.SkuID != "" {
				return c.SkuID
			}
		}
		return ""
	}
	if gm := d.GuildMemberProfile; gm != nil && guildID.IsValid() {
		if sku := find(gm.Collectibles); sku != "" {
			return sku
		}
	}
	return find(d.UserProfile.Collectibles)
}

var profileFrames struct {
	sync.Mutex
	bySKU map[string]*profileFrame
	// failed is when each SKU could not be had, asked again an hour on.
	failed   map[string]time.Time
	fetching map[string]bool
	raw      map[string]json.RawMessage
}

func profileFramesPath() string {
	return filepath.Join(filepath.Dir(logPath()), "profile-frames.json")
}

// profileFrameOf is the frame p's profile wears, or nil while it is fetched
// or where it wears none.
func (c *chatView) profileFrameOf(p *profileView) *profileFrame {
	sku := p.data.frameSKU(p.guildID)
	if sku == "" {
		return nil
	}
	if c.demo {
		return demoFrame(sku)
	}
	pf := &profileFrames
	pf.Lock()
	defer pf.Unlock()
	if pf.bySKU == nil {
		pf.bySKU, pf.failed, pf.fetching = make(map[string]*profileFrame), make(map[string]time.Time), make(map[string]bool)
		pf.raw = make(map[string]json.RawMessage)
		if data, err := os.ReadFile(profileFramesPath()); err == nil && json.Unmarshal(data, &pf.raw) == nil {
			for k, v := range pf.raw {
				if fr := parseFrameItem(v); fr != nil {
					fr.sku = k
					pf.bySKU[k] = fr
				}
			}
		}
	}
	if fr := pf.bySKU[sku]; fr != nil {
		return fr
	}
	if pf.fetching[sku] || time.Since(pf.failed[sku]) < time.Hour {
		return nil
	}
	pf.fetching[sku] = true
	go func() {
		// The product of the SKU, as Discord's client asks for it to
		// draw a frame it has not seen.
		var prod struct {
			Items          []json.RawMessage `json:"items"`
			TenantMetadata struct {
				Collectibles struct {
					Item json.RawMessage `json:"item"`
				} `json:"collectibles"`
			} `json:"tenant_metadata"`
		}
		err := c.st.Client.RequestJSONInto(&prod, "GET", api.Endpoint+"collectibles-products/"+sku)
		var item json.RawMessage
		var fr *profileFrame
		for _, it := range append(prod.Items, prod.TenantMetadata.Collectibles.Item) {
			if fr = parseFrameItem(it); fr != nil {
				item = it
				break
			}
		}
		pf.Lock()
		delete(pf.fetching, sku)
		if err != nil || fr == nil {
			pf.failed[sku] = time.Now()
			pf.Unlock()
			if err != nil {
				slog.Warn("could not get the profile frame", "sku", sku, "err", err)
			}
			return
		}
		fr.sku = sku
		pf.bySKU[sku] = fr
		pf.raw[sku] = item
		data, _ := json.Marshal(pf.raw)
		pf.Unlock()
		writeFile(profileFramesPath(), data)
		c.u.win.Invalidate()
	}()
	return nil
}

// parseFrameItem is the frame of a product's item, or nil if it is not one.
func parseFrameItem(raw json.RawMessage) *profileFrame {
	if len(raw) == 0 {
		return nil
	}
	var fr struct {
		Type int `json:"type"`
		profileFrame
	}
	if json.Unmarshal(raw, &fr) != nil || fr.Type != collectibleFrame || len(fr.Layers) == 0 || fr.InnerWidth <= 0 {
		return nil
	}
	f := fr.profileFrame
	return &f
}

// frameLayerURL is where a layer's picture is: Discord's still of it.
func frameLayerURL(sku string, l frameLayer) string {
	if l.src != "" {
		return l.src
	}
	return "https://cdn.discordapp.com/media/v1/collectibles-shop/" + sku + "/" + l.ID + "/static"
}

// frameAspects are the heights of the layers' pictures to their widths, by
// address, known once each has loaded, to load it as big as it is drawn.
var frameAspects = map[string]float32{}

// frameLayerImage is the picture at url for drawing it w wide.
func (c *chatView) frameLayerImage(gtx layout.Context, url string, w int) *paint.ImageOp {
	size := w
	if a, ok := frameAspects[url]; ok && a > 1 {
		size = int(float32(w)*a + 0.5)
	}
	img := c.u.images.get(url, size)
	if img == nil {
		return nil
	}
	if s := img.Size(); s.X > 0 {
		if _, ok := frameAspects[url]; !ok {
			a := float32(s.Y) / float32(s.X)
			frameAspects[url] = a
			if a > 1 {
				// Taller than wide, it loaded too small: again, bigger.
				gtx.Execute(op.InvalidateCmd{})
			}
		}
	}
	return img
}

// frameShown reports whether a card's frame shows in a window h high: as
// Discord's, not in a window too low for it, 480 for the small cards and
// 785 for the full profile.
func frameShown(gtx layout.Context, p *profileView, h int) bool {
	if p.full() {
		return h > gtx.Dp(785)
	}
	return h > gtx.Dp(480)
}

// layoutProfileFrame draws the layers of fr behind a card of size, or with
// front those over it. The frame is as wide as the card and the overflow
// to its sides, its layers scaled from the frame's inner width: a staple
// at its anchor, reaching past the card's top or bottom; a rail down the
// card at its anchor, a responsive one only on a card taller than 480 to
// 300; a border repeated down it.
func (c *chatView) layoutProfileFrame(gtx layout.Context, fr *profileFrame, size image.Point, front bool) {
	if fr == nil || fr.InnerWidth <= 0 || size.X <= 0 || size.Y <= 0 {
		return
	}
	k := float32(size.X) / fr.InnerWidth
	ox := int(fr.OverflowHorizontal*k + 0.5)
	fw := size.X + 2*ox
	for _, l := range fr.Layers {
		if (l.Order == "back") == front {
			continue
		}
		if l.Type == "rail" && l.Responsive && size.X*480 >= size.Y*300 {
			continue
		}
		img := c.frameLayerImage(gtx, frameLayerURL(fr.sku, l), fw)
		if img == nil {
			continue
		}
		is := img.Size()
		if is.X <= 0 || is.Y <= 0 {
			continue
		}
		h := max(int(float32(fw)*float32(is.Y)/float32(is.X)+0.5), 1)
		draw := func(y int) {
			t := op.Offset(image.Pt(-ox, y)).Push(gtx.Ops)
			igtx := gtx
			igtx.Constraints = layout.Exact(image.Pt(fw, h))
			widget.Image{Src: *img, Fit: widget.Fill}.Layout(igtx)
			t.Pop()
		}
		switch l.Type {
		case "staple":
			y := 0
			switch l.Anchor {
			case "top":
				y = -int(fr.OverflowTop*k + 0.5)
			case "bottom":
				y = size.Y + int(fr.OverflowBottom*k+0.5) - h
			}
			draw(y)
		case "rail":
			st := clip.Rect{Min: image.Pt(-ox, 0), Max: image.Pt(size.X+ox, size.Y)}.Push(gtx.Ops)
			y := 0
			switch l.Anchor {
			case "center":
				y = (size.Y - h) / 2
			case "bottom":
				y = size.Y - h
			}
			draw(y)
			st.Pop()
		case "border":
			st := clip.Rect{Min: image.Pt(-ox, 0), Max: image.Pt(size.X+ox, size.Y)}.Push(gtx.Ops)
			for y := 0; y < size.Y; y += h {
				draw(y)
			}
			st.Pop()
		}
	}
}
