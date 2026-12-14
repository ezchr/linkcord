//go:build windows && !no_voice

package golive

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"github.com/thomas-vilte/dave-go/frame"
	"image"
	"log/slog"
	"math/big"
	"slices"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/ayn2op/arikawa/v3/discord"
	"github.com/ayn2op/arikawa/v3/utils/ws"
	"github.com/ayn2op/arikawa/v3/voice/voicegateway"
	"github.com/ezchr/linkcord/internal/opus"
	"github.com/thomas-vilte/dave-go/session"
)

// Stream is a screen or a window being shared.
type Stream struct {
	p   Params
	key string
	log *slog.Logger
	// connP and medP are the connections to the stream server, swapped
	// for new ones when the stream reconnects.
	connP atomic.Pointer[conn]
	medP  atomic.Pointer[media]
	ops   <-chan ws.Op
	rm    []func()

	// rtcServer and daveChannel are what the stream server is joined with.
	rtcServer   string
	daveChannel *big.Int
	// created and servers carry the stream's STREAM_CREATE and
	// STREAM_SERVER_UPDATE events.
	created chan *StreamCreateEvent
	servers chan *StreamServerUpdateEvent
	// loopCtx lives as long as the stream, and connCancel closes the
	// connection to the stream server.
	loopCtx    context.Context
	connCancel context.CancelFunc
	// sentW and sentH are the size last told to the stream server.
	sentW, sentH atomic.Int32
	// reconnecting is set while the stream server is dialed again, and
	// reconnects are when the last ones were.
	reconnecting atomic.Bool
	reconnects   []time.Time

	cancel context.CancelFunc
	done   chan struct{}
	// keyframeInterval is how often the server wants keyframes, 0 if it
	// did not say.
	keyframeInterval atomic.Int64
	stopped          atomic.Bool
	preview          atomic.Pointer[image.RGBA]
	// previewW is how wide the preview is shown, in pixels, for it to be
	// made as wide.
	previewW atomic.Int32
	// previewAsked is when SetPreviewWidth was last called, in Unix
	// nanoseconds: previews are made only while someone shows them, each
	// one read back from the graphics card otherwise for nothing.
	previewAsked atomic.Int64
	// keyframe asks the loop for a keyframe, and source to share another
	// screen or window.
	keyframe chan struct{}
	source   chan *capturer
	// quality is how the stream is sent, which SetQuality changes while it
	// goes on, and requality tells the loop it changed.
	quality   atomic.Pointer[Quality]
	requality chan struct{}

	mu      sync.Mutex
	viewers []discord.UserID
	// connected are who connected to the stream's server: its viewers.
	connected map[discord.UserID]bool
	// soundStop stops sending the sound, if it is sent.
	soundStop func()

	// seen are the kinds of events of the stream's gateway logged.
	seen map[string]bool

	// sinkPixels is the most pixels a viewer shows the stream at, as the
	// stream server tells in its media sink wants (op 15), 0 if it did not;
	// sinkQuality the quality it wants of the video, 0 to 100, -1 if it did
	// not say.
	sinkPixels  atomic.Int64
	sinkQuality atomic.Int32
}

// Start starts streaming the source of p.
func Start(ctx context.Context, p Params) (*Stream, error) {
	codec, err := codecPath(ctx, p.CodecDir)
	if err != nil {
		return nil, err
	}
	if err := loadCodec(codec); err != nil {
		return nil, err
	}

	s := &Stream{
		p:         p,
		key:       StreamKey(p.GuildID, p.ChannelID, p.UserID),
		log:       slog.Default().With("stream", StreamKey(p.GuildID, p.ChannelID, p.UserID)),
		done:      make(chan struct{}),
		keyframe:  make(chan struct{}, 1),
		source:    make(chan *capturer, 1),
		requality: make(chan struct{}, 1),
		seen:      make(map[string]bool),
		connected: make(map[discord.UserID]bool),
		created:   make(chan *StreamCreateEvent, 1),
		servers:   make(chan *StreamServerUpdateEvent, 1),
	}
	q := p.Quality
	s.quality.Store(&q)
	s.sinkQuality.Store(-1)
	ok := false
	defer func() {
		if !ok {
			s.teardown()
		}
	}()

	created, server := s.created, s.servers
	// ours is set once Discord created this stream: an end told before is
	// that of a stream of the same key before it, which Discord ends a
	// moment late, and not this one's.
	var ours atomic.Bool
	s.rm = append(s.rm,
		p.Subscribe(func(ev *StreamCreateEvent) {
			if ev.StreamKey == s.key {
				ours.Store(true)
				select {
				case created <- ev:
				default:
				}
			}
		}),
		p.Subscribe(func(ev *StreamServerUpdateEvent) {
			if ev.StreamKey == s.key {
				select {
				case server <- ev:
				default:
				}
			}
		}),
		p.Subscribe(func(ev *StreamUpdateEvent) {
			if ev.StreamKey == s.key {
				s.mu.Lock()
				s.viewers = slices.Clone(ev.ViewerIDs)
				s.mu.Unlock()
			}
		}),
		p.Subscribe(func(ev *StreamDeleteEvent) {
			if ev.StreamKey == s.key {
				if !ours.Load() {
					s.log.Info("the end of a stream before this one", "reason", ev.Reason)
					return
				}
				reason := ev.Reason
				if reason == "" {
					reason = "the stream was ended"
				}
				s.end(errors.New(reason))
			}
		}),
	)

	create := &streamCreateCommand{Type: "guild", ChannelID: p.ChannelID}
	if p.GuildID.IsValid() {
		create.GuildID = &p.GuildID
	} else {
		create.Type = "call"
	}
	if err := p.Main.SendGateway(ctx, create); err != nil {
		return nil, fmt.Errorf("golive: could not ask for a stream: %w", err)
	}
	if err := p.Main.SendGateway(ctx, &streamSetPausedCommand{StreamKey: s.key}); err != nil {
		return nil, err
	}

	wait, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var ce *StreamCreateEvent
	var se *StreamServerUpdateEvent
	for ce == nil || se == nil {
		select {
		case ce = <-created:
		case se = <-server:
		case <-wait.Done():
			return nil, errors.New("golive: Discord did not give a stream server")
		}
	}

	daveChannel := daveChannelOf(ce)
	s.log.Info("stream created", "rtc_server", ce.RTCServerID, "rtc_channel", ce.RTCChannelID, "dave_channel", daveChannel.String())

	loopCtx, loopCancel := context.WithCancel(context.Background())
	s.cancel, s.loopCtx = loopCancel, loopCtx
	s.rtcServer, s.daveChannel = ce.RTCServerID, daveChannel
	c, ops, med, connCancel, err := s.connect(wait, loopCtx, se)
	if err != nil {
		return nil, err
	}
	s.connP.Store(c)
	s.medP.Store(med)
	s.ops, s.connCancel = ops, connCancel
	r := c.ready

	capt := newCapturer(p.Source, true)
	first, okGrab, gone := capt.grab()
	if gone {
		capt.close()
		return nil, ErrSourceGone
	}
	w, h := p.Source.W, p.Source.H
	if okGrab {
		w, h = first.w, first.h
	}
	ow, oh := s.q().size(w, h)
	c.send(wait, &voicegateway.SpeakingEvent{Speaking: voicegateway.Soundshare, SSRC: r.SSRC})
	if err := s.sendVideo(wait, c, ow, oh); err != nil {
		capt.close()
		return nil, err
	}

	s.log.Info("stream capturing", "with", capt.method())
	ok = true
	go s.watch()
	go s.keyframesOnTime()
	go s.loop(capt)
	if p.Sound {
		s.SetSound(true)
	}
	return s, nil
}

