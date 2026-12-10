package gui

import (
	"cmp"
	"fmt"
	"image"
	"log/slog"
	"maps"
	"slices"
	"strings"

	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"github.com/ayn2op/arikawa/v3/api"
	"github.com/ayn2op/arikawa/v3/discord"
	"github.com/ayn2op/arikawa/v3/utils/httputil"
	"github.com/ayn2op/ningen/v3"
)

// Forums: channels that hold only posts, which are threads. The channel
// list shows a forum with the posts the user joined under it, as it does a
// text channel and its threads; opening the forum lists its posts in place
// of messages: the active ones the gateway state has, then the older ones
// Discord is asked for.

// guildMedia is a media channel, a forum whose posts are pictures and videos.
const guildMedia discord.ChannelType = 16

func isForum(t discord.ChannelType) bool {
	return t == discord.GuildForum || t == guildMedia
}

// holdsThreads reports whether threads are listed under a channel of kind t.
func holdsThreads(t discord.ChannelType) bool {
	return hasThreads(t) || isForum(t)
}

// forumState is the list of posts of the forum open.
type forumState struct {
	list    widget.List
	clicks  map[discord.ChannelID]*widget.Clickable
	newPost widget.Clickable
	// first are the posts' first messages, by post, and firstOf the forum
	// they were asked for.
	first   map[discord.ChannelID]discord.Message
	firstOf discord.ChannelID
	// firstBy keeps the first messages of every forum opened, so that a
	// forum opened again shows its pictures at once while they are asked
	// for again.
	firstBy map[discord.ChannelID]map[discord.ChannelID]discord.Message
	// searching counts the searches of the open forum not answered yet;
	// asked are the posts whose preview was asked for apart, as the
	// searches give the 25 latest posts only, queue those waiting for it,
	// and askedN the batches of them on their way.
	searching int
	asked     map[discord.ChannelID]bool
	queue     []discord.ChannelID
	askedN    int
	// pos is where each forum's list was scrolled to, so that coming back
	// from a post shows the list where it was left.
	pos map[discord.ChannelID]layout.Position
	// The buttons that show the posts as a list or as squares, and that
	// take or add a column of them.
	asList, asGrid, fewer, more widget.Clickable
	// demoFirst are the first messages of the demo's posts.
	demoFirst map[discord.ChannelID]discord.Message
	// filter is the search, sort and tags of the forum's bar.
	filter forumFilter
}

// The fewest and most columns of squares, and those first chosen.
const (
	minForumColumns     = 2
	maxForumColumns     = 8
	defaultForumColumns = 3
)

// forumColumns is how many squares across the forums' posts show in, or 0
// if they are listed.
func (c *chatView) forumColumns() int {
	switch n := c.u.appearance.ForumColumns; {
	case n < 0:
		return 0
	case n == 0:
		return defaultForumColumns
	default:
		return min(max(n, minForumColumns), maxForumColumns)
	}
}

// setForumColumns shows the forums' posts in n squares across, or lists
// them if n is 0, and keeps the choice.
func (c *chatView) setForumColumns(n int) {
	if n == 0 {
		n = -1
	} else {
		n = min(max(n, minForumColumns), maxForumColumns)
	}
	c.u.appearance.ForumColumns = n
	c.forum.list.Position = layout.Position{}
	if !c.demo {
		saveAppearance(c.u.appearance)
	}
}

func (f *forumState) click(id discord.ChannelID) *widget.Clickable {
	if f.clicks == nil {
		f.clicks = make(map[discord.ChannelID]*widget.Clickable)
	}
	cl, ok := f.clicks[id]
	if !ok {
		cl = new(widget.Clickable)
		f.clicks[id] = cl
	}
	return cl
}

// olderThreadsPage is how many archived threads one search asks for.
const olderThreadsPage = 25

