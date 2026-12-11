package gui

import (
	"strings"
	"sync"
	"sync/atomic"

	"github.com/ayn2op/arikawa/v3/api"
	"github.com/ayn2op/arikawa/v3/discord"
)

// apps keeps the names and icons of applications, asked for once each:
// the games of activities and of profiles' widgets.
var apps sync.Map // discord.AppID → *appEntry

type appEntry struct {
	once sync.Once
	// name and icon are set before done.
	name, icon string
	done       atomic.Bool
}

// appData is the name and icon hash of the application id, and whether they
// are known: false until Discord answers. One it does not know has neither.
func (c *chatView) appData(id discord.AppID) (name, icon string, done bool) {
	if !id.IsValid() {
		return "", "", true
	}
	if c.demo {
		name, icon = demoApp(id)
		return name, icon, true
	}
	v, _ := apps.LoadOrStore(id, new(appEntry))
	a := v.(*appEntry)
	a.once.Do(func() {
		go func() {
			info, err := c.st.Client.RequestJSON[struct {
				Name string `json:"name"`
				Icon string `json:"icon"`
			}]("GET", api.Endpoint+"applications/"+id.String()+"/rpc")
			if err == nil {
				a.name, a.icon = info.Name, info.Icon
			}
			a.done.Store(true)
			c.u.win.Invalidate()
		}()
	})
	if !a.done.Load() {
		return "", "", false
	}
	return a.name, a.icon, true
}

// appIconAt is the address of an application's icon size wide, or empty.
func appIconAt(id discord.AppID, hash, size string) string {
	switch {
	case hash == "":
		return ""
	case strings.HasPrefix(hash, "demo:"):
		return hash
	}
	return "https://cdn.discordapp.com/app-icons/" + id.String() + "/" + hash + ".png?size=" + size
}

// appIconURL is the icon of the application id, which Discord shows for an
// activity without a picture of its own, as games it detects; empty until
// it arrives, or if it has none.
func (c *chatView) appIconURL(id discord.AppID) string {
	_, hash, _ := c.appData(id)
	return appIconAt(id, hash, "128")
}
