package gui

import (
	"image"
	"os"
	"runtime"
	"runtime/pprof"
	"testing"
	"time"

	"gioui.org/app"
	"gioui.org/gpu/headless"
	"gioui.org/io/input"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
)

// TestLayoutCost measures what one frame of the demo costs, laid out and
// drawn at 1920x1040: what Linkcord pays for each picture of a watched
// stream, as every picture draws the window again. It runs with
// LINKCORD_LAYOUT_BENCH=1; LINKCORD_LAYOUT_PROFILE is a file for a CPU
// profile of it.
func TestLayoutCost(t *testing.T) {
	if os.Getenv("LINKCORD_LAYOUT_BENCH") == "" {
		t.Skip("set LINKCORD_LAYOUT_BENCH=1 to measure")
	}
	w, h := 1920, 1040
	u := &ui{win: new(app.Window), th: newTheme(), focused: true}
	u.images = newImages(u)
	u.startDemo()
	win, err := headless.NewWindow(w, h)
	if err != nil {
		t.Fatal(err)
	}
	defer win.Release()
	var router input.Router
	var ops op.Ops
	var laid, drawn time.Duration
	frame := func() {
		u.runPending()
		ops.Reset()
		gtx := layout.Context{
			Ops:         &ops,
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Now:         time.Now(),
			Constraints: layout.Exact(image.Pt(w, h)),
			Source:      router.Source(),
		}
		start := time.Now()
		u.layout(gtx)
		router.Frame(&ops)
		mid := time.Now()
		if err := win.Frame(&ops); err != nil {
			t.Fatal(err)
		}
		laid += mid.Sub(start)
		drawn += time.Since(mid)
	}
	for range 30 {
		frame()
		time.Sleep(20 * time.Millisecond)
	}
	laid, drawn = 0, 0
	if p := os.Getenv("LINKCORD_LAYOUT_PROFILE"); p != "" {
		f, err := os.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		pprof.StartCPUProfile(f)
		defer func() { pprof.StopCPUProfile(); f.Close() }()
	}
	var ms0, ms1 runtime.MemStats
	runtime.ReadMemStats(&ms0)
	const n = 300
	for range n {
		frame()
	}
	runtime.ReadMemStats(&ms1)
	t.Logf("per frame: layout %.2f ms, drawing %.2f ms; allocated %.0f KB in %.0f objects",
		float64(laid.Microseconds())/n/1000, float64(drawn.Microseconds())/n/1000,
		float64(ms1.TotalAlloc-ms0.TotalAlloc)/n/1024, float64(ms1.Mallocs-ms0.Mallocs)/n)
}
