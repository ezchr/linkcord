package gui

import (
	"cmp"
	"fmt"
	"image"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"gioui.org/io/clipboard"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/transfer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/ayn2op/arikawa/v3/api"
	"github.com/ayn2op/arikawa/v3/discord"
	"github.com/ayn2op/arikawa/v3/utils/json/option"
	"github.com/ncruces/zenity"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

var (
	// iconSilentOff is the bell of messages that notify, iconSilentOn of
	// those that do not.
	iconSilentOff = mustIcon(icons.SocialNotificationsNone)
	iconSilentOn  = mustIcon(icons.SocialNotificationsOff)
	iconAdd       = mustIcon(icons.ContentAddCircle)
	iconEmoji     = mustIcon(icons.SocialMood)
	iconFile      = mustIcon(icons.EditorInsertDriveFile)
)

// pendingFile is a file chosen to be sent with the next message.
type pendingFile struct {
	path, name string
	size       int64
	remove     widget.Clickable
	// A picture shows a preview, thumb, which opens the editor, edit.
	thumb        *paint.ImageOp
	thumbLoading bool
	edit         widget.Clickable
	// An audio file shows its sound, audio, to trim and hear with
	// audioPlay.
	audio        *audioTrim
	audioLoading bool
	audioErr     string
	audioPlay    widget.Clickable
}

// mentionItem is a person or role offered when typing @.
type mentionItem struct {
	name, sub string
	color     colorT
	user      *discord.User
	role      bool
	// markup is what is sent in place of @name: <@id>, <@&id> or @everyone.
	markup string
	// cmd is the slash command of a line of the commands list, and icon
	// its app's picture.
	cmd  *cmdEntry
	icon string
}

// composerState is the box to write messages, with its attachments, its
// emoji picker and its list of mentions.
type composerState struct {
	files []*pendingFile
	// voice is the voice message being recorded.
	voice     voiceRecording
	attachBtn widget.Clickable
	emojiBtn  widget.Clickable
	// stickerBtn and gifBtn open the picker on its tab.
	stickerBtn, gifBtn widget.Clickable
	// appsBtn lists the apps' commands.
	appsBtn widget.Clickable
	sending            bool
	// While files upload: the bytes of them read into the request so far,
	// out of upTotal (the request is streamed, so what is read is what has
	// gone out, but for what the connection still buffers).
	upSent  *atomic.Int64
	upTotal int64
	// emojiBackdrop closes the emoji picker when clicked.
	emojiBackdrop widget.Clickable

	// The list of mentions while typing @: the start of the @ in runes, what
	// follows it, the items that match, and the one picked with the arrows.
	mentionOn     bool
	mentionStart  int
	mentionQuery  string
	mentionItems  []mentionItem
	mentionSel    int
	mentionClicks []widget.Clickable
	mentionList   widget.List
	searched      string
	// dismissed is the @ that Escape closed, which stays closed until the
	// text before the caret changes.
	dismissed string
	// mentions maps the @name put in the box to what is sent for it.
	mentions map[string]string
	// cmd is the slash command picked from the list, sent as such.
	cmd *cmdEntry
	// commands is whether the list shows slash commands, not mentions;
	// appClicks are the apps' icons at its left, which go to their commands.
	commands  bool
	appClicks map[discord.Snowflake]*widget.Clickable

	emoji *emojiPicker
	// pasted receives the text of the clipboard pasted in the box.
	pasted int
	// silent sends the next message without notifying, which silentBtn
	// turns.
	silent    bool
	silentBtn widget.Clickable

	// The place of the box, for the popups drawn above it: paneBottom is
	// the bottom of the chat, above the server strip when it is there.
	paneX, paneW, paneBottom, boxH int
}

func (c *chatView) attachFiles() {
	owner := zenity.Attach(c.u.hwnd)
	go func() {
		paths, err := zenity.SelectFileMultiple(zenity.Title("Attach files"), owner)
		if err != nil {
			if err != zenity.ErrCanceled {
				slog.Error("failed to pick files", "err", err)
			}
			return
		}
		c.u.post(func() { c.attachPaths(paths) })
	}()
}

// maxAttachments is how many files a message can carry.
const maxAttachments = 10

// attachPaths adds files to the message being written, leaving out folders
// and those too big for Discord.
func (c *chatView) attachPaths(paths []string) {
	for _, p := range paths {
		info, err := os.Stat(p)
		if err != nil || info.IsDir() {
			continue
		}
		if len(c.comp.files) >= maxAttachments {
			c.sendErr = fmt.Sprintf(tr("You can send up to %d files at once."), maxAttachments)
			break
		}
		if limit := c.uploadLimit(); info.Size() > limit {
			// Too big for one file here: zipped and cut into parts that
			// each fit, sent together.
			c.splitAttach(p, info.Size(), limit)
			continue
		}
		c.comp.files = append(c.comp.files, &pendingFile{path: p, name: filepath.Base(p), size: info.Size()})
	}
	gtxFocus(c)
}

// pasteDir holds the pictures pasted into the box until they are sent.
var pasteDir = filepath.Join(os.TempDir(), "linkcord-paste")

// paste handles Ctrl+V in the box: files copied in Explorer and pictures,
// such as screenshots, become attachments; anything else is text, which the
// box pastes, but long text, attached as message.txt.
func (c *chatView) paste(gtx layout.Context) {
	clip, err := readClipboard()
	if err != nil {
		slog.Warn("failed to read the clipboard", "err", err)
	}
	switch {
	case len(clip.files) > 0:
		c.attachPaths(clip.files)
	case len(clip.png) > 0:
		c.attachPicture(clip.png)
	default:
		gtx.Execute(clipboard.ReadCmd{Tag: &c.comp.pasted})
	}
}

// attachPicture attaches pasted picture data as image.png, as Discord names
// pasted pictures. Each paste gets its own folder so the names do not clash.
func (c *chatView) attachPicture(data []byte) {
	cleanPastes()
	if err := os.MkdirAll(pasteDir, 0o755); err != nil {
		c.sendErr = "Could not keep the pasted picture: " + err.Error()
		return
	}
	dir, err := os.MkdirTemp(pasteDir, "p")
	if err == nil {
		path := filepath.Join(dir, "image.png")
		if err = os.WriteFile(path, data, 0o644); err == nil {
			c.attachPaths([]string{path})
			return
		}
	}
	c.sendErr = "Could not keep the pasted picture: " + err.Error()
}

// cleanPastes removes pasted pictures older than a day, long since sent.
func cleanPastes() {
	entries, err := os.ReadDir(pasteDir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > 24*time.Hour {
			os.RemoveAll(filepath.Join(pasteDir, e.Name()))
		}
	}
}

// pasteAsFile is how long pasted text must be, in characters, to be
// attached as message.txt rather than put in the box.
const pasteAsFile = 3000

// pasteText puts text pasted in the box, or attaches it as message.txt when
// long, so that the message can still be written, as Discord does.
func (c *chatView) pasteText(e transfer.DataEvent) {
	r := e.Open()
	data, err := io.ReadAll(r)
	r.Close()
	if err != nil {
		return
	}
	text := string(data)
	if utf8.RuneCountInString(text) <= pasteAsFile {
		if c.composer.Insert(text) != 0 {
			c.sendTyping()
		}
		return
	}
	if len(c.comp.files) >= maxAttachments {
		c.sendErr = fmt.Sprintf(tr("You can send up to %d files at once."), maxAttachments)
		return
	}
	f, err := textAsFile(text)
	if err != nil {
		c.sendErr = tr("Could not keep the long text as a file: ") + err.Error()
		return
	}
	c.comp.files = append(c.comp.files, f)
	gtxFocus(c)
}

// gtxFocus asks for the box to get the keyboard focus on the next frame.
func gtxFocus(c *chatView) {
	c.focusComposer = true
	c.u.win.Invalidate()
}

func (c *chatView) updateComposer(gtx layout.Context) {
	cs := &c.comp
	c.updateReply(gtx)
	if c.focusComposer {
		gtx.Execute(key.FocusCmd{Tag: &c.composer})
		c.focusComposer = false
	}
	c.updateVoiceRecording(gtx)
	if cs.attachBtn.Clicked(gtx) {
		c.attachFiles()
	}
	c.updateSchedule(gtx)
	if cs.silentBtn.Clicked(gtx) {
		cs.silent = !cs.silent
		if cs.silent {
			c.showNotice(tr("The next message will not notify anyone"))
		}
		gtxFocus(c)
	}
	for tab, btn := range map[int]*widget.Clickable{tabEmoji: &cs.emojiBtn, tabStickers: &cs.stickerBtn, tabGIFs: &cs.gifBtn} {
		if !btn.Clicked(gtx) {
			continue
		}
		switch {
		case cs.emoji == nil:
			cs.emoji = newEmojiPicker()
			cs.emoji.tab = tab
			cs.mentionOn = false
		case cs.emoji.tab != tab:
			cs.emoji.tab = tab
		default:
			cs.emoji = nil
		}
	}
	for i := 0; i < len(cs.files); i++ {
		if cs.files[i].remove.Clicked(gtx) {
			c.stopAudioPreviews()
			cs.files = slices.Delete(cs.files, i, i+1)
			i--
		}
	}

	// While the list of mentions shows, the arrows, Enter, Tab and Escape
	// work it instead of the box.
	if cs.mentionOn && len(cs.mentionItems) > 0 {
		for {
			ev, ok := gtx.Event(
				key.Filter{Focus: &c.composer, Name: key.NameUpArrow},
				key.Filter{Focus: &c.composer, Name: key.NameDownArrow},
				key.Filter{Focus: &c.composer, Name: key.NameReturn},
				key.Filter{Focus: &c.composer, Name: key.NameEnter},
				key.Filter{Focus: &c.composer, Name: key.NameTab},
				key.Filter{Focus: &c.composer, Name: key.NameEscape},
			)
			if !ok {
				break
			}
			e, ok := ev.(key.Event)
			if !ok || e.State != key.Press {
				continue
			}
			switch e.Name {
			case key.NameUpArrow:
				cs.mentionSel = (cs.mentionSel - 1 + len(cs.mentionItems)) % len(cs.mentionItems)
				cs.mentionList.ScrollTo(cs.mentionSel)
			case key.NameDownArrow:
				cs.mentionSel = (cs.mentionSel + 1) % len(cs.mentionItems)
				cs.mentionList.ScrollTo(cs.mentionSel)
			case key.NameReturn, key.NameEnter, key.NameTab:
				c.pickMention(cs.mentionItems[cs.mentionSel])
			case key.NameEscape:
				cs.mentionOn = false
				cs.dismissed = fmt.Sprint(cs.mentionStart, cs.mentionQuery)
				if cs.commands {
					cs.dismissed = "/" + cs.mentionQuery
				}
			}
		}
		for i := range cs.mentionClicks {
			if i < len(cs.mentionItems) && cs.mentionClicks[i].Clicked(gtx) {
				c.pickMention(cs.mentionItems[i])
				break
			}
		}
	}

	// Escape stops replying, and the up arrow in an empty box edits the
	// newest message of the user, as in Discord. Both are asked for before
	// the box reads the keys.
	if !cs.mentionOn || len(cs.mentionItems) == 0 {
		if c.act.replyTo != nil {
			for {
				ev, ok := gtx.Event(key.Filter{Focus: &c.composer, Name: key.NameEscape})
				if !ok {
					break
				}
				if e, ok := ev.(key.Event); ok && e.State == key.Press {
					c.act.replyTo = nil
				}
			}
		}
		if c.composer.Len() == 0 {
			for {
				ev, ok := gtx.Event(key.Filter{Focus: &c.composer, Name: key.NameUpArrow})
				if !ok {
					break
				}
				if e, ok := ev.(key.Event); ok && e.State == key.Press {
					c.editLast()
				}
			}
		}
	}

	// Ctrl+V is asked for before the box reads the keys, so that files and
	// pictures can be attached; text is handed back to the box.
	for {
		ev, ok := gtx.Event(key.Filter{Focus: &c.composer, Name: "V", Required: key.ModShortcut})
		if !ok {
			break
		}
		if e, ok := ev.(key.Event); ok && e.State == key.Press {
			c.paste(gtx)
		}
	}

	for {
		ev, ok := gtx.Event(transfer.TargetFilter{Target: &cs.pasted, Type: "application/text"})
		if !ok {
			break
		}
		if e, ok := ev.(transfer.DataEvent); ok {
			c.pasteText(e)
		}
	}

	for {
		ev, ok := c.composer.Update(gtx)
		if !ok {
			break
		}
		switch ev.(type) {
		case widget.SubmitEvent:
			c.send()
		case widget.ChangeEvent:
			c.sendTyping()
		}
	}
	c.updateMentions()
}

// updateMentions shows the list of mentions while the word before the caret
// starts with @, with the people and roles that match what follows it.
func (c *chatView) updateMentions() {
	cs := &c.comp
	text := []rune(c.composer.Text())
	_, caret := c.composer.Selection()
	caret = min(caret, len(text))
	// A / at the start, before any space: the slash commands, as Discord's
	// list of them.
	if len(text) > 0 && text[0] == '/' && c.selChannel != nil && !slices.ContainsFunc(text[:caret], unicode.IsSpace) {
		query := string(text[1:caret])
		if cs.mentionOn && cs.commands && cs.mentionQuery == query {
			return
		}
		if cs.dismissed == "/"+query {
			return
		}
		cs.dismissed = ""
		cs.mentionOn, cs.commands, cs.mentionStart, cs.mentionQuery, cs.mentionSel = true, true, 0, query, 0
		c.rebuildMentions()
		return
	}
	if cs.commands {
		cs.commands, cs.mentionOn = false, false
	}
	if cs.cmd != nil && !strings.HasPrefix(string(text), "/"+cs.cmd.name()) {
		cs.cmd = nil
	}
	i := caret - 1
	for i >= 0 && !unicode.IsSpace(text[i]) && text[i] != '@' {
		i--
	}
	if i < 0 || text[i] != '@' || (i > 0 && !unicode.IsSpace(text[i-1])) || c.selChannel == nil {
		cs.mentionOn = false
		return
	}
	query := string(text[i+1 : caret])
	if cs.mentionOn && cs.mentionStart == i && cs.mentionQuery == query {
		return
	}
	if cs.dismissed == fmt.Sprint(i, query) {
		return
	}
	cs.dismissed = ""
	cs.mentionOn, cs.mentionStart, cs.mentionQuery, cs.mentionSel = true, i, query, 0
	c.rebuildMentions()
	// Big servers have members that are not loaded yet: ask Discord, whose
	// answer rebuilds the list when it arrives.
	if guildID := c.selChannel.GuildID; guildID.IsValid() && query != "" && query != cs.searched && !c.demo {
		cs.searched = query
		go c.st.MemberState.SearchMember(guildID, query)
	}
}

func (c *chatView) rebuildMentions() {
	cs := &c.comp
	if !cs.mentionOn {
		return
	}
	if cs.commands {
		cs.mentionItems = c.commandItems(cs.mentionQuery)
		cs.mentionSel = min(cs.mentionSel, max(len(cs.mentionItems)-1, 0))
		if len(cs.mentionClicks) < len(cs.mentionItems) {
			cs.mentionClicks = make([]widget.Clickable, len(cs.mentionItems))
		}
		return
	}
	q := strings.ToLower(cs.mentionQuery)
	matches := func(s ...string) int {
		best := -1
		for _, x := range s {
			x = strings.ToLower(x)
			switch {
			case x == "":
			case strings.HasPrefix(x, q):
				return 0
			case strings.Contains(x, q):
				best = 1
			}
		}
		return best
	}

	type ranked struct {
		item mentionItem
		rank int
	}
	var people, roles []ranked
	ch := c.selChannel
	guildID := ch.GuildID
	addUser := func(u discord.User, member *discord.Member) {
		name := u.DisplayOrUsername()
		if member != nil && member.Nick != "" {
			name = member.Nick
		}
		r := matches(name, u.Username, u.DisplayName)
		if r < 0 || u.ID == c.me.ID && q == "" {
			return
		}
		col := colorHeader
		if guildID.IsValid() {
			if mc, ok := c.memberColor(guildID, u.ID); ok && mc != 0 && mc != discord.NullColor {
				col = rgb(uint32(mc))
			}
		}
		user := u
		people = append(people, ranked{mentionItem{name: name, sub: u.Username, color: col, user: &user, markup: "<@" + u.ID.String() + ">"}, r})
	}
	if guildID.IsValid() {
		members, _ := c.st.Cabinet.Members(guildID)
		for i := range members {
			addUser(members[i].User, &members[i])
		}
		canEveryone := c.can(ch.ID, discord.PermissionMentionEveryone)
		guildRoles, _ := c.st.Cabinet.Roles(guildID)
		for _, r := range guildRoles {
			if discord.Snowflake(r.ID) == discord.Snowflake(guildID) || !r.Mentionable && !canEveryone {
				continue
			}
			if rank := matches(r.Name); rank >= 0 {
				col := colorMention
				if r.Color != 0 {
					col = rgb(uint32(r.Color))
				}
				roles = append(roles, ranked{mentionItem{name: r.Name, color: col, role: true, markup: "<@&" + r.ID.String() + ">"}, rank})
			}
		}
		if canEveryone {
			for _, s := range []struct{ name, sub string }{{"everyone", "Notifies everyone who can access this channel."}, {"here", "Notifies everyone online who can access this channel."}} {
				if rank := matches(s.name); rank >= 0 {
					roles = append(roles, ranked{mentionItem{name: s.name, sub: s.sub, color: colorMention, role: true, markup: "@" + s.name}, rank})
				}
			}
		}
	} else {
		for _, u := range ch.DMRecipients {
			addUser(u, nil)
		}
	}
	sortRanked := func(rs []ranked) {
		slices.SortFunc(rs, func(a, b ranked) int {
			return cmp.Or(cmp.Compare(a.rank, b.rank), strings.Compare(strings.ToLower(a.item.name), strings.ToLower(b.item.name)))
		})
	}
	sortRanked(people)
	sortRanked(roles)
	cs.mentionItems = cs.mentionItems[:0]
	for i, r := range people {
		if i == 8 {
			break
		}
		cs.mentionItems = append(cs.mentionItems, r.item)
	}
	for i, r := range roles {
		if i == 6 {
			break
		}
		cs.mentionItems = append(cs.mentionItems, r.item)
	}
	cs.mentionSel = min(cs.mentionSel, max(len(cs.mentionItems)-1, 0))
	if len(cs.mentionClicks) < len(cs.mentionItems) {
		cs.mentionClicks = make([]widget.Clickable, len(cs.mentionItems))
	}
}

// pickMention puts the mention in place of the @ being typed.
func (c *chatView) pickMention(it mentionItem) {
	if it.cmd != nil {
		c.pickCommand(it.cmd)
		return
	}
	cs := &c.comp
	text := []rune(c.composer.Text())
	_, caret := c.composer.Selection()
	caret = min(caret, len(text))
	shown := "@" + it.name
	if cs.mentions == nil {
		cs.mentions = make(map[string]string)
	}
	cs.mentions[shown] = it.markup
	out := string(text[:cs.mentionStart]) + shown + " " + string(text[caret:])
	pos := cs.mentionStart + utf8.RuneCountInString(shown) + 1
	c.composer.SetText(out)
	c.composer.SetCaret(pos, pos)
	cs.mentionOn = false
	gtxFocus(c)
}

// insertText puts s at the caret of the box, as the emoji picker does.
func (c *chatView) insertText(s string) {
	c.composer.Insert(s)
	gtxFocus(c)
}

// withMarkup turns the @names that came from the list of mentions into the
// markup that Discord expects.
func (c *chatView) withMarkup(text string) string {
	names := make([]string, 0, len(c.comp.mentions))
	for name := range c.comp.mentions {
		names = append(names, name)
	}
	// Longer names first, so that @Ana Maria is not taken as @Ana.
	slices.SortFunc(names, func(a, b string) int { return cmp.Compare(len(b), len(a)) })
	for _, name := range names {
		text = strings.ReplaceAll(text, name, c.comp.mentions[name])
	}
	return c.withoutExternalEmoji(text)
}

// customEmojiRe matches the markup of a custom emoji.
var customEmojiRe = regexp.MustCompile(`<(a?):(\w+):(\d+)>`)

// withoutExternalEmoji turns the custom emoji of other servers into their
// :name: when the user lacks Use External Emojis in the server channel, as
// Discord's client leaves them unconverted then.
func (c *chatView) withoutExternalEmoji(text string) string {
	ch := c.selChannel
	if ch == nil || !ch.GuildID.IsValid() || c.can(ch.ID, discord.PermissionUseExternalEmojis) {
		return text
	}
	here := map[discord.EmojiID]bool{}
	if emojis, err := c.st.Cabinet.Emojis(ch.GuildID); err == nil {
		for _, e := range emojis {
			here[e.ID] = true
		}
	}
	return customEmojiRe.ReplaceAllStringFunc(text, func(m string) string {
		sub := customEmojiRe.FindStringSubmatch(m)
		if id, err := discord.ParseSnowflake(sub[3]); err == nil && here[discord.EmojiID(id)] {
			return m
		}
		return ":" + sub[2] + ":"
	})
}

func (c *chatView) layoutComposer(gtx layout.Context) layout.Dimensions {
	if c.selectedHidden() {
		return layout.Dimensions{}
	}
	th := c.u.th
	cs := &c.comp
	if c.msel.on {
		// While selecting, the bar of those selected takes the box's place.
		dims := c.layoutSelectionBar(gtx)
		cs.boxH = dims.Size.Y
		return dims
	}
	canSend := !c.selChannel.GuildID.IsValid() || c.can(c.selChannel.ID, discord.PermissionSendMessages)
	// As on Discord, the box is 8 dp from the chat's sides and bottom.
	dims := layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if !canSend {
					return layout.Dimensions{}
				}
				return c.layoutReplyBar(gtx)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if !canSend {
					return roundedOutlined(gtx, colorInput, 8, func(gtx layout.Context) layout.Dimensions {
						gtx.Constraints.Min.X = gtx.Constraints.Max.X
						return layout.UniformInset(unit.Dp(16)).Layout(gtx,
							label(th, 15, colorMuted, c.cannotSendText()).Layout)
					})
				}
				return roundedOutlined(gtx, colorInput, 8, func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(c.layoutPendingFiles),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Left: unit.Dp(12), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return svgButton(gtx, &cs.attachBtn, dcIconPlus, colorMuted, colorHeader)
									}),
									layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
									layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
										// A voice message records in place of the text.
										if cs.voice.active() {
											return c.layoutVoiceRecording(gtx)
										}
										// 16 above and below make the box 56 high, as Discord's.
										return layout.Inset{Top: unit.Dp(16), Bottom: unit.Dp(16)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
											// Long messages grow the box up to a limit, then scroll.
											gtx.Constraints.Max.Y = min(gtx.Constraints.Max.Y, gtx.Dp(200))
											gtx.Constraints.Min.X = gtx.Constraints.Max.X
											hint := "Message #" + c.selChannel.Name
											if !c.selChannel.GuildID.IsValid() {
												hint = "Message @" + c.dmName(*c.selChannel)
											}
											e := material.Editor(th, &c.composer, "")
											e.Color = colorText
											e.TextSize = 16
											e.SelectionColor = withAlpha(colorAccent, 0x60)
											// The mentions picked show in their box, as once sent,
											// drawn under the text.
											macro := op.Record(gtx.Ops)
											d := e.Layout(gtx)
											call := macro.Stop()
											if c.composer.Len() == 0 {
												// On one line, cut short with "…" as Discord's.
												hgtx := gtx
												hgtx.Constraints.Min = image.Point{}
												oneLine(label(th, 16, colorMuted, tr(hint))).Layout(hgtx)
											}
											c.paintComposerMentions(gtx, d.Size)
											call.Add(gtx.Ops)
											return d
										})
									}),
									// With nothing written, a voice message can be
									// recorded, as on Discord's phones.
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										if cs.voice.active() || c.composer.Len() > 0 || len(cs.files) > 0 || !c.canVoiceMessage() {
											return layout.Dimensions{}
										}
										return iconButton(gtx, &cs.voice.mic, iconMic, colorMuted, colorHeader)
									}),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										// The clock schedules the message to be sent later.
										return c.layoutScheduleButton(gtx)
									}),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										// The bell sends the next message without notifying anyone,
										// crossed out while on.
										ic, col := iconSilentOff, colorMuted
										if cs.silent {
											ic, col = iconSilentOn, colorAccent
										}
										return iconButton(gtx, &cs.silentBtn, ic, col, colorHeader)
									}),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return pickerButton(gtx, &cs.gifBtn, cs.emoji != nil && cs.emoji.tab == tabGIFs, c.gifGlyph)
									}),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return pickerButton(gtx, &cs.stickerBtn, cs.emoji != nil && cs.emoji.tab == tabStickers, stickerGlyph)
									}),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return pickerButton(gtx, &cs.emojiBtn, cs.emoji != nil && cs.emoji.tab == tabEmoji, emojiGlyph)
									}),
									// The apps, as Discord's last button: its App Launcher.
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										if cs.appsBtn.Clicked(gtx) {
											c.toggleAppLauncher()
										}
										col := colorMuted
										if c.launcher.open {
											col = colorHeader
										}
										return svgButton(gtx, &cs.appsBtn, dcIconAppDirectory, col, colorHeader)
									}),
								)
							})
						}),
					)
				})
			}),
		)
	})
	c.layoutTypingLine(gtx)
	cs.boxH = dims.Size.Y
	return dims
}

