package gui

import (
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/paint"
	"github.com/ayn2op/arikawa/v3/discord"
	"github.com/ezchr/linkcord/internal/lottie"
)

// Discord's own stickers, such as Wave, are Lottie animations: vector
// shapes moving, in JSON, which its CDN has in no other format. They are
// drawn here with rlottie, at the size they are shown, every frame once,
// and played from memory like a GIF.

// lottieCacheBudget bounds the frames kept of all Lottie stickers. Wave at
// 160 pixels is 120 frames of 100 KB, 12 MB; what is on the window is kept
// even over the budget, as images does.
const lottieCacheBudget = 48 << 20

// lottieStickerURL is where the CDN has the animation of a Lottie sticker,
// or "" if s is not one.
func lottieStickerURL(s discord.StickerItem) string {
	if !s.ID.IsValid() || s.FormatType != discord.StickerFormatLottie {
		return ""
	}
	return "https://cdn.discordapp.com/stickers/" + s.ID.String() + ".json"
}

type lottieEntry struct {
	state    imageState
	failedAt time.Time
	// frames are the frames kept, each shown for delay.
	frames []paint.ImageOp
	delay  time.Duration
	bytes  int64
	// shownAt is when the sticker was last laid out: one off screen for
	// animIdleDrop lets its frames go, and is drawn again if it returns.
	shownAt time.Time
}

// lottieCache keeps the drawn frames of Lottie stickers, by size and
// address. It is the package's, not the window's images, so that it outlives
// a switch of Performance Mode; the entries of each mode are apart.
type lottieCache struct {
	mu      sync.Mutex
	entries map[string]*lottieEntry
	bytes   int64
	swept   time.Time
}

var lottieStickers = &lottieCache{entries: make(map[string]*lottieEntry)}

// frame returns the frame of the Lottie animation at url due now, drawn at
// size pixels square, asking for a redraw when the next is due; nil while it
// loads or if it failed, which failed reports. Like images.frame, it stays on
// its first frame in Performance Mode and while the window is minimized or
// in the background.
func (lc *lottieCache) frame(gtx layout.Context, u *ui, url string, size int) (img *paint.ImageOp, failed bool) {
	im := u.images
	if url == "" || size < 1 || im == nil {
		return nil, false
	}
	now := gtx.Now
	if now.IsZero() {
		now = time.Now()
	}
	still := im.lowPower
	key := fmt.Sprintf("%d:%t:%s", size, still, url)
	lc.mu.Lock()
	defer lc.mu.Unlock()
	lc.sweepLocked(now)
	e, ok := lc.entries[key]
	if ok && e.state == imageFailed && now.Sub(e.failedAt) > imageRetryAfter {
		delete(lc.entries, key)
		ok = false
	}
	if !ok {
		e = &lottieEntry{state: imageLoading}
		lc.entries[key] = e
		go lc.load(u, im, e, url, size, still)
	}
	e.shownAt = now
	switch e.state {
	case imageLoading:
		return nil, false
	case imageFailed:
		return nil, true
	}
	if len(e.frames) < 2 || still || u.minimized || !u.focused {
		f := e.frames[0]
		return &f, false
	}
	// Counted from animEpoch, the same sticker shown twice moves in step.
	n := int64(len(e.frames))
	k := max(int64(now.Sub(animEpoch)/e.delay), 0)
	next := animEpoch.Add(time.Duration(k+1) * e.delay)
	gtx.Execute(op.InvalidateCmd{At: now.Add(max(next.Sub(now), animFrameMin))})
	f := e.frames[k%n]
	return &f, false
}

// load downloads the animation at url, through images so that it is kept on
// disk as downloaded, and draws its frames at size pixels.
func (lc *lottieCache) load(u *ui, im *images, e *lottieEntry, url string, size int, still bool) {
	im.sem <- struct{}{}
	data, err := im.fetch(url)
	<-im.sem
	var frames []paint.ImageOp
	var delay time.Duration
	if err == nil {
		frames, delay, err = renderLottie(data, size, still)
	}
	lc.mu.Lock()
	if err != nil {
		slog.Warn("failed to load Lottie sticker", "url", url, "err", err)
		e.state = imageFailed
		e.failedAt = time.Now()
	} else {
		e.frames, e.delay = frames, delay
		e.bytes = int64(len(frames)) * int64(size) * int64(size) * 4
		e.state = imageReady
		lc.bytes += e.bytes
		lc.trimLocked(e)
	}
	lc.mu.Unlock()
	if u.win != nil {
		u.win.Invalidate()
	}
}

// renderLottie draws the frames of a Lottie animation at size pixels square:
// only the first if still. Frames beyond what animBudget allows, or faster
// than animFrameMin, are skipped evenly, and those kept show longer, so the
// animation keeps its speed.
func renderLottie(data []byte, size int, still bool) ([]paint.ImageOp, time.Duration, error) {
	if size > animationMaxSide {
		return nil, 0, errors.New("lottie sticker too large")
	}
	a, err := lottie.Load(data)
	if err != nil {
		return nil, 0, err
	}
	defer a.Close()
	n, delay := a.FrameCount(), a.FrameDelay()
	if still {
		n = 1
	}
	keep := max(1, min(n, animBudget/max(size*size*4, 1)))
	step := (n + keep - 1) / keep
	if delay > 0 && delay < animFrameMin {
		step = max(step, int((animFrameMin+delay-1)/delay))
	}
	var frames []paint.ImageOp
	for f := 0; f < n; f += step {
		img := a.Render(f, size, size)
		if img == nil {
			return nil, 0, errors.New("lottie sticker could not be drawn")
		}
		frames = append(frames, paint.NewImageOp(img))
	}
	return frames, max(delay*time.Duration(step), animFrameMin), nil
}

// sweepLocked lets go, every few seconds, the frames of stickers off the
// window for animIdleDrop.
func (lc *lottieCache) sweepLocked(now time.Time) {
	if now.Sub(lc.swept) < 5*time.Second {
		return
	}
	lc.swept = now
	for key, e := range lc.entries {
		if e.state != imageLoading && now.Sub(e.shownAt) > animIdleDrop {
			lc.bytes -= e.bytes
			delete(lc.entries, key)
		}
	}
}

// trimLocked lets go of the stickers shown longest ago while the frames kept
// are over lottieCacheBudget, but not of protect nor of those shown in the
// last second, which are on the window.
func (lc *lottieCache) trimLocked(protect *lottieEntry) {
	for lc.bytes > lottieCacheBudget {
		var oldestKey string
		var oldest *lottieEntry
		for key, e := range lc.entries {
			if e == protect || e.state != imageReady || time.Since(e.shownAt) < time.Second {
				continue
			}
			if oldest == nil || e.shownAt.Before(oldest.shownAt) {
				oldestKey, oldest = key, e
			}
		}
		if oldest == nil {
			return
		}
		lc.bytes -= oldest.bytes
		delete(lc.entries, oldestKey)
	}
}
