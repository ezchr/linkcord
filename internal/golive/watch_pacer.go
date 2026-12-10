//go:build windows && !no_voice

package golive

import (
	"slices"
	"time"
)

// A stream's pictures arrive unevenly: each is sent in a burst of packets
// paced over the network, some wait for a resend, and the network itself
// adds jitter. Shown as each arrives, that unevenness is on the screen.
// Discord's client holds pictures in a small jitter buffer and shows each at
// the time its RTP timestamp says, a little later than the earliest any
// picture arrived; playoutPacer does the same before a picture is decoded,
// decoding taking a few milliseconds that are much the same each time.

const (
	// rtpVideoRate is the clock of H.264's RTP timestamps.
	rtpVideoRate = 90000
	// pacerMaxDelay is the most a picture is held: more jitter than that is
	// let through rather than make the stream lag.
	pacerMaxDelay = 150 * time.Millisecond
	// pacerAVDelay is the least a picture is held while the stream's sound
	// plays: the sound waits that long in its own buffer
	// (streamAudioCushion), and a picture shown before its sound looks
	// wrong.
	pacerAVDelay = 60 * time.Millisecond
	// pacerSamples is how many pictures' lateness the delay is reckoned
	// from, about two seconds at 60 a second.
	pacerSamples = 128
)

// playoutPacer works out when to show each picture. Used by the decoding
// goroutine only.
type playoutPacer struct {
	started bool
	// ts is the last RTP timestamp, extended past its wrapping.
	lastTS uint32
	ts     int64
	// base is the arrival time of RTP time zero for the earliest picture
	// seen lately, each picture's time on the stream's clock from it; it
	// creeps later, for the two clocks drift apart and the route changes.
	base     time.Time
	baseAt   time.Time
	late     []time.Duration // how late each recent picture was after base
	delay    time.Duration   // how long after base pictures are shown
	lastShow time.Time
}

// at is when to show the picture of RTP timestamp ts that arrived at
// arrived, audio telling whether the stream's sound plays. A time already
// past shows it at once.
func (p *playoutPacer) at(ts uint32, arrived time.Time, audio bool) time.Time {
	if !p.started {
		p.reset(ts, arrived)
		return arrived
	}
	p.ts += int64(int32(ts - p.lastTS))
	p.lastTS = ts
	clock := time.Duration(p.ts * int64(time.Second) / rtpVideoRate)
	expected := p.base.Add(clock)
	// A jump of the stream's clock, as when it starts over or pauses for
	// long, starts afresh.
	if d := arrived.Sub(expected); d > 2*time.Second || d < -2*time.Second {
		p.reset(ts, arrived)
		return arrived
	}
	// Earlier than any lately: the base moves to it.
	if arrived.Before(expected) {
		p.base = p.base.Add(arrived.Sub(expected))
		for i := range p.late {
			p.late[i] += expected.Sub(arrived)
		}
		expected = arrived
	}
	// The base creeps later by a millisecond a second, so that a clock
	// running slow or a route grown longer does not hold every picture
	// ever longer.
	if since := arrived.Sub(p.baseAt); since > time.Second {
		creep := since / time.Second * time.Millisecond
		p.base = p.base.Add(creep)
		p.baseAt = p.baseAt.Add(since / time.Second * time.Second)
		expected = expected.Add(creep)
		for i := range p.late {
			p.late[i] = max(p.late[i]-creep, 0)
		}
	}
	late := max(arrived.Sub(expected), 0)
	if len(p.late) == pacerSamples {
		copy(p.late, p.late[1:])
		p.late = p.late[:pacerSamples-1]
	}
	p.late = append(p.late, late)
	// Held long enough for all but the latest 1% of pictures, so that
	// keyframes, sent over longer, are on time too: a jitter buffer sized by
	// the jitter seen, growing at once and shrinking slowly.
	want := percentile(p.late, 0.99) + 4*time.Millisecond
	if audio {
		want = max(want, pacerAVDelay)
	}
	want = min(want, pacerMaxDelay)
	if want > p.delay {
		p.delay = want
	} else {
		p.delay -= (p.delay - want) / 64
	}
	show := expected.Add(p.delay)
	// Never before the last one shown.
	if show.Before(p.lastShow) {
		show = p.lastShow
	}
	p.lastShow = show
	return show
}

func (p *playoutPacer) reset(ts uint32, arrived time.Time) {
	*p = playoutPacer{started: true, lastTS: ts, base: arrived, baseAt: arrived, late: p.late[:0], delay: p.delay, lastShow: arrived}
}

// percentile is the q-th of the durations, 0 to 1.
func percentile(d []time.Duration, q float64) time.Duration {
	if len(d) == 0 {
		return 0
	}
	s := slices.Clone(d)
	slices.Sort(s)
	return s[min(int(float64(len(s)-1)*q+0.5), len(s)-1)]
}