// loadOlderThreads asks Discord for the archived threads of parent, the most
// recently active first, as its app lists a channel's older threads. They
// land in the thread state while parent is still the one browsed.
func (c *chatView) loadOlderThreads(parent discord.Channel) {
	t := &c.threads
	if t.browseParent != parent.ID {
		// The same list asked again stays meanwhile, so that its scroll
		// position holds.
		t.archived = nil
	}
	t.browseParent, t.loadErr, t.loading, t.hasMore = parent.ID, "", true, false
	if c.demo {
		for _, th := range t.demoArchived {
			if th.ParentID == parent.ID {
				t.archived = append(t.archived, th)
			}
		}
		t.loading = false
		return
	}
	c.searchOlderThreads(parent, 0)
}

// loadMoreOlderThreads asks for the next page of parent's archived threads,
// as Discord's app does when its list is scrolled to the end, unless there
// are no more or a page is already on its way.
func (c *chatView) loadMoreOlderThreads(parent discord.Channel) {
	t := &c.threads
	if c.demo || t.browseParent != parent.ID || t.loading || !t.hasMore || t.loadErr != "" {
		return
	}
	t.loading = true
	c.searchOlderThreads(parent, len(t.archived))
}

// searchOlderThreads asks for parent's archived threads from offset on,
// which replace those listed if offset is 0 and follow them otherwise.
func (c *chatView) searchOlderThreads(parent discord.Channel, offset int) {
	t := &c.threads
	go func() {
		res, err := c.st.SearchThreads(parent.ID, api.SearchThreadsData{
			Archived: true, SortBy: api.LastMessageTime, SortOrder: api.SortDescending,
			Limit: olderThreadsPage, Offset: offset,
		})
		c.u.post(func() {
			if t.browseParent != parent.ID {
				return
			}
			t.loading = false
			if err != nil {
				t.loadErr = "Older threads could not be loaded"
				return
			}
			for i := range res.Threads {
				if !res.Threads[i].GuildID.IsValid() {
					res.Threads[i].GuildID = parent.GuildID
				}
			}
			for _, m := range res.Members {
				if m.UserID == c.me.ID || !m.UserID.IsValid() {
					t.setJoined(m.ID, true)
				}
			}
			if offset == 0 {
				t.archived = nil
			}
			t.archived = appendThreads(t.archived, res.Threads)
			t.hasMore = res.HasMore && len(res.Threads) > 0
			if offset > 0 && len(res.FirstMessages) > 0 {
				c.noteFirstMessages(parent.ID, res.FirstMessages)
			}
		})
	}()
}

// appendThreads adds to list the threads of more it does not have yet.
func appendThreads(list, more []discord.Channel) []discord.Channel {
	seen := make(map[discord.ChannelID]bool, len(list))
	for _, th := range list {
		seen[th.ID] = true
	}
	for _, th := range more {
		if !seen[th.ID] {
			seen[th.ID] = true
			list = append(list, th)
		}
	}
	return list
}

// openForum shows the posts of a forum in place of messages.
func (c *chatView) openForum(ch discord.Channel) {
	c.forum.list.Axis = layout.Vertical
	c.forum.list.Position = c.forum.pos[ch.ID]
	c.loadOlderThreads(ch)
	c.loadFirstMessages(ch)
}

// noteFirstMessages keeps the first messages of posts of the forum.
func (c *chatView) noteFirstMessages(forum discord.ChannelID, msgs []discord.Message) {
	f := &c.forum
	if f.firstBy == nil {
		f.firstBy = make(map[discord.ChannelID]map[discord.ChannelID]discord.Message)
	}
	first := f.firstBy[forum]
	if first == nil {
		first = make(map[discord.ChannelID]discord.Message)
		f.firstBy[forum] = first
	}
	for _, m := range msgs {
		first[m.ChannelID] = m
	}
	if f.firstOf == forum {
		f.first = first
	}
}