// layoutTypingLine says who is typing, how an upload goes, or why sending
// failed, over the room the messages leave above the box, as Discord's: the
// box then stays 8 dp from the bottom, beside the user panel.
func (c *chatView) layoutTypingLine(gtx layout.Context) {
	th := c.u.th
	cs := &c.comp
	txt, col := c.typingText(), colorText
	typing := txt != ""
	if c.act.notice != "" && time.Now().Before(c.act.noticeUntil) {
		txt, col, typing = c.act.notice, colorGreen, false
	}
	if c.sendErr != "" {
		txt, col, typing = c.sendErr, colorRed, false
	}
	uploading := cs.sending && c.sendErr == ""
	if txt == "" && !uploading {
		return
	}
	h := gtx.Dp(24)
	w := gtx.Constraints.Max.X
	defer op.Offset(image.Pt(0, -h)).Push(gtx.Ops).Pop()
	// Over the messages scrolled under it, the line keeps the chat's
	// background.
	paint.FillShape(gtx.Ops, c.paneFill(colorChat, paneAlphaChat), clip.Rect{Max: image.Pt(w, h)}.Op())
	lgtx := gtx
	lgtx.Constraints = layout.Exact(image.Pt(max(w-gtx.Dp(32), 0), h))
	layout.Inset{Left: unit.Dp(16)}.Layout(lgtx, func(gtx layout.Context) layout.Dimensions {
		if uploading {
			return c.layoutUploadProgress(gtx)
		}
		if typing {
			return vcenter(gtx, c.layoutTyping)
		}
		return vcenter(gtx, oneLine(label(th, 12, col, txt)).Layout)
	})
}

