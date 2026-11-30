//go:build windows && !no_voice

package golive

import (
	"testing"
	"time"
)

// TestStreamClipBounded watches, for an hour, a stream that sends a keyframe
// only at its start, as Discord's own client does until asked: what is kept
// must stay within twice the length of a clip, and a keyframe be asked for.
func TestStreamClipBounded(t *testing.T) {
	var c streamClip
	c.keep = time.Minute
	start := time.Now()
	pic := make([]byte, 5000)
	asked := 0
	for i := 0; i < 30*3600; i++ {
		now := start.Add(time.Duration(i) * time.Second / 30)
		if c.pictureAt(pic, i == 0, now) {
			asked++
		}
	}
	if n := len(c.video); n > 2*30*60+1 {
		t.Errorf("kept %d pictures, %v of the stream, for clips of a minute", n, c.video[len(c.video)-1].at.Sub(c.video[0].at))
	}
	if asked == 0 {
		t.Error("no keyframe was asked for")
	}

	// A keyframe that comes stops the asking, and what is kept starts from
	// the last keyframe before a clip's reach, as before.
	var d streamClip
	d.keep = time.Minute
	for i := 0; i < 30*600; i++ {
		now := start.Add(time.Duration(i) * time.Second / 30)
		want := d.pictureAt(pic, i%(30*20) == 0, now)
		if want && i > 30*120 {
			t.Fatalf("picture %d: a keyframe was asked for with one every 20 s", i)
		}
	}
	if !d.video[0].key {
		t.Error("what is kept does not start with a keyframe")
	}
	if span := d.video[len(d.video)-1].at.Sub(d.video[0].at); span < time.Minute || span > 81*time.Second {
		t.Errorf("kept %v of the stream, want a minute and up to 20 s more", span)
	}
}
