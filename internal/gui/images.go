package gui

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	neturl "net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	_ "image/jpeg"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"github.com/ezchr/linkcord/internal/wicimg"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// imageState is how far the loading of an image got.
type imageState int

const (
	imageLoading imageState = iota
	imageReady
	imageFailed
)

type imageEntry struct {
	state imageState
	// failedAt is when the load failed: it is tried again after
	// imageRetryAfter, as a download that timed out may work now.
	failedAt time.Time
	bytes    int64
	used     uint64
	// pool is the cache the entry counts against: pictures, videos and
	// GIFs posted in chat, or Discord's own artwork (see imagePool).
	pool imagePoolID
	// op is the picture, or the first frame of an animation.
	op paint.ImageOp
	// frames and delays are the frames of a GIF or APNG and how long each
	// shows; cycle is how long they all take.
	frames []paint.ImageOp
	delays []time.Duration
	cycle  time.Duration
	// shownAt is when an animation was last laid out: one off screen for
	// animIdleDrop lets its frames go, and is decoded again if it returns.
	shownAt time.Time
}

// animEpoch is when animations start, so that the same GIF shown twice
// moves in step.
var animEpoch = time.Now()

// animBudget limits retained frames per animation. Source canvas limits are
// separate so that reducing retained frames does not reject normal APNGs.
const animBudget = 16 << 20

// animFrameMin caps animations at 60 frames a second: those made at 60 play
// at their own pace, while a GIF asking for 10 ms frames (most browsers
// treat it as 100 ms) would otherwise redraw the whole window at every
// vsync.
const animFrameMin = time.Second / 60

// animIdleDrop is how long an animation not laid out keeps its frames.
const animIdleDrop = 30 * time.Second

const (
	imagePendingLoads     = 64
	animationMaxSide      = 2048
	animationCanvasBudget = 48 << 20
	imageRetryAfter       = 20 * time.Second
)

// imageKey is what a picture is kept under, in memory and on disk. The
// signature Discord adds to attachment addresses (ex, is, hm) changes when it
// expires, so it is left out: the same picture is not downloaded again
// because its address was signed again.
func imageKey(size int, url string) string {
	return fmt.Sprintf("%d:%s", size, unsignedURL(url))
}

// unsignedURL is url without the signature of Discord's attachment addresses.
func unsignedURL(raw string) string {
	if !strings.Contains(raw, "hm=") {
		return raw
	}
	u, err := neturl.Parse(raw)
	if err != nil || !discordMediaHost(u.Hostname()) {
		return raw
	}
	q := u.Query()
	q.Del("ex")
	q.Del("is")
	q.Del("hm")
	u.RawQuery = q.Encode()
	return u.String()
}

// images loads small pictures such as avatars and server icons in the
// background, scales them to the size they are shown at, and keeps them in
// memory and on disk so that they download once.
type images struct {
	u *ui

	mu           sync.Mutex
	entries      map[string]*imageEntry
	cacheBytes   [imagePools]int64
	cacheCount   [imagePools]int
	clock        uint64
	pendingLoads int
	// shown is the clock when the frame before the current one started:
	// what was used since is on the window, and is not released.
	shown, frameStart uint64
	// animSwept is when newFrame last looked for animations off screen.
	animSwept time.Time

	// sem limits the downloads at once, for slow connections.
	sem chan struct{}
	// decode limits the cached images read from disk at once, so a fast
	// scroll doesn't start dozens of decodes competing with the window.
	decode chan struct{}
	// redraw is set while a redraw for loaded images is pending.
	redraw atomic.Bool
	// warming counts the pictures being kept on disk ahead of the picker.
	warming  atomic.Int32
	client   *http.Client
	dir      string
	lowPower bool

	// colors are the primary colors of avatars (by unsigned URL) asked by
	// avatarColor, computed once off the window's goroutine; a key with
	// ok false is being computed.
	colors map[string]avatarColorEntry

	// local are pictures picked on this computer and not sent yet, by a
	// token that stands for their hash in the addresses that show them, as
	// the Edit Profile window previews a new avatar or banner.
	local sync.Map // token → []byte
}