// layoutTyping says who is typing as Discord does: three pulsing dots, then
// the names in bold and what they do.
func (c *chatView) layoutTyping(gtx layout.Context) layout.Dimensions {
	th := c.u.th
	names := c.typingNames()
	var text []layout.FlexChild
	plain := func(s string) {
		text = append(text, layout.Rigid(oneLine(label(th, 14, colorText, s)).Layout))
	}
	name := func(s string) {
		text = append(text, layout.Rigid(oneLine(bold(label(th, 14, colorHeader, s))).Layout))
	}
	switch len(names) {
	case 1:
		name(names[0])
		plain(tr(" is typing…"))
	case 2:
		name(names[0])
		plain(tr(" and "))
		name(names[1])
		plain(tr(" are typing…"))
	case 3:
		name(names[0])
		plain(", ")
		name(names[1])
		plain(tr(" and "))
		name(names[2])
		plain(tr(" are typing…"))
	default:
		plain(tr("Several people are typing…"))
	}
	children := append([]layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return pulsingDots(gtx, 5) }),
		layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
	}, text...)
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx, children...)
}

// layoutPendingFiles shows the files to be sent as cards above the text.
func (c *chatView) layoutPendingFiles(gtx layout.Context) layout.Dimensions {
	th := c.u.th
	cs := &c.comp
	if len(cs.files) == 0 {
		return layout.Dimensions{}
	}
	var cards []layout.FlexChild
	for _, f := range cs.files {
		if isImageFile(f.path) {
			cards = append(cards, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Right: unit.Dp(8), Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return c.layoutImageChip(gtx, f)
				})
			}))
			continue
		}
		if isAudioFile(f.path) {
			cards = append(cards, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Right: unit.Dp(8), Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return c.layoutAudioChip(gtx, f)
				})
			}))
			continue
		}
		cards = append(cards, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Right: unit.Dp(8), Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Max.X = gtx.Dp(220)
				return rounded(gtx, colorSidebar, 6, func(gtx layout.Context) layout.Dimensions {
					return layout.UniformInset(unit.Dp(8)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions { return icon(gtx, iconFile, 28, colorAccent) }),
							layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
									layout.Rigid(oneLine(label(th, 13, colorHeader, f.name)).Layout),
									layout.Rigid(label(th, 11, colorMuted, formatSize(uint64(f.size))).Layout),
								)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return iconButton(gtx, &f.remove, iconClose, colorMuted, colorRed)
							}),
						)
					})
				})
			})
		}))
	}
	return layout.Inset{Left: unit.Dp(12), Right: unit.Dp(12), Top: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		dims := wrapLayout(gtx, cards)
		dims.Size.X = gtx.Constraints.Max.X
		// A line separates the files from the text.
		paint.FillShape(gtx.Ops, colorSelected, clip.Rect{Min: image.Pt(0, dims.Size.Y-1), Max: dims.Size}.Op())
		return dims
	})
}

