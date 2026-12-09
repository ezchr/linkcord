package gui

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"gioui.org/layout"

	"github.com/ayn2op/arikawa/v3/api"
	"github.com/ayn2op/arikawa/v3/discord"
	"github.com/ayn2op/arikawa/v3/utils/httputil"
)

// The kinds of an application command's options, as Discord numbers them.
const (
	optSubCommand      = 1
	optSubCommandGroup = 2
	optString          = 3
	optInteger         = 4
	optBoolean         = 5
	optUser            = 6
	optChannel         = 7
	optRole            = 8
	optMentionable     = 9
	optNumber          = 10
	optAttachment      = 11
)

// appCommand is a slash command of an app, as the command index gives it.
type appCommand struct {
	ID            discord.Snowflake `json:"id"`
	ApplicationID discord.Snowflake `json:"application_id"`
	// GuildID is the server a command was made for alone; Discord's client
	// sends it with the command, without which Discord does not find it.
	GuildID     discord.Snowflake `json:"guild_id"`
	Version     string            `json:"version"`
	Type        int               `json:"type"`
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Options     []cmdOption       `json:"options"`
	// raw is the command as Discord gave it, which the interaction sends
	// back.
	raw json.RawMessage
}

type cmdOption struct {
	Type        int         `json:"type"`
	Name        string      `json:"name"`
	Description string      `json:"description"`
	Required    bool        `json:"required"`
	Options     []cmdOption `json:"options"`
	Choices     []struct {
		Name  string `json:"name"`
		Value any    `json:"value"`
	} `json:"choices"`
}

type cmdApp struct {
	ID          discord.Snowflake `json:"id"`
	Name        string            `json:"name"`
	Icon        string            `json:"icon"`
	Description string            `json:"description"`
}

// iconURL is the app's icon, or "" for one without; px is how big it is
// shown, up to which Discord sends it.
func (a cmdApp) iconURL(px int) string {
	if a.Icon == "" {
		return ""
	}
	size := 64
	if px > 64 {
		size = 128
	}
	return fmt.Sprintf("https://cdn.discordapp.com/app-icons/%s/%s.png?size=%d", a.ID, a.Icon, size)
}

// Kinds of commands: typed after /, and Apps in a user's or a message's
// menu.
const (
	cmdChat    = 1
	cmdUser    = 2
	cmdMessage = 3
)

// cmdEntry is one line of the commands list: a command, or one of its
// subcommands, with the options typed after it.
type cmdEntry struct {
	cmd  *appCommand
	path []string // the command's name, then the group's and subcommand's
	opts []cmdOption
	desc string
	app  cmdApp
}

func (e *cmdEntry) name() string { return strings.Join(e.path, " ") }

// cmdIndex is the commands that can be used in a server or conversation.
type cmdIndex struct {
	entries []*cmdEntry
	// users and messages are the commands of the Apps of a user's and of
	// a message's menu, and apps every app with commands, in order.
	users, messages []*cmdEntry
	apps            []cmdApp
	loading         bool
	err             string
}

