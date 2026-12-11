package gui

import (
	"bytes"
	"encoding/json"
	"slices"

	"github.com/ayn2op/arikawa/v3/api"
	"github.com/ayn2op/arikawa/v3/discord"
)

// What the Edit Profile window changes is kept pending, as on Discord,
// shown on the profile at once and sent together when saved: one request
// for each place it goes to, as Discord's own window sends them (its
// profile modal's save, in the web bundle's 82692c017e3faaa8.js, with the
// bodies built in 27f0bb31e49495e5.js).

// opt is a change of one part of the profile: set if it changed, to v.
type opt[T any] struct {
	set bool
	v   T
}

func some[T any](v T) opt[T] { return opt[T]{set: true, v: v} }

// pendingImage is a picture picked for the avatar or banner: uri is the
// picture as Discord takes it, a data URI, or empty to remove it; token
// stands for its hash in the addresses that preview it.
type pendingImage struct {
	uri, token string
}

// The kinds of the collectibles, as Discord numbers them.
const (
	itemDecoration = 0
	itemEffect     = 1
	itemNameplate  = 2
	itemFrame      = 3
)

// ownedItem is a collectible the user owns, which their profile can wear.
type ownedItem struct {
	kind int
	sku  discord.Snowflake
	// id is the profile effect's own, which its animation is found by.
	id                    string
	asset, label, palette string
}

// profileCollectible is one of what a profile wears, as the profile
// endpoint says: its effect and frame.
type profileCollectible struct {
	SKU  discord.Snowflake `json:"sku_id"`
	Type int               `json:"type"`
}

// profileDraft is what was changed and not saved of one profile, the main
// one or a server's.
type profileDraft struct {
	// name is the display name, or the nickname in a server.
	name, pronouns, bio opt[string]
	avatar, banner      opt[pendingImage]
	// theme is the profile's two colors, nil to remove them.
	theme opt[[]int]
	// style is the display name's style, nil to remove it.
	style opt[*discord.DisplayNameStyles]
	// The collectibles worn, nil to wear none.
	decoration, nameplate, effect, frame opt[*ownedItem]
	// widgets are the widgets of the Board, the user's in every profile.
	widgets opt[[]profileWidget]
}

// changed reports whether anything is pending.
func (d *profileDraft) changed() bool {
	return d.name.set || d.pronouns.set || d.bio.set || d.avatar.set || d.banner.set || d.theme.set ||
		d.style.set || d.decoration.set || d.nameplate.set || d.effect.set || d.frame.set || d.widgets.set
}

// skuOrNil is the item's SKU as Discord takes it, or null for none.
func skuOrNil(it *ownedItem) any {
	if it == nil {
		return nil
	}
	return it.sku.String()
}

// styleFields sets the display name style's fields of a user or member.
func (d *profileDraft) styleFields(body map[string]any) {
	if !d.style.set {
		return
	}
	if s := d.style.v; s != nil {
		body["display_name_font_id"] = s.FontID
		body["display_name_effect_id"] = s.EffectID
		body["display_name_colors"] = s.Colors
		return
	}
	body["display_name_font_id"] = nil
	body["display_name_effect_id"] = nil
	body["display_name_colors"] = nil
}

// imageOrNil is the picture as Discord takes it, or null to remove it.
func imageOrNil(p pendingImage) any {
	if p.uri == "" {
		return nil
	}
	return p.uri
}

// userBody is what goes to PATCH /users/@me for the main profile: the
// name, avatar, decoration, nameplate and name style, as Discord's
// saveAccountChanges sends them.
func (d *profileDraft) userBody() map[string]any {
	body := map[string]any{}
	if d.name.set {
		body["global_name"] = d.name.v
	}
	if d.avatar.set {
		body["avatar"] = imageOrNil(d.avatar.v)
	}
	if d.decoration.set {
		body["avatar_decoration_sku_id"] = skuOrNil(d.decoration.v)
	}
	if d.nameplate.set {
		body["nameplate_sku_id"] = skuOrNil(d.nameplate.v)
	}
	d.styleFields(body)
	return body
}

// memberBody is what goes to PATCH /guilds/{id}/members/@me for a
// server's profile: the same as userBody, with the nickname for the name
// and the nameplate inside collectibles, as Discord sends them.
func (d *profileDraft) memberBody() map[string]any {
	body := map[string]any{}
	if d.name.set {
		body["nick"] = d.name.v
	}
	if d.avatar.set {
		body["avatar"] = imageOrNil(d.avatar.v)
	}
	if d.decoration.set {
		body["avatar_decoration_sku_id"] = skuOrNil(d.decoration.v)
	}
	if d.nameplate.set {
		var np any
		if d.nameplate.v != nil {
			np = map[string]any{"sku_id": d.nameplate.v.sku.String()}
		}
		body["collectibles"] = map[string]any{"nameplate": np}
	}
	d.styleFields(body)
	return body
}