// layoutMentions is the list of people and roles that match the @ being
// typed, drawn above the box.
func (c *chatView) layoutMentions(gtx layout.Context) layout.Dimensions {
	th := c.u.th
	cs := &c.comp
	cs.mentionList.Axis = layout.Vertical
	if cs.commands {
		return c.layoutCommandList(gtx)
	}
	// As tall as its items, up to eight of them.
	rowH := gtx.Dp(36)
	gtx.Constraints.Max.Y = min(gtx.Constraints.Max.Y, rowH*min(len(cs.mentionItems), 8)+gtx.Dp(44))
	return rounded(gtx, colorPanel, 8, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return layout.UniformInset(unit.Dp(8)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			title := "MEMBERS"
			if len(cs.mentionItems) > 0 && cs.mentionItems[0].role {
				title = "ROLES"
			}
			if cs.mentionQuery != "" {
				title += " MATCHING @" + strings.ToUpper(cs.mentionQuery)
			}
			if cs.commands {
				title = "COMMANDS"
				if cs.mentionQuery != "" {
					title = "COMMANDS MATCHING /" + strings.ToUpper(cs.mentionQuery)
				}
			}
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(8), Bottom: unit.Dp(6), Top: unit.Dp(2)}.Layout(gtx, oneLine(bold(label(th, 11, colorMuted, title))).Layout)
				}),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return listLayout(gtx, th, &cs.mentionList, len(cs.mentionItems), func(gtx layout.Context, i int) layout.Dimensions {
						it := cs.mentionItems[i]
						return rowItem(gtx, &cs.mentionClicks[i], func(gtx layout.Context, hovered bool) layout.Dimensions {
							return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									if it.user != nil {
										return c.u.picture(gtx, c.authorAvatarURL(c.selChannel.GuildID, *it.user), 24, colorFor(uint64(it.user.ID)), it.name, -1)
									}
									if it.cmd != nil {
										return c.u.picture(gtx, it.icon, 24, colorFor(uint64(it.cmd.app.ID)), it.cmd.app.Name, -1)
									}
									gtx.Constraints.Min.X = gtx.Dp(24)
									return label(th, 18, it.color, "@").Layout(gtx)
								}),
								layout.Rigid(layout.Spacer{Width: unit.Dp(10)}.Layout),
								layout.Rigid(oneLine(label(th, 15, it.color, it.name)).Layout),
								layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
								layout.Flexed(1, oneLine(label(th, 13, colorMuted, it.sub)).Layout),
							)
						}, i == cs.mentionSel)
					})
				}),
			)
		})
	})
}

