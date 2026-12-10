package gui

import (
	"image"
	"testing"
	"time"

	"gioui.org/app"
	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
)

// TestStripViewport checks the part of the strip the bar shows: from its
// start unscrolled, to its very end scrolled to the end, the thumb as long
// as the part shown.
func TestStripViewport(t *testing.T) {
	near := func(a, b float32) bool { return a-b < 0.01 && b-a < 0.01 }
	// Ten entries of 50, 200 shown.
	start, end := stripViewport(layout.Position{First: 0, Offset: 0, Count: 4, OffsetLast: 0, Length: 500}, 10, 200)
	if !near(start, 0) || !near(end, 0.4) {
		t.Errorf("unscrolled: %v to %v, want 0 to 0.4", start, end)
	}
	start, end = stripViewport(layout.Position{First: 6, Offset: 0, Count: 4, OffsetLast: 0, Length: 500}, 10, 200)
	if !near(start, 0.6) || !near(end, 1) {
		t.Errorf("at the end: %v to %v, want 0.6 to 1", start, end)
	}
	start, end = stripViewport(layout.Position{First: 2, Offset: 25, Count: 5, OffsetLast: -25, Length: 500}, 10, 200)
	if !near(start, 0.25) || !near(end, 0.65) {
		t.Errorf("in the middle: %v to %v, want 0.25 to 0.65", start, end)
	}
	if start, end := stripViewport(layout.Position{}, 0, 200); start != 0 || end != 1 {
		t.Errorf("empty: %v to %v, want 0 to 1", start, end)
	}
}

// TestGuildStripBar drives the demo's server strip at the top and at the
// bottom of a window too narrow for it: the bar is hidden until the
// pointer is over the strip, its thumb drags from where it was taken
// rather than jumping under the pointer, a press on the track scrolls
// without opening a server, and the wheel scrolls the strip along.
func TestGuildStripBar(t *testing.T) {
	for _, place := range []string{placeTop, placeBottom} {
		t.Run(place, func(t *testing.T) {
			u := &ui{win: new(app.Window), th: newTheme(), focused: true}
			u.appearance.Layout = paneLayout{Servers: place}
			u.images = newImages(u)
			u.startDemo()
			w, h := 340, 500
			var router input.Router
			var ops op.Ops
			frame := func() {
				u.runPending()
				ops.Reset()
				gtx := layout.Context{Ops: &ops, Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Now: time.Now(),
					Constraints: layout.Exact(image.Pt(w, h)), Source: router.Source()}
				u.layout(gtx)
				router.Frame(&ops)
			}
			// Each event comes a second after the last, for presses not to
			// count as double clicks.
			var now time.Duration
			send := func(kind pointer.Kind, x, y float32) {
				now += time.Second
				e := pointer.Event{Kind: kind, Source: pointer.Mouse, Position: f32.Pt(x, y), Time: now}
				if kind == pointer.Press || kind == pointer.Move && u.chat.guildList.Scrollbar.Dragging() {
					e.Buttons = pointer.ButtonPrimary
				}
				router.Queue(e)
				for range 3 {
					frame()
				}
			}
			for range 4 {
				frame()
			}
			c := u.chat
			pos := func() int { return c.guildList.Position.First*1000 + c.guildList.Position.Offset }
			if c.guildList.Position.Length <= w {
				t.Skip("the demo's servers fit across the window")
			}
			// The columns are under the title bar.
			strip := c.cols.servers.Add(image.Pt(0, int(titleBarHeight)))
			// The bar is along the strip's edge by the window's middle,
			// clear of the 48 high icons in the strip's middle.
			barY := float32(strip.Max.Y - 4)
			if place == placeBottom {
				barY = float32(strip.Min.Y + 4)
			}
			midY := float32(strip.Min.Y+strip.Max.Y) / 2

			if c.guildStripHover {
				t.Fatal("the bar shows with the pointer away from the strip")
			}
			send(pointer.Move, 150, midY)
			if !c.guildStripHover {
				t.Fatal("the bar is hidden with the pointer over the strip")
			}

			// Taken at its right part and dragged, the thumb moves as far
			// as the pointer; taken, it stays where it was.
			sel := c.selGuild
			send(pointer.Move, 200, barY)
			send(pointer.Press, 200, barY)
			if pos() != 0 {
				t.Fatalf("pressing the thumb scrolled the strip to %d", pos())
			}
			send(pointer.Move, 201, barY)
			send(pointer.Move, 221, barY)
			moved := pos()
			// 20 along the bar is 20 times the strip's length over the
			// window's width along the strip.
			want := 20 * c.guildList.Position.Length / w
			if moved < want*2/3 || moved > want*3/2 {
				t.Errorf("dragging the thumb 20 scrolled the strip %d, want about %d", moved, want)
			}
			send(pointer.Release, 221, barY)
			if c.selGuild != sel {
				t.Error("dragging the bar opened a server")
			}

			// A press on the track before the thumb scrolls back.
			send(pointer.Move, 4, barY)
			send(pointer.Press, 4, barY)
			send(pointer.Release, 4, barY)
			if pos() >= moved {
				t.Errorf("a press on the track before the thumb left the strip at %d", pos())
			}
			if c.selGuild != sel {
				t.Error("a press on the bar opened a server")
			}

			// The wheel turned down scrolls along.
			send(pointer.Move, 150, midY)
			before := pos()
			router.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: f32.Pt(150, midY), Scroll: f32.Pt(0, 30)})
			for range 3 {
				frame()
			}
			if pos() <= before {
				t.Errorf("the wheel left the strip at %d", pos())
			}

			send(pointer.Move, 150, float32(h)/2)
			if c.guildStripHover {
				t.Error("the bar still shows with the pointer gone from the strip")
			}
		})
	}
}