type avatarColorEntry struct {
	c  color.NRGBA
	ok bool
}

func newImages(u *ui) *images {
	base := filepath.Dir(logPath())
	dir := filepath.Join(base, "images")
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		// Preserve the cache from releases that used the Spanish folder name.
		_ = os.Rename(filepath.Join(base, "imagenes"), dir)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		slog.Warn("failed to create image cache dir", "err", err)
		dir = ""
	}
	if dir != "" {
		go func() {
			// Once the window has started, out of its way.
			time.Sleep(time.Minute)
			pruneDiskCache(dir, diskCacheMax, diskCacheKeep)
		}()
	}
	return &images{
		u:        u,
		entries:  make(map[string]*imageEntry),
		sem:      make(chan struct{}, 12),
		decode:   make(chan struct{}, 4),
		client:   &http.Client{Timeout: 30 * time.Second},
		dir:      dir,
		lowPower: performanceModeEnabled(),
		colors:   make(map[string]avatarColorEntry),
	}
}

// avatarColor returns the primary color of the picture at url as loaded at
// size pixels (see primaryColor), and false until it is known. It is computed
// once per picture, when it loads, or from the disk cache if it had loaded.
func (im *images) avatarColor(url string, size int) (color.NRGBA, bool) {
	if url == "" {
		return color.NRGBA{}, false
	}
	ck := unsignedURL(url)
	im.mu.Lock()
	defer im.mu.Unlock()
	if e, ok := im.colors[ck]; ok {
		return e.c, e.ok
	}
	if len(im.colors) > 4096 {
		clear(im.colors)
	}
	im.colors[ck] = avatarColorEntry{}
	key := imageKey(size, url)
	if e, ok := im.entries[key]; ok && e.state == imageReady {
		// Loaded before anyone asked: read its copy on disk again.
		go func() {
			im.decode <- struct{}{}
			img, err := im.fromDisk(stillKey(key, url))
			if err != nil {
				var frames []image.Image
				if frames, _, err = im.animFromDisk(key, size); err == nil && len(frames) > 0 {
					img = frames[0]
				}
			}
			<-im.decode
			if img == nil {
				im.mu.Lock()
				delete(im.colors, ck)
				im.mu.Unlock()
				return
			}
			im.setColor(ck, primaryColor(img))
		}()
	}
	return color.NRGBA{}, false
}

func (im *images) setColor(ck string, c color.NRGBA) {
	im.mu.Lock()
	im.colors[ck] = avatarColorEntry{c: c, ok: true}
	im.mu.Unlock()
	if im.u != nil {
		im.u.win.Invalidate()
	}
}

// get returns the picture at url scaled to size pixels, or nil while it loads
// or if it failed. The window is redrawn once it loads. An animated GIF
// returns its first frame; frame returns the one due.
// room reports whether another picture can start loading now.
func (im *images) room() bool {
	im.mu.Lock()
	defer im.mu.Unlock()
	return im.pendingLoads < imagePendingLoads/2
}

func (im *images) get(url string, size int) *paint.ImageOp {
	if url == "" {
		return nil
	}
	key := imageKey(size, url)
	im.mu.Lock()
	defer im.mu.Unlock()
	e, ok := im.entries[key]
	if ok && e.state == imageFailed && time.Since(e.failedAt) > imageRetryAfter {
		im.dropLocked(key, e)
		ok = false
	}
	if !ok {
		if im.pendingLoads >= imagePendingLoads {
			return nil
		}
		e = &imageEntry{state: imageLoading, pool: imagePool(url)}
		im.entries[key] = e
		im.cacheCount[e.pool]++
		im.pendingLoads++
		go im.load(key, url, size, e)
	}
	im.clock++
	e.used = im.clock
	im.trimCacheLocked(e)
	if e.state != imageReady {
		return nil
	}
	op := e.op
	return &op
}

