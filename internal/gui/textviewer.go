package gui

import (
	"bytes"
	"errors"
	"context"
	"fmt"
	"image"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/ayn2op/arikawa/v3/discord"
)

// maxTextView is the most of a text file read to be shown.
const maxTextView = 4 << 20

// textExts are the files shown as text in Linkcord.
var textExts = map[string]bool{
	".txt": true, ".log": true, ".md": true, ".json": true, ".csv": true, ".tsv": true, ".xml": true,
	".yml": true, ".yaml": true, ".toml": true, ".ini": true, ".cfg": true, ".conf": true, ".properties": true,
	".go": true, ".py": true, ".js": true, ".ts": true, ".jsx": true, ".tsx": true, ".java": true, ".kt": true,
	".c": true, ".h": true, ".cpp": true, ".hpp": true, ".cs": true, ".rs": true, ".lua": true, ".rb": true,
	".php": true, ".html": true, ".css": true, ".sh": true, ".bat": true, ".ps1": true, ".sql": true,
	".srt": true, ".vtt": true, ".diff": true, ".patch": true, ".gradle": true, ".mcfunction": true,
}

// isTextAttachment reports whether a is a text file Linkcord can show.
func isTextAttachment(a discord.Attachment) bool {
	if a.Size > maxTextView {
		return false
	}
	if strings.HasPrefix(a.ContentType, "text/") || strings.HasPrefix(a.ContentType, "application/json") {
		return true
	}
	return textExts[strings.ToLower(filepath.Ext(a.Filename))]
}

// textViewer is a text file shown over the chat: read into memory, never
// saved, and let go when closed.
type textViewer struct {
	name, url   string
	loading     bool
	err         string
	size        int
	cut         bool
	editor      widget.Editor
	close, save widget.Clickable
	backdrop    widget.Clickable
}

// openTextViewer shows the text file at url.
func (c *chatView) openTextViewer(url, name string) {
	v := &textViewer{name: name, url: url, loading: true}
	v.editor.ReadOnly = true
	c.textView = v
	local := ""
	if d := c.downloads[url]; d != nil {
		if _, _, path, err, done := d.state(); done && err == nil {
			local = path
		}
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		// A file saved already is read from where it is, not again.
		var text string
		var size int
		var cut bool
		var err error
		if local != "" {
			text, size, cut, err = readText(local)
		}
		if local == "" || err != nil {
			text, size, cut, err = fetchText(ctx, url)
		}
		c.u.post(func() {
			if c.textView != v {
				return
			}
			v.loading = false
			if err != nil {
				v.err = err.Error()
				return
			}
			v.size, v.cut = size, cut
			v.editor.SetText(text)
		})
	}()
}

func readText(path string) (string, int, bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, false, err
	}
	defer f.Close()
	return readTextFrom(f)
}

func fetchText(ctx context.Context, url string) (string, int, bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", 0, false, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", 0, false, fmt.Errorf("could not load the file: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", 0, false, fmt.Errorf("could not load the file: %s", resp.Status)
	}
	return readTextFrom(resp.Body)
}

// readTextFrom reads up to maxTextView of r, as text.
func readTextFrom(r io.Reader) (string, int, bool, error) {
	b, err := io.ReadAll(io.LimitReader(r, maxTextView+1))
	if err != nil {
		return "", 0, false, fmt.Errorf("could not load the file: %w", err)
	}
	// A file named as text that is not, as a picture renamed.
	if bytes.IndexByte(b[:min(len(b), 8192)], 0) >= 0 {
		return "", 0, false, errors.New("this file is not text")
	}
	cut := len(b) > maxTextView
	if cut {
		b = b[:maxTextView]
	}
	text := strings.ToValidUTF8(string(b), "�")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	return text, len(b), cut, nil
}

// layoutTextViewer draws the text file open, if any, over everything.
func (c *chatView) layoutTextViewer(gtx layout.Context) {
	v := c.textView
	if v == nil {
		return
	}
	th := c.u.th
	if v.close.Clicked(gtx) || v.backdrop.Clicked(gtx) {
		c.textView = nil
		return
	}
	for {
		ev, ok := gtx.Event(key.Filter{Name: key.NameEscape})
		if !ok {
			break
		}
		if e, ok := ev.(key.Event); ok && e.State == key.Press {
			c.textView = nil
			return
		}
	}
	if v.save.Clicked(gtx) {
		c.saveFile(v.url, v.name)
	}
	size := gtx.Constraints.Max
	v.backdrop.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		paint.FillShape(gtx.Ops, withAlpha(rgb(0x000000), 0xb0), clip.Rect{Max: size}.Op())
		return layout.Dimensions{Size: size}
	})
	w := min(gtx.Dp(1000), size.X-gtx.Dp(48))
	h := size.Y - gtx.Dp(64)
	if w <= 0 || h <= 0 {
		return
	}
	pgtx := gtx
	pgtx.Constraints = layout.Exact(image.Pt(w, h))
	defer op.Offset(image.Pt((size.X-w)/2, (size.Y-h)/2)).Push(gtx.Ops).Pop()
	solid(gtx, &v.editor, layout.Dimensions{Size: image.Pt(w, h)})
	rounded(pgtx, colorChat, 8, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(16), Right: unit.Dp(8), Top: unit.Dp(8), Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					info := formatSize(uint64(v.size))
					if v.cut {
						info += " · only the first 4 MB"
					}
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
								layout.Rigid(oneLine(bold(label(th, 16, colorHeader, v.name))).Layout),
								layout.Rigid(label(th, 12, colorMuted, info).Layout),
							)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return iconButton(gtx, &v.save, iconDownload, colorMuted, colorHeader)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return iconButton(gtx, &v.close, iconClose, colorMuted, colorHeader)
						}),
					)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				paint.FillShape(gtx.Ops, colorServers, clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, gtx.Dp(1))}.Op())
				return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, gtx.Dp(1))}
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return layout.UniformInset(unit.Dp(12)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					switch {
					case v.err != "":
						return label(th, 14, colorRed, v.err).Layout(gtx)
					case v.loading:
						return label(th, 14, colorMuted, "Loading…").Layout(gtx)
					}
					gtx.Constraints.Min = gtx.Constraints.Max
					ed := material.Editor(th, &v.editor, "")
					ed.TextSize = unit.Sp(14)
					ed.Color = colorText
					return ed.Layout(gtx)
				})
			}),
		)
	})
}

