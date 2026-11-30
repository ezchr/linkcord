package gui

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ayn2op/arikawa/v3/discord"
	"github.com/ezchr/linkcord/internal/auth"
	lchttp "github.com/ezchr/linkcord/internal/http"
)

// savedAccount is an account the user signed in to, to switch back to it
// as Discord's Switch Accounts does. Its token is in the Credential Manager
// (auth.SaveAccount), not here.
type savedAccount struct {
	ID     discord.UserID `json:"id"`
	Name   string         `json:"name"`
	Avatar string         `json:"avatar,omitempty"`
}

func accountsPath() string {
	return filepath.Join(filepath.Dir(logPath()), "accounts.json")
}

func loadAccounts() []savedAccount {
	b, err := os.ReadFile(accountsPath())
	if err != nil {
		return nil
	}
	var list []savedAccount
	if json.Unmarshal(b, &list) != nil {
		return nil
	}
	return list
}

func saveAccounts(list []savedAccount) {
	b, err := json.Marshal(list)
	if err == nil {
		err = os.WriteFile(accountsPath(), b, 0o600)
	}
	if err != nil {
		slog.Warn("could not save the accounts", "err", err)
	}
}

// rememberAccount keeps the account signed in to now, with its token, in
// the accounts to switch to.
func (u *ui) rememberAccount(me discord.User, token string) {
	if token == "" || !me.ID.IsValid() || os.Getenv(tokenEnvVar) != "" {
		return
	}
	if err := auth.SaveAccount(me.ID.String(), token); err != nil {
		slog.Warn("could not keep the account's token", "err", err)
		return
	}
	list := slices.DeleteFunc(loadAccounts(), func(a savedAccount) bool { return a.ID == me.ID })
	list = append([]savedAccount{{ID: me.ID, Name: me.DisplayOrUsername(), Avatar: me.AvatarURL()}}, list...)
	saveAccounts(list)
}

// forgetAccount takes id out of the accounts to switch to.
func forgetAccount(id discord.UserID) {
	if err := auth.DeleteAccount(id.String()); err != nil {
		slog.Warn("could not forget the account's token", "err", err)
	}
	saveAccounts(slices.DeleteFunc(loadAccounts(), func(a savedAccount) bool { return a.ID == id }))
}

// clearAccountData removes what the account signed in to left here, as on
// log out: the next account must not see it.
func clearAccountData() {
	for _, p := range []string{deletedLogPath(), strings.TrimSuffix(deletedLogPath(), ".json") + ".jsonl", inboxPath(), lastPlacePath(), lostVoiceFile()} {
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			slog.Warn("could not clear local data", "path", p, "err", err)
		}
	}
}

// openSwitchAccount opens the menu of the accounts to switch to, and to add
// one.
func (c *chatView) openSwitchAccount() {
	u := c.u
	var items []menuItem
	for _, a := range loadAccounts() {
		if a.ID == c.me.ID {
			continue
		}
		id, name := a.ID, a.Name
		items = append(items, menuItem{key: "acct" + id.String(), text: "Switch to " + name, act: func() { u.switchAccount(id) }})
	}
	if len(items) > 0 {
		items = append(items, menuItem{sep: true})
	}
	items = append(items, menuItem{text: "Add an Account", act: u.addAccount})
	c.openMenu(c.pointerAt, 260, func() []menuItem { return items })
}

// switchAccount signs in to the saved account id in place of this one,
// which stays signed in, to switch back.
func (u *ui) switchAccount(id discord.UserID) {
	token, err := auth.LoadAccount(id.String())
	if err != nil || token == "" {
		forgetAccount(id)
		if u.chat != nil {
			u.chat.showNotice("That account is no longer signed in here")
		}
		return
	}
	if u.chat != nil {
		u.chat.closeSettings()
		u.chat.close()
		u.chat = nil
	}
	clearAccountData()
	lchttp.ResetHeartbeatSession()
	if err := auth.SaveToken(token); err != nil {
		slog.Error("failed to save token", "err", err)
	}
	u.connect(token)
}

// addAccount shows the login to sign in to another account; this one stays
// signed in, to switch back.
func (u *ui) addAccount() {
	if u.chat != nil {
		u.chat.closeSettings()
	}
	clearAccountData()
	u.showLogin("")
}
