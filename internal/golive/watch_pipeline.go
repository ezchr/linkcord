//go:build windows && !no_voice

package golive

import (
	"bytes"
	"sync"
	"time"
)

type pictureJob struct {
	frame      []byte
	generation uint64
	// ts is the picture's RTP timestamp, and arrived when its last packet
	// came, for playoutPacer.
	ts      uint32
	arrived time.Time
}

func (w *Watch) requireKeyframe() {
	w.videoGeneration.Add(1)
	w.needIDR.Store(true)
}

func (w *Watch) submitPicture(frame []byte, ts uint32) {
	if w.decodeQueue == nil {
		w.decode(frame)
		return
	}
	job := pictureJob{frame: bytes.Clone(frame), generation: w.videoGeneration.Load(), ts: ts, arrived: time.Now()}
	select {
	case w.decodeQueue <- job:
		if n := int64(len(w.decodeQueue)); n > w.deepest.Load() {
			w.deepest.Store(n)
		}
	case <-w.done:
	default:
		// Never block the UDP reader behind a slow decoder.
		w.overflows.Add(1)
		w.requireKeyframe()
		w.requestKeyframe()
	}
}

func (w *Watch) decodeLoop() {
	var generation uint64
	var pacer playoutPacer
	wait := time.NewTimer(0)
	<-wait.C
	defer wait.Stop()
	for {
		select {
		case <-w.done:
			return
		case job := <-w.decodeQueue:
			select {
			case <-w.done:
				return
			default:
			}
			if job.generation != generation {
				w.needIDR.Store(true)
				generation = job.generation
			}
			// Each picture at its time, unless pictures are piling up
			// behind it, which the decoder then catches up on.
			show := pacer.at(job.ts, job.arrived, w.audio != nil && w.audio.isPlaying())
			if d := time.Until(show); d > time.Millisecond && len(w.decodeQueue) < cap(w.decodeQueue)/2 {
				wait.Reset(d)
				select {
				case <-w.done:
					return
				case <-wait.C:
				}
			}
			w.paced.Store(int64(pacer.delay / time.Millisecond))
			w.decode(job.frame)
		}
	}
}

// FFmpeg writes stderr on another goroutine. Retain only the final 64 KiB.
type decoderLog struct {
	mu   sync.Mutex
	data []byte
}

func (l *decoderLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := len(p)
	if len(p) >= 64<<10 {
		l.data = append(l.data[:0], p[len(p)-(64<<10):]...)
	} else {
		l.data = append(l.data, p...)
		if len(l.data) > 64<<10 {
			l.data = bytes.Clone(l.data[len(l.data)-(64<<10):])
		}
	}
	return n, nil
}

func (l *decoderLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return string(l.data)
}