func (c *chatView) send() {
	if c.selChannel == nil {
		return
	}
	cs := &c.comp
	raw := c.composer.Text()
	text := strings.TrimSpace(raw)
	if text == "" && len(cs.files) == 0 {
		return
	}
	// As on Discord, @silent before the text sends it without notifying,
	// as the bell beside the box does.
	silent := cs.silent
	if rest, ok := strings.CutPrefix(text, "@silent"); ok && (rest == "" || rest[0] == ' ' || rest[0] == '\n') {
		silent, text = true, strings.TrimSpace(rest)
		if text == "" && len(cs.files) == 0 {
			return
		}
	}
	// A slash command runs as one, as Discord's box does.
	if e, rest, ok := c.typedCommand(text); ok && len(cs.files) == 0 {
		c.sendCommand(e, rest)
		return
	}
	content := c.withMarkup(text)
	// Audio files trimmed go as the part kept.
	c.stopAudioPreviews()
	files, err := c.trimmedFiles(cs.files)
	if err != nil {
		c.sendErr = tr("Could not trim the audio: ") + tr(err.Error())
		return
	}
	// Files need Attach Files, as Discord's client checks before sending.
	if len(cs.files) > 0 && c.selChannel.GuildID.IsValid() && !c.can(c.selChannel.ID, discord.PermissionAttachFiles) {
		c.sendErr = tr("You do not have permission to attach files in this channel.")
		return
	}
	parts := []string{content}
	if limit := c.messageLimit(); utf8.RuneCountInString(content) > limit {
		if c.u.app.SplitLong {
			// Sent as several messages, as Linkcord Features chooses.
			parts = splitMessage(content, limit)
		} else {
			// Too long for a message, the text goes as message.txt, as
			// Discord does with long text.
			f, err := textAsFile(text)
			if err != nil {
				c.sendErr = tr("Could not keep the long text as a file: ") + err.Error()
				return
			}
			parts, files = []string{""}, append(slices.Clone(files), f)
		}
	}
	kept := cs.files
	reply, ping := c.act.replyTo, c.act.replyPing
	c.act.replyTo = nil
	c.composer.SetText("")
	cs.files, cs.mentions, cs.mentionOn, cs.silent = nil, nil, false, false
	c.sendErr = ""
	c.typingUntil = time.Time{}
	// Show the newest messages, where this one lands.
	c.messageList.Position = layout.Position{}
	c.jumpToPresent()

	id := c.selChannel.ID
	if c.demo {
		for i, part := range parts {
			m := discord.Message{
				ID: discord.MessageID(discord.NewSnowflake(time.Now().Add(time.Duration(i) * time.Millisecond))), ChannelID: id, GuildID: c.selChannel.GuildID,
				Author: c.me, Content: part, Timestamp: discord.NewTimestamp(time.Now()),
			}
			if silent {
				m.Flags = discord.SuppressNotifications
			}
			if i == 0 {
				m.ReferencedMessage = reply
				for _, f := range files {
					m.Attachments = append(m.Attachments, discord.Attachment{Filename: f.name, Size: uint64(f.size), URL: discord.URL("file:///" + filepath.ToSlash(f.path))})
				}
			}
			c.messages = append(c.messages, m)
		}
		return
	}
	cs.sending = len(files) > 0
	// A message of text alone shows at once, faded, until Discord has it,
	// as in its client.
	echoNonce := newNonce()
	var echoID discord.MessageID
	if len(files) == 0 && len(parts) == 1 {
		echoID = discord.MessageID(discord.NewSnowflake(time.Now()))
		m := discord.Message{
			ID: echoID, ChannelID: id, GuildID: c.selChannel.GuildID, Author: c.me,
			Content: parts[0], Timestamp: discord.NewTimestamp(time.Now()), Nonce: echoNonce,
		}
		if silent {
			m.Flags = discord.SuppressNotifications
		}
		if reply != nil {
			m.Type = discord.InlinedReplyMessage
			m.Reference = &discord.MessageReference{MessageID: reply.ID, ChannelID: id, GuildID: reply.GuildID}
			m.ReferencedMessage = reply
		}
		if c.echoes == nil {
			c.echoes = make(map[string]discord.MessageID)
		}
		c.echoes[echoNonce] = echoID
		c.messages = append(c.messages, m)
	}
	sentBytes := new(atomic.Int64)
	cs.upSent, cs.upTotal = sentBytes, 0
	for _, f := range files {
		cs.upTotal += f.size
	}
	go func() {
		var opened []*os.File
		defer func() {
			for _, f := range opened {
				f.Close()
			}
		}()
		var err error
		sent := 0
		for i, part := range parts {
			data := api.SendMessageData{
				Content: part,
				Nonce:   newNonce(),
			}
			if i == 0 {
				data.Nonce = echoNonce
			}
			if silent {
				data.Flags = discord.SuppressNotifications
			}
			// The first message answers, and carries the files.
			if i == 0 {
				if reply != nil {
					data.Reference = &discord.MessageReference{MessageID: reply.ID, ChannelID: id, GuildID: reply.GuildID}
					if !ping {
						// Everything else in the message still mentions as usual.
						data.AllowedMentions = &api.AllowedMentions{
							Parse:       []api.AllowedMentionType{api.AllowUserMention, api.AllowRoleMention, api.AllowEveryoneMention},
							RepliedUser: option.Some(false),
						}
					}
				}
				// Each file goes to Discord's storage first, one after the
				// other, as its client does; all in the message's own
				// request, big ones ran past the request's time limit.
				for i, f := range files {
					up, uerr := c.cloudUpload(id, f.path, f.name, f.size, sentBytes)
					if uerr != nil {
						err = uerr
						break
					}
					up.ID = fmt.Sprint(i)
					data.Attachments = append(data.Attachments, up)
				}
				if err != nil {
					break
				}
			}
			var sentMsg *discord.Message
			if sentMsg, err = c.st.SendMessageComplex(id, data); err != nil {
				break
			}
			if i == 0 && echoID.IsValid() {
				real := *sentMsg
				c.u.post(func() { c.replaceEcho(echoNonce, &real) })
			}
			sent++
		}
		c.u.post(func() {
			cs.sending = false
			if err != nil {
				c.replaceEcho(echoNonce, nil)
			}
			if err == nil || c.selChannel == nil || c.selChannel.ID != id {
				return
			}
			if sent > 0 {
				// Some of the messages went: what is left cannot be put
				// back as written.
				c.sendErr = fmt.Sprintf(tr("Sent %d of %d messages: "), sent, len(parts)) + err.Error()
				return
			}
			c.sendErr = "Could not send the message: " + err.Error()
			if c.composer.Text() == "" {
				c.composer.SetText(raw)
			}
			if len(cs.files) == 0 {
				cs.files = kept
			}
			if c.act.replyTo == nil {
				c.act.replyTo = reply
			}
		})
	}()
}

