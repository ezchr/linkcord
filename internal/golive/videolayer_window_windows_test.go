//go:build windows && !no_voice

package golive

import (
	"image"
	"image/color"
	"os"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"gioui.org/app"
	"gioui.org/io/system"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"golang.org/x/sys/windows"
)

// TestVideoLayerWindow draws a stream in a Gio window shown through
// DirectComposition, as the GUI does: once the stream's swap chain is
// placed under the window, its pictures must go to the screen with no
// frame drawn for them, and the window must show them. The window is kept
// off the screen. Run with LINKCORD_DECODE_BENCH=1, LINKCORD_OFFSCREEN=1 and
// FFmpeg on PATH.
func TestVideoLayerWindow(t *testing.T) {
	if os.Getenv("LINKCORD_DECODE_BENCH") == "" || os.Getenv("LINKCORD_OFFSCREEN") == "" {
		t.Skip("set LINKCORD_DECODE_BENCH=1 and LINKCORD_OFFSCREEN=1 to draw a stream in a window")
	}
	aus := accessUnits(mustRead(t, benchStream(t, benchFFmpeg(t))))
	const pw, ph = 640, 360
	const at = 20 // where the picture is in the window, in pixels

	d, err := openHWDecoder(1080, 1080)
	if err != nil {
		t.Skip(err)
	}
	defer d.close()
	f := d.newSharedFrame(pw, ph)
	if f == nil {
		t.Skip("no shared texture")
	}
	defer f.free()

	app.WindowComposition = Composition{}
	defer func() { app.WindowComposition = nil }()
	win := new(app.Window)
	win.Option(app.Size(unit.Dp(900), unit.Dp(600)), app.Decorated(false))

	hwndc := make(chan uintptr, 1)
	surfc := make(chan *videoSurface, 1)
	done := make(chan struct{})
	var frames atomic.Int64
	go func() {
		var ops op.Ops
		var hwnd uintptr
		var surf *videoSurface
		for {
			switch e := win.Event().(type) {
			case app.Win32ViewEvent:
				if e.HWND != 0 {
					hwnd = e.HWND
					hwndc <- hwnd
				}
			case app.FrameEvent:
				gtx := app.NewContext(&ops, e)
				if surf == nil {
					// Once the window is shown through DirectComposition.
					if surf = newVideoSurface(); surf != nil {
						f.surf = surf
						surfc <- surf
					}
				}
				frames.Add(1)
				paint.FillShape(gtx.Ops, color.NRGBA{R: 0x30, G: 0x30, B: 0x40, A: 0xff}, clip.Rect{Max: gtx.Constraints.Max}.Op())
				off := op.Offset(image.Pt(at, at)).Push(gtx.Ops)
				rr := clip.UniformRRect(image.Rect(0, 0, pw, ph), 8).Push(gtx.Ops)
				paint.NewSharedImageOp(f).Add(gtx.Ops)
				paint.PaintOp{}.Add(gtx.Ops)
				rr.Pop()
				off.Pop()
				if surf != nil && surf.active.Load() {
					gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(time.Second)})
				}
				e.Frame(gtx.Ops)
			case app.DestroyEvent:
				close(done)
				return
			}
		}
	}()
	var hwnd uintptr
	select {
	case hwnd = <-hwndc:
	case <-time.After(10 * time.Second):
		t.Fatal("the window did not open")
	}
	var surf *videoSurface
	select {
	case surf = <-surfc:
	case <-time.After(10 * time.Second):
		win.Perform(system.ActionClose)
		t.Fatal("the window is not shown through DirectComposition")
	}

	// The stream comes at 60 pictures a second, decoded as writeShared
	// does.
	var direct, toTex, made int
	var directFrom time.Time
	var framesAt int64
	for i, au := range aus {
		s := surf
		if !s.use() {
			s = nil
		}
		dir := s != nil && s.direct()
		got, m, err := d.decodeShared(au, f, s, !dir)
		if err != nil {
			t.Fatal(err)
		}
		if m < 0 {
			t.Fatalf("presenting picture %d failed", i)
		}
		made += m
		if got {
			if dir && m == 0 {
				if direct == 0 {
					directFrom = time.Now()
					framesAt = frames.Load()
				}
				direct++
			} else {
				toTex++
				win.Invalidate()
			}
		}
		time.Sleep(16 * time.Millisecond)
	}
	// The last picture shown under the window.
	time.Sleep(300 * time.Millisecond)
	shot := printClient(t, hwnd)
	framesDirect := frames.Load() - framesAt
	directFor := time.Since(directFrom)

	win.Perform(system.ActionClose)
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the window did not close")
	}
	if layered.Load() != 0 {
		t.Errorf("%d windows still shown through DirectComposition after closing", layered.Load())
	}

	t.Logf("%d pictures: %d to the texture, %d only to the screen; %d swap chains made; %d frames drawn in the %v shown directly",
		len(aus), toTex, direct, made, framesDirect, directFor.Round(time.Millisecond))
	if direct < len(aus)/2 {
		t.Fatalf("only %d of %d pictures went to the screen directly", direct, len(aus))
	}
	// About one a second, to keep the stream placed, rather than one a
	// picture.
	if max := int64(directFor/time.Second) + 3; framesDirect > max {
		t.Errorf("%d frames drawn while pictures went to the screen directly, want at most %d", framesDirect, max)
	}

	// What the window shows where the stream is: the last picture.
	rd, err := openHWDecoder(1080, 1080)
	if err != nil {
		t.Fatal(err)
	}
	defer rd.close()
	want := image.NewRGBA(image.Rect(0, 0, pw, ph))
	for _, au := range aus {
		if _, err := rd.decode(au, want); err != nil {
			t.Fatal(err)
		}
	}
	// Away from the round corners.
	var sum, worst, n int
	for y := 16; y < ph-16; y += 3 {
		for x := 16; x < pw-16; x += 3 {
			g := shot.RGBAAt(at+x, at+y)
			w := want.RGBAAt(x, y)
			for _, dd := range []int{int(g.R) - int(w.R), int(g.G) - int(w.G), int(g.B) - int(w.B)} {
				if dd < 0 {
					dd = -dd
				}
				sum += dd
				worst = max(worst, dd)
				n++
			}
		}
	}
	mean := float64(sum) / float64(n)
	t.Logf("the window vs the picture decoded: mean difference %.2f, worst %d", mean, worst)
	if mean > 2 {
		t.Errorf("the window does not show the stream: mean difference %.2f", mean)
	}
	// Outside the stream, the window's own drawing.
	if c := shot.RGBAAt(at/2, at/2); c.R != 0x30 || c.G != 0x30 || c.B != 0x40 {
		t.Errorf("the window's background is %v, want 30 30 40", c)
	}
}

