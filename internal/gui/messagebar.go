package gui

import (
	"fmt"
	"image"
	"slices"

	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"github.com/ayn2op/arikawa/v3/discord"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

// The bar over a message under the pointer and its menu, as Discord's: the
// emoji reacted with last, a line, then adding a reaction, replying,
// forwarding and "…", which opens the menu with everything else.

const actMore actionKind = 100

var (
	iconMarkUnread = mustIcon(icons.ContentMarkUnread)
	iconLink       = mustIcon(icons.ContentLink)
	iconSelect     = mustIcon(icons.ToggleCheckBox)
)

// defaultReactions are the quick reactions before the user has reacted.
var defaultReactions = []discord.Emoji{{Name: "👍"}, {Name: "❤️"}, {Name: "😂"}}

// quickReactions are the three emoji offered over a message: those the user
// reacted with last, then Discord's first ones.
func (c *chatView) quickReactions() []discord.Emoji {
	out := slices.Clone(c.u.app.RecentReactions)
	for _, e := range defaultReactions {
		if len(out) >= 3 {
			break
		}
		if !slices.ContainsFunc(out, func(x discord.Emoji) bool { return emojiKey(x) == emojiKey(e) }) {
			out = append(out, e)
		}
	}
	return out[:min(len(out), 3)]
}

// noteRecentReaction puts e first among the emoji reacted with last.
func (c *chatView) noteRecentReaction(e discord.Emoji) {
	a := &c.u.app
	a.RecentReactions = slices.DeleteFunc(a.RecentReactions, func(x discord.Emoji) bool { return emojiKey(x) == emojiKey(e) })
	a.RecentReactions = append([]discord.Emoji{{ID: e.ID, Name: e.Name, Animated: e.Animated}}, a.RecentReactions...)
	a.RecentReactions = a.RecentReactions[:min(len(a.RecentReactions), 8)]
	c.u.saveAppSettings()
}

// quickButton is the click of a quick reaction e over message id.
func (c *chatView) quickButton(id discord.MessageID, e discord.Emoji) *widget.Clickable {
	if c.act.quick == nil {
		c.act.quick = make(map[reactionKey]*widget.Clickable)
	}
	k := reactionKey{id, emojiKey(e)}
	b, ok := c.act.quick[k]
	if !ok {
		b = new(widget.Clickable)
		c.act.quick[k] = b
	}
	return b
}

// layoutToolbar draws the bar of a message over its top right corner.
func (c *chatView) layoutToolbar(gtx layout.Context, m discord.Message, row layout.Dimensions, tags *hoverTags) {
	type barButton struct {
		click *widget.Clickable
		draw  layout.Widget
		act   func()
	}
	svg := func(ic *svgIcon) layout.Widget {
		return func(gtx layout.Context) layout.Dimensions { return ic.Layout(gtx, 20, colorMuted) }
	}
	// A message someone deleted, kept here, can only be changed or taken
	// away, from the menu.
	gone := c.deleted.has(m.ID)
	var quick, rest []barButton
	if c.canReact() && !gone {
		for _, e := range c.quickReactions() {
			id := m.ID
			quick = append(quick, barButton{c.quickButton(m.ID, e), func(gtx layout.Context) layout.Dimensions { return c.layoutEmoji(gtx, e, 20) },
				func() { c.toggleReaction(id, e) }})
		}
		rest = append(rest, barButton{c.actionButton(m.ID, actReact), svg(dcIconAddReaction), func() { c.openReactionPicker(m) }})
	}
	if m.Author.ID == c.me.ID && !gone && isRegular(m) {
		rest = append(rest, barButton{c.actionButton(m.ID, actEdit), svg(dcIconEditProfile), func() { c.startEdit(m) }})
	}
	if c.canSendHere() && !gone {
		rest = append(rest, barButton{c.actionButton(m.ID, actReply), svg(dcIconReply), func() { c.startReply(m) }})
	}
	if c.canForward(m) {
		rest = append(rest, barButton{c.actionButton(m.ID, actForward), svg(dcIconForward), func() { c.openForward([]discord.Message{m}, false) }})
	}
	rest = append(rest, barButton{c.actionButton(m.ID, actMore), svg(dcIconMore), func() { c.openMessageMenu(m) }})
	// What a button does waits for the next frame: the messages must not
	// change while they are laid out.
	for _, b := range append(slices.Clone(quick), rest...) {
		if b.click.Clicked(gtx) {
			c.u.post(b.act)
		}
	}

	button := func(b barButton) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return b.click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				pointer.CursorPointer.Add(gtx.Ops)
				size := image.Pt(gtx.Dp(32), gtx.Dp(32))
				if b.click.Hovered() {
					paint.FillShape(gtx.Ops, withAlpha(colorText, 0x14), clip.UniformRRect(image.Rectangle{Max: size}, gtx.Dp(6)).Op(gtx.Ops))
				}
				gtx.Constraints = layout.Exact(size)
				return layout.Center.Layout(gtx, b.draw)
			})
		})
	}
	var children []layout.FlexChild
	for _, b := range quick {
		children = append(children, button(b))
	}
	if len(quick) > 0 {
		// A line between the quick reactions and the rest.
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(4), Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				s := image.Pt(1, gtx.Dp(20))
				paint.FillShape(gtx.Ops, withAlpha(colorText, 0x24), clip.Rect{Max: s}.Op())
				return layout.Dimensions{Size: s}
			})
		}))
	}
	for _, b := range rest {
		children = append(children, button(b))
	}

	macro := op.Record(gtx.Ops)
	bgtx := gtx
	bgtx.Constraints.Min = image.Point{}
	dims := roundedOutlined(bgtx, colorInput, 8, func(gtx layout.Context) layout.Dimensions {
		return layout.UniformInset(unit.Dp(2)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx, children...)
		})
	})
	call := macro.Stop()

	x := row.Size.X - dims.Size.X - gtx.Dp(16)
	y := -gtx.Dp(16)
	defer op.Offset(image.Pt(x, y)).Push(gtx.Ops).Pop()
	call.Add(gtx.Ops)
	area := clip.Rect{Max: dims.Size}.Push(gtx.Ops)
	pass := pointer.PassOp{}.Push(gtx.Ops)
	event.Op(gtx.Ops, &tags.bar)
	pass.Pop()
	area.Pop()
}