// loadFirstMessages asks Discord for the first messages of the forum's
// posts, active and older, which its list shows: the search of a channel's
// threads gives them with the threads, as Discord's app gets them. Those
// known from before show meanwhile.
func (c *chatView) loadFirstMessages(forum discord.Channel) {
	f := &c.forum
	f.first, f.firstOf = f.firstBy[forum.ID], forum.ID
	f.asked, f.queue, f.askedN = nil, nil, 0
	if c.demo {
		f.first = maps.Clone(f.demoFirst)
		return
	}
	f.searching = 2
	for _, archived := range []bool{false, true} {
		go func() {
			res, err := c.st.SearchThreads(forum.ID, api.SearchThreadsData{
				Archived: archived, SortBy: api.LastMessageTime, SortOrder: api.SortDescending, Limit: 25,
			})
			c.u.post(func() {
				if f.firstOf == forum.ID && f.searching > 0 {
					f.searching--
				}
				if err != nil {
					slog.Warn("forum search failed", "forum", forum.ID, "archived", archived, "err", err)
					return
				}
				c.noteFirstMessages(forum.ID, res.FirstMessages)
			})
		}()
	}
}

// needFirstMessage asks for the first message of a post shown without one,
// once the searches are answered: they give the latest posts only. A post's
// first message has the post's id.
func (c *chatView) needFirstMessage(post discord.Channel) {
	f := &c.forum
	if c.demo || f.searching > 0 || f.firstOf != post.ParentID {
		return
	}
	if _, ok := f.first[post.ID]; ok || f.asked[post.ID] {
		return
	}
	if f.asked == nil {
		f.asked = make(map[discord.ChannelID]bool)
	}
	f.asked[post.ID] = true
	f.queue = append(f.queue, post.ID)
	c.sendPostData(post.ParentID)
}

// postDataBatch is how many posts Discord's app asks the previews of at once.
const postDataBatch = 10

// sendPostData asks for the previews of the posts waiting, as Discord's app
// does: ten at a time, one batch after another, from the forum's post data.
func (c *chatView) sendPostData(forum discord.ChannelID) {
	f := &c.forum
	if f.askedN > 0 || len(f.queue) == 0 {
		return
	}
	n := min(len(f.queue), postDataBatch)
	ids := slices.Clone(f.queue[:n])
	f.queue = f.queue[n:]
	f.askedN = 1
	go func() {
		var res struct {
			Threads map[string]struct {
				FirstMessage *discord.Message `json:"first_message"`
			} `json:"threads"`
		}
		err := c.st.Client.RequestJSONInto(&res, "POST", api.EndpointChannels+forum.String()+"/post-data",
			httputil.WithJSONBody(map[string]any{"thread_ids": ids}))
		c.u.post(func() {
			if f.firstOf != forum {
				return
			}
			f.askedN = 0
			if err != nil {
				slog.Warn("could not get the forum's post previews", "forum", forum, "err", err)
				return
			}
			got := make([]discord.Message, 0, len(ids))
			for _, id := range ids {
				m := discord.Message{ID: discord.MessageID(id)}
				// None is a first message deleted: the post shows its sign.
				if t, ok := res.Threads[id.String()]; ok && t.FirstMessage != nil {
					m = *t.FirstMessage
				}
				m.ChannelID = id
				got = append(got, m)
			}
			c.noteFirstMessages(forum, got)
			c.sendPostData(forum)
		})
	}()
}

// postPicture is the picture a post shows in the list: the first picture
// attached to its first message, or the picture of its first embed.
func postPicture(m discord.Message) (proxy, url string, ok bool) {
	for _, a := range m.Attachments {
		if isImage(a) {
			return a.Proxy, a.URL, true
		}
	}
	// A video shows its first picture, as on Discord.
	for _, a := range m.Attachments {
		if isVideo(a) && a.Proxy != "" {
			poster := videoPosterURL(string(a.Proxy))
			return discord.URL(poster), discord.URL(poster), true
		}
	}
	for _, e := range m.Embeds {
		if e.Thumbnail != nil && e.Thumbnail.URL != "" {
			return e.Thumbnail.Proxy, e.Thumbnail.URL, true
		}
		if e.Image != nil && e.Image.URL != "" {
			return e.Image.Proxy, e.Image.URL, true
		}
	}
	return "", "", false
}

