package gui

import (
	"math"
	"testing"

	"gioui.org/f32"
)

func TestSVGIcons(t *testing.T) {
	icons := map[string]*svgIcon{
		"Text": dcIconText, "TextLocked": dcIconTextLocked, "Voice": dcIconVoice, "VoiceLocked": dcIconVoiceLocked,
		"Plus": dcIconPlus, "Invite": dcIconInvite, "Gear": dcIconGear, "CreateChannel": dcIconCreateChannel,
		"Threads": dcIconThreads, "Bell": dcIconBell, "Pin": dcIconPin, "Members": dcIconMembers,
		"Inbox": dcIconInbox, "Search": dcIconSearch, "Reply": dcIconReply, "Forward": dcIconForward,
		"More": dcIconMore, "AddReaction": dcIconAddReaction,
	}
	for name, ic := range icons {
		ic.once.Do(ic.parse)
		if len(ic.shapes) != len(ic.paths) {
			t.Errorf("%s: %d shapes for %d paths", name, len(ic.shapes), len(ic.paths))
		}
		for _, subs := range ic.shapes {
			if len(subs) == 0 {
				t.Errorf("%s: a path read as nothing", name)
			}
			for _, s := range subs {
				for _, c := range s.segs {
					for _, p := range c {
						if math.IsNaN(float64(p.X)) || math.IsNaN(float64(p.Y)) || p.X < -2 || p.X > 26 || p.Y < -2 || p.Y > 26 {
							t.Errorf("%s: point %v off the grid", name, p)
						}
					}
				}
			}
		}
	}
}

func TestSVGEvenOdd(t *testing.T) {
	// A square with a square hole, both drawn the same way round: the
	// hole must turn the other way.
	subs := parseSVGPath("M0 0H10V10H0ZM3 3H7V7H3Z")
	if len(subs) != 2 {
		t.Fatalf("%d outlines", len(subs))
	}
	evenOdd(subs)
	a, b := area(subs[0].polygon()), area(subs[1].polygon())
	if a*b >= 0 {
		t.Errorf("the hole goes the same way as the square: %v %v", a, b)
	}
}

func TestSVGArc(t *testing.T) {
	// A half circle from (0,0) to (2,0) of radius 1 passes through (1,±1).
	subs := parseSVGPath("M0 0A1 1 0 0 0 2 0")
	mid := subs[0].polygon()
	found := false
	for _, p := range mid {
		if d := p.Sub(f32.Pt(1, 1)); d.X*d.X+d.Y*d.Y < 0.01 {
			found = true
		}
	}
	if !found {
		t.Errorf("the arc does not pass through (1, 1): %v", mid)
	}
}
