package gui

import (
	"fmt"
	"image"
	"testing"
	"time"

	"gioui.org/io/input"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/paint"
)

func TestImageCacheEviction(t *testing.T) {
	budget := imagePoolBytes[poolMedia]
	entryBytes := budget / 2
	oldest := &imageEntry{state: imageReady, bytes: entryBytes, used: 1}
	recent := &imageEntry{state: imageReady, bytes: entryBytes, used: 3}
	current := &imageEntry{state: imageReady, bytes: entryBytes, used: 4}
	loading := &imageEntry{state: imageLoading}
	im := &images{
		cacheBytes: [imagePools]int64{poolMedia: 3 * entryBytes},
		cacheCount: [imagePools]int{poolMedia: 4},
		entries: map[string]*imageEntry{
			"oldest": oldest, "recent": recent, "current": current, "loading": loading,
		},
	}
	im.trimCacheLocked(current)
	if _, ok := im.entries["oldest"]; ok {
		t.Fatal("least recently used pixels were retained")
	}
	if im.entries["recent"] != recent || im.entries["current"] != current || im.entries["loading"] != loading {
		t.Fatal("recent or in-flight entries were evicted")
	}
	if im.cacheBytes[poolMedia] != budget {
		t.Fatalf("cache bytes = %d, want %d", im.cacheBytes[poolMedia], budget)
	}
}

// TestImageCacheKeepsShown keeps the pictures on the window while a big one,
// as a GIF opened, holds the cache over its budget: released, they would
// load again and release one another over and over.
func TestImageCacheKeepsShown(t *testing.T) {
	big := &imageEntry{state: imageReady, bytes: imagePoolBytes[poolMedia]}
	avatar := &imageEntry{state: imageReady, bytes: 1 << 10}
	old := &imageEntry{state: imageReady, bytes: 1 << 10, used: 1}
	im := &images{
		cacheBytes: [imagePools]int64{poolMedia: imagePoolBytes[poolMedia] + 2<<10},
		cacheCount: [imagePools]int{poolMedia: 3},
		entries:    map[string]*imageEntry{"big": big, "avatar": avatar, "old": old},
		clock:      5,
	}
	im.newFrame()
	im.newFrame()
	avatar.used, big.used = 6, 7
	im.trimCacheLocked(big)
	if im.entries["avatar"] != avatar {
		t.Fatal("a picture on the window was released")
	}
	if _, ok := im.entries["old"]; ok {
		t.Fatal("a picture off the window was kept over the budget")
	}
}

func TestImageCacheEntryLimit(t *testing.T) {
	im := &images{entries: make(map[string]*imageEntry)}
	limit := imagePoolEntries[poolMedia]
	for i := range limit + 10 {
		im.entries[fmt.Sprint(i)] = &imageEntry{state: imageFailed, used: uint64(i)}
		im.cacheCount[poolMedia]++
	}
	im.trimCacheLocked(nil)
	if len(im.entries) != limit {
		t.Fatalf("retained %d entries", len(im.entries))
	}
	for i := range 10 {
		if _, ok := im.entries[fmt.Sprint(i)]; ok {
			t.Fatal("old failure entries were retained")
		}
	}
}

func TestImagePendingLimit(t *testing.T) {
	im := &images{entries: make(map[string]*imageEntry), pendingLoads: imagePendingLoads}
	if im.get("https://example.invalid/image.png", 32) != nil || len(im.entries) != 0 {
		t.Fatal("a new worker was registered beyond the pending-load limit")
	}
}

