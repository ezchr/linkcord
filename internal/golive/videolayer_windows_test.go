//go:build windows && !no_voice

package golive

import (
	"os"
	"testing"
)

// TestVideoSurfacePresents checks that the decoder presents a stream's
// pictures into its swap chain under the window, with the shared texture
// left alone while only the screen needs them. Run with
// LINKCORD_DECODE_BENCH=1 and FFmpeg on PATH, as TestSharedFrameDraws.
func TestVideoSurfacePresents(t *testing.T) {
	if os.Getenv("LINKCORD_DECODE_BENCH") == "" {
		t.Skip("set LINKCORD_DECODE_BENCH=1 to decode on the graphics card")
	}
	aus := accessUnits(mustRead(t, benchStream(t, benchFFmpeg(t))))[:60]
	d, err := openHWDecoder(1080, 1080)
	if err != nil {
		t.Skip(err)
	}
	defer d.close()
	f := d.newSharedFrame(640, 360)
	if f == nil {
		t.Skip("no shared texture")
	}
	defer f.free()
	layered.Add(1)
	s := newVideoSurface()
	layered.Add(-1)
	if s == nil {
		t.Fatal("no surface")
	}
	defer s.free()

	var made, got int
	for i, au := range aus {
		// The first half to the texture as well, the rest to the screen
		// only.
		toTex := i < len(aus)/2
		before := f.version.Load()
		g, m, err := d.decodeShared(au, f, s, toTex)
		if err != nil {
			t.Fatal(err)
		}
		if m < 0 {
			t.Fatal("presenting failed")
		}
		made += m
		if g {
			got++
		}
		if after := f.version.Load(); !toTex && after != before {
			t.Fatalf("picture %d went to the texture too", i)
		} else if toTex && g && after == before {
			t.Fatalf("picture %d did not go to the texture", i)
		}
	}
	if made != 1 {
		t.Errorf("%d swap chains made, want 1", made)
	}
	if !s.presented() {
		t.Error("the surface shows no picture")
	}
	t.Logf("%d of %d access units gave a picture", got, len(aus))
}
