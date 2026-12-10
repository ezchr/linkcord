// Package lottie plays Lottie animations, the vector animations of
// Discord's own stickers, with rlottie, the renderer Discord's apps use.
// The sources are those of rlottie (https://github.com/Samsung/rlottie,
// commit ea06d2f of 2026-09-23, MIT with parts under other permissive
// licenses, see third_party/rlottie/COPYING and licenses), in
// third_party/rlottie. Only what plays an animation is there, with two
// changes, marked "Linkcord" in the sources:
//
//   - RLOTTIE_STATIC, in inc/rlottie.h, inc/rlottiecommon.h and
//     src/vector/stb/stb_image.cpp, so that nothing of it is exported from
//     Linkcord's program.
//   - In src/lottie/lottieitem.cpp, an animated path counts the points of
//     its largest keyframe, not 1024, against the budget of shape points
//     rlottie added in 2026: at 1024, Discord's Wave sticker lost its face
//     and arms.
//
// The rlottie_*.cpp files of this folder build it, config.h holds its build
// options and lottie_c.cpp is the C interface. Go does not notice a change
// to the files of third_party/rlottie, which this folder only includes:
// after one, build with -a.
package lottie

/*
#cgo CPPFLAGS: -I${SRCDIR} -I${SRCDIR}/../../third_party/rlottie/inc -I${SRCDIR}/../../third_party/rlottie/src/vector -I${SRCDIR}/../../third_party/rlottie/src/vector/freetype -I${SRCDIR}/../../third_party/rlottie/src/vector/stb -I${SRCDIR}/../../third_party/rlottie/src/lottie -DRLOTTIE_STATIC -DNDEBUG
#cgo CXXFLAGS: -std=c++14 -O2 -w -fno-exceptions -fno-rtti
#cgo windows LDFLAGS: -static

#include "lottie_c.h"
*/
import "C"

import (
	"errors"
	"image"
	"sync"
	"time"
	"unsafe"
)

// maxSide bounds the pictures Render makes, so that a wrong size cannot ask
// for gigabytes.
const maxSide = 4096

// mu lets one call into rlottie run at a time. Built without its threads,
// rlottie keeps the scratch memory of its rasterizer in globals, which two
// animations drawn at once on two threads would share.
var mu sync.Mutex

// Animation is a parsed Lottie animation. Its methods may be called from
// any goroutine; Close lets its memory go.
type Animation struct {
	p      *C.lc_lottie
	frames int
	rate   float64
	w, h   int
}

// Load parses the JSON of a Lottie animation.
func Load(data []byte) (*Animation, error) {
	if len(data) == 0 {
		return nil, errors.New("lottie: empty animation")
	}
	mu.Lock()
	defer mu.Unlock()
	p := C.lc_lottie_load((*C.char)(unsafe.Pointer(&data[0])), C.size_t(len(data)))
	if p == nil {
		return nil, errors.New("lottie: not an animation rlottie can play")
	}
	// rlottie counts the frame at the animation's out point, where Lottie
	// players stop: the layers that end there are gone from it, and a loop
	// that showed it would blink once a turn.
	a := &Animation{p: p, frames: max(int(C.lc_lottie_frames(p))-1, 1), rate: float64(C.lc_lottie_rate(p))}
	var w, h C.size_t
	C.lc_lottie_size(p, &w, &h)
	a.w, a.h = int(w), int(h)
	if a.frames < 1 || a.w < 1 || a.h < 1 || !(a.rate > 0) {
		C.lc_lottie_free(p)
		return nil, errors.New("lottie: animation without frames or size")
	}
	return a, nil
}

// FrameCount is how many frames the animation has.
func (a *Animation) FrameCount() int { return a.frames }

// FrameRate is how many frames the animation shows a second.
func (a *Animation) FrameRate() float64 { return a.rate }

// Size is the size the animation was made at, in its own units.
func (a *Animation) Size() (w, h int) { return a.w, a.h }

// FrameDelay is how long each frame shows.
func (a *Animation) FrameDelay() time.Duration {
	return time.Duration(float64(time.Second) / a.rate)
}

// Render draws frame (0 to FrameCount-1) in a picture of w by h pixels,
// the animation fit inside and centered, on a transparent background. The
// picture is premultiplied, as image.RGBA is. It returns nil after Close or
// for a size out of bounds.
func (a *Animation) Render(frame, w, h int) *image.RGBA {
	if w < 1 || h < 1 || w > maxSide || h > maxSide {
		return nil
	}
	frame = min(max(frame, 0), a.frames-1)
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	mu.Lock()
	defer mu.Unlock()
	if a.p == nil {
		return nil
	}
	C.lc_lottie_render(a.p, C.size_t(frame), (*C.uint8_t)(unsafe.Pointer(&img.Pix[0])), C.size_t(w), C.size_t(h), C.size_t(img.Stride))
	return img
}

// Close lets the animation's memory go. It may be called more than once.
func (a *Animation) Close() {
	mu.Lock()
	defer mu.Unlock()
	if a.p != nil {
		C.lc_lottie_free(a.p)
		a.p = nil
	}
}
