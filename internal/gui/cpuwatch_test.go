package gui

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

// TestLogMemory checks the memory line names where the memory is, and that
// Windows gives Linkcord's own memory.
func TestLogMemory(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	defer slog.SetDefault(old)
	logMemory("memory", 0.5)
	line := buf.String()
	for _, k := range []string{"private_mb=", "go_mb=", "go_live_heap_mb=", "outside_go_mb=", "gc_cpu_share=", "goroutines="} {
		if !strings.Contains(line, k) {
			t.Errorf("no %s in %q", k, line)
		}
	}
	if private, working, ok := processMemory(); ok && (private == 0 || working == 0) {
		t.Errorf("private %d, working set %d", private, working)
	}
	t.Log(line)
}