// frame returns the picture at url scaled to size pixels like get, and for an
// animated GIF the frame due now, asking for a redraw when the next is due.
func (im *images) frame(gtx layout.Context, url string, size int) *paint.ImageOp {
	img := im.get(url, size)
	if img == nil {
		return nil
	}
	im.mu.Lock()
	defer im.mu.Unlock()
	e := im.entries[imageKey(size, url)]
	if e == nil || len(e.frames) < 2 || e.cycle <= 0 {
		return img
	}
	now := gtx.Now
	if now.IsZero() {
		now = time.Now()
	}
	e.shownAt = now
	// Low-power mode, and a window minimized or in the background, pause
	// playback, as Discord plays GIFs only while it is in front: each
	// frame of an animation redraws the whole window.
	if im.lowPower || (im.u != nil && (im.u.minimized || !im.u.focused)) {
		return img
	}
	pos := now.Sub(animEpoch) % e.cycle
	for i, d := range e.delays {
		if pos < d {
			// Only the animations laid out this frame ask for the next,
			// at the time their frame changes, no sooner than animFrameMin.
			gtx.Execute(op.InvalidateCmd{At: now.Add(max(d-pos, animFrameMin))})
			f := e.frames[i]
			return &f
		}
		pos -= d
	}
	return img
}

// failed reports whether the picture at url could not be loaded.
func (im *images) failed(url string, size int) bool {
	im.mu.Lock()
	defer im.mu.Unlock()
	e, ok := im.entries[imageKey(size, url)]
	return ok && e.state == imageFailed
}

func (im *images) load(key, url string, size int, e *imageEntry) {
	// The limit is for reading the disk only: holding it while downloading
	// let two pictures load at a time, which made emoji and stickers crawl.
	im.decode <- struct{}{}
	var frames []image.Image
	var delays []time.Duration
	var img image.Image
	var err error
	if im.lowPower {
		// The still kept on disk, small, before the whole animation,
		// decoded only for its first picture.
		if img, err = im.fromDisk(stillKey(key, url)); err != nil {
			frames, delays, err = im.animFromDisk(key, size)
		}
	} else {
		frames, delays, err = im.animFromDisk(key, size)
		if err != nil && !isGIFVideoURL(url) {
			img, err = im.fromDisk(stillKey(key, url))
		}
	}
	<-im.decode
	if err != nil {
		frames, delays, img, err = im.download(key, url, size)
	}
	if err == nil && len(frames) == 1 {
		img = frames[0]
	}
	ck := unsignedURL(url)
	var col color.NRGBA
	im.mu.Lock()
	ce, wantColor := im.colors[ck]
	im.mu.Unlock()
	if wantColor && !ce.ok && err == nil {
		src := img
		if src == nil && len(frames) > 0 {
			src = frames[0]
		}
		if src != nil {
			col = primaryColor(src)
		} else {
			wantColor = false
		}
	} else {
		wantColor = false
	}
	im.mu.Lock()
	if wantColor {
		im.colors[ck] = avatarColorEntry{c: col, ok: true}
	}
	switch {
	case err != nil:
		slog.Warn("failed to load image", "url", url, "err", err)
		e.state = imageFailed
		e.failedAt = time.Now()
	case len(frames) > 1:
		for _, f := range frames {
			e.frames = append(e.frames, paint.NewImageOp(f))
			e.bytes += imageBytes(f)
		}
		e.delays = delays
		for _, d := range delays {
			e.cycle += d
		}
		e.op = e.frames[0]
		e.state = imageReady
	default:
		e.op = paint.NewImageOp(img)
		e.bytes = imageBytes(img)
		e.state = imageReady
	}
	im.cacheBytes[e.pool] += e.bytes
	im.pendingLoads--
	im.trimCacheLocked(e)
	im.mu.Unlock()
	// One redraw at most every 50 ms, including failed loads so that their
	// fallback appears without waiting for another user event.
	if im.u != nil && im.redraw.CompareAndSwap(false, true) {
		time.AfterFunc(50*time.Millisecond, func() {
			im.redraw.Store(false)
			im.u.win.Invalidate()
		})
	}
}