// commandsFor is the command index of the open channel's server, or of the
// conversation; it is asked for once, and is nil until it arrives.
func (c *chatView) commandsFor(ch *discord.Channel) *cmdIndex {
	key, url := "c"+ch.ID.String(), api.EndpointChannels+ch.ID.String()+"/application-command-index"
	if ch.GuildID.IsValid() {
		key, url = "g"+ch.GuildID.String(), api.EndpointGuilds+ch.GuildID.String()+"/application-command-index"
	}
	if c.cmdIndexes == nil {
		c.cmdIndexes = make(map[string]*cmdIndex)
	}
	if ix := c.cmdIndexes[key]; ix != nil {
		return ix
	}
	ix := &cmdIndex{loading: true}
	c.cmdIndexes[key] = ix
	if c.demo {
		ix.loading = false
		ix.entries, ix.users, ix.messages, ix.apps = demoCommands()
		return ix
	}
	go func() {
		type index struct {
			Applications []cmdApp          `json:"applications"`
			Commands     []json.RawMessage `json:"application_commands"`
		}
		res, err := c.st.Client.RequestJSON[index]("GET", url)
		if err == nil {
			// Discord also offers the commands of the apps the user added
			// to their account, after the server's or conversation's.
			if mine, err := c.st.Client.RequestJSON[index]("GET", api.EndpointMe+"/application-command-index"); err == nil {
				res.Applications = append(res.Applications, mine.Applications...)
				res.Commands = append(res.Commands, mine.Commands...)
			}
		}
		var entries, users, messages []*cmdEntry
		var order []cmdApp
		if err == nil {
			apps := make(map[discord.Snowflake]cmdApp)
			for _, a := range res.Applications {
				if _, ok := apps[a.ID]; !ok {
					apps[a.ID] = a
				}
			}
			seen := make(map[discord.Snowflake]bool)
			used := make(map[discord.Snowflake]bool)
			for _, raw := range res.Commands {
				cmd := new(appCommand)
				if json.Unmarshal(raw, cmd) != nil || seen[cmd.ID] {
					continue
				}
				seen[cmd.ID] = true
				cmd.raw = raw
				app := apps[cmd.ApplicationID]
				switch cmd.Type {
				case cmdChat:
					entries = append(entries, flattenCommand(cmd, app)...)
				case cmdUser:
					users = append(users, &cmdEntry{cmd: cmd, path: []string{cmd.Name}, app: app})
				case cmdMessage:
					messages = append(messages, &cmdEntry{cmd: cmd, path: []string{cmd.Name}, app: app})
				default:
					continue
				}
				if !used[app.ID] {
					used[app.ID] = true
					order = append(order, app)
				}
			}
		}
		c.u.post(func() {
			ix.loading, ix.entries, ix.users, ix.messages, ix.apps = false, entries, users, messages, order
			if err != nil {
				ix.err = err.Error()
				// Asked again next time.
				delete(c.cmdIndexes, key)
			}
			c.rebuildMentions()
		})
	}()
	return ix
}

// demoCommands are the demo's commands, of two apps, to see the lists: those
// typed after /, the users' and the messages'.
func demoCommands() (chat, users, messages []*cmdEntry, apps []cmdApp) {
	music := cmdApp{ID: 501, Name: "Music Bot", Description: "Plays songs in your voice channel."}
	stats := cmdApp{ID: 502, Name: "Stats bot", Description: "How your server is doing, in numbers."}
	cmd := func(app cmdApp, id discord.Snowflake, name, desc string, opts ...cmdOption) []*cmdEntry {
		return flattenCommand(&appCommand{ID: id, ApplicationID: app.ID, Type: 1, Name: name, Description: desc, Options: opts}, app)
	}
	var out []*cmdEntry
	out = append(out, cmd(music, 601, "play", "Play a song or add it to the queue", cmdOption{Type: optString, Name: "song", Required: true}, cmdOption{Type: optBoolean, Name: "next"})...)
	out = append(out, cmd(music, 602, "queue", "Show the songs coming up")...)
	out = append(out, cmd(music, 603, "skip", "Skip the song playing", cmdOption{Type: optInteger, Name: "count"})...)
	out = append(out, cmd(stats, 604, "stats", "How the server did this week", cmdOption{Type: optUser, Name: "member"}, cmdOption{Type: optChannel, Name: "channel"})...)
	out = append(out, cmd(stats, 605, "top", "The most active members")...)
	menu := func(app cmdApp, id discord.Snowflake, kind int, name string) *cmdEntry {
		return &cmdEntry{cmd: &appCommand{ID: id, ApplicationID: app.ID, Type: kind, Name: name}, path: []string{name}, app: app}
	}
	users = []*cmdEntry{menu(stats, 606, cmdUser, "User Stats")}
	messages = []*cmdEntry{menu(music, 607, cmdMessage, "Add to Queue"), menu(stats, 608, cmdMessage, "Count Words")}
	return out, users, messages, []cmdApp{music, stats}
}