// canPost reports whether the user can start a post in the forum.
func (c *chatView) canPost(forum discord.Channel) bool {
	return isForum(forum.Type) && c.can(forum.ID, discord.PermissionSendMessages)
}

// forumPosts are the posts of the forum to list: the active ones, the most
// recently active first, then the older ones.
func (c *chatView) forumPosts(forum discord.Channel) (active, older []discord.Channel) {
	chs, _ := c.st.Cabinet.Channels(forum.GuildID)
	active = pinnedFirst(activeThreads(chs, forum.ID))
	if c.threads.browseParent == forum.ID {
		older = c.threads.archived
	}
	return active, older
}

// pinnedFirst puts the pinned posts at the top, as Discord lists a forum,
// keeping the order of the rest.
func pinnedFirst(posts []discord.Channel) []discord.Channel {
	slices.SortStableFunc(posts, func(a, b discord.Channel) int {
		pa, pb := a.Flags&discord.PinnedThread != 0, b.Flags&discord.PinnedThread != 0
		switch {
		case pa && !pb:
			return -1
		case pb && !pa:
			return 1
		}
		return 0
	})
	return posts
}

// postSummary is the line under a post's name: how much was said and when.
func postSummary(th discord.Channel) string {
	var parts []string
	if th.Flags&discord.PinnedThread != 0 {
		parts = append(parts, "Pinned")
	}
	if th.MessageCount > 0 {
		parts = append(parts, messageCount(th.MessageCount))
	}
	if last := lastActivity(th); last.IsValid() {
		parts = append(parts, formatTime(last.Time()))
	}
	if threadLocked(th) {
		parts = append(parts, "Locked")
	} else if threadArchived(th) {
		parts = append(parts, "Closed")
	}
	return strings.Join(parts, " · ")
}

// updateForum handles the clicks on the forum's list.
func (c *chatView) updateForum(gtx layout.Context, forum discord.Channel) {
	if c.forum.newPost.Clicked(gtx) && c.canPost(forum) {
		c.openCreateThread(forum, nil)
	}
	cols := c.forumColumns()
	if c.forum.asList.Clicked(gtx) {
		c.setForumColumns(0)
	}
	if c.forum.asGrid.Clicked(gtx) && cols == 0 {
		c.setForumColumns(defaultForumColumns)
	}
	if c.forum.fewer.Clicked(gtx) && cols > 0 {
		c.setForumColumns(cols - 1)
	}
	if c.forum.more.Clicked(gtx) && cols > 0 {
		c.setForumColumns(cols + 1)
	}
	active, older := c.forumPosts(forum)
	for _, th := range append(active[:len(active):len(active)], older...) {
		if c.forum.click(th.ID).Clicked(gtx) {
			if _, err := c.st.Cabinet.Channel(th.ID); err != nil {
				c.st.Cabinet.ChannelSet(&th, false)
			}
			// Beside the forum, as Discord opens a post, unless chosen
			// otherwise.
			if !c.u.app.NoForumPanel {
				c.forumPanel = forum
			}
			c.openThread(th)
			if !c.u.app.NoForumPanel {
				c.forumPanel = forum
			}
			return
		}
	}
}

// forumLine is a line of the forum's list: a heading, a note, a post, or a
// row of posts as squares.
type forumLine struct {
	title string
	post  *discord.Channel
	row   []discord.Channel
	note  string
	noteC colorT
}

// layoutForum is the forum open: a button to post, and its posts.
func (c *chatView) layoutForum(gtx layout.Context) layout.Dimensions {
	return c.layoutForumOf(gtx, *c.selChannel)
}