// download fetches the picture at url and keeps it on disk: the frames of an
// animated GIF, or a still picture.
func (im *images) download(key, url string, size int) ([]image.Image, []time.Duration, image.Image, error) {
	im.sem <- struct{}{}
	defer func() { <-im.sem }()
	data, err := im.fetch(url)
	if err != nil {
		return nil, nil, nil, err
	}
	if isGIFVideoURL(url) {
		data, err = gifVideoData(data, size)
		if err != nil {
			return nil, nil, nil, err
		}
	}
	if isGIF(data) || isAPNG(data) {
		if im.lowPower {
			poster, err := decodeAnimationPoster(data, size)
			if err != nil {
				return nil, nil, nil, err
			}
			im.animToDisk(key, data)
			im.toDisk(stillKey(key, url), poster)
			return nil, nil, poster, nil
		}
		frames, delays, err := decodeAnimation(data, size)
		if err == nil && len(frames) > 1 {
			im.animToDisk(key, data)
			return frames, delays, nil, nil
		}
		if err == nil && len(frames) == 1 {
			// A single APNG frame may differ from its default PNG poster.
			im.toDisk(stillKey(key, url), frames[0])
			return nil, nil, frames[0], nil
		}
	}
	img, err := decodeScaled(data, size)
	if err != nil {
		return nil, nil, nil, err
	}
	im.toDisk(stillKey(key, url), img)
	return nil, nil, img, nil
}

// stillKey is the key a still picture is kept on disk under. Versions before
// animation kept the first frame of every GIF as a still under its key; the
// stills of GIF addresses moved to another key, so those are not taken for
// the animation.
func stillKey(key, url string) string {
	if isGIFVideoURL(url) {
		return key + "#gifv-still"
	}
	path, _, _ := strings.Cut(strings.ToLower(url), "?")
	if strings.HasSuffix(path, ".gif") {
		return key + "#still"
	}
	if strings.HasSuffix(path, ".png") || strings.HasSuffix(path, ".apng") {
		// A cached PNG from before APNG support may contain only frame one.
		return key + "#png-still-v2"
	}
	return key
}

// demoPictures are the pictures the demo makes itself, by their addresses,
// for what it shows that has none on Discord's servers.
var demoPictures sync.Map // string → []byte

// demoKey reports whether a picture's key is of one the demo makes, which
// is made again each time rather than kept on disk.
func demoKey(key string) bool {
	return strings.Contains(key, "demo:")
}

// fetch downloads the picture at url.
func (im *images) fetch(url string) ([]byte, error) {
	if data, ok := im.localPicture(url); ok {
		return data, nil
	}
	if data, ok := demoPictures.Load(url); ok {
		return data.([]byte), nil
	}
	// Small files, such as emoji and stickers, are kept as downloaded too,
	// so that showing them at another size needs no download.
	raw := ""
	if im.dir != "" && !isGIFVideoURL(url) {
		raw = strings.TrimSuffix(im.path("raw:"+unsignedURL(url)), ".png") + ".raw"
		if data, err := os.ReadFile(raw); err == nil {
			return data, nil
		}
	}
	data, err := im.fetchNet(url)
	if err == nil && raw != "" && len(data) <= 512<<10 {
		writeFile(raw, data)
	}
	return data, err
}

// addLocal has the addresses with token in them show data, a picture of
// this computer.
func (im *images) addLocal(token string, data []byte) {
	im.local.Store(token, data)
}

