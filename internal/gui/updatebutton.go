package gui

import (
	"context"
	"log/slog"
	"os"
	"time"

	"gioui.org/layout"
	"gioui.org/widget"
	"github.com/ezchr/linkcord/internal/update"
	"github.com/ezchr/linkcord/internal/version"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

var iconUpdate = mustIcon(icons.ActionSystemUpdateAlt)

// updateNotice is a newer Linkcord found while running, which a restart
// installs, as at start; the header then shows a button for it.
type updateNotice struct {
	tag string
	btn widget.Clickable
}

// watchUpdates looks for a newer Linkcord every half hour while it runs.
func (u *ui) watchUpdates() {
	if os.Getenv("LINKCORD_NO_UPDATE") == "1" || os.Getenv("LINKCORD_DEMO") == "1" {
		return
	}
	// First a few minutes after start, then every half hour.
	wait := 5 * time.Minute
	for {
		time.Sleep(wait)
		wait = 30 * time.Minute
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		release, err := update.NewManager(version.String(), "").Check(ctx)
		cancel()
		if err != nil || release == nil {
			slog.Info("could not look for an update", "err", err)
			continue
		}
		newer, err := update.Newer(release.Tag, version.String())
		slog.Info("looked for an update", "latest", release.Tag, "newer", newer, "err", err)
		if err == nil && newer {
			tag := release.Tag
			u.post(func() {
				u.update.tag = tag
				u.win.Invalidate()
			})
		}
	}
}

// layoutUpdateButton is the header's button to restart into the update,
// shown once one is found.
func (c *chatView) layoutUpdateButton(gtx layout.Context) layout.Dimensions {
	n := &c.u.update
	if n.tag == "" {
		return layout.Dimensions{}
	}
	if n.btn.Clicked(gtx) {
		c.u.restartForUpdate()
	}
	// Discord's green arrow.
	return svgButton(gtx, &n.btn, dcIconDownload, colorGreen, colorGreen)
}

// restartForUpdate starts Linkcord again once this one has closed, which
// installs the update as it starts, and closes this one.
func (u *ui) restartForUpdate() {
	exe, err := os.Executable()
	if err != nil {
		u.voiceInfo("Could not restart Linkcord: " + err.Error())
		return
	}
	// A moment for this one to go: a second Linkcord would only bring this
	// one to the front.
	if err := relaunchLater(exe); err != nil {
		slog.Warn("could not restart for the update", "err", err)
		u.voiceInfo("Could not restart Linkcord: " + err.Error())
		return
	}
	u.saveResume()
	slog.Info("restarting for the update", "to", u.update.tag)
	u.quit()
}
