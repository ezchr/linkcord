package logger

import (
	"context"
	"io"
	"log/slog"
	"os"
	"strings"
)

// streamFileName keeps what streams and watching did across sessions: the
// session log is replaced each start, and a stream that failed was gone
// after three restarts.
const streamFileName = "streams.txt"

// streamLogMax is how big streams.txt may grow; past it the older half goes.
const streamLogMax = 8 << 20

// openStreamLog opens streams.txt to append, cut to its newer half first
// when too big.
func openStreamLog(path string) *os.File {
	if st, err := os.Stat(path); err == nil && st.Size() > streamLogMax {
		if b, err := os.ReadFile(path); err == nil {
			b = b[len(b)/2:]
			if i := strings.IndexByte(string(b), '\n'); i >= 0 {
				b = b[i+1:]
			}
			os.WriteFile(path, b, 0o644)
		}
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil
	}
	return f
}

// streamRecord reports whether a record is about streaming or watching.
func streamRecord(r slog.Record) bool {
	m := strings.ToLower(r.Message)
	if strings.Contains(m, "stream") || strings.Contains(m, "watch") || strings.Contains(m, "decrypt") {
		return true
	}
	found := false
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == "stream" || a.Key == "watch" {
			found = true
			return false
		}
		return true
	})
	return found
}

// teeHandler writes every record to main and the streaming ones of INFO
// and above to streams too.
type teeHandler struct {
	main, streams slog.Handler
}

func (h *teeHandler) Enabled(ctx context.Context, l slog.Level) bool {
	return h.main.Enabled(ctx, l)
}

func (h *teeHandler) Handle(ctx context.Context, r slog.Record) error {
	err := h.main.Handle(ctx, r)
	if r.Level >= slog.LevelInfo && streamRecord(r) {
		h.streams.Handle(ctx, r.Clone())
	}
	return err
}

func (h *teeHandler) WithAttrs(as []slog.Attr) slog.Handler {
	t := &teeHandler{main: h.main.WithAttrs(as), streams: h.streams.WithAttrs(as)}
	for _, a := range as {
		if a.Key == "stream" || a.Key == "watch" {
			return &streamOnly{teeHandler: t}
		}
	}
	return t
}

func (h *teeHandler) WithGroup(n string) slog.Handler {
	return &teeHandler{main: h.main.WithGroup(n), streams: h.streams.WithGroup(n)}
}

// streamOnly is a teeHandler for a logger of one stream or watch: all its
// records of INFO and above are about streaming.
type streamOnly struct{ *teeHandler }

func (h *streamOnly) Handle(ctx context.Context, r slog.Record) error {
	err := h.main.Handle(ctx, r)
	if r.Level >= slog.LevelInfo {
		h.streams.Handle(ctx, r.Clone())
	}
	return err
}

func (h *streamOnly) WithAttrs(as []slog.Attr) slog.Handler {
	return &streamOnly{&teeHandler{main: h.main.WithAttrs(as), streams: h.streams.WithAttrs(as)}}
}

func (h *streamOnly) WithGroup(n string) slog.Handler {
	return &streamOnly{&teeHandler{main: h.main.WithGroup(n), streams: h.streams.WithGroup(n)}}
}

type multiCloser []io.Closer

func (m multiCloser) Close() error {
	var err error
	for _, c := range m {
		if e := c.Close(); e != nil && err == nil {
			err = e
		}
	}
	return err
}