// localPicture is the picture added for a token in url, if any.
func (im *images) localPicture(url string) (data []byte, ok bool) {
	im.local.Range(func(k, v any) bool {
		if strings.Contains(url, k.(string)) {
			data, ok = v.([]byte)
			return false
		}
		return true
	})
	return data, ok
}

func (im *images) fetchNet(url string) ([]byte, error) {
	resp, err := im.client.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %s", resp.Status)
	}
	if strings.HasPrefix(strings.ToLower(resp.Header.Get("Content-Type")), "video/") && !isGIFVideoURL(url) {
		return nil, errors.New("media proxy returned a video instead of an image")
	}
	// Pictures shown in the chat are resized by Discord; a limit keeps a
	// broken server from filling the memory.
	return io.ReadAll(io.LimitReader(resp.Body, 16<<20))
}

// decodeScaled decodes a still picture and shrinks it to size pixels. On
// Windows, WIC shrinks it while it decodes; the Go decoders are used where it
// fails.
func decodeScaled(data []byte, size int) (image.Image, error) {
	if img, err := wicimg.Still(data, size); err == nil {
		return orient(img, exifOrientation(data)), nil
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	// Photos kept on their side are turned as they say.
	return scale(orient(src, exifOrientation(data)), size), nil
}

func isGIF(data []byte) bool {
	return bytes.HasPrefix(data, []byte("GIF8"))
}

// decodeGIF decodes the frames of a GIF as they are seen, each drawn over
// the ones before as the GIF says, shrunk to size pixels. A GIF of one frame
// returns no frames. Frames beyond what animBudget allows are merged into
// the ones kept, so the animation keeps its speed.
func decodeGIF(data []byte, size int) ([]image.Image, []time.Duration, error) {
	size = min(size, animationMaxSide)
	if frames, delays, err := wicimg.GIF(data, size, animBudget); err == nil {
		return frames, delays, nil
	}
	g, err := gif.DecodeAll(bytes.NewReader(data))
	if err != nil {
		return nil, nil, err
	}
	if len(g.Image) < 2 {
		return nil, nil, nil
	}
	bounds := image.Rect(0, 0, g.Config.Width, g.Config.Height)
	if bounds.Empty() {
		bounds = g.Image[0].Bounds()
	}
	sw, sh := fitSize(bounds.Dx(), bounds.Dy(), size)
	keep := max(1, min(len(g.Image), animBudget/max(sw*sh*4, 1)))
	step := (len(g.Image) + keep - 1) / keep

	canvas := image.NewRGBA(bounds)
	var frames []image.Image
	var delays []time.Duration
	for i, f := range g.Image {
		disposal := byte(0)
		if i < len(g.Disposal) {
			disposal = g.Disposal[i]
		}
		var before *image.RGBA
		if disposal == gif.DisposalPrevious {
			before = image.NewRGBA(bounds)
			draw.Draw(before, bounds, canvas, bounds.Min, draw.Src)
		}
		draw.Draw(canvas, f.Bounds(), f, f.Bounds().Min, draw.Over)
		// Like browsers, delays of 0 or 1 hundredths of a second show for a
		// tenth.
		d := 100 * time.Millisecond
		if i < len(g.Delay) && g.Delay[i] > 1 {
			d = time.Duration(g.Delay[i]) * 10 * time.Millisecond
		}
		if i%step == 0 {
			frames = append(frames, scaleCopy(canvas, size))
			delays = append(delays, d)
		} else {
			delays[len(delays)-1] += d
		}
		switch disposal {
		case gif.DisposalBackground:
			draw.Draw(canvas, f.Bounds(), image.Transparent, image.Point{}, draw.Src)
		case gif.DisposalPrevious:
			canvas = before
		}
	}
	return frames, delays, nil
}

// fitSize is the size of a w×h picture shrunk to fit a square of size.
func fitSize(w, h, size int) (int, int) {
	if w <= size && h <= size {
		return max(w, 1), max(h, 1)
	}
	if w > h {
		return size, max(size*h/w, 1)
	}
	return max(size*w/h, 1), size
}

// scale returns src shrunk to fit a square of size pixels.
func scale(src image.Image, size int) image.Image {
	b := src.Bounds()
	if b.Dx() <= size && b.Dy() <= size {
		return src
	}
	w, h := fitSize(b.Dx(), b.Dy(), size)
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Src, nil)
	return dst
}

