package golive

import "time"

const (
	reorderLimit = 256
	// reorderDelay is the least a gap is waited for, and all of it while
	// the round trip to the streamer is not known yet.
	reorderDelay = 100 * time.Millisecond
	// reorderMaxDelay is the most a gap is waited for, however long the
	// round trip: past it the picture is given up and a keyframe asked for.
	reorderMaxDelay = 600 * time.Millisecond
	// nackTries is how many times a missing packet is asked for again, once
	// a round trip apart, as libwebrtc's NACK module does.
	nackTries = 10
)

type receivedPacket struct {
	seq     uint16
	ts      uint32
	marker  bool
	payload []byte
	at      time.Time
}

// packetOrder repairs short gaps without letting an interrupted stream build
// an unbounded queue. Sequence comparisons use RTP's modular arithmetic.
type packetOrder struct {
	started  bool
	next     uint16
	pending  map[uint16]receivedPacket
	lastNACK time.Time
	// nacked is each packet asked for again: when first and last, and how
	// many times. A resend answering the first ask gives the round trip,
	// rtt, smoothed; zero until one has.
	nacked map[uint16]nackState
	rtt    time.Duration
}

type nackState struct {
	first, last time.Time
	tries       int
}

// wait is how long a gap is waited for before the packets after it go on
// without it: long enough for a packet to be asked for again a couple of
// times, as Discord's client waits for resends rather than for a fixed
// time.
func (q *packetOrder) wait() time.Duration {
	if q.rtt == 0 {
		return reorderDelay
	}
	return min(max(reorderDelay, 2*q.rtt+30*time.Millisecond), reorderMaxDelay)
}

// nackEvery is how long after asking for a packet it is asked for again.
func (q *packetOrder) nackEvery() time.Duration {
	if q.rtt == 0 {
		return 30 * time.Millisecond
	}
	return max(20*time.Millisecond, q.rtt+q.rtt/4)
}

func (q *packetOrder) push(p receivedPacket) bool {
	if !q.started {
		q.started, q.next = true, p.seq
		q.pending = make(map[uint16]receivedPacket)
	}
	if int16(p.seq-q.next) < 0 {
		return false
	}
	if _, exists := q.pending[p.seq]; exists {
		return false
	}
	if len(q.pending) >= reorderLimit {
		return false
	}
	if n, ok := q.nacked[p.seq]; ok {
		// Only the answer to a single ask tells the round trip for sure.
		if n.tries == 1 {
			sample := p.at.Sub(n.first)
			if q.rtt == 0 {
				q.rtt = sample
			} else {
				q.rtt += (sample - q.rtt) / 8
			}
		}
		delete(q.nacked, p.seq)
	}
	q.pending[p.seq] = p
	return true
}

func (q *packetOrder) pop(now time.Time) (receivedPacket, bool) {
	if p, ok := q.pending[q.next]; ok {
		delete(q.pending, q.next)
		q.next++
		return p, true
	}
	if len(q.pending) == 0 {
		return receivedPacket{}, false
	}
	var nearest receivedPacket
	distance := uint16(0xffff)
	var oldest time.Time
	for seq, p := range q.pending {
		if d := seq - q.next; d < distance {
			nearest, distance = p, d
		}
		if oldest.IsZero() || p.at.Before(oldest) {
			oldest = p.at
		}
	}
	if len(q.pending) < reorderLimit && now.Sub(oldest) < q.wait() {
		return receivedPacket{}, false
	}
	// Given up: what was asked for is not asked for again.
	for seq := range q.nacked {
		if int16(seq-nearest.seq) < 0 {
			delete(q.nacked, seq)
		}
	}
	q.next = nearest.seq
	return q.pop(now)
}

// missing is what to ask the streamer for again: each packet missing that
// was not asked for yet, or was a round trip ago, up to nackTries times.
func (q *packetOrder) missing(now time.Time) []uint16 {
	if len(q.pending) == 0 || now.Sub(q.lastNACK) < 10*time.Millisecond {
		return nil
	}
	if _, ok := q.pending[q.next]; ok {
		return nil
	}
	if q.nacked == nil {
		q.nacked = make(map[uint16]nackState)
	}
	farthest := uint16(0)
	for seq := range q.pending {
		farthest = max(farthest, seq-q.next)
	}
	every := q.nackEvery()
	var missing []uint16
	for d := uint16(0); d < farthest && len(missing) < 64; d++ {
		seq := q.next + d
		if _, ok := q.pending[seq]; ok {
			continue
		}
		n, asked := q.nacked[seq]
		if asked && (n.tries >= nackTries || now.Sub(n.last) < every) {
			continue
		}
		if !asked {
			n.first = now
		}
		n.last = now
		n.tries++
		q.nacked[seq] = n
		missing = append(missing, seq)
	}
	if len(missing) > 0 {
		q.lastNACK = now
	}
	return missing
}

// RTT is the round trip to the streamer as resends tell it, or zero.
func (q *packetOrder) RTT() time.Duration { return q.rtt }