// printClient captures the client area of the window hwnd as Windows
// composes it, DirectComposition included.
func printClient(t *testing.T, hwnd uintptr) *image.RGBA {
	user32 := windows.NewLazySystemDLL("user32.dll")
	gdi32 := windows.NewLazySystemDLL("gdi32.dll")
	var r struct{ L, T, R, B int32 }
	user32.NewProc("GetClientRect").Call(hwnd, uintptr(unsafe.Pointer(&r)))
	w, h := int(r.R-r.L), int(r.B-r.T)
	if w <= 0 || h <= 0 {
		t.Fatalf("the window is %dx%d", w, h)
	}
	wdc, _, _ := user32.NewProc("GetDC").Call(hwnd)
	defer user32.NewProc("ReleaseDC").Call(hwnd, wdc)
	mdc, _, _ := gdi32.NewProc("CreateCompatibleDC").Call(wdc)
	defer gdi32.NewProc("DeleteDC").Call(mdc)
	bi := struct {
		Size                  uint32
		Width, Height         int32
		Planes, BitCount      uint16
		Compression, SizeImg  uint32
		XPels, YPels          int32
		ClrUsed, ClrImportant uint32
		Colors                [4]byte
	}{Width: int32(w), Height: -int32(h), Planes: 1, BitCount: 32}
	bi.Size = 40
	var bits unsafe.Pointer
	bmp, _, _ := gdi32.NewProc("CreateDIBSection").Call(mdc, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bmp == 0 {
		t.Fatal("CreateDIBSection failed")
	}
	defer gdi32.NewProc("DeleteObject").Call(bmp)
	gdi32.NewProc("SelectObject").Call(mdc, bmp)
	// PW_CLIENTONLY | PW_RENDERFULLCONTENT.
	if ok, _, err := user32.NewProc("PrintWindow").Call(hwnd, mdc, 3); ok == 0 {
		t.Fatalf("PrintWindow: %v", err)
	}
	src := unsafe.Slice((*byte)(bits), w*h*4)
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < w*h; i++ {
		img.Pix[i*4+0] = src[i*4+2]
		img.Pix[i*4+1] = src[i*4+1]
		img.Pix[i*4+2] = src[i*4+0]
		img.Pix[i*4+3] = 0xff
	}
	return img
}