// scaleCopy is scale that never returns src itself, for a canvas that keeps
// changing.
func scaleCopy(src *image.RGBA, size int) image.Image {
	b := src.Bounds()
	w, h := fitSize(b.Dx(), b.Dy(), size)
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	if w == b.Dx() && h == b.Dy() {
		draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
	} else {
		draw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Src, nil)
	}
	return dst
}

func (im *images) path(key string) string {
	sum := sha1.Sum([]byte(key))
	return filepath.Join(im.dir, hex.EncodeToString(sum[:])+".png")
}

func (im *images) fromDisk(key string) (image.Image, error) {
	if im.dir == "" || demoKey(key) {
		return nil, os.ErrNotExist
	}
	p := im.path(key)
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	// Its time is the last use, which pruneDiskCache keeps the newest by.
	now := time.Now()
	_ = os.Chtimes(p, now, now)
	return png.Decode(f)
}

func (im *images) toDisk(key string, img image.Image) {
	if im.dir == "" || demoKey(key) {
		return
	}
	var buf bytes.Buffer
	// Fastest compression: a cached picture is written once and read a few
	// times, and the default level took three times as long for a little
	// less disk.
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&buf, img); err != nil {
		return
	}
	writeFile(im.path(key), buf.Bytes())
}

// Animations are kept as downloaded and decoded again when loaded. The .gif
// cache extension stays for compatibility; the contents identify GIF or APNG.
func (im *images) animPath(key string) string {
	return strings.TrimSuffix(im.path(key), ".png") + ".gif"
}

func (im *images) animToDisk(key string, data []byte) {
	if im.dir != "" {
		writeFile(im.animPath(key), data)
	}
}

func (im *images) animFromDisk(key string, size int) ([]image.Image, []time.Duration, error) {
	if im.dir == "" {
		return nil, nil, os.ErrNotExist
	}
	data, err := os.ReadFile(im.animPath(key))
	if err == nil {
		now := time.Now()
		_ = os.Chtimes(im.animPath(key), now, now)
	}
	if err != nil {
		return nil, nil, err
	}
	if im.lowPower {
		poster, err := decodeAnimationPoster(data, size)
		if err != nil {
			return nil, nil, err
		}
		return []image.Image{poster}, nil, nil
	}
	frames, delays, err := decodeAnimation(data, size)
	if err == nil && len(frames) < 2 {
		err = errors.New("not animated")
	}
	return frames, delays, err
}

// writeFile writes then renames, so that a crash never leaves half a file.
func writeFile(path string, data []byte) {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
	}
}

// cdnSize asks the Discord CDN for a picture of 128 pixels, enough for every
// place it is shown without downloading the full one.
func cdnSize(url string) string {
	if url == "" {
		return ""
	}
	return url + "?size=128"
}

// picture lays out the picture at url as a square of size, with corners of
// radius (negative for a circle), or the initials of name over bg while it
// loads or if there is none. Animated GIFs move.
func (u *ui) picture(gtx layout.Context, url string, size unit.Dp, bg colorT, name string, radius int) layout.Dimensions {
	px := gtx.Dp(size)
	if radius < 0 {
		radius = px / 2
	}
	img := u.images.frame(gtx, url, px)
	if img == nil {
		return avatar(gtx, u.th, size, bg, name, radius)
	}
	r := image.Rectangle{Max: image.Pt(px, px)}
	defer clip.UniformRRect(r, radius).Push(gtx.Ops).Pop()
	gtx.Constraints = layout.Exact(r.Max)
	return widget.Image{Src: *img, Fit: widget.Cover}.Layout(gtx)
}