// layoutForumOf is the forum: open, or beside one of its posts.
func (c *chatView) layoutForumOf(gtx layout.Context, forum discord.Channel) layout.Dimensions {
	th := c.u.th
	c.updateForum(gtx, forum)
	if c.selChannel == nil || c.selChannel.ID != forum.ID && c.forumPanel.ID != forum.ID {
		// A post was opened in its place.
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}
	active, older := c.forumPosts(forum)
	f := &c.forum.filter
	active = f.sortPosts(f.filterPosts(active))
	older = f.filterPosts(older)
	t := &c.threads
	if c.forum.pos == nil {
		c.forum.pos = make(map[discord.ChannelID]layout.Position)
	}
	c.forum.pos[forum.ID] = c.forum.list.Position

	cols := c.forumColumns()
	var lines []forumLine
	if len(active) > 0 {
		// The gallery runs on without headings, as Discord's.
		if cols == 0 {
			lines = append(lines, forumLine{title: "Active Posts"})
		}
		for i := range active {
			lines = append(lines, forumLine{post: &active[i]})
		}
	}
	if cols == 0 {
		lines = append(lines, forumLine{title: "Older Posts"})
	}
	switch {
	case t.browseParent == forum.ID && t.loading && len(older) == 0:
		lines = append(lines, forumLine{note: "Loading…", noteC: colorMuted})
	case t.browseParent == forum.ID && t.loadErr != "":
		lines = append(lines, forumLine{note: t.loadErr, noteC: colorRed})
	case len(older) == 0:
		lines = append(lines, forumLine{note: "No older posts", noteC: colorMuted})
	}
	for i := range older {
		lines = append(lines, forumLine{post: &older[i]})
	}
	if t.browseParent == forum.ID && t.loading && len(older) > 0 {
		lines = append(lines, forumLine{note: "Loading…", noteC: colorMuted})
	}
	if cols > 0 {
		lines = gridLines(lines, cols)
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return c.layoutForumBar(gtx, forum) }),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			// The next page of older posts is asked for as the list nears
			// its end, as Discord's app does.
			if p := c.forum.list.Position; p.Count > 0 && p.First+p.Count >= len(lines)-3 {
				c.loadMoreOlderThreads(forum)
			}
			return listLayout(gtx, th, &c.forum.list, len(lines), func(gtx layout.Context, i int) layout.Dimensions {
				ln := lines[i]
				switch {
				case ln.title != "":
					return layout.Inset{Left: unit.Dp(16), Right: unit.Dp(16), Top: unit.Dp(14), Bottom: unit.Dp(4)}.Layout(gtx,
						bold(label(th, 12, colorMuted, strings.ToUpper(ln.title))).Layout)
				case ln.row != nil:
					return c.layoutForumRow(gtx, ln.row, cols, forum)
				case ln.post == nil:
					return layout.Inset{Left: unit.Dp(16), Right: unit.Dp(16), Top: unit.Dp(6), Bottom: unit.Dp(6)}.Layout(gtx,
						label(th, 14, ln.noteC, ln.note).Layout)
				}
				return c.layoutForumPost(gtx, *ln.post)
			})
		}),
	)
}

// gridLines puts the posts that follow each other in lines into rows of
// cols squares; headings and notes keep their own lines.
func gridLines(lines []forumLine, cols int) []forumLine {
	var out []forumLine
	for _, ln := range lines {
		if ln.post == nil {
			out = append(out, ln)
			continue
		}
		if n := len(out); n > 0 && out[n-1].row != nil && len(out[n-1].row) < cols {
			out[n-1].row = append(out[n-1].row, *ln.post)
			continue
		}
		out = append(out, forumLine{row: []discord.Channel{*ln.post}})
	}
	return out
}

