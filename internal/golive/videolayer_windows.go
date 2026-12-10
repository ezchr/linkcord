//go:build windows && !no_voice

package golive

/*
#cgo CXXFLAGS: -O2 -std=c++17
#include <stdlib.h>
#include "native.h"
*/
import "C"

import (
	"image"
	"log/slog"
	"os"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"
)

// The video layer: each watched stream's pictures go to the screen from the
// decoder, through a swap chain under the window's picture
// (vlayer_windows.cpp), instead of the window being laid out and drawn again
// for each of them. The window's renderer leaves a hole where the stream
// is and says where (SharedFrame.VideoHole); as the window is presented,
// the stream's swap chain is placed there (Composition.Presenting).

// noVideoLayer, set in the environment, draws streams in the window as
// before.
const noVideoLayer = "LINKCORD_NO_VIDEO_LAYER"

// Composition shows windows through DirectComposition with the streams
// watched under them: the GUI sets it as its windows' composition.
type Composition struct{}

// comps are the windows shown through DirectComposition, by HWND.
var comps sync.Map

// vlMu guards the windows' compositions and the surfaces placed in them:
// a frame may place a stream while its watch ends, in another goroutine.
var vlMu sync.Mutex

// layered reports whether a window is shown through DirectComposition, so
// streams may be placed under it.
var layered atomic.Int32

type windowComp struct {
	hwnd uintptr
	c    *C.lc_comp
	// pending are the streams the frame being drawn placed, shown as it is
	// presented; placed those shown, and whether their picture shows.
	pending map[*videoSurface]placement
	placed  map[*videoSurface]bool
}

type placement struct {
	dst  [4]float32
	clip image.Rectangle
	hole bool
}

// NewSwapChain makes the window's swap chain, shown through DirectComposition,
// or returns nil where it cannot be.
func (Composition) NewSwapChain(hwnd uintptr, dev unsafe.Pointer, w, h int) unsafe.Pointer {
	if os.Getenv(noVideoLayer) != "" {
		return nil
	}
	var sc unsafe.Pointer
	c := C.lc_comp_open(C.uintptr_t(hwnd), dev, C.int(w), C.int(h), &sc)
	if c == nil {
		slog.Info("no video layer: the window is drawn as before")
		return nil
	}
	comps.Store(hwnd, &windowComp{
		hwnd:    hwnd,
		c:       c,
		pending: make(map[*videoSurface]placement),
		placed:  make(map[*videoSurface]bool),
	})
	layered.Add(1)
	return sc
}

// Presenting shows the streams where the frame about to be presented
// leaves holes for them, and takes away those it did not place, in one
// commit that shows with the frame.
func (Composition) Presenting(hwnd uintptr) {
	v, ok := comps.Load(hwnd)
	if !ok {
		return
	}
	wc := v.(*windowComp)
	vlMu.Lock()
	defer vlMu.Unlock()
	if wc.c == nil {
		return
	}
	for s, p := range wc.pending {
		r := C.lc_comp_place(wc.c, s.v,
			C.float(p.dst[0]), C.float(p.dst[1]), C.float(p.dst[2]), C.float(p.dst[3]),
			C.int(p.clip.Min.X), C.int(p.clip.Min.Y), C.int(p.clip.Max.X), C.int(p.clip.Max.Y))
		ready := r == 1 && s.presented()
		wc.placed[s] = ready
		// The window shows the stream from its swap chain only: its
		// pictures need no frame drawn.
		s.active.Store(p.hole && ready)
		s.in.Store(wc)
	}
	for s := range wc.placed {
		if _, ok := wc.pending[s]; !ok {
			C.lc_comp_remove(wc.c, s.v)
			delete(wc.placed, s)
			s.active.Store(false)
			s.wanted.Store(0)
			s.in.CompareAndSwap(wc, nil)
		}
	}
	clear(wc.pending)
	C.lc_comp_commit(wc.c)
}

// Closed lets the window's composition go with its swap chain.
func (Composition) Closed(hwnd uintptr) {
	v, ok := comps.LoadAndDelete(hwnd)
	if !ok {
		return
	}
	wc := v.(*windowComp)
	vlMu.Lock()
	defer vlMu.Unlock()
	for s := range wc.placed {
		s.active.Store(false)
		s.wanted.Store(0)
		s.in.CompareAndSwap(wc, nil)
	}
	clear(wc.placed)
	clear(wc.pending)
	C.lc_comp_close(wc.c)
	wc.c = nil
	layered.Add(-1)
}