// decoration draws the frame of an avatar of px pixels over it: a fifth
// wider, centered on it, as Discord draws them. Nothing shows while it loads.
func (u *ui) decoration(gtx layout.Context, url string, px int) {
	size := px * 6 / 5
	img := u.images.frame(gtx, url, size)
	if img == nil {
		return
	}
	off := (size - px) / 2
	defer op.Offset(image.Pt(-off, -off)).Push(gtx.Ops).Pop()
	gtx.Constraints = layout.Exact(image.Pt(size, size))
	widget.Image{Src: *img, Fit: widget.Contain}.Layout(gtx)
}

// newFrame starts a frame: what the last two used stays cached.
func (im *images) newFrame() {
	im.mu.Lock()
	defer im.mu.Unlock()
	im.shown, im.frameStart = im.frameStart, im.clock+1
	// Every few seconds, the animations off screen for animIdleDrop let
	// their decoded frames go; they stay on disk.
	now := time.Now()
	if now.Sub(im.animSwept) < 5*time.Second {
		return
	}
	im.animSwept = now
	for key, e := range im.entries {
		if e.state == imageReady && len(e.frames) > 1 && !e.shownAt.IsZero() && now.Sub(e.shownAt) > animIdleDrop {
			im.dropLocked(key, e)
		}
	}
}

// The pictures kept on disk were never let go: 867 MB in 14,000 files after a
// few weeks. Past diskCacheMax, the least recently used go until the folder
// is down to diskCacheKeep, once at each start.
const (
	diskCacheMax  = 400 << 20
	diskCacheKeep = 300 << 20
)

// pruneDiskCache removes the files of dir used longest ago (their time is
// their last use) while it holds more than max bytes, down to keep.
func pruneDiskCache(dir string, max, keep int64) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type file struct {
		name string
		size int64
		at   time.Time
	}
	var files []file
	var total int64
	for _, e := range ents {
		if e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		files = append(files, file{e.Name(), info.Size(), info.ModTime()})
		total += info.Size()
	}
	if total <= max {
		return
	}
	slices.SortFunc(files, func(a, b file) int { return a.at.Compare(b.at) })
	removed, freed := 0, int64(0)
	for _, f := range files {
		if total <= keep {
			break
		}
		if os.Remove(filepath.Join(dir, f.name)) == nil {
			total -= f.size
			freed += f.size
			removed++
		}
	}
	slog.Info("image cache pruned", "files", removed, "freed_mb", freed>>20, "kept_mb", total>>20)
}

// warmRoom reports whether another picture can start warming now.
func (im *images) warmRoom() bool {
	return im.warming.Load() < imagePendingLoads/4
}

// warm makes sure the picture at url, scaled to size, is kept on disk,
// without decoding it into memory: the picker's preload used get, which
// filled the memory cache with every server's emoji and pushed out the
// pictures on screen, so those were read and decoded from disk again and
// again.
func (im *images) warm(url string, size int) {
	if url == "" || im.dir == "" {
		return
	}
	key := imageKey(size, url)
	if demoKey(key) {
		return
	}
	im.mu.Lock()
	_, inMemory := im.entries[key]
	im.mu.Unlock()
	if inMemory {
		return
	}
	if _, err := os.Stat(im.animPath(key)); err == nil {
		return
	}
	if _, err := os.Stat(im.path(stillKey(key, url))); err == nil {
		return
	}
	im.warming.Add(1)
	go func() {
		defer im.warming.Add(-1)
		im.sem <- struct{}{}
		data, err := im.fetch(url)
		<-im.sem
		if err != nil || isGIFVideoURL(url) {
			return
		}
		// An animation is kept as downloaded and decoded when shown.
		if isGIF(data) || isAPNG(data) {
			im.animToDisk(key, data)
			return
		}
		if img, err := decodeScaled(data, size); err == nil {
			im.toDisk(stillKey(key, url), img)
		}
	}()
}