// layoutForumView are the buttons that choose how the posts show: listed,
// or as squares, with how many across.
func (c *chatView) layoutForumView(gtx layout.Context, cols int) layout.Dimensions {
	th := c.u.th
	f := &c.forum
	chip := func(cl *widget.Clickable, txt string, on bool) layout.Widget {
		return func(gtx layout.Context) layout.Dimensions {
			bg := colorInput
			switch {
			case on:
				bg = colorAccent
			case cl.Hovered():
				bg = colorHover
			}
			return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return cl.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					pointer.CursorPointer.Add(gtx.Ops)
					return rounded(gtx, bg, 4, func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(9), Right: unit.Dp(9)}.Layout(gtx,
							label(th, 13, colorHeader, txt).Layout)
					})
				})
			})
		}
	}
	children := []layout.FlexChild{
		layout.Rigid(chip(&f.asList, "List", cols == 0)),
		layout.Rigid(chip(&f.asGrid, "Grid", cols > 0)),
	}
	if cols > 0 {
		children = append(children,
			layout.Rigid(chip(&f.fewer, "−", false)),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(2), Right: unit.Dp(6)}.Layout(gtx, label(th, 13, colorText, fmt.Sprint(cols)).Layout)
			}),
			layout.Rigid(chip(&f.more, "+", false)),
		)
	}
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx, children...)
}

// layoutForumRow is a row of posts as squares, cols across.
func (c *chatView) layoutForumRow(gtx layout.Context, posts []discord.Channel, cols int, forum discord.Channel) layout.Dimensions {
	gap := gtx.Dp(16)
	return layout.Inset{Left: unit.Dp(16), Right: unit.Dp(16), Top: unit.Dp(8), Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		side := max((gtx.Constraints.Max.X-gap*(cols-1))/cols, gtx.Dp(60))
		// Cards a little less tall than wide, as Discord's, room kept for
		// the header and footer when they are narrow.
		h := max(side*95/100, gtx.Dp(240))
		for i, post := range posts {
			t := op.Offset(image.Pt(i*(side+gap), 0)).Push(gtx.Ops)
			cgtx := gtx
			cgtx.Constraints = layout.Exact(image.Pt(side, h))
			c.layoutForumCard(cgtx, post, forum)
			t.Pop()
		}
		return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, h)}
	})
}

// layoutForumSquare is a post as a square: its picture, or its sign when
// it has none, over its name and how much was said.
func (c *chatView) layoutForumSquare(gtx layout.Context, post discord.Channel) layout.Dimensions {
	th := c.u.th
	size := gtx.Constraints.Max
	cl := c.forum.click(post.ID)
	first, hasFirst := c.forum.first[post.ID]
	if !hasFirst {
		c.needFirstMessage(post)
	}
	return cl.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		pointer.CursorPointer.Add(gtx.Ops)
		bg := colorSidebar
		if cl.Hovered() {
			bg = colorHover
		}
		r := image.Rectangle{Max: size}
		defer clip.UniformRRect(r, gtx.Dp(8)).Push(gtx.Ops).Pop()
		paint.FillShape(gtx.Ops, bg, clip.Rect(r).Op())
		// The text takes what it needs at the bottom, the picture the rest.
		// The same in every square, with room for two lines of the name, the
		// summary and the reactions, so that the names line up across a row
		// whether a post has any or not.
		textH := min(gtx.Dp(88), size.Y*2/3)
		picH := size.Y - textH
		pic := image.Rectangle{Max: image.Pt(size.X, picH)}
		proxy, url, ok := postPicture(first)
		var img *paint.ImageOp
		if hasFirst && ok {
			img = c.u.images.get(mediaURL(proxy, url, size.X, picH), max(size.X, picH))
		}
		if img != nil {
			st := clip.Rect(pic).Push(gtx.Ops)
			igtx := gtx
			igtx.Constraints = layout.Exact(pic.Max)
			widget.Image{Src: *img, Fit: widget.Cover}.Layout(igtx)
			st.Pop()
		} else {
			paint.FillShape(gtx.Ops, colorPanel, clip.Rect(pic).Op())
			s := min(gtx.Dp(32), picH/2)
			t := op.Offset(image.Pt((size.X-s)/2, (picH-s)/2)).Push(gtx.Ops)
			igtx := gtx
			igtx.Constraints = layout.Exact(image.Pt(s, s))
			iconMenuThreads.layoutPx(igtx, s, colorChannel)
			t.Pop()
		}
		t := op.Offset(image.Pt(0, picH)).Push(gtx.Ops)
		tgtx := gtx
		tgtx.Constraints = layout.Exact(image.Pt(size.X, textH))
		layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(6), Bottom: unit.Dp(6)}.Layout(tgtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min = image.Point{}
			nameCol := colorText
			if c.threadJoined(post.ID) {
				nameCol = colorHeader
			}
			name := bold(label(th, 13, nameCol, post.Name))
			name.MaxLines = 2
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(name.Layout),
				layout.Rigid(oneLine(label(th, 11, colorMuted, postSummary(post))).Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return c.layoutPostReactions(gtx, first, 4, true) }),
			)
		})
		t.Pop()
		return layout.Dimensions{Size: size}
	})
}

