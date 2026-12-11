package gui

import (
	"encoding/json"
	"testing"

	"github.com/ayn2op/arikawa/v3/api"
	"github.com/ayn2op/arikawa/v3/discord"
)

// requestsJSON is the requests as method, address and body, the body as
// JSON with its keys in order.
func requestsJSON(t *testing.T, reqs []profileRequest) []string {
	t.Helper()
	var out []string
	for _, r := range reqs {
		body, err := json.Marshal(r.body)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, r.method+" "+r.url+" "+string(body))
	}
	return out
}

func checkRequests(t *testing.T, got []profileRequest, want []string) {
	t.Helper()
	g := requestsJSON(t, got)
	if len(g) != len(want) {
		t.Fatalf("got %d requests, want %d:\n%v", len(g), len(want), g)
	}
	for i := range g {
		if g[i] != want[i] {
			t.Errorf("request %d:\n got %s\nwant %s", i, g[i], want[i])
		}
	}
}

func TestDraftRequestsNothing(t *testing.T) {
	var d profileDraft
	if d.changed() {
		t.Fatal("an empty draft reports changes")
	}
	if reqs := draftRequests(&d, discord.NullGuildID, nil); len(reqs) != 0 {
		t.Fatalf("an empty draft sends %v", requestsJSON(t, reqs))
	}
}

func TestDraftRequestsMainProfile(t *testing.T) {
	d := profileDraft{
		name:       some("New Name"),
		pronouns:   some("they/them"),
		bio:        some(""),
		avatar:     some(pendingImage{uri: "data:image/png;base64,AAAA", token: "lcpending1"}),
		banner:     some(pendingImage{}),
		theme:      some([]int{0x112233, 0x445566}),
		style:      some(&discord.DisplayNameStyles{FontID: 3, EffectID: 2, Colors: []uint32{1, 2}}),
		decoration: some(&ownedItem{kind: itemDecoration, sku: 11}),
		nameplate:  some[*ownedItem](nil),
		effect:     some(&ownedItem{kind: itemEffect, sku: 13, id: "e13"}),
		frame:      some[*ownedItem](nil),
	}
	worn := []profileCollectible{{SKU: 50, Type: itemEffect}, {SKU: 60, Type: itemFrame}, {SKU: 70, Type: 7}}
	checkRequests(t, draftRequests(&d, discord.NullGuildID, worn), []string{
		"PATCH " + api.EndpointMe + ` {"avatar":"data:image/png;base64,AAAA","avatar_decoration_sku_id":"11","display_name_colors":[1,2],"display_name_effect_id":2,"display_name_font_id":3,"global_name":"New Name","nameplate_sku_id":null}`,
		"PATCH " + api.EndpointMe + `/profile {"banner":null,"bio":"","collectibles_sku_ids":["70","13"],"pronouns":"they/them","theme_colors":[1122867,4478310]}`,
	})
}

func TestDraftRequestsRemovals(t *testing.T) {
	d := profileDraft{
		avatar: some(pendingImage{}),
		theme:  some[[]int](nil),
		style:  some[*discord.DisplayNameStyles](nil),
	}
	checkRequests(t, draftRequests(&d, discord.NullGuildID, nil), []string{
		"PATCH " + api.EndpointMe + ` {"avatar":null,"display_name_colors":null,"display_name_effect_id":null,"display_name_font_id":null}`,
		"PATCH " + api.EndpointMe + `/profile {"theme_colors":null}`,
	})
}

func TestDraftRequestsServerProfile(t *testing.T) {
	d := profileDraft{
		name:      some("Nick"),
		bio:       some("Hello server"),
		nameplate: some(&ownedItem{kind: itemNameplate, sku: 12}),
		banner:    some(pendingImage{uri: "data:image/png;base64,BBBB"}),
		frame:     some(&ownedItem{kind: itemFrame, sku: 14}),
	}
	g := discord.GuildID(42)
	checkRequests(t, draftRequests(&d, g, []profileCollectible{{SKU: 60, Type: itemFrame}}), []string{
		"PATCH " + api.EndpointGuilds + `42/members/@me {"collectibles":{"nameplate":{"sku_id":"12"}},"nick":"Nick"}`,
		"PATCH " + api.EndpointGuilds + `42/profile/@me {"banner":"data:image/png;base64,BBBB","bio":"Hello server","collectibles_sku_ids":["14"]}`,
	})

	// A nickname emptied, and the nameplate taken off.
	d = profileDraft{name: some(""), nameplate: some[*ownedItem](nil)}
	checkRequests(t, draftRequests(&d, g, nil), []string{
		"PATCH " + api.EndpointGuilds + `42/members/@me {"collectibles":{"nameplate":null},"nick":""}`,
	})
}