func TestMinimizedAnimationDoesNotRedraw(t *testing.T) {
	first := paint.NewImageOp(image.NewRGBA(image.Rect(0, 0, 2, 2)))
	second := paint.NewImageOp(image.NewRGBA(image.Rect(0, 0, 2, 2)))
	im := &images{
		u: &ui{focused: false, minimized: true},
		entries: map[string]*imageEntry{
			"2:test": {
				state: imageReady, op: first, frames: []paint.ImageOp{first, second},
				delays: []time.Duration{time.Millisecond, time.Millisecond},
				cycle:  2 * time.Millisecond,
			},
		},
	}
	var ops op.Ops
	var router input.Router
	gtx := layout.Context{Ops: &ops, Source: router.Source(), Now: animEpoch.Add(time.Millisecond)}
	if im.frame(gtx, "test", 2) == nil {
		t.Fatal("background animation lost its poster")
	}
	router.Frame(&ops)
	if _, redraw := router.WakeupTime(); redraw {
		t.Fatal("background animation requested a redraw")
	}

	// A visible window in the background pauses too, as Discord plays GIFs
	// only while it is in front: the frames redraw the whole window.
	ops.Reset()
	var unfocusedRouter input.Router
	gtx.Source = unfocusedRouter.Source()
	im.u.minimized = false
	gtx.Now = animEpoch
	im.frame(gtx, "test", 2)
	unfocusedRouter.Frame(&ops)
	if _, redraw := unfocusedRouter.WakeupTime(); redraw {
		t.Fatal("background window requested a redraw")
	}

	// In front, it plays at its own pace.
	ops.Reset()
	var focusedRouter input.Router
	gtx.Source = focusedRouter.Source()
	im.u.focused = true
	im.frame(gtx, "test", 2)
	focusedRouter.Frame(&ops)
	at, redraw := focusedRouter.WakeupTime()
	if !redraw || !at.Equal(gtx.Now.Add(animFrameMin)) {
		t.Fatalf("focused window not capped at 60 fps: %v, %v", at, redraw)
	}

	ops.Reset()
	var lowPowerRouter input.Router
	gtx.Source = lowPowerRouter.Source()
	im.lowPower = true
	im.frame(gtx, "test", 2)
	lowPowerRouter.Frame(&ops)
	if _, redraw := lowPowerRouter.WakeupTime(); redraw {
		t.Fatal("low-power preview requested an animation redraw")
	}
}

func TestImageKeyIgnoresSignature(t *testing.T) {
	a := "https://cdn.discordapp.com/attachments/1/2/p.png?ex=aa&is=bb&hm=cc&width=300&height=200"
	b := "https://cdn.discordapp.com/attachments/1/2/p.png?ex=dd&is=ee&hm=ff&width=300&height=200"
	if imageKey(300, a) != imageKey(300, b) {
		t.Fatalf("keys differ: %q %q", imageKey(300, a), imageKey(300, b))
	}
	if imageKey(300, a) == imageKey(300, "https://cdn.discordapp.com/attachments/1/3/p.png?hm=cc&width=300&height=200") {
		t.Fatal("different pictures share a key")
	}
	other := "https://example.com/p.png?hm=1"
	if unsignedURL(other) != other {
		t.Fatal("non-Discord address changed")
	}
}

// TestImagePoolsApart keeps the emoji and icons when pictures posted in chat
// fill their own cache.
func TestImagePoolsApart(t *testing.T) {
	for raw, want := range map[string]imagePoolID{
		"https://cdn.discordapp.com/emojis/1.webp?size=48":                  poolArtwork,
		"https://media.discordapp.net/stickers/2.png":                       poolArtwork,
		"https://cdn.discordapp.com/avatars/3/abc.png":                      poolArtwork,
		"https://cdn.discordapp.com/guilds/4/users/5/avatars/abc.png":       poolArtwork,
		"https://cdn.discordapp.com/icons/6/abc.png":                        poolArtwork,
		"https://cdn.discordapp.com/attachments/1/2/p.png?hm=cc":            poolMedia,
		"https://media.discordapp.net/attachments/1/2/p.gif?width=300":      poolMedia,
		"https://media.discordapp.net/external/abc/https/example.com/a.png": poolMedia,
		"https://media.tenor.com/x/cat.gif":                                 poolMedia,
	} {
		if got := imagePool(raw); got != want {
			t.Errorf("imagePool(%q) = %d, want %d", raw, got, want)
		}
	}

	emoji := &imageEntry{state: imageReady, bytes: 1 << 10, used: 1, pool: poolArtwork}
	big := &imageEntry{state: imageReady, bytes: imagePoolBytes[poolMedia], used: 2}
	newer := &imageEntry{state: imageReady, bytes: 1 << 20, used: 3}
	im := &images{
		entries:    map[string]*imageEntry{"emoji": emoji, "big": big, "newer": newer},
		cacheBytes: [imagePools]int64{poolMedia: imagePoolBytes[poolMedia] + 1<<20, poolArtwork: 1 << 10},
		cacheCount: [imagePools]int{poolMedia: 2, poolArtwork: 1},
	}
	im.trimCacheLocked(newer)
	if im.entries["emoji"] != emoji {
		t.Fatal("an emoji, older than the pictures, was let go for them")
	}
	if _, ok := im.entries["big"]; ok {
		t.Fatal("the media cache stayed over its budget")
	}
}