// layoutPostReactions are the reactions to a post's first message, the most
// given first, at most n of them, as the buttons a message has: each adds
// or takes back the user's own. They are as big as the text beside them:
// small in a square, a little bigger in a row of the list.
func (c *chatView) layoutPostReactions(gtx layout.Context, first discord.Message, n int, small bool) layout.Dimensions {
	if len(first.Reactions) == 0 {
		return layout.Dimensions{}
	}
	th := c.u.th
	emoji, text, padX, padY, corner, gap := unit.Dp(16), unit.Sp(13), unit.Dp(8), unit.Dp(4), unit.Dp(8), unit.Dp(5)
	if small {
		emoji, text, padX, padY, corner, gap = 14, 12, 6, 3, 6, 4
	}
	rs := slices.Clone(first.Reactions)
	slices.SortStableFunc(rs, func(a, b discord.Reaction) int { return cmp.Compare(b.Count, a.Count) })
	var children []layout.FlexChild
	for _, r := range rs[:min(len(rs), n)] {
		btn := c.reactionButton(first.ID, r.Emoji)
		if btn.Clicked(gtx) {
			post, e := first.ChannelID, r.Emoji
			c.u.post(func() { c.togglePostReaction(post, e) })
		}
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Right: gap, Top: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					pointer.CursorPointer.Add(gtx.Ops)
					bg, border, count := colorChat, colorSelected, colorText
					if btn.Hovered() {
						border = colorMuted
					}
					if r.Me {
						bg, border, count = colorMentionB, colorAccent, colorMention
					}
					macro := op.Record(gtx.Ops)
					dims := layout.Inset{Left: padX, Right: padX, Top: padY, Bottom: padY}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions { return c.layoutEmoji(gtx, r.Emoji, emoji) }),
							layout.Rigid(layout.Spacer{Width: gap}.Layout),
							layout.Rigid(bold(label(th, text, count, fmt.Sprint(r.Count))).Layout),
						)
					})
					call := macro.Stop()
					radius := gtx.Dp(corner)
					rect := image.Rectangle{Max: dims.Size}
					paint.FillShape(gtx.Ops, border, clip.UniformRRect(rect, radius).Op(gtx.Ops))
					inner := image.Rectangle{Min: image.Pt(1, 1), Max: dims.Size.Sub(image.Pt(1, 1))}
					paint.FillShape(gtx.Ops, bg, clip.UniformRRect(inner, radius-1).Op(gtx.Ops))
					call.Add(gtx.Ops)
					return dims
				})
			})
		}))
	}
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx, children...)
}