func TestDraftRequestsWidgets(t *testing.T) {
	raw := []json.RawMessage{
		json.RawMessage(`{"id":"w1","data":{"type":"favorite_games","games":[{"game_id":"100","comment":"best"}]}}`),
		json.RawMessage(`{"id":"w2","data":{"type":"application","application_id":"555"}}`),
		json.RawMessage(`{"id":"w3","data":{"type":"played_games","games":[{"application_id":"200"},{"application_id":"200"},{"application_id":"300"}]}}`),
		json.RawMessage(`{"id":"w4","data":{"type":"clips_gallery","clips":[{"id":"c1","file_id":"f1","game_id":"100","title":"gg","video_url":"https://x"}]}}`),
	}
	ws := parseWidgets(raw)
	if len(ws) != 4 || len(ws[2].games) != 2 {
		t.Fatalf("parsed %+v", ws)
	}
	if !sameWidgets(ws, parseWidgets(raw)) {
		t.Fatal("the same widgets do not save the same")
	}
	// A widget added without games is not sent, the order is changed and
	// a game removed, as on the Board.
	ws = append([]profileWidget{{kind: "current_games"}}, ws...)
	ws[1], ws[2] = ws[2], ws[1]
	ws[3].games = ws[3].games[1:]
	d := profileDraft{widgets: some(ws)}
	checkRequests(t, draftRequests(&d, discord.NullGuildID, nil), []string{
		"PUT " + api.EndpointMe + `/widgets {"widgets":[` +
			`{"data":{"type":"application","application_id":"555"},"id":"w2"},` +
			`{"data":{"games":[{"game_id":"100","comment":"best"}],"type":"favorite_games"},"id":"w1"},` +
			`{"data":{"games":[{"game_id":"300"}],"type":"played_games"},"id":"w3"},` +
			`{"data":{"clips":[{"file_id":"f1","game_id":"100","id":"c1","title":"gg"}],"type":"clips_gallery"},"id":"w4"}]}`,
	})
	// The widgets go to the user's even from a server's profile.
	reqs := draftRequests(&d, 42, nil)
	if len(reqs) != 1 || reqs[0].url != api.EndpointMe+"/widgets" {
		t.Fatalf("from a server's profile: %v", requestsJSON(t, reqs))
	}
}

func TestParseOwnedItems(t *testing.T) {
	data := []byte(`[
		{"sku_id":"1","name":"Halo","items":[{"type":0,"sku_id":"1","asset":"a_halo","label":"Halo"}]},
		{"sku_id":"2","name":"Bundle","items":[{"type":1,"id":"e2","sku_id":"2","title":"Sparkles"},{"type":2,"sku_id":"3","asset":"np/","label":"Plate","palette":"violet"}]},
		{"sku_id":"4","name":"Group","variants":[{"name":"Red","items":[{"type":3,"sku_id":"5"}]}]},
		{"sku_id":"6","name":"Other","items":[{"type":1000,"sku_id":"6"}]}
	]`)
	items := parseOwnedItems(data)
	want := []ownedItem{
		{kind: itemDecoration, sku: 1, asset: "a_halo", label: "Halo"},
		{kind: itemEffect, sku: 2, id: "e2", label: "Sparkles"},
		{kind: itemNameplate, sku: 3, asset: "np/", label: "Plate", palette: "violet"},
		{kind: itemFrame, sku: 5, label: "Red"},
	}
	if len(items) != len(want) {
		t.Fatalf("got %+v", items)
	}
	for i := range want {
		if items[i] != want[i] {
			t.Errorf("item %d: got %+v, want %+v", i, items[i], want[i])
		}
	}
}