// flattenCommand makes a line for the command, or one for each of its
// subcommands, as Discord's list shows them.
func flattenCommand(cmd *appCommand, app cmdApp) []*cmdEntry {
	var out []*cmdEntry
	var walk func(path []string, desc string, opts []cmdOption)
	walk = func(path []string, desc string, opts []cmdOption) {
		sub := false
		for _, o := range opts {
			if o.Type == optSubCommand || o.Type == optSubCommandGroup {
				sub = true
				walk(append(slices.Clone(path), o.Name), o.Description, o.Options)
			}
		}
		if !sub {
			out = append(out, &cmdEntry{cmd: cmd, path: path, opts: opts, desc: desc, app: app})
		}
	}
	walk([]string{cmd.Name}, cmd.Description, cmd.Options)
	return out
}

// commandItems are the lines of the commands list that match query, what
// follows the / typed.
func (c *chatView) commandItems(query string) []mentionItem {
	ix := c.commandsFor(c.selChannel)
	q := strings.ToLower(query)
	var starts, contains []mentionItem
	for _, e := range ix.entries {
		n := strings.ToLower(e.name())
		if q != "" && !strings.Contains(n, q) {
			continue
		}
		it := mentionItem{name: "/" + e.name(), sub: commandHint(e), color: colorHeader, cmd: e}
		if e.app.Icon != "" {
			it.icon = "https://cdn.discordapp.com/app-icons/" + e.app.ID.String() + "/" + e.app.Icon + ".png?size=64"
		}
		if strings.HasPrefix(n, q) {
			starts = append(starts, it)
		} else {
			contains = append(contains, it)
		}
	}
	items := append(starts, contains...)
	return items[:min(len(items), 25)]
}

// commandHint is a line's description with its options after it, the
// optional ones counted, as Discord's list shows them.
func commandHint(e *cmdEntry) string {
	var req []string
	optional := 0
	for _, o := range e.opts {
		if o.Required {
			req = append(req, o.Name)
		} else {
			optional++
		}
	}
	hint := strings.Join(req, " ")
	if optional > 0 {
		if hint != "" {
			hint += " "
		}
		hint += fmt.Sprintf("+%d optional", optional)
	}
	if hint != "" && e.desc != "" {
		return hint + " · " + e.desc
	}
	return hint + e.desc
}

// pickCommand puts the command in the box, with the name of its first
// required option to type after, and keeps it for sending.
func (c *chatView) pickCommand(e *cmdEntry) {
	cs := &c.comp
	text := "/" + e.name() + " "
	for _, o := range e.opts {
		if o.Required {
			text += o.Name + ": "
			break
		}
	}
	cs.cmd = e
	c.composer.SetText(text)
	n := utf8.RuneCountInString(text)
	c.composer.SetCaret(n, n)
	cs.mentionOn = false
	gtxFocus(c)
}

// typedCommand is the command the box starts with: the one picked, or one
// of the index whose name is typed whole.
func (c *chatView) typedCommand(text string) (*cmdEntry, string, bool) {
	if !strings.HasPrefix(text, "/") || c.selChannel == nil {
		return nil, "", false
	}
	var entries []*cmdEntry
	if e := c.comp.cmd; e != nil {
		entries = append(entries, e)
	}
	entries = append(entries, c.commandsFor(c.selChannel).entries...)
	// The longest name first: "/ia reset" before "/ia".
	slices.SortStableFunc(entries, func(a, b *cmdEntry) int { return len(b.name()) - len(a.name()) })
	for _, e := range entries {
		name := "/" + e.name()
		if text == name || strings.HasPrefix(text, name+" ") {
			return e, strings.TrimSpace(text[len(name):]), true
		}
	}
	return nil, "", false
}

