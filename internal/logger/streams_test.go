package logger

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStreamLogKeepsStreamLines(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "logs.txt")
	for i := 0; i < 2; i++ {
		c, err := Load(path, slog.LevelDebug)
		if err != nil {
			t.Fatal(err)
		}
		slog.Info("signed in")
		slog.Info("stream created", "n", i)
		slog.Debug("stream packet")
		slog.With("watch", "x").Info("joined")
		c.Close()
	}
	b, _ := os.ReadFile(filepath.Join(dir, streamFileName))
	s := string(b)
	if strings.Count(s, "stream created") != 2 || strings.Count(s, "joined") != 2 {
		t.Fatalf("stream lines of both sessions not kept:\n%s", s)
	}
	if strings.Contains(s, "signed in") || strings.Contains(s, "stream packet") {
		t.Fatalf("other lines kept:\n%s", s)
	}
}
