package lottie

import (
	"image"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// square is a Lottie animation of 100 by 100 at 30 frames a second, 10
// frames long: a red square of 20 moving from the left (center at 25, 50)
// to the right (75, 50), and a fixed blue one at half opacity, centered at
// 50, 85.
const square = `{"v":"5.5.2","fr":30,"ip":0,"op":10,"w":100,"h":100,"layers":[
{"ddd":0,"ind":1,"ty":4,"nm":"red","sr":1,"ao":0,"ip":0,"op":10,"st":0,"bm":0,
 "ks":{"o":{"a":0,"k":100},"r":{"a":0,"k":0},"a":{"a":0,"k":[0,0,0]},"s":{"a":0,"k":[100,100,100]},
  "p":{"a":1,"k":[{"t":0,"s":[25,50,0],"e":[75,50,0],"i":{"x":1,"y":1},"o":{"x":0,"y":0}},{"t":9,"s":[75,50,0]}]}},
 "shapes":[{"ty":"gr","it":[
  {"ty":"rc","d":1,"s":{"a":0,"k":[20,20]},"p":{"a":0,"k":[0,0]},"r":{"a":0,"k":0}},
  {"ty":"fl","c":{"a":0,"k":[1,0,0,1]},"o":{"a":0,"k":100}},
  {"ty":"tr","p":{"a":0,"k":[0,0]},"a":{"a":0,"k":[0,0]},"s":{"a":0,"k":[100,100]},"r":{"a":0,"k":0},"o":{"a":0,"k":100}}]}]},
{"ddd":0,"ind":2,"ty":4,"nm":"blue","sr":1,"ao":0,"ip":0,"op":10,"st":0,"bm":0,
 "ks":{"o":{"a":0,"k":100},"r":{"a":0,"k":0},"a":{"a":0,"k":[0,0,0]},"s":{"a":0,"k":[100,100,100]},"p":{"a":0,"k":[50,85,0]}},
 "shapes":[{"ty":"gr","it":[
  {"ty":"rc","d":1,"s":{"a":0,"k":[20,20]},"p":{"a":0,"k":[0,0]},"r":{"a":0,"k":0}},
  {"ty":"fl","c":{"a":0,"k":[0,0,1,1]},"o":{"a":0,"k":50}},
  {"ty":"tr","p":{"a":0,"k":[0,0]},"a":{"a":0,"k":[0,0]},"s":{"a":0,"k":[100,100]},"r":{"a":0,"k":0},"o":{"a":0,"k":100}}]}]}]}`

func TestRenderSquare(t *testing.T) {
	a, err := Load([]byte(square))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if a.FrameCount() != 10 || a.FrameRate() != 30 {
		t.Fatalf("frames %d at %v a second, want 10 at 30", a.FrameCount(), a.FrameRate())
	}
	if w, h := a.Size(); w != 100 || h != 100 {
		t.Fatalf("size %dx%d, want 100x100", w, h)
	}
	if d := a.FrameDelay(); d < 33*time.Millisecond || d > 34*time.Millisecond {
		t.Fatalf("frame delay %v, want a 30th of a second", d)
	}
	at := func(img *image.RGBA, x, y int) [4]uint8 {
		i := img.PixOffset(x, y)
		return [4]uint8(img.Pix[i : i+4])
	}
	red, clear := [4]uint8{255, 0, 0, 255}, [4]uint8{}

	first := a.Render(0, 100, 100)
	if got := at(first, 25, 50); got != red {
		t.Errorf("frame 0 at (25, 50) = %v, want red", got)
	}
	if got := at(first, 75, 50); got != clear {
		t.Errorf("frame 0 at (75, 50) = %v, want transparent", got)
	}
	if got := at(first, 2, 2); got != clear {
		t.Errorf("frame 0 at (2, 2) = %v, want transparent", got)
	}
	// Half-opaque blue is premultiplied: blue as strong as its alpha.
	if got := at(first, 50, 85); got[0] != 0 || got[1] != 0 || got[3] < 120 || got[3] > 135 || got[2] != got[3] {
		t.Errorf("frame 0 at (50, 85) = %v, want premultiplied half blue", got)
	}

	last := a.Render(9, 100, 100)
	if got := at(last, 75, 50); got != red {
		t.Errorf("frame 9 at (75, 50) = %v, want red", got)
	}
	if got := at(last, 25, 50); got != clear {
		t.Errorf("frame 9 at (25, 50) = %v, want transparent", got)
	}

	// At twice the size, and in a wider picture, the animation is scaled
	// and centered.
	wide := a.Render(0, 400, 200)
	if got := at(wide, 100+50, 100); got != red {
		t.Errorf("wide frame 0 at (150, 100) = %v, want red", got)
	}
	if got := at(wide, 50, 100); got != clear {
		t.Errorf("wide frame 0 at (50, 100) = %v, want transparent", got)
	}

	// The same frame drawn again comes out the same: rlottie skips the
	// update of an unchanged frame, but still draws it.
	again := a.Render(0, 100, 100)
	if string(again.Pix) != string(first.Pix) {
		t.Error("frame 0 drawn twice differs")
	}
}

func TestLoadInvalid(t *testing.T) {
	for _, data := range []string{"", "{", "not json", `{"v":"5.5.2"}`, "\x89PNG\r\n\x1a\n"} {
		if a, err := Load([]byte(data)); err == nil {
			a.Close()
			t.Errorf("Load(%q) succeeded", data)
		}
	}
}

func TestClose(t *testing.T) {
	a, err := Load([]byte(square))
	if err != nil {
		t.Fatal(err)
	}
	a.Close()
	a.Close()
	if a.Render(0, 10, 10) != nil {
		t.Error("Render after Close returned a picture")
	}
}

// TestWave draws Discord's "Wave" sticker, a Lottie animation, from its CDN;
// it is skipped offline. LINKCORD_LOTTIE_PNG names a folder to write some of
// its frames to, to look at.
func TestWave(t *testing.T) {
	if testing.Short() {
		t.Skip("needs the network")
	}
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Get("https://cdn.discordapp.com/stickers/749054660769218631.json")
	if err != nil {
		t.Skip("no network: ", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Skip("CDN answered ", resp.Status)
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Skip("download: ", err)
	}
	a, err := Load(data)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	t.Logf("%d frames at %v a second, %v", a.FrameCount(), a.FrameRate(), func() image.Point { w, h := a.Size(); return image.Pt(w, h) }())
	dir := os.Getenv("LINKCORD_LOTTIE_PNG")
	start := time.Now()
	for f := range a.FrameCount() {
		img := a.Render(f, 160, 160)
		opaque := 0
		for i := 3; i < len(img.Pix); i += 4 {
			if img.Pix[i] != 0 {
				opaque++
			}
		}
		if opaque < 160*160/50 {
			t.Errorf("frame %d has %d pixels drawn", f, opaque)
		}
		if dir != "" && f%10 == 0 {
			out, err := os.Create(filepath.Join(dir, "wave_"+string(rune('a'+f/10))+".png"))
			if err != nil {
				t.Fatal(err)
			}
			png.Encode(out, img)
			out.Close()
		}
	}
	t.Logf("all frames at 160x160 in %v", time.Since(start))

	// Wumpus has his face: his eyes are black at (105, 168) and (212, 168)
	// of frame 45 at its own size. rlottie's budget of shape points once
	// dropped every part drawn above his head.
	img := a.Render(45, 320, 320)
	for _, p := range []image.Point{{105, 168}, {212, 168}} {
		i := img.PixOffset(p.X, p.Y)
		if px := img.Pix[i : i+4]; px[3] < 200 || px[0] > 60 || px[1] > 60 || px[2] > 60 {
			t.Errorf("frame 45 at %v = %v, want the black of an eye", p, px)
		}
	}
}