// connect joins the stream server of se, as Start and reconnect do: it
// identifies, sets up the media connection and gets its key. The
// connection lives until loopCtx ends or the returned cancel is called.
func (s *Stream) connect(wait, loopCtx context.Context, se *StreamServerUpdateEvent) (c *conn, ops <-chan ws.Op, med *media, cancel context.CancelFunc, err error) {
	connCtx, cancel := context.WithCancel(loopCtx)
	defer func() {
		if err != nil {
			if med != nil {
				med.close()
			}
			cancel()
		}
	}()
	c, ops = dial(connCtx, se.Endpoint, identifyCommand{
		ServerID:  s.rtcServer,
		ChannelID: s.daveChannel.String(),
		UserID:    s.p.UserID,
		SessionID: s.p.SessionID,
		Token:     se.Token,
		Video:     true,
		Streams:   []streamInfo{{Type: "screen", RID: "100", Quality: 100}},
	}, s.daveChannel.Uint64(), s.log)

	ready, err := s.waitFor(wait, c, ops, func(ev ws.Event) bool { _, ok := ev.(*readyEvent); return ok })
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("golive: the stream server did not answer: %w", err)
	}
	r := ready.(*readyEvent)
	if len(r.Streams) == 0 {
		return nil, nil, nil, nil, errors.New("golive: the stream server takes no video")
	}
	mode := slices.IndexFunc(modes, func(m string) bool { return slices.Contains(r.Modes, m) })
	if mode < 0 {
		return nil, nil, nil, nil, fmt.Errorf("golive: no encryption mode in common with the stream server (%v)", r.Modes)
	}
	var ip string
	var port uint16
	med, ip, port, err = dialMedia(wait, fmt.Sprintf("%s:%d", r.IP, r.Port), r.SSRC)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	med.linkcordOnly = s.p.LinkcordOnly
	med.mu.Lock()
	med.ssrc = r.Streams[0].SSRC
	med.rtxSSRC = r.Streams[0].RTXSSRC
	med.audioSSRC = r.SSRC
	med.mu.Unlock()
	// As Discord's clients do: the server's version, and the stream told
	// before it is active.
	c.send(wait, &versionCommand{})
	if err = c.send(wait, s.videoInactive(c)); err != nil {
		return nil, nil, nil, nil, err
	}
	if err = c.send(wait, &selectProtocolCommand{
		Protocol: "udp",
		Codecs: []codecInfo{
			{Name: "opus", Type: "audio", Priority: 1000, PayloadType: payloadOpus},
			{Name: "H264", Type: "video", Priority: 2000, PayloadType: payloadH264, RTXPayloadType: payloadH264RTX, Encode: true, Decode: true},
		},
		Data:            voicegateway.SelectProtocolData{Address: ip, Port: port, Mode: modes[mode]},
		Address:         ip,
		Port:            port,
		Mode:            modes[mode],
		RTCConnectionID: newUUID(),
		Experiments:     []string{"fixed_keyframe_interval"},
	}); err != nil {
		return nil, nil, nil, nil, err
	}
	desc, err := s.waitFor(wait, c, ops, func(ev ws.Event) bool { _, ok := ev.(*sessionDescriptionEvent); return ok })
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("golive: the stream server did not give a key: %w", err)
	}
	d := desc.(*sessionDescriptionEvent)
	s.setKeyframeInterval(d.KeyframeInterval)
	s.log.Info("stream server ready", "mode", d.Mode, "audio_codec", d.AudioCodec, "video_codec", d.VideoCodec,
		"dave", d.DAVEProtocolVersion, "ssrc", r.SSRC, "video_ssrc", r.Streams[0].SSRC, "stream_type", r.Streams[0].Type, "rtx_ssrc", r.Streams[0].RTXSSRC, "streams", len(r.Streams), "modes", r.Modes)
	if err = med.useSecret(d.Mode, d.SecretKey); err != nil {
		return nil, nil, nil, nil, err
	}
	return c, ops, med, cancel, nil
}

