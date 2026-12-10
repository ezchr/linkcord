package gui

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"testing"
	"time"

	"gioui.org/app"
	"gioui.org/layout"
	"gioui.org/op"
	"github.com/ayn2op/arikawa/v3/discord"
)

// lottieSquare is a Lottie animation of 100 by 100, frames long at rate
// frames a second: a red square moving from left to right.
func lottieSquare(rate, frames int) string {
	return fmt.Sprintf(`{"v":"5.5.2","fr":%d,"ip":0,"op":%d,"w":100,"h":100,"layers":[
{"ddd":0,"ind":1,"ty":4,"nm":"red","sr":1,"ao":0,"ip":0,"op":%[2]d,"st":0,"bm":0,
 "ks":{"o":{"a":0,"k":100},"r":{"a":0,"k":0},"a":{"a":0,"k":[0,0,0]},"s":{"a":0,"k":[100,100,100]},
  "p":{"a":1,"k":[{"t":0,"s":[25,50,0],"e":[75,50,0],"i":{"x":1,"y":1},"o":{"x":0,"y":0}},{"t":%d,"s":[75,50,0]}]}},
 "shapes":[{"ty":"gr","it":[
  {"ty":"rc","d":1,"s":{"a":0,"k":[20,20]},"p":{"a":0,"k":[0,0]},"r":{"a":0,"k":0}},
  {"ty":"fl","c":{"a":0,"k":[1,0,0,1]},"o":{"a":0,"k":100}},
  {"ty":"tr","p":{"a":0,"k":[0,0]},"a":{"a":0,"k":[0,0]},"s":{"a":0,"k":[100,100]},"r":{"a":0,"k":0},"o":{"a":0,"k":100}}]}]}]}`,
		rate, frames, frames-1)
}

func TestLottieStickerURL(t *testing.T) {
	if got := lottieStickerURL(discord.StickerItem{ID: 749054660769218631, FormatType: discord.StickerFormatLottie}); got != "https://cdn.discordapp.com/stickers/749054660769218631.json" {
		t.Errorf("Lottie sticker URL %q", got)
	}
	for _, s := range []discord.StickerItem{
		{ID: 1, FormatType: discord.StickerFormatPNG},
		{ID: 1, FormatType: discord.StickerFormatAPNG},
		{ID: 1, FormatType: stickerFormatGIF},
		{FormatType: discord.StickerFormatLottie},
	} {
		if got := lottieStickerURL(s); got != "" {
			t.Errorf("%+v gave %q", s, got)
		}
	}
}

func TestRenderLottie(t *testing.T) {
	for _, tc := range []struct {
		name         string
		rate, frames int
		size         int
		still        bool
		want         int
		delay        time.Duration
	}{
		{"every frame", 30, 10, 64, false, 10, time.Second / 30},
		{"still", 30, 10, 64, true, 1, time.Second / 30},
		// At 120 frames a second, every other one is kept, at 60.
		{"capped at 60 a second", 120, 20, 32, false, 10, time.Second / 60},
		// 40 frames of 1024 square are 160 MB: those within animBudget
		// are kept, evenly.
		{"within budget", 30, 40, 1024, false, 4, 10 * time.Second / 30},
	} {
		frames, delay, err := renderLottie([]byte(lottieSquare(tc.rate, tc.frames)), tc.size, tc.still)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if len(frames) != tc.want {
			t.Errorf("%s: %d frames, want %d", tc.name, len(frames), tc.want)
		}
		if d := delay - tc.delay; d < -time.Millisecond || d > time.Millisecond {
			t.Errorf("%s: frames of %v, want %v", tc.name, delay, tc.delay)
		}
		if got := int64(len(frames)) * int64(tc.size*tc.size*4); !tc.still && got > animBudget {
			t.Errorf("%s: %d bytes kept, over the budget", tc.name, got)
		}
	}
	if _, _, err := renderLottie([]byte("not json"), 64, false); err == nil {
		t.Error("renderLottie of a broken animation succeeded")
	}
}

type lottieFixtureTransport map[string]string

func (f lottieFixtureTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	body, ok := f[r.URL.Path]
	status := http.StatusOK
	if !ok {
		status = http.StatusNotFound
	}
	return &http.Response{
		StatusCode: status, Status: http.StatusText(status), Header: make(http.Header),
		Body: io.NopCloser(bytes.NewReader([]byte(body))), Request: r,
	}, nil
}

// TestLottieStickerFrames loads a Lottie sticker as the chat does: nothing
// while it loads, then frames that follow the clock, and a failure for an
// animation that cannot be read.
func TestLottieStickerFrames(t *testing.T) {
	u := &ui{win: new(app.Window), focused: true}
	u.images = &images{
		entries: make(map[string]*imageEntry),
		sem:     make(chan struct{}, 2), decode: make(chan struct{}, 2),
		client: &http.Client{Transport: lottieFixtureTransport{
			"/stickers/1.json": lottieSquare(30, 10),
			"/stickers/2.json": "not json",
		}},
	}
	lc := &lottieCache{entries: make(map[string]*lottieEntry)}
	good, bad := "https://cdn.discordapp.com/stickers/1.json", "https://cdn.discordapp.com/stickers/2.json"
	wait := func(url string) {
		t.Helper()
		for range 500 {
			lc.mu.Lock()
			state := lc.entries[fmt.Sprintf("%d:%t:%s", 48, false, url)].state
			lc.mu.Unlock()
			if state != imageLoading {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("%s did not load", url)
	}
	ctx := func(now time.Time) layout.Context { return layout.Context{Ops: new(op.Ops), Now: now} }

	if img, failed := lc.frame(ctx(animEpoch), u, good, 48); img != nil || failed {
		t.Fatal("a sticker loading gave a frame or a failure")
	}
	lc.frame(ctx(animEpoch), u, bad, 48)
	wait(good)
	wait(bad)

	first, failed := lc.frame(ctx(animEpoch), u, good, 48)
	if first == nil || failed {
		t.Fatal("no frame once loaded")
	}
	again, _ := lc.frame(ctx(animEpoch.Add(time.Second/60)), u, good, 48)
	later, _ := lc.frame(ctx(animEpoch.Add(time.Second/30*5)), u, good, 48)
	if *again != *first || *later == *first {
		t.Error("frames do not follow the clock at 30 a second")
	}
	looped, _ := lc.frame(ctx(animEpoch.Add(time.Second/3)), u, good, 48)
	if *looped != *first {
		t.Error("the animation does not loop after its 10 frames")
	}
	u.focused = false
	if paused, _ := lc.frame(ctx(animEpoch.Add(time.Second/30*5)), u, good, 48); *paused != *first {
		t.Error("the animation plays with the window in the background")
	}

	if img, failed := lc.frame(ctx(animEpoch), u, bad, 48); img != nil || !failed {
		t.Error("a broken animation did not fail")
	}
	lc.mu.Lock()
	defer lc.mu.Unlock()
	if want := int64(10 * 48 * 48 * 4); lc.bytes != want {
		t.Errorf("%d bytes counted, want %d", lc.bytes, want)
	}
	if len(lc.entries) != 2 {
		t.Errorf("%d entries, want 2", len(lc.entries))
	}
}
