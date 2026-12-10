package golive

import (
	"encoding/binary"
	"math"
	"time"
)

// Delay-based congestion control of the video sent, as WebRTC's GoogCC
// does it with the transport feedback the stream server sends back (RTCP
// 205, format 15): the loss viewers report only says the link is full once
// packets are already dropped, by when the queues on the way have held the
// pictures back for a while; the time packets take to arrive grows before
// that, and the bitrate is cut as soon as it does.
//
// https://datatracker.ietf.org/doc/html/draft-ietf-rmcat-gcc-02

// monoEpoch is what the send and feedback times of the transport-wide
// packets count from.
var monoEpoch = time.Now()

// sentTransport is a packet sent with a transport-wide number: when, and
// how big, for the feedback about it to be matched with.
type sentTransport struct {
	valid, acked bool
	seq          uint16
	// at is when it was sent, in microseconds since monoEpoch.
	at   int64
	size int
}

// twccResult is what transport feedback says of a packet: whether it
// arrived and when, in microseconds from the feedback's reference time.
type twccResult struct {
	seq      uint16
	received bool
	arrival  int64
}

// parseTWCC reads the FCI of transport feedback: the first number told of,
// how many, the reference time (64 ms units), the feedback count, then the
// packet status chunks and the receive deltas (250 µs units). ref is the
// reference time, 24 bits.
func parseTWCC(fci []byte) (ref int32, out []twccResult, ok bool) {
	if len(fci) < 8 {
		return 0, nil, false
	}
	base := binary.BigEndian.Uint16(fci)
	count := int(binary.BigEndian.Uint16(fci[2:]))
	ref = int32(fci[4])<<16 | int32(fci[5])<<8 | int32(fci[6])
	b := fci[8:]
	// The statuses: 0 not received, 1 a small delta, 2 a large or negative
	// one.
	symbols := make([]byte, 0, count)
	for len(symbols) < count {
		if len(b) < 2 {
			return 0, nil, false
		}
		chunk := binary.BigEndian.Uint16(b)
		b = b[2:]
		switch {
		case chunk&0x8000 == 0:
			// Run length: one status, so many times.
			sym := byte(chunk >> 13 & 3)
			for n := int(chunk & 0x1FFF); n > 0 && len(symbols) < count; n-- {
				symbols = append(symbols, sym)
			}
		case chunk&0x4000 == 0:
			// Status vector of fourteen one-bit statuses.
			for i := 13; i >= 0 && len(symbols) < count; i-- {
				symbols = append(symbols, byte(chunk>>i&1))
			}
		default:
			// Status vector of seven two-bit statuses.
			for i := 6; i >= 0 && len(symbols) < count; i-- {
				symbols = append(symbols, byte(chunk>>(2*i)&3))
			}
		}
	}
	out = make([]twccResult, count)
	var at int64
	for i, sym := range symbols {
		out[i].seq = base + uint16(i)
		switch sym {
		case 1:
			if len(b) < 1 {
				return 0, nil, false
			}
			at += int64(b[0]) * 250
			b = b[1:]
		case 2:
			if len(b) < 2 {
				return 0, nil, false
			}
			at += int64(int16(binary.BigEndian.Uint16(b))) * 250
			b = b[2:]
		default:
			continue
		}
		out[i].received, out[i].arrival = true, at
	}
	return ref, out, true
}

// ccPacket is a packet sent and acknowledged: when it was sent and when it
// arrived, in microseconds, and its size in bytes.
type ccPacket struct {
	send, arrival int64
	size          int
}

// The overuse detector's verdicts.
const (
	bwNormal = iota
	bwUnderusing
	bwOverusing
)

// sendGroup is a burst of packets sent within groupLength of the first,
// which the arrival of is compared to that of the burst before.
type sendGroup struct {
	firstSend, lastSend, firstArrival, lastArrival int64
	valid                                          bool
}

// WebRTC's constants for the trendline and the rate control.
const (
	groupLength       = 5_000 // µs
	trendWindow       = 20
	trendSmoothing    = 0.9
	trendGain         = 4.0
	overuseTimeMs     = 10.0
	thresholdUp       = 0.0087
	thresholdDown     = 0.039
	maxAdaptOffsetMs  = 15.0
	decreaseFactor    = 0.85
	ackedWindow       = 500_000 // µs
	minDelayBitrate   = 300_000
	decreaseEvery     = 200 * time.Millisecond
	increasePerSecond = 1.08
)

type trendPoint struct{ x, y float64 }