// sendTyping tells the others that the user is typing, at most every 8
// seconds as Discord expects.
func (c *chatView) sendTyping() {
	if c.selChannel == nil || c.composer.Text() == "" || c.u.app.GhostTyping {
		return
	}
	now := time.Now()
	if now.Before(c.typingUntil) {
		return
	}
	c.typingUntil = now.Add(8 * time.Second)
	if c.demo {
		return
	}
	id := c.selChannel.ID
	go c.st.Typing(id)
}

func (c *chatView) typingText() string {
	names := c.typingNames()
	switch len(names) {
	case 0:
		return ""
	case 1:
		return names[0] + " is typing…"
	case 2:
		return names[0] + " and " + names[1] + " are typing…"
	case 3:
		return names[0] + ", " + names[1] + " and " + names[2] + " are typing…"
	default:
		return "Several people are typing…"
	}
}

// typingNames are who is typing in the channel now, by name.
func (c *chatView) typingNames() []string {
	now := time.Now()
	var names []string
	for id, until := range c.typers {
		if now.After(until) {
			delete(c.typers, id)
			continue
		}
		names = append(names, c.memberName(c.selChannel.GuildID, id, nil))
	}
	slices.Sort(names)
	return names
}

// layoutComposerPopups draws the list of mentions and the emoji picker above
// the box, over the messages.
func (c *chatView) layoutComposerPopups(gtx layout.Context) {
	cs := &c.comp
	if c.selChannel == nil {
		return
	}
	size := gtx.Constraints.Max
	paneBottom := size.Y
	if cs.paneBottom > 0 {
		paneBottom = cs.paneBottom
	}
	bottom := paneBottom - cs.boxH + gtx.Dp(4)
	if cs.mentionOn && len(cs.mentionItems) > 0 {
		pgtx := gtx
		w := cs.paneW - gtx.Dp(32)
		pgtx.Constraints = layout.Constraints{Max: image.Pt(w, bottom-gtx.Dp(60))}
		drawAbove(gtx, pgtx, image.Pt(cs.paneX+gtx.Dp(16), bottom-gtx.Dp(8)), &cs.mentionList, c.layoutMentions)
	}
	if cs.emoji != nil {
		// Clicking anywhere else closes the picker.
		if cs.emojiBackdrop.Clicked(gtx) {
			cs.emoji = nil
			return
		}
		cs.emojiBackdrop.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: size}
		})
		w, h := min(gtx.Dp(460), cs.paneW-gtx.Dp(32)), min(gtx.Dp(480), bottom-gtx.Dp(60))
		pgtx := gtx
		pgtx.Constraints = layout.Exact(image.Pt(w, h))
		drawAbove(gtx, pgtx, image.Pt(cs.paneX+cs.paneW-gtx.Dp(16)-w, bottom-gtx.Dp(8)), cs.emoji, c.layoutEmojiPicker)
	}
	if l := &c.launcher; l.open {
		// As the picker: a click anywhere else closes it.
		if l.backdrop.Clicked(gtx) {
			l.open = false
			return
		}
		l.backdrop.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: size}
		})
		w, h := min(gtx.Dp(440), cs.paneW-gtx.Dp(32)), min(gtx.Dp(520), bottom-gtx.Dp(60))
		pgtx := gtx
		pgtx.Constraints = layout.Exact(image.Pt(w, h))
		drawAbove(gtx, pgtx, image.Pt(cs.paneX+cs.paneW-gtx.Dp(16)-w, bottom-gtx.Dp(8)), l, c.layoutAppLauncher)
	}
}