// c and m are the connections to the stream server in use.
func (s *Stream) c() *conn  { return s.connP.Load() }
func (s *Stream) m() *media { return s.medP.Load() }

// sendVideo tells the stream server of c the stream is w by h.
func (s *Stream) sendVideo(ctx context.Context, c *conn, w, h int) error {
	s.sentW.Store(int32(w))
	s.sentH.Store(int32(h))
	return c.send(ctx, s.video(c, w, h))
}

// video is what the stream sends on c, w by h.
func (s *Stream) video(c *conn, w, h int) *videoCommand {
	r := c.ready
	st := r.Streams[0]
	return &videoCommand{
		AudioSSRC: r.SSRC,
		VideoSSRC: st.SSRC,
		RTXSSRC:   st.RTXSSRC,
		Streams: []videoStream{{
			// As Discord's client, the kind of stream the server gave.
			Type: cmp.Or(st.Type, "video"), RID: "100", SSRC: st.SSRC, Active: true, Quality: 100, RTXSSRC: st.RTXSSRC,
			MaxBitrate:    s.q().bitrate(w, h) * 3 / 2,
			MaxFramerate:  s.q().FPS,
			MaxResolution: maxResolution{Type: "fixed", Width: w, Height: h},
		}},
	}
}

// videoInactive tells the server of the stream before it sends anything.
func (s *Stream) videoInactive(c *conn) *videoCommand {
	v := s.video(c, 0, 0)
	v.Streams[0].Active = false
	v.Streams[0].MaxBitrate, v.Streams[0].MaxFramerate = 0, 0
	return v
}

