package gui

import (
	"image"

	"gioui.org/op/paint"
	"net/url"
	"strings"
)

// ImageOp retains RGBA pixels even when its source used a palette.
func imageBytes(img image.Image) int64 {
	if img == nil {
		return 0
	}
	b := img.Bounds()
	return int64(b.Dx()) * int64(b.Dy()) * 4
}

// imagePoolID names one of the image caches in memory. Pictures, videos and
// GIFs posted in chat, and people's avatars and banners, have their own
// cache, apart from Discord's artwork (emoji, stickers, server and role
// icons, badges): a channel scrolled full of big pictures no longer pushes
// out the emoji and icons on every screen, which would only load again a
// moment later.
type imagePoolID uint8

const (
	poolMedia imagePoolID = iota
	poolArtwork
	imagePools
)

// Budgets of each pool. The artwork is many small pictures; the media fewer,
// bigger ones.
var (
	imagePoolBytes   = [imagePools]int64{poolMedia: 24 << 20, poolArtwork: 16 << 20}
	imagePoolEntries = [imagePools]int{poolMedia: 256, poolArtwork: 1024}
)

// artworkPaths are the first parts of the paths of Discord's CDN that hold
// its artwork rather than what people post. Avatars and banners
// ("avatars", "banners", "embed/avatars", "guilds/…/users/…") are media.
var artworkPaths = []string{
	"emojis", "stickers", "icons", "role-icons", "badge-icons",
	"guild-tag-badges", "clan-badges", "splashes", "discovery-splashes",
	"app-icons", "app-assets", "channel-icons", "avatar-decoration-presets",
	"assets", "team-icons",
}

// imagePool tells which cache the picture at raw counts against.
func imagePool(raw string) imagePoolID {
	u, err := url.Parse(raw)
	if err != nil {
		return poolMedia
	}
	switch u.Host {
	case "cdn.discordapp.com", "media.discordapp.net", "discord.com":
	default:
		return poolMedia
	}
	first, _, _ := strings.Cut(strings.TrimPrefix(u.Path, "/"), "/")
	for _, p := range artworkPaths {
		if first == p {
			return poolArtwork
		}
	}
	return poolMedia
}

// dropLocked removes the entry at key from the cache and its pool's totals.
func (im *images) dropLocked(key string, e *imageEntry) {
	for _, k := range e.kept {
		k.Release()
	}
	im.cacheBytes[e.pool] -= e.bytes
	im.cacheCount[e.pool]--
	delete(im.entries, key)
}

// trimCacheLocked releases the least recently used completed entries of the
// pool of protect (of every pool with nil) while it is over its budget.
// Loading entries stay registered until their worker completes. The caller
// keeps the entry it is about to draw, avoiding eviction between lookup and use.
// What the window shows now is kept even over the budget, as with a big GIF
// open: released, it would load again at once, and release another shown
// picture in turn, over and over.
func (im *images) trimCacheLocked(protect *imageEntry) {
	if protect != nil {
		im.trimPoolLocked(protect.pool, protect)
		return
	}
	for p := range imagePools {
		im.trimPoolLocked(p, nil)
	}
}

func (im *images) trimPoolLocked(pool imagePoolID, protect *imageEntry) {
	for im.cacheBytes[pool] > imagePoolBytes[pool] || im.cacheCount[pool] > imagePoolEntries[pool] {
		var oldestKey string
		var oldest *imageEntry
		overCount := im.cacheCount[pool] > imagePoolEntries[pool]
		for key, entry := range im.entries {
			if entry.pool != pool {
				continue
			}
			shown := im.shown > 0 && entry.used >= im.shown && !overCount
			if entry == protect || entry.state == imageLoading || shown {
				continue
			}
			if oldest == nil || entry.used < oldest.used {
				oldestKey, oldest = key, entry
			}
		}
		if oldest == nil {
			return
		}
		im.dropLocked(oldestKey, oldest)
	}
}

// keep is the ImageOp of img, uploaded to the graphics card once and kept
// there, its pixels then let go (see paint.KeptImage): a picture is in
// memory once rather than in both.
func (e *imageEntry) keep(img image.Image) paint.ImageOp {
	k := paint.NewKeptImage(toRGBA(img))
	e.kept = append(e.kept, k)
	return paint.NewKeptImageOp(k)
}

// lost reports whether a window could not draw one of the entry's
// pictures, its pixels gone: it is loaded again.
func (e *imageEntry) lost() bool {
	for _, k := range e.kept {
		if k.Lost() {
			return true
		}
	}
	return false
}

// dropAll lets go of every picture loaded, as when the window is in the
// tray; they load again from disk when shown.
func (im *images) dropAll() {
	im.mu.Lock()
	defer im.mu.Unlock()
	for key, e := range im.entries {
		if e.state != imageLoading {
			im.dropLocked(key, e)
		}
	}
}
