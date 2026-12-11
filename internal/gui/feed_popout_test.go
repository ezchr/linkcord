package gui

import (
	"encoding/json"
	"testing"
	"time"
)

func TestGameCoverOf(t *testing.T) {
	raw := json.RawMessage(`[{"id":"42","media":{"cover":{"type":"hash","value":"abc"}}}]`)
	if got, want := gameCoverOf(raw, 42), "https://cdn.discordapp.com/app-icons/42/abc.png?size=128&keep_aspect_ratio=true"; got != want {
		t.Fatalf("cover %q, want %q", got, want)
	}
	if got := gameCoverOf(json.RawMessage(`[{"id":"42","media":{}}]`), 42); got != "" {
		t.Fatalf("cover %q of a game without one", got)
	}
}

func TestHeroDarken(t *testing.T) {
	c := rgb(0xe0c040)
	for k := 1; k < 8 && darkness(c) < 0.725; k++ {
		c = darkenLab(c, 0.5)
	}
	if darkness(c) < 0.725 {
		t.Fatalf("%v is not dark enough for the hero's text", c)
	}
}

func TestReturningText(t *testing.T) {
	now := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	if got := returningText(now.AddDate(0, -3, 0), now); got != "Returning after 3 months" {
		t.Fatalf("got %q", got)
	}
	if got := returningText(now.AddDate(0, 0, -1), now); got != "Returning after 1 day" {
		t.Fatalf("got %q", got)
	}
}
