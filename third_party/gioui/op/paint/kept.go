package paint

import (
	"image"
	"sync"
	"sync/atomic"
	"time"
)

// KeptImage is a picture the renderer uploads to the graphics card once and
// keeps there until Release, instead of uploading it again whenever a frame
// goes by without it. Its pixels are let go keptGrace after the first upload,
// so the picture is in memory once, on the graphics card, rather than twice
// (Linkcord).
//
// A renderer that finds no texture of it and no pixels left, as after the
// graphics device was lost or in a second window opened later, draws it
// transparent and marks it lost: its owner then makes a new one.
type KeptImage struct {
	size image.Point

	mu    sync.Mutex
	src   *image.RGBA
	timer *time.Timer

	released atomic.Bool
	lost     atomic.Bool
}

// keptGrace is how long pixels stay after the first upload, for the other
// windows drawing the same picture to upload it too.
const keptGrace = 5 * time.Second

// NewKeptImage makes a KeptImage of src, which it owns from now on.
func NewKeptImage(src *image.RGBA) *KeptImage {
	return &KeptImage{size: src.Bounds().Size(), src: src}
}

// NewKeptImageOp is an ImageOp drawing k.
func NewKeptImageOp(k *KeptImage) ImageOp {
	return ImageOp{kept: k, handle: k}
}

// Size is the size of the picture.
func (k *KeptImage) Size() image.Point { return k.size }

// Pixels are the pixels to upload, nil once they were let go. The first
// call starts keptGrace.
func (k *KeptImage) Pixels() *image.RGBA {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.src != nil && k.timer == nil {
		k.timer = time.AfterFunc(keptGrace, k.dropPixels)
	}
	return k.src
}

func (k *KeptImage) dropPixels() {
	k.mu.Lock()
	k.src = nil
	k.mu.Unlock()
}

// Release tells the renderers the picture is no longer drawn: they free its
// texture at their next frame.
func (k *KeptImage) Release() {
	k.released.Store(true)
	k.mu.Lock()
	k.src = nil
	if k.timer != nil {
		k.timer.Stop()
	}
	k.mu.Unlock()
}

// Released reports whether Release was called.
func (k *KeptImage) Released() bool { return k.released.Load() }

// MarkLost is called by a renderer with no texture of the picture and no
// pixels to make one.
func (k *KeptImage) MarkLost() { k.lost.Store(true) }

// Lost reports whether a renderer could not draw the picture.
func (k *KeptImage) Lost() bool { return k.lost.Load() }