// videoSurface is a watched stream's swap chain, which its decoder presents
// pictures into while a window places it.
type videoSurface struct {
	v *C.lc_vsurf
	// wanted is when a window last placed it, in Unix nanoseconds, 0 once
	// none does: the decoder presents into it while one does.
	wanted atomic.Int64
	// active is set while a window shows the stream from it, through a
	// hole, the frames drawn then leaving its pictures out.
	active atomic.Bool
	// in is the window it is placed in.
	in atomic.Pointer[windowComp]
	// failed is set once presenting failed: the stream is drawn in the
	// window from then on.
	failed atomic.Bool
	// texWanted is when a window last drew the stream from its texture
	// while another showed it from the surface, in Unix nanoseconds: the
	// texture is kept up to date for it meanwhile.
	texWanted atomic.Int64
}

// direct reports whether the stream's pictures go to the screen only
// through the surface, with no texture written and no frame drawn for them.
func (s *videoSurface) direct() bool {
	if !s.active.Load() {
		return false
	}
	at := s.texWanted.Load()
	return at == 0 || time.Since(time.Unix(0, at)) >= surfaceWanted
}

// surfaceWanted is how long after a window last placed a stream its
// pictures still go to its swap chain: windows draw a stream shown at least
// once a second.
const surfaceWanted = 2 * time.Second

// newVideoSurface makes a stream's swap chain, or returns nil when no window
// could show it.
func newVideoSurface() *videoSurface {
	if layered.Load() == 0 {
		return nil
	}
	v := C.lc_vsurf_new()
	if v == nil {
		return nil
	}
	return &videoSurface{v: v}
}

// presented reports whether the surface's current swap chain shows a
// picture.
func (s *videoSurface) presented() bool {
	var gen, w, h C.int
	var shown C.longlong
	C.lc_vsurf_state(s.v, &gen, &shown, &w, &h)
	return gen > 0 && shown > 0
}

// use reports whether the decoder presents into the surface.
func (s *videoSurface) use() bool {
	if s == nil || s.failed.Load() {
		return false
	}
	at := s.wanted.Load()
	return at != 0 && time.Since(time.Unix(0, at)) < surfaceWanted
}

// hole places the surface at dst in the window tag, shown in clip, in the
// frame being drawn, and reports whether its picture shows there.
func (s *videoSurface) hole(tag uintptr, dst [4]float32, clip image.Rectangle) bool {
	if s == nil {
		return false
	}
	v, ok := comps.Load(tag)
	if !ok {
		return false
	}
	wc := v.(*windowComp)
	vlMu.Lock()
	defer vlMu.Unlock()
	if wc.c == nil || s.v == nil || s.failed.Load() {
		return false
	}
	// Placed in another window as well: that one shows it, and this one
	// draws it from the texture.
	if in := s.in.Load(); in != nil && in != wc {
		s.texWanted.Store(time.Now().UnixNano())
		return false
	}
	ready := wc.placed[s]
	wc.pending[s] = placement{dst: dst, clip: clip, hole: ready}
	s.wanted.Store(time.Now().UnixNano())
	return ready
}

// free takes the surface out of the window showing it and lets it go,
// once its decoder is closed.
func (s *videoSurface) free() {
	if s == nil {
		return
	}
	vlMu.Lock()
	defer vlMu.Unlock()
	if s.v == nil {
		return
	}
	comps.Range(func(_, v any) bool {
		wc := v.(*windowComp)
		_, placed := wc.placed[s]
		if placed && wc.c != nil {
			C.lc_comp_remove(wc.c, s.v)
			C.lc_comp_commit(wc.c)
		}
		delete(wc.placed, s)
		delete(wc.pending, s)
		return true
	})
	s.active.Store(false)
	C.lc_vsurf_free(s.v)
	s.v = nil
}

// Direct reports whether the stream's pictures go to the screen from the
// decoder, under the window, with no frame drawn for each: the window then
// only needs to be drawn now and then for the stream to stay placed.
func (w *Watch) Direct() bool {
	w.mu.Lock()
	s := w.surf
	w.mu.Unlock()
	return s != nil && s.active.Load()
}