var mentionID = regexp.MustCompile(`^<[@#][!&]?(\d+)>$`)

// commandOptions reads the options from what follows the command's name:
// name: value for each, or, if none is named, all of it as the first
// required option (or the only one).
func (c *chatView) commandOptions(e *cmdEntry, rest string) ([]map[string]any, error) {
	values := map[string]string{}
	type at struct {
		name  string
		start int
		end   int
	}
	var found []at
	for _, o := range e.opts {
		for _, m := range regexp.MustCompile(`(^|\s)`+regexp.QuoteMeta(o.Name)+`:`).FindAllStringIndex(rest, -1) {
			found = append(found, at{o.Name, m[0], m[1]})
		}
	}
	slices.SortFunc(found, func(a, b at) int { return a.start - b.start })
	if len(found) == 0 && rest != "" {
		var first *cmdOption
		for i := range e.opts {
			if e.opts[i].Required || len(e.opts) == 1 {
				first = &e.opts[i]
				break
			}
		}
		if first == nil && len(e.opts) > 0 {
			first = &e.opts[0]
		}
		if first == nil {
			return nil, fmt.Errorf("/%s takes no options", e.name())
		}
		values[first.Name] = rest
	}
	for i, f := range found {
		end := len(rest)
		if i+1 < len(found) {
			end = found[i+1].start
		}
		values[f.name] = strings.TrimSpace(rest[f.end:end])
	}
	var out []map[string]any
	for _, o := range e.opts {
		v, ok := values[o.Name]
		if !ok || v == "" {
			if o.Required {
				return nil, fmt.Errorf("/%s needs %s", e.name(), o.Name)
			}
			continue
		}
		val, err := c.optionValue(o, v)
		if err != nil {
			return nil, err
		}
		out = append(out, map[string]any{"type": o.Type, "name": o.Name, "value": val})
	}
	return out, nil
}

// optionValue turns what was typed for o into what Discord takes.
func (c *chatView) optionValue(o cmdOption, v string) (any, error) {
	for _, ch := range o.Choices {
		if strings.EqualFold(ch.Name, v) || strings.EqualFold(fmt.Sprint(ch.Value), v) {
			return ch.Value, nil
		}
	}
	if len(o.Choices) > 0 {
		var names []string
		for _, ch := range o.Choices {
			names = append(names, ch.Name)
		}
		return nil, fmt.Errorf("%s must be one of: %s", o.Name, strings.Join(names, ", "))
	}
	switch o.Type {
	case optInteger:
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("%s must be a whole number", o.Name)
		}
		return n, nil
	case optNumber:
		n, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return nil, fmt.Errorf("%s must be a number", o.Name)
		}
		return n, nil
	case optBoolean:
		switch strings.ToLower(v) {
		case "true", "yes", "si", "sí", "1", "on":
			return true, nil
		case "false", "no", "0", "off":
			return false, nil
		}
		return nil, fmt.Errorf("%s must be true or false", o.Name)
	case optUser, optChannel, optRole, optMentionable:
		// A mention picked with @ or #, or an ID.
		m := strings.TrimSpace(c.withMarkup(v))
		if sub := mentionID.FindStringSubmatch(m); sub != nil {
			return sub[1], nil
		}
		if _, err := strconv.ParseUint(m, 10, 64); err == nil {
			return m, nil
		}
		return nil, fmt.Errorf("%s must be a mention: pick it with @ or #", o.Name)
	case optAttachment:
		return nil, fmt.Errorf("%s is a file, which Linkcord cannot send to commands yet", o.Name)
	}
	return v, nil
}