// drawAbove lays out w with the constraints of wgtx so that its bottom left
// corner is at p, taking the clicks on it so that they do not reach what is
// below.
func drawAbove(gtx, wgtx layout.Context, p image.Point, tag event.Tag, w layout.Widget) {
	macro := op.Record(gtx.Ops)
	dims := w(wgtx)
	call := macro.Stop()
	t := op.Offset(image.Pt(p.X, p.Y-dims.Size.Y)).Push(gtx.Ops)
	solid(gtx, tag, dims)
	call.Add(gtx.Ops)
	t.Pop()
}

// countingReader adds what is read through it to n: the upload's progress.
type countingReader struct {
	r io.Reader
	n *atomic.Int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	k, err := c.r.Read(p)
	c.n.Add(int64(k))
	return k, err
}

// layoutUploadProgress is the line below the box while files upload: how much
// has gone out of how much, and a bar of it. It draws again ten times a second
// until the upload ends.
func (c *chatView) layoutUploadProgress(gtx layout.Context) layout.Dimensions {
	th := c.u.th
	cs := &c.comp
	var sent int64
	if cs.upSent != nil {
		sent = cs.upSent.Load()
	}
	total := cs.upTotal
	frac := float32(0)
	if total > 0 {
		frac = min(float32(sent)/float32(total), 1)
	}
	txt := tr("Uploading files…")
	if total > 0 {
		txt = fmt.Sprintf("%s %s / %s  %d%%", tr("Uploading"), formatSize(uint64(min(sent, total))), formatSize(uint64(total)), int(frac*100))
		if sent >= total {
			// Everything has gone; Discord is still answering.
			txt = tr("Uploaded, sending…")
		}
	}
	gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(100 * time.Millisecond)})
	h := gtx.Dp(24)
	gtx.Constraints = layout.Exact(image.Pt(gtx.Constraints.Max.X, h))
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return oneLine(label(th, 12, colorMuted, txt)).Layout(gtx)
		}),
		layout.Rigid(layout.Spacer{Width: unit.Dp(10)}.Layout),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			w, bh := gtx.Constraints.Max.X, gtx.Dp(6)
			r := gtx.Dp(3)
			track := clip.UniformRRect(image.Rect(0, 0, w, bh), r)
			paint.FillShape(gtx.Ops, colorSidebar, track.Op(gtx.Ops))
			if fw := int(float32(w) * frac); fw > 0 {
				fill := clip.UniformRRect(image.Rect(0, 0, max(fw, 2*r), bh), r)
				paint.FillShape(gtx.Ops, colorAccent, fill.Op(gtx.Ops))
			}
			return layout.Dimensions{Size: image.Pt(w, bh)}
		}),
	)
}

// replaceEcho swaps the faded message shown for one being sent with the one
// Discord made of it, or takes it away if real is nil.
func (c *chatView) replaceEcho(nonce string, real *discord.Message) {
	id, ok := c.echoes[nonce]
	if !ok {
		return
	}
	delete(c.echoes, nonce)
	i := slices.IndexFunc(c.messages, func(m discord.Message) bool { return m.ID == id })
	if i < 0 {
		return
	}
	if real == nil || slices.ContainsFunc(c.messages, func(m discord.Message) bool { return m.ID == real.ID }) {
		c.messages = slices.Delete(c.messages, i, i+1)
		return
	}
	c.messages[i] = *real
}

// isEcho reports whether message id is one being sent, shown before Discord
// has it.
func (c *chatView) isEcho(id discord.MessageID) bool {
	for _, e := range c.echoes {
		if e == id {
			return true
		}
	}
	return false
}