// openMessageMenu opens the menu of a message, from its "…" or a right
// click, as Discord's: the quick reactions and adding one; replying,
// forwarding and a thread; pinning, marking unread, copying; deleting.
func (c *chatView) openMessageMenu(m discord.Message) {
	if c.messageIndex(m.ID) < 0 || isEphemeral(m) || c.act.editing == m.ID || c.msel.on {
		return
	}
	gone := c.deleted.has(m.ID)
	ch := c.selChannel
	var items []menuItem
	group := func(more ...menuItem) {
		if len(more) == 0 {
			return
		}
		if len(items) > 0 {
			items = append(items, menuItem{sep: true})
		}
		items = append(items, more...)
	}
	if !c.sel.empty() {
		group(menuItem{text: "Copy", lead: menuIcon(iconCopy, colorText), act: c.copySelection})
	}
	if c.canReact() && !gone {
		group(
			menuItem{w: func(gtx layout.Context) layout.Dimensions { return c.layoutMenuReactions(gtx, m.ID) }},
			menuItem{text: "Add Reaction", sub: true, lead: dcMenuIcon(dcIconAddReaction, colorText), act: func() { c.openReactionPicker(m) }},
		)
	}
	var acts []menuItem
	if m.Author.ID == c.me.ID && !gone && isRegular(m) {
		acts = append(acts, menuItem{text: "Edit Message", lead: dcMenuIcon(dcIconEditProfile, colorText), act: func() { c.startEdit(m) }})
	}
	if c.canSendHere() && !gone {
		// "Reply to Message", as "Reply" is the inbox's noun in Spanish.
		acts = append(acts, menuItem{key: "reply", text: "Reply to Message", lead: dcMenuIcon(dcIconReply, colorText), act: func() { c.startReply(m) }})
	}
	if c.canForward(m) {
		acts = append(acts, menuItem{text: "Forward", lead: dcMenuIcon(dcIconForward, colorText), act: func() { c.openForward([]discord.Message{m}, false) }})
	}
	if ch != nil && !gone && m.Thread == nil && isRegular(m) && c.canCreateThread(*ch) {
		acts = append(acts, menuItem{text: "Create Thread", lead: dcMenuIcon(dcIconThreads, colorText), act: func() { c.openCreateThread(*ch, &m) }})
	}
	group(acts...)
	// The commands apps have for a message, as Discord's Apps, after what
	// can be done with it; their list may come after the menu opens.
	appsAt, appsPage := len(items), false
	var appCmds []*cmdEntry
	if ch != nil && !gone {
		appCmds = c.commandsFor(ch).messages
	}
	appsItem := func() menuItem {
		return menuItem{key: "apps", text: "Apps", sub: true, lead: dcMenuIcon(dcIconAppDirectory, colorText), act: func() {
			appsPage = true
			c.menu.stay = true
			c.menu.list.Position = layout.Position{}
		}}
	}
	if len(appCmds) > 0 {
		items = slices.Insert(items, appsAt, appsItem())
	}
	var more []menuItem
	if !gone && isRegular(m) && c.canPin() {
		pin := "Pin Message"
		if m.Pinned {
			pin = "Unpin Message"
		}
		more = append(more, menuItem{text: pin, lead: dcMenuIcon(dcIconPin, colorText), act: func() { c.togglePin(m) }})
	}
	if !gone {
		more = append(more, menuItem{text: "Mark Unread", lead: menuIcon(iconMarkUnread, colorText), act: func() { c.markUnread(m) }})
	}
	if m.Content != "" {
		text := c.renderContent(m)
		more = append(more,
			menuItem{text: "Copy Text", lead: menuIcon(iconCopy, colorText), act: func() {
				c.copyText = text
				c.showNotice("Text copied")
			}},
			menuItem{text: "Translate", lead: menuIcon(iconTranslate, colorText), act: func() { c.translate(m) }},
		)
	}
	if ch != nil && !gone {
		guild := "@me"
		if ch.GuildID.IsValid() {
			guild = ch.GuildID.String()
		}
		link := fmt.Sprintf("https://discord.com/channels/%s/%s/%s", guild, ch.ID, m.ID)
		more = append(more, menuItem{text: "Copy Message Link", lead: menuIcon(iconLink, colorText), act: func() {
			c.copyText = link
			c.showNotice("Link copied")
		}})
	}
	if selectableMessage(m, gone) {
		// Holding the button on a message does the same.
		more = append(more, menuItem{text: "Select", lead: menuIcon(iconSelect, colorText), act: func() { c.enterSelection(m) }})
	}
	group(more...)
	if m.Author.ID == c.me.ID && gone {
		group(menuItem{text: "Edit Message", lead: dcMenuIcon(dcIconEditProfile, colorText), act: func() { c.startEdit(m) }})
	}
	if c.canDelete(m) || gone {
		group(menuItem{text: "Delete Message", col: colorRed, lead: dcMenuIcon(dcIconChanDelete, colorRed), act: func() { c.askDelete(m, false) }})
	} else if !isEphemeral(m) {
		// Someone else's: gone from this screen only, until Linkcord closes.
		group(menuItem{text: "Delete for Me", col: colorRed, lead: dcMenuIcon(dcIconChanDelete, colorRed), act: func() { c.hideMessage(m.ID) }})
	}
	if len(items) == 0 {
		return
	}
	c.openMenu(c.pointerAt, 240, func() []menuItem {
		if ch != nil && !gone && appCmds == nil {
			if cmds := c.commandsFor(ch).messages; len(cmds) > 0 {
				appCmds = cmds
				items = slices.Insert(items, appsAt, appsItem())
			}
		}
		if appsPage {
			back := menuItem{key: "back", text: "Apps", back: true, act: func() {
				appsPage = false
				c.menu.stay = true
				c.menu.list.Position = layout.Position{}
			}}
			return c.menuAppItems(back, appCmds, ch, discord.Snowflake(m.ID))
		}
		return items
	})
}

// layoutMenuReactions is the row of quick reactions at the top of a
// message's menu, each in a square, which react and close the menu.
func (c *chatView) layoutMenuReactions(gtx layout.Context, id discord.MessageID) layout.Dimensions {
	var children []layout.FlexChild
	for _, e := range c.quickReactions() {
		cl := c.quickButton(id+1, e) // apart from the bar's
		if cl.Clicked(gtx) {
			c.u.post(func() {
				c.toggleReaction(id, e)
				c.closeMenu()
			})
		}
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return cl.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					pointer.CursorPointer.Add(gtx.Ops)
					size := image.Pt(gtx.Dp(44), gtx.Dp(44))
					bg := withAlpha(colorText, 0x0c)
					if cl.Hovered() {
						bg = withAlpha(colorText, 0x1c)
					}
					paint.FillShape(gtx.Ops, bg, clip.UniformRRect(image.Rectangle{Max: size}, gtx.Dp(8)).Op(gtx.Ops))
					gtx.Constraints = layout.Exact(size)
					return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return c.layoutEmoji(gtx, e, 24) })
				})
			})
		}))
	}
	return layout.Flex{}.Layout(gtx, children...)
}
