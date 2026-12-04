package gui

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gioui.org/app"
	"gioui.org/gpu/headless"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"github.com/ayn2op/arikawa/v3/discord"
)

// TestStreamLoadingRender draws a stream's card while it loads, and the
// voice state icons, to LINKCORD_TRIM_RENDER/stream-loading.png.
func TestStreamLoadingRender(t *testing.T) {
	out := os.Getenv("LINKCORD_TRIM_RENDER")
	if out == "" {
		t.Skip("set LINKCORD_TRIM_RENDER to a folder to draw it")
	}
	const w, h = 520, 340
	win, err := headless.NewWindow(w, h)
	if err != nil {
		t.Fatal(err)
	}
	defer win.Release()
	uiLang = "es"
	defer func() { uiLang = "" }()
	c := &chatView{u: &ui{th: newTheme(), win: new(app.Window)}}
	var ops op.Ops
	gtx := layout.Context{Ops: &ops, Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Now: time.UnixMilli(1_000_100), Constraints: layout.Exact(image.Pt(w, h))}
	c.layoutStreamLoading(gtx, image.Pt(w, 290), 8)
	t2 := op.Offset(image.Pt(16, 300)).Push(gtx.Ops)
	igtx := gtx
	igtx.Constraints = layout.Constraints{Max: image.Pt(200, 30)}
	voiceStateIcons(igtx, discord.VoiceState{SelfMute: true, SelfDeaf: true}, 24)
	t2.Pop()
	if err := win.Frame(&ops); err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	if err := win.Screenshot(img); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(out, "stream-loading.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	png.Encode(f, img)
}
