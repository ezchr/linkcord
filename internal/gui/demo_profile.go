package gui

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"sync"

	"github.com/ayn2op/arikawa/v3/discord"
)

// What the demo's profiles wear and play that Discord's servers would
// otherwise tell: the games' names and icons, and a profile frame, drawn
// here as pictures of their own.

// demoApps are the demo's games, by application: a name, and the colors of
// its made-up icon; one without colors has no icon, as some games.
var demoApps = map[discord.AppID]struct {
	name   string
	colors [2]uint32
}{
	1158877933042143272: {"Counter-Strike", [2]uint32{0xf5a623, 0x3a2a12}},
	356875570916753438:  {"Demo Blocks", [2]uint32{0x5fbf4a, 0x6b4a2b}},
	432980957394370572:  {"Demo Royale", [2]uint32{0x7b5cff, 0x22c6f2}},
	363445589247131668:  {"Demo Builder", [2]uint32{0xe03a3a, 0x2a2a2a}},
	401518684763586560:  {"Demo Arena", [2]uint32{0xc8a24a, 0x14324a}},
	356869127241072640:  {"Demo Puzzle", [2]uint32{}},
	880218394199220334:  {"Watch Together", [2]uint32{0xff4f6a, 0x5865f2}},
}

// demoApp is the name and icon of the demo's application id; one it does
// not have is unknown, as one Discord does not know.
func demoApp(id discord.AppID) (name, icon string) {
	a, ok := demoApps[id]
	if !ok {
		return "", ""
	}
	if a.colors == [2]uint32{} {
		return a.name, ""
	}
	url := "demo:app/" + id.String()
	if _, ok := demoPictures.Load(url); !ok {
		demoPictures.Store(url, demoPNG(demoGameIcon(rgb(a.colors[0]), rgb(a.colors[1]))))
	}
	return a.name, url
}

// demoGameIcon is a game's icon: its two colors across, and a white mark.
func demoGameIcon(a, b colorT) image.Image {
	const s = 128
	img := image.NewNRGBA(image.Rect(0, 0, s, s))
	for y := range s {
		for x := range s {
			c := mixSRGB(a, b, float32(x+y)/(2*s))
			if d := math.Hypot(float64(x)-s/2, float64(y)-s/2); d < s/4 {
				c = mixSRGB(c, rgb(0xffffff), float32(min(1, s/4-d)))
			}
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}

// demoFrameSKU is the frame the demo's profiles wear.
const demoFrameSKU = "1000000000000000300"

var demoFrameOnce sync.Once

// demoFrame is the demo's frame: a gilded crest stapled over the card's
// top, a band under its foot, and rails beside it behind the card, as
// Discord's frames are made.
func demoFrame(sku string) *profileFrame {
	if sku != demoFrameSKU {
		return nil
	}
	demoFrameOnce.Do(func() {
		demoPictures.Store("demo:frame/top", demoPNG(demoFrameTop()))
		demoPictures.Store("demo:frame/bottom", demoPNG(demoFrameBottom()))
		demoPictures.Store("demo:frame/rail", demoPNG(demoFrameRail()))
	})
	return &profileFrame{
		sku:                sku,
		InnerWidth:         1200,
		OverflowTop:        120,
		OverflowBottom:     60,
		OverflowHorizontal: 56,
		Layers: []frameLayer{
			{ID: "rail", Type: "border", Order: "back", Anchor: "top", src: "demo:frame/rail"},
			{ID: "top", Type: "staple", Order: "front", Anchor: "top", src: "demo:frame/top"},
			{ID: "bottom", Type: "staple", Order: "front", Anchor: "bottom", src: "demo:frame/bottom"},
		},
	}
}

var (
	demoGold     = rgb(0xe2b453)
	demoGoldDark = rgb(0x8a6424)
	demoGem      = rgb(0x3fa7ff)
)

// demoFrameTop is the top staple, 1312 wide as the frame: a gold band
// along the card's top edge, under a crest with a gem.
func demoFrameTop() image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, 1312, 200))
	band(img, 104, 136)
	disc(img, 656, 96, 80, demoGoldDark)
	disc(img, 656, 96, 68, demoGold)
	disc(img, 656, 96, 36, demoGem)
	for _, x := range []float64{420, 892} {
		disc(img, x, 120, 30, demoGoldDark)
		disc(img, x, 120, 20, demoGem)
	}
	return img
}

// demoFrameBottom is the bottom staple: a gold band at the card's foot,
// with a gem in its middle.
func demoFrameBottom() image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, 1312, 140))
	band(img, 52, 88)
	disc(img, 656, 70, 46, demoGoldDark)
	disc(img, 656, 70, 34, demoGem)
	return img
}

// demoFrameRail is the border, repeated down beside the card: gold bars in
// the overflow to each side, studded every so often.
func demoFrameRail() image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, 1312, 320))
	for y := range 320 {
		for _, x0 := range []int{14, 1262} {
			for x := x0; x < x0+36; x++ {
				img.SetNRGBA(x, y, mixSRGB(demoGold, demoGoldDark, float32(math.Abs(float64(x-x0-18))/18)))
			}
		}
	}
	for _, x := range []float64{32, 1280} {
		disc(img, x, 160, 26, demoGoldDark)
		disc(img, x, 160, 16, demoGem)
	}
	return img
}

// band is a gold band across img from y0 to y1, shaded at its edges.
func band(img *image.NRGBA, y0, y1 int) {
	for y := y0; y < y1; y++ {
		t := math.Abs(float64(y-y0)-float64(y1-y0)/2) / (float64(y1-y0) / 2)
		for x := range img.Bounds().Dx() {
			img.SetNRGBA(x, y, mixSRGB(demoGold, demoGoldDark, float32(t*t)))
		}
	}
}

// disc is a round spot of c on img, smooth at its edge.
func disc(img *image.NRGBA, cx, cy, r float64, c colorT) {
	for y := int(cy - r - 1); y <= int(cy+r+1); y++ {
		for x := int(cx - r - 1); x <= int(cx+r+1); x++ {
			if !(image.Point{x, y}).In(img.Bounds()) {
				continue
			}
			a := min(max(r-math.Hypot(float64(x)-cx, float64(y)-cy)+0.5, 0), 1)
			if a == 0 {
				continue
			}
			old := img.NRGBAAt(x, y)
			out := mixSRGB(color.NRGBA{R: old.R, G: old.G, B: old.B, A: 0xff}, c, float32(a))
			if old.A == 0 {
				out = c
				out.A = uint8(a * 255)
			}
			img.SetNRGBA(x, y, out)
		}
	}
}

// demoPNG is img as a PNG file.
func demoPNG(img image.Image) []byte {
	var b bytes.Buffer
	png.Encode(&b, img)
	return b.Bytes()
}