// delayControl estimates from the transport feedback what the link takes,
// with WebRTC's trendline filter and AIMD rate control. Its caller
// serializes it.
type delayControl struct {
	cur, prev sendGroup

	// The trendline: deltas is how many inter-group delay deltas were seen
	// (up to 1000), accumulated their sum and smoothed its smoothed value,
	// history the last trendWindow (arrival, smoothed) points.
	deltas       int
	accumulated  float64
	smoothed     float64
	firstArrival float64
	history      []trendPoint
	// The detector: threshold adapts to the trend's usual size.
	threshold      float64
	thresholdAt    float64
	prevTrend      float64
	overusingMs    float64
	overuseCount   int
	state          int
	haveThreshTime bool

	// acked are the packets that arrived in the last ackedWindow, for the
	// bitrate that gets through.
	acked []ccPacket
	// The rate control: target is the bitrate aimed at, 0 before any
	// feedback; capacity the link's, as estimated at the cuts, with its
	// variance, when known.
	target              float64
	capacity, deviation float64
	haveCapacity        bool
	lastUpdate, lastCut time.Duration
}

func newDelayControl() *delayControl {
	return &delayControl{threshold: 12.5, overusingMs: -1}
}

// onFeedback takes the packets a feedback acknowledges, in the order they
// were sent, at now, and returns the bitrate to aim at: start is the
// bitrate sent before any estimate, and limit the most to aim at.
func (d *delayControl) onFeedback(pkts []ccPacket, now time.Duration, start, limit float64) float64 {
	if d.target == 0 {
		d.target = start
		d.lastUpdate = now
	}
	for _, p := range pkts {
		d.packet(p)
		d.acked = append(d.acked, p)
	}
	d.rate(now, limit)
	return d.target
}

// packet groups the packet with those sent within groupLength of the
// first of its group, as WebRTC's InterArrivalDelta does, and feeds the
// trendline with each group completed.
func (d *delayControl) packet(p ccPacket) {
	if !d.cur.valid {
		d.cur = sendGroup{p.send, p.send, p.arrival, p.arrival, true}
		return
	}
	if p.send < d.cur.firstSend {
		return // sent out of order
	}
	arrivalDelta := p.arrival - d.cur.lastArrival
	// A burst that arrives at once, queued together on the way, belongs
	// to the group whatever its sending times.
	burst := arrivalDelta >= 0 && arrivalDelta <= groupLength && arrivalDelta-(p.send-d.cur.lastSend) < 0 &&
		p.arrival-d.cur.firstArrival < 100_000
	if p.send-d.cur.firstSend <= groupLength || burst {
		d.cur.lastSend = max(d.cur.lastSend, p.send)
		d.cur.lastArrival = max(d.cur.lastArrival, p.arrival)
		return
	}
	if d.prev.valid {
		sendDelta := d.cur.lastSend - d.prev.lastSend
		arrDelta := d.cur.lastArrival - d.prev.lastArrival
		if arrDelta > 3_000_000 || arrDelta < -3_000_000 {
			// The clock of the feedback jumped: start over.
			d.reset()
		} else {
			d.trend(float64(arrDelta)/1000, float64(sendDelta)/1000, float64(d.cur.lastArrival)/1000)
		}
	}
	d.prev = d.cur
	d.cur = sendGroup{p.send, p.send, p.arrival, p.arrival, true}
}

func (d *delayControl) reset() {
	d.prev, d.cur = sendGroup{}, sendGroup{}
	d.deltas, d.accumulated, d.smoothed = 0, 0, 0
	d.history = d.history[:0]
	d.overusingMs, d.overuseCount, d.state = -1, 0, bwNormal
}

// trend is WebRTC's TrendlineEstimator: the delay that builds up between
// groups is smoothed, and the slope of it over the last groups, against
// an adaptive threshold, tells a queue growing (overuse) or draining.
func (d *delayControl) trend(recvDeltaMs, sendDeltaMs, arrivalMs float64) {
	delta := recvDeltaMs - sendDeltaMs
	d.deltas = min(d.deltas+1, 1000)
	if d.deltas == 1 {
		d.firstArrival = arrivalMs
	}
	d.accumulated += delta
	d.smoothed = trendSmoothing*d.smoothed + (1-trendSmoothing)*d.accumulated
	d.history = append(d.history, trendPoint{arrivalMs - d.firstArrival, d.smoothed})
	if len(d.history) > trendWindow {
		d.history = d.history[1:]
	}
	trend := d.prevTrend
	if len(d.history) == trendWindow {
		if s, ok := slope(d.history); ok {
			trend = s
		}
	}
	d.detect(trend, sendDeltaMs, arrivalMs)
}

// slope is the least-squares slope of the points.
func slope(pts []trendPoint) (float64, bool) {
	var sx, sy float64
	for _, p := range pts {
		sx += p.x
		sy += p.y
	}
	mx, my := sx/float64(len(pts)), sy/float64(len(pts))
	var num, den float64
	for _, p := range pts {
		num += (p.x - mx) * (p.y - my)
		den += (p.x - mx) * (p.x - mx)
	}
	if den == 0 {
		return 0, false
	}
	return num / den, true
}

