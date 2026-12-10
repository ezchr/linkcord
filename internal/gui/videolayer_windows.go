//go:build windows && !no_voice

package gui

import (
	"gioui.org/app"

	"github.com/ezchr/linkcord/internal/golive"
)

// Windows are shown through DirectComposition, with the streams watched
// shown under them straight from their decoders (golive.Composition), so
// that a stream's pictures do not each draw the whole window.
func init() { app.WindowComposition = golive.Composition{} }