// newUUID returns a random UUID, which names a connection.
func newUUID() string {
	var b [16]byte
	rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// waitFor waits for the gateway to send an event that match accepts.
func (s *Stream) waitFor(ctx context.Context, c *conn, ops <-chan ws.Op, match func(ws.Event) bool) (ws.Event, error) {
	for {
		select {
		case op, ok := <-ops:
			if !ok {
				return nil, c.gw.LastError()
			}
			if ce, ok := op.Data.(*ws.CloseEvent); ok {
				return nil, ce
			}
			// Why the stream server does not answer, if it does not.
			if be, ok := op.Data.(*ws.BackgroundErrorEvent); ok {
				s.log.Warn("stream server error", "err", be.Err)
			}
			if match(op.Data) {
				return op.Data, nil
			}
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// watch follows the stream's gateway: new viewers and new keys need a
// keyframe to start from, and a closed gateway is dialed again, or ends
// the stream if it cannot be.
func (s *Stream) watch() {
	for {
		select {
		case op, ok := <-s.ops:
			if !ok {
				if s.reconnect() {
					continue
				}
				s.end(errors.New("the connection to the stream server was lost"))
				return
			}
			if op.Data != nil {
				if t := fmt.Sprintf("%T", op.Data); !s.seen[t] {
					s.seen[t] = true
					s.log.Info("stream gateway event", "op", op.Code, "type", t)
				}
			}
			switch data := op.Data.(type) {
			case *ws.CloseEvent:
				s.log.Warn("stream gateway closed", "err", data)
			case *voicegateway.ClientsConnectEvent:
				s.mu.Lock()
				for _, id := range data.UserIDs {
					if id != s.p.UserID {
						s.connected[id] = true
					}
				}
				s.mu.Unlock()
				s.requestKeyframe()
			case *voicegateway.ClientDisconnectEvent:
				s.mu.Lock()
				delete(s.connected, data.UserID)
				s.mu.Unlock()
			case *voicegateway.DAVEExecuteTransitionEvent:
				s.requestKeyframe()
			case *sessionUpdateEvent:
				s.setKeyframeInterval(data.KeyframeInterval)
			case *voicegateway.MediaSinkWantsCommand:
				s.sinkWants(*data)
			}
		case <-s.m().keyframe:
			s.requestKeyframe()
		case <-s.done:
			return
		}
	}
}

// sinkWants reads what the viewers want of the video, which the stream
// server sends the streamer as op 15: the quality of each SSRC, 0 to 100
// ("any" for all), and in pixelCounts how many pixels each is shown at, the
// largest viewer's. As Discord's client, a change of under 5% in the pixels
// is not taken, for a viewer resizing a window not to move the bitrate on
// every step.
func (s *Stream) sinkWants(w voicegateway.MediaSinkWantsCommand) {
	c := s.c()
	if c == nil {
		return
	}
	c.mu.Lock()
	r := c.ready
	c.mu.Unlock()
	if r == nil || len(r.Streams) == 0 {
		return
	}
	key := fmt.Sprint(r.Streams[0].SSRC)
	quality := int32(-1)
	if v, ok := w[key].(float64); ok {
		quality = int32(v)
	} else if v, ok := w["any"].(float64); ok {
		quality = int32(v)
	}
	var pixels int64
	if pc, ok := w["pixelCounts"].(map[string]any); ok {
		if v, ok := pc[key].(float64); ok {
			pixels = int64(v)
		} else {
			for _, v := range pc {
				if f, ok := v.(float64); ok {
					pixels = max(pixels, int64(f))
				}
			}
		}
	}
	old := s.sinkPixels.Load()
	if old > 0 && pixels > 0 {
		if r := float64(pixels) / float64(old); r >= 0.95 && r <= 1.05 {
			pixels = old
		}
	}
	s.sinkPixels.Store(pixels)
	if s.sinkQuality.Swap(quality) != quality || old != pixels {
		s.log.Info("stream viewers want", "quality", quality, "pixels", pixels)
	}
}

// viewerBitrate is full, the bitrate of w by h at fps, cut to what the
// viewers show of it, as Discord's quality manager does (getGoliveQuality):
// in proportion to the pixels of the largest viewer against those encoded,
// down to 0.02 bit a pixel a picture, rather than lowering the resolution.
// A 1080p stream counts as 720p's pixels, as Discord's reports it, for a
// viewer at 720p to get it all. A quality under 100 asked for cuts it in
// proportion too.
func (s *Stream) viewerBitrate(full, w, h, fps int) int {
	b := full
	encoded := int64(w) * int64(h)
	if h >= 1080 {
		encoded = min(encoded, 1280*720)
	}
	floor := min(int(0.02*float64(w)*float64(h)*float64(fps)), full)
	if px := s.sinkPixels.Load(); px > 0 && px < encoded {
		b = max(int(int64(full)*px/encoded), floor)
	}
	if q := s.sinkQuality.Load(); q > 0 && q < 100 {
		b = min(b, max(full*int(q)/100, floor))
	}
	return max(b, 300_000)
}

// setKeyframeInterval keeps the keyframe interval the server asked for, in
// milliseconds (seconds if under 100): with fixed_keyframe_interval said,
// as Discord's client says it, the server can count on keyframes that often
// for viewers to start from, more than on passing on their requests; at
// keyframeEvery only, viewers of a Linkcord stream waited longer.
func (s *Stream) setKeyframeInterval(v int) {
	if v <= 0 {
		return
	}
	d := time.Duration(v) * time.Millisecond
	if v < 100 {
		d = time.Duration(v) * time.Second
	}
	d = max(d, 500*time.Millisecond)
	if old := time.Duration(s.keyframeInterval.Swap(int64(d))); old != d {
		s.log.Info("stream keyframe interval", "asked", v, "every", d)
	}
}

// keyframesOnTime asks for a keyframe as often as the server wants them.
func (s *Stream) keyframesOnTime() {
	t := time.NewTicker(250 * time.Millisecond)
	defer t.Stop()
	last := time.Now()
	for {
		select {
		case <-t.C:
			if d := time.Duration(s.keyframeInterval.Load()); d > 0 && time.Since(last) >= d {
				last = time.Now()
				s.requestKeyframe()
			}
		case <-s.done:
			return
		}
	}
}

func (s *Stream) requestKeyframe() {
	select {
	case s.keyframe <- struct{}{}:
	default:
	}
}

// keyframeEvery is the longest a stream goes without a keyframe. Viewers
// that join, lose a picture or get new keys ask for one and get it at once,
// so, as Discord's own client, this is only a safety net: keyframes are many
// times the size of other pictures, and fewer of them leave more of the
// bitrate to the picture.
const keyframeEvery = 30 * time.Second

// idrRetry is how long a keyframe asked for may take before it is asked for
// again, and idrGiveUp before the encoder is opened anew to get one.
const (
	idrRetry  = 300 * time.Millisecond
	idrGiveUp = 1500 * time.Millisecond
)

// streamFrame is a picture handed from the capture thread to the encoder
// thread: in buf, converted by the processor, or in tex, converted by the
// graphics card; neither to send the last picture again.
type streamFrame struct {
	// buf is the picture, w by h, in NV12 if nv12 or else I420.
	buf  []byte
	w, h int
	nv12 bool
	// tex is the NV12 texture of the device dev, each with a reference the
	// frame holds until the encoder is done with it.
	tex, dev unsafe.Pointer
	elapsed  time.Duration
	// fps is the rate it was captured at: a change of quality takes effect
	// with the pictures captured after it.
	fps int
	// idr asks for a keyframe.
	idr bool
}

// empty reports whether the frame is a request to send the last picture again.
func (f streamFrame) empty() bool { return f.buf == nil && f.tex == nil }

// encodeStats are counted by the encoder thread and logged by the capture
// loop.
type encodeStats struct {
	frames, idrs, failed, bytes, encodeNs atomic.Int64
	name                                  atomic.Pointer[string]
}

// loop captures pictures until the stream stops and hands them to
// encodeLoop, on a thread of its own: capturing and converting the next
// picture runs while the last one is encoded and sent. From Windows 8 the
// graphics card captures, converts and encodes (gpuCapture); otherwise the
// processor converts, each picture split across the cores.
func (s *Stream) loop(capt *capturer) {
	// One thread captures, which the duplication and the multimedia class
	// scheduler both want.
	defer mmcssThread()()
	jobs := make(chan streamFrame, 1)
	free := make(chan []byte, 4)
	var st encodeStats
	var wantNV12 atomic.Bool
	// gpuOK is cleared by the encoder thread when the graphics card cannot
	// encode its own textures: the processor converts from then on.
	var gpuOK atomic.Bool
	gpuOK.Store(true)
	var gpu *gpuCapture
	openGPU := func() {
		if gpu != nil {
			gpu.close()
			gpu = nil
		}
		if gpuOK.Load() {
			// The screen is duplicated once per program: the processor's
			// capture lets go of it, and takes it again only if needed.
			capt.release()
			gpu = newGPUCapture(capt.src, true)
		}
	}
	openGPU()
	// The preview is made in turn in a few pictures rather than a new one
	// each time: ten a second as wide as the window are 30 MB a second for
	// the collector, whose pauses break the sound. The GUI shows the
	// latest; the ones before it are free.
	var previews [3]*image.RGBA
	previewAt := 0
	nextPreview := func(w, h int) *image.RGBA {
		img := previews[previewAt]
		if img == nil || img.Rect.Dx() != w || img.Rect.Dy() != h {
			img = image.NewRGBA(image.Rect(0, 0, w, h))
			previews[previewAt] = img
		}
		previewAt = (previewAt + 1) % len(previews)
		return img
	}
	encDone := make(chan struct{})
	go func() {
		defer close(encDone)
		s.encodeLoop(jobs, free, &st, &wantNV12, &gpuOK)
	}()
	defer func() {
		close(jobs)
		<-encDone
		if gpu != nil {
			gpu.close()
		}
		capt.close()
		// One handed over as the stream ended is not shared.
		select {
		case next := <-s.source:
			next.close()
		default:
		}
	}()
	fps := max(s.q().FPS, 1)
	interval := time.Second / time.Duration(fps)
	report := time.NewTicker(time.Second)
	defer report.Stop()

	stats := time.NewTicker(5 * time.Second)
	defer stats.Stop()
	var empty, grabs int
	var grabTime, convertTime time.Duration
	var (
		ow, oh     int
		srcW, srcH int
		// start is when the stream's time begins, and lastAt the time of the
		// last picture handed over, both in microseconds of qpcMicros.
		start, lastAt = qpcMicros(), int64(-1)
		// due is the soonest the next picture may be taken, for the rate to
		// stay under fps; polled when the last grab was.
		due, polled time.Time
		lastThumb   time.Time
		// lastFrame is when a picture was last handed over, haveLast whether
		// the encoder has one to send again, wantFrame whether a viewer
		// asked for one and idr whether as a keyframe.
		lastFrame                time.Time
		haveLast, wantFrame, idr bool
	)
	// buffer returns a picture buffer of n bytes, one the encoder is done
	// with if there is one: at most four are ever in use.
	buffer := func(n int) []byte {
		select {
		case b := <-free:
			if cap(b) >= n {
				return b[:n]
			}
		default:
		}
		return make([]byte, n)
	}
	// resize follows the size of what is captured.
	resize := func(w, h int) {
		if w != srcW || h != srcH {
			srcW, srcH = w, h
			ow, oh = s.q().size(srcW, srcH)
		}
	}
	method := func() string {
		if gpu != nil {
			return gpu.method()
		}
		return capt.method()
	}
	for {
		select {
		case <-s.done:
			return
		case <-report.C:
			if err := s.m().sendReport(); err != nil {
				s.log.Debug("could not send a sender report", "err", err)
			}
			continue
		case <-stats.C:
			ds := s.c().dave.Stats()
			dst := s.c().dave.State()
			frames := st.frames.Swap(0)
			encodeNs := st.encodeNs.Swap(0)
			name := ""
			if n := st.name.Load(); n != nil {
				name = *n
			}
			s.log.Info("stream stats", "frames", frames, "idr", st.idrs.Swap(0), "kbytes", st.bytes.Swap(0)/1024, "no_picture", empty, "failed", st.failed.Swap(0),
				"encoder", name,
				"encode_avg", (time.Duration(encodeNs) / time.Duration(max(frames, 1))).Round(100*time.Microsecond),
				"grab_avg", (grabTime / time.Duration(max(grabs, 1))).Round(100*time.Microsecond),
				"convert_avg", (convertTime / time.Duration(max(grabs, 1))).Round(100*time.Microsecond),
				"with", method(),
				"size", fmt.Sprintf("%dx%d", ow, oh),
				"dave_ready", dst.Ready, "dave_epoch", dst.EpochID, "dave_version", dst.ProtocolVersion,
				"passthrough", ds.PassthroughFrames, "encrypt_failures", ds.EncryptFailures,
				"rtcp_in", s.m().rtcpSummary(), "packets", s.m().packetCount(), "resent", s.m().resentCounts())
			empty, grabs, grabTime, convertTime = 0, 0, 0, 0
			continue
		case next := <-s.source:
			capt.close()
			capt = next
			openGPU()
			s.log.Info("stream capturing", "with", method())
			// The new picture starts afresh, with a keyframe, and at its own
			// size if that differs, which a new encoder takes care of.
			haveLast, wantFrame, idr = false, true, true
			continue
		case <-s.keyframe:
			// Sent at once, even if the screen did not change: a viewer
			// waits for it.
			wantFrame, idr = true, true
			continue
		case <-s.requality:
			// As Discord's client: the stream goes on at the new size and
			// rate, from a keyframe, which the encoder opened anew for it
			// starts with.
			if f := max(s.q().FPS, 1); f != fps {
				fps = f
				interval = time.Second / time.Duration(fps)
				due = time.Time{}
			}
			srcW, srcH = 0, 0
			haveLast, wantFrame, idr = false, true, true
			continue
		default:
		}
		// The picture is taken when the source has a new one, as Discord's
		// capture does, rather than on a timer of its own, which took it up
		// to a whole picture late and unevenly. One that comes sooner than
		// the rate allows waits until due, and the newest by then is taken.
		// With nothing new, the grab is made once a picture's time all the
		// same: for the pointer, which the capture draws, and to send the
		// last picture again. A keyframe asked for is not waited for, once
		// there is a picture to send.
		if !wantFrame || !haveLast {
			if d := time.Until(due); d > 0 {
				time.Sleep(min(d, interval))
				continue
			}
			if left := time.Until(polled.Add(interval)); left > 0 {
				var r int
				if gpu != nil {
					r = gpu.wait(left)
				} else {
					r = capt.wait(left)
				}
				if r < 0 {
					time.Sleep(left)
				}
			}
		}
		polled = time.Now()
		grabAt := qpcMicros()
		var capturedAt int64

		if gpu != nil && !gpuOK.Load() {
			s.log.Info("the graphics card cannot encode its own pictures; the processor converts them")
			gpu.close()
			gpu = nil
		}
		var job streamFrame
		// picked: this tick's capture is done, with a new picture in job or
		// with none.
		picked, fresh := false, false
		if gpu != nil {
			g0 := time.Now()
			w, h, status, changed, gone := gpu.grab()
			grabTime += time.Since(g0)
			grabs++
			if gone {
				s.end(ErrSourceGone)
				return
			}
			switch status {
			case gpuNever:
				s.log.Info("the graphics card cannot capture this; the processor does")
				gpu.close()
				gpu = nil
			case gpuNone:
				picked = true
			case gpuPicture:
				picked = true
				// The same picture as the last is not converted or encoded
				// again.
				if changed || !haveLast || w != srcW || h != srcH {
					resize(w, h)
					c0 := time.Now()
					tex, dev, err := gpu.convert(ow, oh)
					convertTime += time.Since(c0)
					if err != nil {
						s.log.Info("the graphics card cannot convert this; the processor does", "err", err)
						gpu.close()
						gpu = nil
						picked = false
						break
					}
					job = streamFrame{tex: tex, dev: dev, w: ow, h: oh, nv12: true}
					fresh = true
					capturedAt = gpu.time()
					if now := time.Now(); now.Sub(lastThumb) >= previewEvery && s.previewWanted(now) {
						lastThumb = now
						tw := min(int(s.previewW.Load()), w)
						if tw <= 0 {
							tw = 320
						}
						if img := nextPreview(tw, max(tw*h/w, 1)); gpu.previewInto(img) {
							s.setPreview(img)
						}
					}
				}
			}
			// gpuThisCPU: the processor captures this one picture.
		}
		if !picked {
			g0 := time.Now()
			pic, ok, gone := capt.grab()
			grabTime += time.Since(g0)
			grabs++
			if gone {
				s.end(ErrSourceGone)
				return
			}
			// The same picture as the last, which a still screen gives sixty
			// times a second, is neither converted nor encoded again.
			if ok && (pic.changed || !haveLast || pic.w != srcW || pic.h != srcH) {
				resize(pic.w, pic.h)
				c0 := time.Now()
				nv12 := wantNV12.Load()
				capturedAt = capt.time()
				job = streamFrame{buf: buffer(ow * oh * 3 / 2), w: ow, h: oh, nv12: nv12}
				pic.toYUV(job.buf, ow, oh, nv12)
				convertTime += time.Since(c0)
				fresh = true
				if now := time.Now(); now.Sub(lastThumb) >= previewEvery && s.previewWanted(now) {
					lastThumb = now
					tw := min(int(s.previewW.Load()), pic.w)
					if tw <= 0 {
						tw = 320
					}
					img := nextPreview(tw, max(tw*pic.h/pic.w, 1))
					pic.intoRGBA(img)
					s.setPreview(img)
				}
			}
		}
		if fresh {
			haveLast = true
		} else {
			empty++
			// Nothing changed on the screen, so the capture has nothing new.
			// The last picture is sent again when a keyframe is asked for,
			// and every staleResend, as Discord's capture does of a window
			// that stopped drawing, so that a viewer who joins a still
			// screen sees it at once.
			if !haveLast || !wantFrame && time.Since(lastFrame) < staleResend {
				continue
			}
		}
		// The picture is timed when it was made, as the source says, rather
		// than after it was converted; a time the source does not know, or
		// far from now, is that of the grab.
		at := capturedAt
		if at <= 0 || at > grabAt+5_000 || grabAt-at > 200_000 {
			at = grabAt
		}
		at = max(at, lastAt+1000, start)
		lastAt = at
		due = maxTime(due.Add(interval), time.Now().Add(interval/2))
		job.elapsed, job.idr, job.fps = time.Duration(at-start)*time.Microsecond, idr, fps
		wantFrame, idr, lastFrame = false, false, time.Now()
		select {
		case jobs <- job:
		case <-s.done:
			releaseCOM(job.tex)
			releaseCOM(job.dev)
			return
		}
	}
}

// staleResend is how often the last picture is sent again while the source
// has nothing new: Discord's videoHookStaleFrameTimeoutMs.
const staleResend = 500 * time.Millisecond

// maxTime is the later of a and b.
func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// encodeLoop encodes, encrypts and sends the pictures of jobs until it is
// closed, on one OS thread, which the graphics card's encoder needs. Each
// buffer it is done with goes to free.
func (s *Stream) encodeLoop(jobs <-chan streamFrame, free chan<- []byte, st *encodeStats, wantNV12, gpuOK *atomic.Bool) {
	// One thread, which the encoder needs, and which sends the packets too.
	defer mmcssThread()()
	var (
		// encFPS is the rate the encoder was opened for.
		encFPS  int
		enc     *encoder
		last    streamFrame
		scratch []byte
	)
	// done lets go of what a frame holds.
	done := func(f streamFrame) {
		if f.buf != nil {
			select {
			case free <- f.buf:
			default:
			}
		}
		releaseCOM(f.tex)
		releaseCOM(f.dev)
	}
	defer func() {
		done(last)
		if enc != nil {
			enc.close()
		}
	}()
	var rateAt, rateChanged, idrWanted time.Time
	rateNow := 0
	for job := range jobs {
		if s.stopped.Load() {
			done(job)
			continue
		}
		if job.empty() {
			if last.empty() {
				continue
			}
			// The last picture again; last keeps what it holds.
			job.buf, job.tex, job.dev, job.w, job.h, job.nv12, job.fps = last.buf, last.tex, last.dev, last.w, last.h, last.nv12, last.fps
		} else {
			done(last)
			last = job
		}
		onGPU := job.tex != nil
		fps := max(job.fps, 1)
		q := Quality{FPS: fps}
		idrEvery := fps * int(keyframeEvery/time.Second)
		// A keyframe a viewer waits for: some graphics cards' encoders
		// ignore the request, or lose it, and the viewer would wait for the
		// next one on schedule, up to keyframeEvery. Asked again after
		// idrRetry, and after idrGiveUp a new encoder, which starts with one.
		if job.idr && idrWanted.IsZero() {
			idrWanted = time.Now()
		}
		if !idrWanted.IsZero() && enc != nil {
			switch waited := time.Since(idrWanted); {
			case waited > idrGiveUp:
				s.log.Warn("the encoder gave no keyframe; opening it again", "encoder", enc.name, "waited", waited)
				enc.close()
				enc = nil
				idrWanted = time.Now()
			case waited > idrRetry:
				job.idr = true
			}
		}
		// A new size or rate gets a new encoder, which starts with a
		// keyframe; so does a texture of another device, as after a change
		// of resolution.
		if enc == nil || enc.w != job.w || enc.h != job.h || encFPS != fps || onGPU && !enc.textures(job.dev) {
			resized := enc != nil && (enc.w != job.w || enc.h != job.h || encFPS != fps)
			if enc != nil {
				enc.close()
				enc = nil
			}
			bitrate := q.bitrate(job.w, job.h)
			encFPS = fps
			if onGPU {
				if enc = newEncoderOn(addRefCOM(job.dev), job.w, job.h, fps, bitrate, idrEvery); enc == nil {
					// The capture goes back to the processor; this picture,
					// on the graphics card only, is not sent.
					gpuOK.Store(false)
					last = streamFrame{}
					done(job)
					continue
				}
			} else {
				var err error
				if enc, err = newEncoder(job.w, job.h, fps, bitrate, idrEvery); err != nil {
					enc = nil
					s.end(err)
					return
				}
			}
			if resized {
				s.sendVideo(context.Background(), s.c(), job.w, job.h)
			}
			wantNV12.Store(enc.nv12())
			rateNow, rateAt = 0, time.Time{}
			name := enc.name
			st.name.Store(&name)
			s.log.Info("stream encoder", "encoder", enc.name, "hardware", enc.hardware(), "size", fmt.Sprintf("%dx%d", job.w, job.h), "fps", fps)
		}
		// The bitrate follows what gets through to the viewers and what
		// they show of it, checked four times a second: lowered at once, as
		// the delay-based estimate asks as soon as a queue builds up, and
		// raised once a second at most.
		if s.m() != nil && time.Since(rateAt) > 250*time.Millisecond {
			rateAt = time.Now()
			full := s.viewerBitrate(q.bitrate(job.w, job.h), job.w, job.h, fps)
			if want := s.m().targetBitrate(full); want != rateNow {
				if rateNow == 0 || abs(want-rateNow)*20 > rateNow && (want < rateNow || time.Since(rateChanged) >= time.Second) {
					enc.setBitrate(want)
					s.m().paceBps.Store(int64(want))
					if rateNow != 0 {
						s.log.Info("stream bitrate", "bps", want)
					}
					rateNow, rateChanged = want, time.Now()
				}
			}
		}
		if job.idr {
			enc.forceIDR()
		}
		var (
			frame []byte
			tsMs  int64
			idr   bool
			err   error
		)
		t0 := time.Now()
		if onGPU {
			frame, tsMs, idr, err = enc.encodeTexture(job.tex, job.elapsed.Milliseconds())
		} else {
			pic := job.buf
			if job.nv12 != enc.nv12() {
				// Converted before the capture knew the encoder's layout.
				scratch = slices.Grow(scratch[:0], len(pic))[:len(pic)]
				if enc.nv12() {
					i420ToNV12(scratch, pic, job.w, job.h)
				} else {
					nv12ToI420(scratch, pic, job.w, job.h)
				}
				pic = scratch
			}
			frame, tsMs, idr, err = enc.encode(pic, job.elapsed.Milliseconds())
		}
		st.encodeNs.Add(int64(time.Since(t0)))
		if err != nil {
			st.failed.Add(1)
			if enc.hardware() {
				// The next picture goes to OpenH264, which always works, and
				// is converted by the processor for it.
				s.log.Warn("the graphics card's encoder failed; OpenH264 takes over", "encoder", enc.name, "err", err)
				hardwareFailed.Store(true)
				gpuOK.Store(false)
				enc.close()
				enc = nil
				wantNV12.Store(false)
			} else {
				s.log.Warn("could not encode a picture", "err", err)
			}
			continue
		}
		if idr {
			st.idrs.Add(1)
			if !idrWanted.IsZero() {
				if waited := time.Since(idrWanted); waited > idrRetry {
					s.log.Info("keyframe late", "waited", waited)
				}
				idrWanted = time.Time{}
			}
		}
		if frame == nil {
			continue
		}
		out, err := s.encrypt(frame)
		if errors.Is(err, session.ErrStartCode) {
			enc.forceIDR()
			continue
		}
		if err != nil {
			s.log.Warn("could not encrypt a picture", "err", err)
			continue
		}
		if out == nil {
			continue
		}
		st.frames.Add(1)
		st.bytes.Add(int64(len(out)))
		med := s.m()
		if err := med.sendFrame(out, uint32(tsMs*90)); err != nil {
			// The media connection given up for a new one.
			if s.reconnecting.Load() || med != s.m() {
				continue
			}
			s.end(fmt.Errorf("could not send the stream: %w", err))
			return
		}
	}
}

// previewEvery is how often the preview is made again: 30 a second, as
// smooth as a stream looks; at 10 it looked choppy. It is the size it is
// shown at, a small part of the work of the stream.
const previewEvery = time.Second / 30

// Preview is a recent picture of what is shared, or nil.
func (s *Stream) Preview() *image.RGBA {
	return s.preview.Load()
}

// SetPreviewWidth makes the preview w pixels wide, as wide as it is shown,
// or as what is shared if narrower.
func (s *Stream) SetPreviewWidth(w int) {
	s.previewW.Store(int32(w))
	s.previewAsked.Store(time.Now().UnixNano())
}

// previewWanted reports whether the preview was shown lately. The first one
// is always made, which is what a card waits for to show it at all.
func (s *Stream) previewWanted(now time.Time) bool {
	return s.preview.Load() == nil || now.UnixNano()-s.previewAsked.Load() < int64(time.Second)
}

func (s *Stream) setPreview(img *image.RGBA) {
	s.preview.Store(img)
	if f := s.p.OnPreview; f != nil {
		f()
	}
}

// Viewers are who watch the stream.
func (s *Stream) Viewers() []discord.UserID {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := slices.Clone(s.viewers)
	for id := range s.connected {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	out = slices.DeleteFunc(out, func(id discord.UserID) bool { return id == s.p.UserID })
	slices.Sort(out)
	return out
}

// Sound reports whether the sound of the source is sent.
func (s *Stream) Sound() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.soundStop != nil
}

// SetSound sends the sound of the source along, or stops.
func (s *Stream) SetSound(on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if on == (s.soundStop != nil) || s.stopped.Load() {
		return
	}
	if !on {
		s.soundStop()
		s.soundStop = nil
		return
	}
	pcm := make(chan []int16, 64)
	how, stopCapture, err := startSound(s.p.Source, pcm)
	if err != nil {
		s.log.Warn("could not capture the sound", "err", err)
		return
	}
	s.log.Info("sending the sound", "of", how)
	quit := make(chan struct{})
	go s.soundLoop(pcm, quit)
	s.soundStop = func() {
		stopCapture()
		close(quit)
	}
}

// soundLoop encodes the sound captured to Opus, 20 ms at a time, encrypts
// it and sends it.
func (s *Stream) soundLoop(pcm <-chan []int16, quit <-chan struct{}) {
	defer mmcssThread()()
	const frame = 960 * 2 // 20 ms of stereo at 48 kHz
	enc, err := opus.NewEncoder(opus.EncoderConfig{SampleRate: 48000, Channels: 2, Application: opus.Audio, Bitrate: 128000, Complexity: 10})
	if err != nil {
		s.log.Warn("could not make the sound encoder", "err", err)
		return
	}
	var (
		buf    []int16
		packet = make([]byte, 4000)
		out    = make([]byte, s.c().dave.MaxEncryptedFrameSize(4000))
		ts     uint32
		last   time.Time
	)
	for {
		select {
		case <-quit:
			return
		case <-s.done:
			return
		case chunk := <-pcm:
			buf = append(buf, chunk...)
		}
		for len(buf) >= frame {
			// Silence sends nothing, and the time it lasted moves the
			// timestamps on, for the sound after it not to come late.
			now := time.Now()
			marker := last.IsZero()
			if gap := now.Sub(last); !last.IsZero() && gap > 100*time.Millisecond {
				ts += uint32(gap*48000/time.Second) / 960 * 960
				marker = true
			}
			last = now
			n, err := enc.Encode(buf[:frame], packet)
			buf = buf[frame:]
			if err != nil {
				continue
			}
			m, err := s.c().dave.Encrypt(s.m().audioSSRC, packet[:n], out)
			if err != nil {
				continue
			}
			if err := s.m().sendAudio(out[:m], ts, marker); err != nil {
				return
			}
			ts += 960
		}
		// Keep what is left from growing if sending falls behind.
		if len(buf) > 10*frame {
			buf = buf[len(buf)-frame:]
		}
	}
}

// end stops the stream for err, telling OnEnd.
func (s *Stream) end(err error) {
	if s.stopped.Swap(true) {
		return
	}
	s.log.Info("stream ended", "err", err)
	go func() {
		s.teardown()
		if s.p.OnEnd != nil {
			s.p.OnEnd(err)
		}
	}()
}

// Stop ends the stream.
// Done is closed once the stream ended.
func (s *Stream) Done() <-chan struct{} { return s.done }

func (s *Stream) Stop() {
	if s.stopped.Swap(true) {
		return
	}
	s.teardown()
}

// teardown tells Discord the stream ended and closes its connections.
func (s *Stream) teardown() {
	defer releaseNativeLater()
	select {
	case <-s.done:
		return
	default:
		close(s.done)
	}
	for _, rm := range s.rm {
		rm()
	}
	s.mu.Lock()
	if s.soundStop != nil {
		s.soundStop()
		s.soundStop = nil
	}
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.p.Main.SendGateway(ctx, &streamDeleteCommand{StreamKey: s.key}); err != nil {
		s.log.Warn("could not end the stream", "err", err)
	}
	if med := s.m(); med != nil {
		med.close()
	}
	if s.cancel != nil {
		s.cancel()
	}
}

// encrypt encrypts a picture end to end, veiled for a stream for Linkcord
// only.
func (s *Stream) encrypt(pic []byte) ([]byte, error) {
	for range 8 {
		out, err := s.c().dave.EncryptH264(pic)
		if err != nil || !s.p.LinkcordOnly || veil(out) {
			return out, err
		}
		// Not encrypted end to end yet, so not to be veiled either: not
		// sent, as Discord's clients would show it.
		if !frame.LooksLikeDAVEFrame(out) {
			return nil, nil
		}
	}
	return nil, errors.New("golive: could not veil a picture")
}

// LinkcordOnly reports whether only Linkcord shows the stream.
func (s *Stream) LinkcordOnly() bool { return s.p.LinkcordOnly }

// q is the quality the stream is sent at.
func (s *Stream) q() Quality { return *s.quality.Load() }

// SetQuality sends the stream at q from now on, without ending it, as
// Discord's client changes a stream's resolution and frame rate: the
// encoder is opened anew at the new size and rate, and the stream server
// told of them.
func (s *Stream) SetQuality(q Quality) {
	s.quality.Store(&q)
	s.log.Info("stream quality", "height", q.Height, "fps", q.FPS)
	select {
	case s.requality <- struct{}{}:
	default:
	}
}

// SetSource shares src in place of what is shared, without ending the
// stream, and moves the sound along with it.
func (s *Stream) SetSource(src Source) error {
	if s.stopped.Load() {
		return errors.New("golive: the stream ended")
	}
	capt := newCapturer(src, true)
	if _, _, gone := capt.grab(); gone {
		capt.close()
		return ErrSourceGone
	}
	select {
	case old := <-s.source:
		old.close()
	default:
	}
	s.source <- capt
	s.mu.Lock()
	sound := s.soundStop != nil
	s.p.Source = src
	s.mu.Unlock()
	if sound {
		s.SetSound(false)
		s.SetSound(true)
	}
	return nil
}