func (d *delayControl) detect(trend, sendDeltaMs, nowMs float64) {
	if d.deltas < 2 {
		d.state = bwNormal
		return
	}
	modified := float64(min(d.deltas, 60)) * trend * trendGain
	switch {
	case modified > d.threshold:
		if d.overusingMs == -1 {
			d.overusingMs = sendDeltaMs / 2
		} else {
			d.overusingMs += sendDeltaMs
		}
		d.overuseCount++
		if d.overusingMs > overuseTimeMs && d.overuseCount > 1 && trend >= d.prevTrend {
			d.overusingMs, d.overuseCount = 0, 0
			d.state = bwOverusing
		}
	case modified < -d.threshold:
		d.overusingMs, d.overuseCount = -1, 0
		d.state = bwUnderusing
	default:
		d.overusingMs, d.overuseCount = -1, 0
		d.state = bwNormal
	}
	d.prevTrend = trend
	d.adaptThreshold(modified, nowMs)
}

// adaptThreshold moves the threshold toward the size of the trend, faster
// down than up, as WebRTC does, for the detector to hold its own against
// other flows rather than give way to all of them.
func (d *delayControl) adaptThreshold(modified, nowMs float64) {
	if !d.haveThreshTime {
		d.thresholdAt, d.haveThreshTime = nowMs, true
	}
	if math.Abs(modified) > d.threshold+maxAdaptOffsetMs {
		d.thresholdAt = nowMs
		return
	}
	k := thresholdUp
	if math.Abs(modified) < d.threshold {
		k = thresholdDown
	}
	dt := min(nowMs-d.thresholdAt, 100)
	d.threshold += k * (math.Abs(modified) - d.threshold) * dt
	d.threshold = min(max(d.threshold, 6), 600)
	d.thresholdAt = nowMs
}

// ackedRate is the bitrate that arrived over the last ackedWindow, 0 while
// too little arrived to tell.
func (d *delayControl) ackedRate() float64 {
	if len(d.acked) == 0 {
		return 0
	}
	latest := d.acked[0].arrival
	for _, p := range d.acked {
		latest = max(latest, p.arrival)
	}
	keep := d.acked[:0]
	earliest := latest
	bits := 0
	for _, p := range d.acked {
		if latest-p.arrival <= ackedWindow {
			keep = append(keep, p)
			earliest = min(earliest, p.arrival)
			bits += p.size * 8
		}
	}
	d.acked = keep
	span := latest - earliest
	if span < 150_000 {
		return 0
	}
	return float64(bits) * 1e6 / float64(max(span, ackedWindow))
}

// rate is WebRTC's AimdRateControl, following the detector's verdict.
func (d *delayControl) rate(now time.Duration, limit float64) {
	acked := d.ackedRate()
	dt := min(now-d.lastUpdate, time.Second).Seconds()
	d.lastUpdate = now
	if d.haveCapacity && acked > d.capacityUpper() {
		// More gets through than the link was thought to take: it got
		// faster, and the bitrate goes up fast again.
		d.haveCapacity = false
	}
	switch d.state {
	case bwOverusing:
		if now-d.lastCut < decreaseEvery {
			break
		}
		d.lastCut = now
		cut := decreaseFactor * acked
		if acked < d.target/2 {
			// Sending well under the target (a still screen, or between
			// keyframes): what arrived says little of the link; one step
			// down instead.
			cut = decreaseFactor * d.target
		} else {
			d.capacityAt(acked)
		}
		d.target = min(d.target, cut)
	case bwNormal:
		var add float64
		if d.haveCapacity {
			// Near what the link was found to take: a packet more a
			// response time, as WebRTC does (response time taken as 200 ms).
			bitsPerFrame := d.target / 30
			packets := math.Ceil(bitsPerFrame / (1200 * 8))
			add = max(4000, bitsPerFrame/max(packets, 1)/0.2) * dt
		} else {
			add = max(d.target*(math.Pow(increasePerSecond, dt)-1), 1000*dt)
		}
		next := d.target + add
		if acked > 0 {
			// Not far over what gets through: a stream sending less than
			// its target says nothing of how much more the link takes.
			next = min(next, max(d.target, 1.5*acked+10_000))
		}
		d.target = next
	}
	d.target = min(max(d.target, minDelayBitrate), max(limit, minDelayBitrate))
}

// capacityUpper is the most the link is thought to take: three standard
// deviations over the estimate, which WebRTC keeps in kbps.
func (d *delayControl) capacityUpper() float64 {
	return d.capacity + 3000*math.Sqrt(d.deviation*d.capacity/1000)
}

// capacityAt moves the estimate of the link's capacity toward acked, the
// bitrate that got through when the link was found full.
func (d *delayControl) capacityAt(acked float64) {
	kbps := acked / 1000
	if !d.haveCapacity {
		d.capacity, d.deviation, d.haveCapacity = acked, 0.4, true
		return
	}
	const alpha = 0.05
	est := d.capacity / 1000
	est = (1-alpha)*est + alpha*kbps
	norm := max(est, 1)
	dev := (1-alpha)*d.deviation + alpha*(est-kbps)*(est-kbps)/norm
	d.capacity, d.deviation = est*1000, min(max(dev, 0.4), 2.5)
}
