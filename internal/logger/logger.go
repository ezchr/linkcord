package logger

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/ezchr/linkcord/internal/consts"
)

const fileName = "logs.txt"

func DefaultPath() string {
	return filepath.Join(consts.CacheDir(), fileName)
}

// Load opens the log file and configures default logger.
func Load(path string, level slog.Level) (io.Closer, error) {
	if err := os.MkdirAll(filepath.Dir(path), os.ModePerm); err != nil {
		return nil, err
	}

	// The last sessions' logs are kept beside the new one: what went wrong
	// in them is often why the app was restarted. Three, not one: a crash
	// was lost once the app had been started twice since.
	base, ext := strings.TrimSuffix(path, filepath.Ext(path)), filepath.Ext(path)
	prevName := func(i int) string {
		if i == 1 {
			return base + ".prev" + ext
		}
		return fmt.Sprintf("%s.prev%d%s", base, i, ext)
	}
	const keep = 3
	os.Remove(prevName(keep))
	for i := keep - 1; i >= 1; i-- {
		os.Rename(prevName(i), prevName(i+1))
	}
	os.Rename(path, prevName(1))

	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, os.ModePerm)
	if err != nil {
		return nil, fmt.Errorf("failed to open log file: %w", err)
	}

	opts := &slog.HandlerOptions{Level: level}
	var handler slog.Handler = slog.NewTextHandler(file, opts)
	var closer io.Closer = file
	if sf := openStreamLog(filepath.Join(filepath.Dir(path), streamFileName)); sf != nil {
		handler = &teeHandler{main: handler, streams: slog.NewTextHandler(sf, &slog.HandlerOptions{Level: slog.LevelInfo})}
		closer = multiCloser{file, sf}
	}
	slog.SetDefault(slog.New(handler))
	return closer, nil
}