// profileBody is what goes to PATCH /users/@me/profile, or a server's
// /guilds/{id}/profile/@me: the banner, bio, pronouns, colors, and the
// effect and frame as the SKUs of all the profile wears, worn being what
// it wears now.
func (d *profileDraft) profileBody(worn []profileCollectible) map[string]any {
	body := map[string]any{}
	if d.banner.set {
		body["banner"] = imageOrNil(d.banner.v)
	}
	if d.bio.set {
		body["bio"] = d.bio.v
	}
	if d.pronouns.set {
		body["pronouns"] = d.pronouns.v
	}
	if d.theme.set {
		if d.theme.v == nil {
			body["theme_colors"] = nil
		} else {
			body["theme_colors"] = d.theme.v
		}
	}
	if d.effect.set || d.frame.set {
		list := slices.Clone(worn)
		swap := func(c opt[*ownedItem], kind int) {
			if !c.set {
				return
			}
			list = slices.DeleteFunc(list, func(w profileCollectible) bool { return w.Type == kind })
			if c.v != nil {
				list = append(list, profileCollectible{SKU: c.v.sku, Type: kind})
			}
		}
		swap(d.effect, itemEffect)
		swap(d.frame, itemFrame)
		skus := make([]string, 0, len(list))
		for _, w := range list {
			skus = append(skus, w.SKU.String())
		}
		body["collectibles_sku_ids"] = skus
	}
	return body
}

// profileRequest is one request that saves a draft.
type profileRequest struct {
	method, url string
	body        map[string]any
}

// draftRequests are the requests that save the draft of the main profile,
// or of guildID's if valid: at most one to each place, none where nothing
// changed. The widgets are the user's, the same in every profile.
func draftRequests(d *profileDraft, guildID discord.GuildID, worn []profileCollectible) []profileRequest {
	var out []profileRequest
	add := func(method, url string, body map[string]any) {
		if len(body) > 0 {
			out = append(out, profileRequest{method, url, body})
		}
	}
	if guildID.IsValid() {
		g := api.EndpointGuilds + guildID.String()
		add("PATCH", g+"/members/@me", d.memberBody())
		add("PATCH", g+"/profile/@me", d.profileBody(worn))
	} else {
		add("PATCH", api.EndpointMe, d.userBody())
		add("PATCH", api.EndpointMe+"/profile", d.profileBody(worn))
	}
	if d.widgets.set {
		out = append(out, profileRequest{"PUT", api.EndpointMe + "/widgets", widgetsBody(d.widgets.v)})
	}
	return out
}

// The kinds of game widgets, by what Discord calls them when editing, and
// how many games each holds at most.
var gameWidgetKinds = []struct {
	kind, title, about string
	max                int
}{
	{"favorite_games", "Favorite Game", "The game you like the most.", 1},
	{"current_games", "Games in Rotation", "What you are playing these days.", 5},
	{"played_games", "Games I Like", "The games you have liked playing.", 20},
	{"want_to_play_games", "Want to Play", "The games you want to play next.", 20},
}

// gameWidgetKind is the kind of game widget, or false if kind is another.
func gameWidgetKind(kind string) (title string, max int, ok bool) {
	for _, k := range gameWidgetKinds {
		if k.kind == kind {
			return k.title, k.max, true
		}
	}
	return "", 0, false
}

// profileWidget is a widget of the Board.
type profileWidget struct {
	// id is Discord's, empty for one added and not saved yet.
	id   string
	kind string
	// games are a game widget's.
	games []widgetEntry
	// data is what another kind of widget holds, sent back as it came.
	data json.RawMessage
}

// widgetEntry is a game of a widget.
type widgetEntry struct {
	GameID  string          `json:"game_id"`
	Comment *string         `json:"comment,omitempty"`
	Tags    json.RawMessage `json:"tags,omitempty"`
}

// parseWidgets reads the widgets of a profile. Discord sends each as
// {"id", "data": {"type", ...}}, a game widget's games with game_id; the
// demo's have application_id.
func parseWidgets(raw []json.RawMessage) []profileWidget {
	var out []profileWidget
	for _, r := range raw {
		var w struct {
			ID   string          `json:"id"`
			Data json.RawMessage `json:"data"`
		}
		if json.Unmarshal(r, &w) != nil || len(w.Data) == 0 {
			continue
		}
		var head struct {
			Type  string `json:"type"`
			Games []struct {
				widgetEntry
				AppID string `json:"application_id"`
			} `json:"games"`
		}
		if json.Unmarshal(w.Data, &head) != nil {
			continue
		}
		pw := profileWidget{id: w.ID, kind: head.Type}
		if _, _, ok := gameWidgetKind(head.Type); ok {
			for _, g := range head.Games {
				e := g.widgetEntry
				if e.GameID == "" {
					e.GameID = g.AppID
				}
				if e.GameID != "" && !slices.ContainsFunc(pw.games, func(x widgetEntry) bool { return x.GameID == e.GameID }) {
					pw.games = append(pw.games, e)
				}
			}
		} else {
			pw.data = w.Data
		}
		out = append(out, pw)
	}
	return out
}

