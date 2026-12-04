package gui

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"gioui.org/font"
	"gioui.org/font/opentype"
	woff2 "github.com/tdewolff/font"
)

// Linkcord writes in gg sans, Discord's own font, as Discord does. Like the
// fonts of names, it is downloaded from Discord the first time, the files
// Discord's app loads, and kept; until then, and if it cannot be had, the
// text is in the bundled fonts.

// ggSansFaces are gg sans' faces: the file of each weight and style in
// Discord's app.
var ggSansFaces = []struct {
	weight font.Weight
	italic bool
	hash   string
}{
	{font.Normal, false, "66d715454104d24e"},
	{font.Normal, true, "dd24010f3cf7def7"},
	{font.Medium, false, "b272b33815319bae"},
	{font.Medium, true, "6a1346ad3821ff3c"},
	{font.SemiBold, false, "2df2c3ff74408972"},
	{font.SemiBold, true, "d5d789aeb6282532"},
	{font.Bold, false, "189422196a4f8b53"},
	{font.Bold, true, "ce3b8055f5114434"},
	{font.ExtraBold, false, "b2fdbe507d6ce9ef"},
	{font.ExtraBold, true, "03dcf979852e8b8e"},
}

// ggSansName is how the font is offered in the settings; the default.
const ggSansName = "gg sans"

func ggSansPath(hash string) string {
	return filepath.Join(filepath.Dir(logPath()), "fonts", "gg-sans-"+hash+".ttf")
}

// ggSansFetching is set while the faces download, and after they did.
var ggSansFetching atomic.Bool

// loadGGSans returns gg sans' faces that are kept, and has the missing ones
// downloaded, the shaper made again once they are.
func loadGGSans() []font.FontFace {
	var faces []font.FontFace
	missing := false
	for _, f := range ggSansFaces {
		data, err := os.ReadFile(ggSansPath(f.hash))
		if err != nil {
			missing = true
			continue
		}
		face, err := opentype.ParseFirst(data)
		if err != nil {
			slog.Warn("failed to parse gg sans", "file", f.hash, "err", err)
			continue
		}
		// The weight and style as Discord's app gives them, whatever the
		// file says.
		face.Font = font.Font{Typeface: ggSansName, Weight: f.weight}
		if f.italic {
			face.Font.Style = font.Italic
		}
		faces = append(faces, face)
	}
	if missing && ggSansFetching.CompareAndSwap(false, true) {
		go fetchGGSans()
	}
	return faces
}

// fetchGGSans downloads the faces not kept yet, then makes the shaper again.
func fetchGGSans() {
	for _, f := range ggSansFaces {
		if _, err := os.Stat(ggSansPath(f.hash)); err == nil {
			continue
		}
		if err := fetchGGSansFace(f.hash); err != nil {
			slog.Warn("could not get gg sans", "file", f.hash, "err", err)
			// Tried again a while later, when the shaper is next made.
			time.AfterFunc(10*time.Minute, func() { ggSansFetching.Store(false) })
			return
		}
	}
	if onFontNeeds != nil {
		onFontNeeds()
	}
}

func fetchGGSansFace(hash string) error {
	resp, err := http.Get("https://discord.com/assets/" + hash + ".woff2")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	sfnt, err := woff2.ParseWOFF2(data)
	if err != nil {
		return err
	}
	p := ggSansPath(hash)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	// Written whole, then named, so that a start never reads half a font.
	tmp := p + ".part"
	if err := os.WriteFile(tmp, sfnt, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}