// sendCommand runs the command e with what follows it, as an interaction,
// as Discord's client does on Enter.
// sendMenuCommand runs a command of the Apps of a user's or a message's
// menu on target, as Discord's client does.
func (c *chatView) sendMenuCommand(e *cmdEntry, ch *discord.Channel, target discord.Snowflake) {
	if ch == nil {
		return
	}
	c.noteAppUsed(e.app.ID)
	if c.demo {
		c.showNotice(e.app.Name + ": " + e.cmd.Name)
		return
	}
	data := map[string]any{
		"version":             e.cmd.Version,
		"id":                  e.cmd.ID.String(),
		"name":                e.cmd.Name,
		"type":                e.cmd.Type,
		"target_id":           target.String(),
		"options":             []any{},
		"application_command": e.cmd.raw,
		"attachments":         []any{},
	}
	if e.cmd.GuildID.IsValid() {
		data["guild_id"] = e.cmd.GuildID.String()
	}
	body := map[string]any{
		"type":               2,
		"application_id":     e.cmd.ApplicationID.String(),
		"channel_id":         ch.ID.String(),
		"session_id":         c.inter.sessionID,
		"nonce":              newNonce(),
		"data":               data,
		"analytics_location": "context_menu",
	}
	if ch.GuildID.IsValid() {
		body["guild_id"] = ch.GuildID.String()
	}
	go func() {
		if err := c.st.Client.FastRequest("POST", api.Endpoint+"interactions", httputil.WithJSONBody(body)); err != nil {
			c.u.post(func() { c.showNotice("Could not run " + e.cmd.Name + ": " + err.Error()) })
		}
	}()
}

// menuAppItems are the Apps page of a user's or a message's menu: each
// command with its app's icon, as Discord's, under back.
func (c *chatView) menuAppItems(back menuItem, cmds []*cmdEntry, ch *discord.Channel, target discord.Snowflake) []menuItem {
	items := []menuItem{back}
	for _, e := range cmds {
		items = append(items, menuItem{key: "app" + e.cmd.ID.String(), text: e.cmd.Name, lead: func(gtx layout.Context) layout.Dimensions {
			return c.u.picture(gtx, e.app.iconURL(18), 18, colorFor(uint64(e.app.ID)), e.app.Name, -1)
		}, act: func() { c.sendMenuCommand(e, ch, target) }})
	}
	return items
}

func (c *chatView) sendCommand(e *cmdEntry, rest string) {
	c.noteAppUsed(e.app.ID)
	ch := c.selChannel
	opts, err := c.commandOptions(e, rest)
	if err != nil {
		c.sendErr = err.Error()
		return
	}
	// Subcommands wrap the options, from the innermost out.
	for i := len(e.path) - 1; i >= 1; i-- {
		kind := optSubCommand
		if i < len(e.path)-1 {
			kind = optSubCommandGroup
		}
		opts = []map[string]any{{"type": kind, "name": e.path[i], "options": opts}}
	}
	if opts == nil {
		opts = []map[string]any{}
	}
	body := map[string]any{
		"type":           2,
		"application_id": e.cmd.ApplicationID.String(),
		"channel_id":     ch.ID.String(),
		"session_id":     c.inter.sessionID,
		"nonce":          newNonce(),
		"data": map[string]any{
			"version":             e.cmd.Version,
			"id":                  e.cmd.ID.String(),
			"name":                e.cmd.Name,
			"type":                1,
			"options":             opts,
			"application_command": e.cmd.raw,
			"attachments":         []any{},
		},
		"analytics_location": "slash_ui",
	}
	if e.cmd.GuildID.IsValid() {
		body["data"].(map[string]any)["guild_id"] = e.cmd.GuildID.String()
	}
	if ch.GuildID.IsValid() {
		body["guild_id"] = ch.GuildID.String()
	}
	c.composer.SetText("")
	c.comp.cmd = nil
	go func() {
		if err := c.st.Client.FastRequest("POST", api.Endpoint+"interactions", httputil.WithJSONBody(body)); err != nil {
			c.u.post(func() { c.sendErr = "Could not run /" + e.name() + ": " + err.Error() })
		}
	}()
}