// togglePostReaction adds the user's reaction e to the first message of the
// post, or takes it back.
func (c *chatView) togglePostReaction(post discord.ChannelID, e discord.Emoji) {
	m, ok := c.forum.first[post]
	if !ok {
		return
	}
	j := slices.IndexFunc(m.Reactions, func(r discord.Reaction) bool { return emojiKey(r.Emoji) == emojiKey(e) })
	add := j < 0 || !m.Reactions[j].Me
	m.Reactions = slices.Clone(m.Reactions)
	applyReaction(&m, e, add, true)
	c.forum.first[post] = m
	if c.demo {
		return
	}
	go func() {
		var err error
		if add {
			err = c.st.React(m.ChannelID, m.ID, e.APIString())
		} else {
			err = c.st.Unreact(m.ChannelID, m.ID, e.APIString())
		}
		if err != nil {
			c.u.post(func() { c.showNotice("Could not update the reaction") })
		}
	}()
}

// layoutForumPost is one post of the forum's list: its name, and under it
// how many messages it has and when the last one came.
func (c *chatView) layoutForumPost(gtx layout.Context, post discord.Channel) layout.Dimensions {
	th := c.u.th
	cl := c.forum.click(post.ID)
	unread := c.channelUnread(post.ID) != ningen.ChannelRead && c.threadJoined(post.ID)
	first, hasFirst := c.forum.first[post.ID]
	if !hasFirst {
		c.needFirstMessage(post)
	}
	return layout.Inset{Left: unit.Dp(16), Right: unit.Dp(16), Top: unit.Dp(3), Bottom: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return cl.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			pointer.CursorPointer.Add(gtx.Ops)
			bg := colorSidebar
			if cl.Hovered() {
				bg = colorHover
			}
			return rounded(gtx, bg, 8, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return layout.UniformInset(unit.Dp(12)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							nameCol := colorText
							if c.threadJoined(post.ID) {
								nameCol = colorHeader
							}
							name := bold(label(th, 15, nameCol, post.Name))
							name.MaxLines = 2
							rows := []layout.FlexChild{layout.Rigid(name.Layout)}
							if hasFirst {
								// Who started it and how it starts.
								text := strings.Join(strings.Fields(c.renderContent(first)), " ")
								who := c.memberName(post.GuildID, first.Author.ID, nil)
								if text != "" {
									who += ": "
								}
								rows = append(rows,
									layout.Rigid(layout.Spacer{Height: unit.Dp(4)}.Layout),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return layout.Flex{}.Layout(gtx,
											layout.Rigid(oneLine(bold(label(th, 13, colorText, who))).Layout),
											layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
												l := label(th, 13, colorMuted, text)
												l.MaxLines = 2
												return l.Layout(gtx)
											}),
										)
									}),
								)
							}
							rows = append(rows,
								layout.Rigid(layout.Spacer{Height: unit.Dp(4)}.Layout),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
										layout.Rigid(oneLine(label(th, 12, colorMuted, postSummary(post))).Layout),
									)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return c.layoutPostReactions(gtx, first, 6, false)
								}),
							)
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							proxy, url, ok := postPicture(first)
							if !hasFirst || !ok {
								return layout.Dimensions{}
							}
							// The post's picture, small, at its right.
							px := gtx.Dp(72)
							size := image.Pt(px, px)
							return layout.Inset{Left: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								r := image.Rectangle{Max: size}
								defer clip.UniformRRect(r, gtx.Dp(6)).Push(gtx.Ops).Pop()
								img := c.u.images.get(mediaURL(proxy, url, px, px), px)
								if img == nil {
									paint.FillShape(gtx.Ops, colorPanel, clip.Rect(r).Op())
									return layout.Dimensions{Size: size}
								}
								gtx.Constraints = layout.Exact(size)
								return widget.Image{Src: *img, Fit: widget.Cover}.Layout(gtx)
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if !unread {
								return layout.Dimensions{}
							}
							return layout.Inset{Left: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return dot(gtx, colorHeader, 8)
							})
						}),
					)
				})
			})
		})
	})
}

// forumSign is the sign of a forum in the channel list, in place of the #.
func forumSign(gtx layout.Context) layout.Dimensions {
	gtx.Constraints.Min = image.Pt(gtx.Dp(20), 0)
	return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return icon(gtx, iconMenuThreads, 18, colorChannel)
	})
}