// discardable reports whether the widget shows nothing, which Discord
// does not save: a game widget without games, or a clips gallery without
// clips.
func (w profileWidget) discardable() bool {
	if _, _, ok := gameWidgetKind(w.kind); ok {
		return len(w.games) == 0
	}
	if w.kind == "clips_gallery" {
		var d struct {
			Clips []json.RawMessage `json:"clips"`
		}
		json.Unmarshal(w.data, &d)
		return len(d.Clips) == 0
	}
	return false
}

// submission is the widget as Discord takes it back.
func (w profileWidget) submission() map[string]any {
	out := map[string]any{}
	if w.id != "" {
		out["id"] = w.id
	}
	if _, _, ok := gameWidgetKind(w.kind); ok {
		games := w.games
		if games == nil {
			games = []widgetEntry{}
		}
		out["data"] = map[string]any{"type": w.kind, "games": games}
		return out
	}
	if w.kind == "clips_gallery" {
		// The clips saved, with what Discord's submission of them has.
		var d struct {
			Clips []map[string]json.RawMessage `json:"clips"`
		}
		json.Unmarshal(w.data, &d)
		clips := []map[string]json.RawMessage{}
		for _, c := range d.Clips {
			m := map[string]json.RawMessage{}
			for _, k := range []string{"id", "file_id", "game_id", "title", "tags", "clip_events_timeline", "local_clip_id"} {
				if v, ok := c[k]; ok {
					m[k] = v
				}
			}
			clips = append(clips, m)
		}
		out["data"] = map[string]any{"type": w.kind, "clips": clips}
		return out
	}
	out["data"] = w.data
	return out
}

// widgetsBody is what goes to PUT /users/@me/widgets: the widgets in
// their order, without those that show nothing.
func widgetsBody(ws []profileWidget) map[string]any {
	list := []map[string]any{}
	for _, w := range ws {
		if !w.discardable() {
			list = append(list, w.submission())
		}
	}
	return map[string]any{"widgets": list}
}

// sameWidgets reports whether a and b save the same.
func sameWidgets(a, b []profileWidget) bool {
	ja, _ := json.Marshal(widgetsBody(a))
	jb, _ := json.Marshal(widgetsBody(b))
	return bytes.Equal(ja, jb)
}

// widgetsRaw are the widgets as the profile endpoint sends them, for the
// profile's preview.
func widgetsRaw(ws []profileWidget) []json.RawMessage {
	var out []json.RawMessage
	for _, w := range ws {
		if w.discardable() {
			continue
		}
		data, err := json.Marshal(w.submission())
		if err == nil {
			out = append(out, data)
		}
	}
	return out
}

// profileExtras is what the editor reads of the profile endpoint besides
// profileData: what the profile wears.
type profileExtras struct {
	UserProfile struct {
		Collectibles []profileCollectible `json:"collectibles"`
	} `json:"user_profile"`
	GuildMemberProfile *struct {
		Collectibles []profileCollectible `json:"collectibles"`
	} `json:"guild_member_profile"`
}

// worn is what the main profile, or the server's, wears.
func (x profileExtras) worn(guild bool) []profileCollectible {
	if guild {
		if x.GuildMemberProfile == nil {
			return nil
		}
		return x.GuildMemberProfile.Collectibles
	}
	return x.UserProfile.Collectibles
}

// parseOwnedItems reads GET /users/@me/collectibles-purchases: each
// purchase with its items, or its variants' (asked for as
// variants_return_style=2, as Discord does).
func parseOwnedItems(data []byte) []ownedItem {
	type item struct {
		Type    int               `json:"type"`
		ID      string            `json:"id"`
		SKU     discord.Snowflake `json:"sku_id"`
		Asset   string            `json:"asset"`
		Label   string            `json:"label"`
		Title   string            `json:"title"`
		Palette string            `json:"palette"`
	}
	var purchases []struct {
		Name     string `json:"name"`
		Items    []item `json:"items"`
		Variants []struct {
			Name  string `json:"name"`
			Items []item `json:"items"`
		} `json:"variants"`
	}
	if json.Unmarshal(data, &purchases) != nil {
		return nil
	}
	var out []ownedItem
	seen := map[discord.Snowflake]bool{}
	add := func(name string, it item) {
		if it.Type < itemDecoration || it.Type > itemFrame || !it.SKU.IsValid() || seen[it.SKU] {
			return
		}
		seen[it.SKU] = true
		label := it.Label
		if label == "" {
			label = it.Title
		}
		if label == "" {
			label = name
		}
		out = append(out, ownedItem{kind: it.Type, sku: it.SKU, id: it.ID, asset: it.Asset, label: label, palette: it.Palette})
	}
	for _, p := range purchases {
		for _, it := range p.Items {
			add(p.Name, it)
		}
		for _, v := range p.Variants {
			for _, it := range v.Items {
				add(v.Name, it)
			}
		}
	}
	return out
}
