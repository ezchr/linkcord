package gui

import (
	"fmt"
	"encoding/json"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"gioui.org/app"
	"gioui.org/f32"
	"gioui.org/gpu/headless"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
)

// TestRenderDemo draws the demo without a window and saves pictures, to check
// the interface where no screen is at hand. It only runs when
// LINKCORD_RENDER is the folder for the pictures. LINKCORD_RENDER_STEPS is
// what to do, separated by ";":
//
//	move:x,y  click:x,y  shiftclick:x,y  rclick:x,y  press:x,y  release:x,y  scroll:x,y,dy
//	key:Name  ctrlkey:Name  text:abc  wait:ms  snap:name
//
// Keys are Return, Escape, Up, Down or Gio's names.
func TestRenderDemo(t *testing.T) {
	out := os.Getenv("LINKCORD_RENDER")
	if out == "" {
		t.Skip("LINKCORD_RENDER is not set")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	w, h := 1100, 680
	// LINKCORD_RENDER_SIZE is the window's size, as 800x600.
	fmt.Sscanf(os.Getenv("LINKCORD_RENDER_SIZE"), "%dx%d", &w, &h)
	u := &ui{win: new(app.Window), th: newTheme(), focused: true}
	// LINKCORD_RENDER_APPEARANCE is an appearance.json to draw with, such
	// as one with a background picture and the bars moved.
	if path := os.Getenv("LINKCORD_RENDER_APPEARANCE"); path != "" {
		data, err := os.ReadFile(path)
		if err == nil {
			err = json.Unmarshal(data, &u.appearance)
		}
		if err != nil {
			t.Fatal(err)
		}
		applyAppearance(u.appearance)
		defer applyAppearance(appearanceSettings{})
	}
	u.images = newImages(u)
	u.startDemo()

	win, err := headless.NewWindow(w, h)
	if err != nil {
		t.Fatal(err)
	}
	defer win.Release()
	var router input.Router
	var ops op.Ops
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
		u.layout(gtx)
		router.Frame(&ops)
	}
	// Several frames, so that posted work and pictures loading settle.
	settle := func() {
		for range 4 {
			frame()
			time.Sleep(30 * time.Millisecond)
		}
	}
	point := func(arg string) f32.Point {
		x, y, _ := strings.Cut(arg, ",")
		fx, _ := strconv.ParseFloat(x, 32)
		fy, _ := strconv.ParseFloat(y, 32)
		return f32.Pt(float32(fx), float32(fy))
	}
	settle()
	for _, step := range strings.Split(os.Getenv("LINKCORD_RENDER_STEPS"), ";") {
		verb, arg, _ := strings.Cut(strings.TrimSpace(step), ":")
		switch verb {
		case "move":
			router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: point(arg)})
		case "click", "shiftclick":
			var mods key.Modifiers
			if verb == "shiftclick" {
				mods = key.ModShift
			}
			p := point(arg)
			router.Queue(
				pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: p},
				pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Position: p, Buttons: pointer.ButtonPrimary, Modifiers: mods},
				pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: p, Modifiers: mods},
			)
		case "rclick":
			p := point(arg)
			router.Queue(
				pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: p},
				pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Position: p, Buttons: pointer.ButtonSecondary},
				pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: p},
			)
		case "press":
			// press and release apart, with a wait between, hold the button.
			p := point(arg)
			router.Queue(
				pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: p},
				pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Position: p, Buttons: pointer.ButtonPrimary},
			)
		case "release":
			router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: point(arg)})
		case "scroll":
			// scroll:x,y,dy with dy in pixels, negative to go up.
			xy, dy, _ := strings.Cut(arg, ";")
			parts := strings.Split(arg, ",")
			if len(parts) == 3 {
				xy, dy = parts[0]+","+parts[1], parts[2]
			}
			d, _ := strconv.ParseFloat(dy, 32)
			p := point(xy)
			router.Queue(
				pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: p},
				pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: p, Scroll: f32.Pt(0, float32(d))},
			)
		case "key":
			name := key.Name(arg)
			if n, ok := keyNames[arg]; ok {
				name = n
			}
			router.Queue(key.Event{Name: name, State: key.Press}, key.Event{Name: name, State: key.Release})
		case "ctrlkey":
			router.Queue(key.Event{Name: key.Name(arg), Modifiers: key.ModShortcut, State: key.Press},
				key.Event{Name: key.Name(arg), Modifiers: key.ModShortcut, State: key.Release})
		case "text":
			router.Queue(key.EditEvent{Text: arg})
		case "wait":
			ms, _ := strconv.Atoi(arg)
			time.Sleep(time.Duration(ms) * time.Millisecond)
		case "snap":
			settle()
			if err := win.Frame(&ops); err != nil {
				t.Fatal(err)
			}
			img := image.NewRGBA(image.Rect(0, 0, w, h))
			if err := win.Screenshot(img); err != nil {
				t.Fatal(err)
			}
			f, err := os.Create(filepath.Join(out, arg+".png"))
			if err != nil {
				t.Fatal(err)
			}
			png.Encode(f, img)
			f.Close()
			continue
		default:
			continue
		}
		settle()
	}
}

var keyNames = map[string]key.Name{
	"Return": key.NameReturn,
	"Escape": key.NameEscape,
	"Up":     key.NameUpArrow,
	"Down":   key.NameDownArrow,
}
