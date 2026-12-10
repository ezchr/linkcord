package gui

import (
	"testing"
	"time"
)

// TestSmallStreamRedraws checks that a stream in a small tile redraws the
// window for about every other picture at 60 a second, and a big one for
// each.
func TestSmallStreamRedraws(t *testing.T) {
	count := func(px int64) int {
		s := &streamWatch{}
		s.viewPx.Store(px)
		n := 0
		start := time.Now().UnixNano()
		for i := range 60 {
			// Pictures 16.7 ms apart, as the clock would see them.
			if s.redraws(start + int64(i)*int64(time.Second)/60) {
				n++
			}
		}
		return n
	}
	if n := count(194 * 109); n != 30 {
		t.Errorf("a small tile redrew %d times a second, want 30", n)
	}
	if n := count(1340 * 754); n != 60 {
		t.Errorf("a big tile redrew %d times a second, want 60", n)
	}
	if n := count(0); n != 60 {
		t.Errorf("a stream not drawn yet redrew %d times a second, want 60", n)
	}
}
