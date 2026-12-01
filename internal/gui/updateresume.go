package gui

import (
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/ayn2op/arikawa/v3/discord"
	"github.com/ezchr/linkcord/internal/golive"
)

// A restart for an update keeps the call: the voice channel and the stream,
// written down as Linkcord closes and taken up again as it starts, within
// resumeWithin. Discord ends the stream with the old Linkcord; the new one
// joins again and goes live with the same screen or window, on its own.

const resumeWithin = 30 * time.Second

func resumeFile() string { return filepath.Join(filepath.Dir(logPath()), "update-resume.json") }

type resumeState struct {
	At        time.Time         `json:"at"`
	ChannelID discord.ChannelID `json:"channel_id"`
	Streaming bool              `json:"streaming"`
	Kind      golive.SourceKind `json:"kind"`
	Title     string            `json:"title,omitempty"`
	X         int               `json:"x"`
	Y         int               `json:"y"`
	Primary   bool              `json:"primary"`
	Height    int               `json:"height"`
	FPS       int               `json:"fps"`
}

// saveResume writes down the call, if any, before a restart for an update.
func (u *ui) saveResume() {
	st := u.voiceStatus()
	if !st.Joined || !st.ChannelID.IsValid() {
		return
	}
	r := resumeState{At: time.Now(), ChannelID: st.ChannelID}
	if v := &u.voice; v.stream != nil {
		s := v.streamSrc
		r.Streaming, r.Kind, r.Title, r.X, r.Y, r.Primary = true, s.Kind, s.Title, s.X, s.Y, s.Primary
		r.Height, r.FPS = v.streamQ.Height, v.streamQ.FPS
	}
	if b, err := json.Marshal(r); err == nil {
		os.WriteFile(resumeFile(), b, 0o600)
	}
}

// resumeAfterUpdate takes the call up again after a restart for an update,
// and reports whether there was one to take up.
func (c *chatView) resumeAfterUpdate() bool {
	if c.demo {
		return false
	}
	b, err := os.ReadFile(resumeFile())
	if err != nil {
		return false
	}
	os.Remove(resumeFile())
	var r resumeState
	if json.Unmarshal(b, &r) != nil || time.Since(r.At) > resumeWithin || !r.ChannelID.IsValid() {
		return false
	}
	ch, err := c.st.Cabinet.Channel(r.ChannelID)
	if err != nil {
		return false
	}
	slog.Info("taking the call up again after the update", "channel", r.ChannelID, "streaming", r.Streaming)
	os.Remove(lostVoiceFile())
	c.joinVoice(*ch)
	if !r.Streaming {
		return true
	}
	u := c.u
	self := u.hwnd
	go func() {
		// Live once the voice is joined.
		for range 40 {
			time.Sleep(500 * time.Millisecond)
			joined := make(chan bool, 1)
			u.post(func() { joined <- u.voiceStatus().Joined })
			if <-joined {
				break
			}
		}
		var src *golive.Source
		for _, s := range golive.Sources(self, 0) {
			if s.Kind != r.Kind {
				continue
			}
			if r.Kind == golive.Screen && (s.X == r.X && s.Y == r.Y || src == nil && s.Primary == r.Primary) ||
				r.Kind != golive.Screen && s.Title == r.Title {
				s := s
				src = &s
			}
		}
		if src == nil {
			slog.Info("what was streamed is gone; not going live again")
			return
		}
		q := golive.Quality{Height: r.Height, FPS: r.FPS}
		u.post(func() {
			if u.voiceStatus().Joined && u.voice.stream == nil && !u.voice.streamStarting {
				c.startStream(*src, q)
			}
		})
	}()
	return true
}
