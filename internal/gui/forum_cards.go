package gui

import (
	"fmt"
	"image"
	"slices"
	"strings"
	"time"

	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/ayn2op/arikawa/v3/discord"
)

// A forum as Discord shows it: a box to search or start a post, Sort & View
// and the forum's tags to filter by, and the posts as cards: who posted and
// when, the title, the start of the post or its picture, its tags, and how
// much was said and the reaction most given.

// The orders posts can be sorted in, as Discord's Sort & View.
const (
	forumSortActivity = iota
	forumSortCreated
)

// forumFilter is the search and tags the forum's posts are narrowed by.
type forumFilter struct {
	search   widget.Editor
	sortBtn  widget.Clickable
	sort     int
	tagClick map[discord.TagID]*widget.Clickable
	tags     map[discord.TagID]bool
	tagList  widget.List
}

// filterPosts keeps the posts that match the search and the tags chosen.
func (f *forumFilter) filterPosts(posts []discord.Channel) []discord.Channel {
	q := strings.ToLower(strings.TrimSpace(f.search.Text()))
	if q == "" && len(f.tags) == 0 {
		return posts
	}
	var out []discord.Channel
	for _, p := range posts {
		if q != "" && !strings.Contains(strings.ToLower(p.Name), q) {
			continue
		}
		if len(f.tags) > 0 && !slices.ContainsFunc(p.AppliedTags, func(t discord.TagID) bool { return f.tags[t] }) {
			continue
		}
		out = append(out, p)
	}
	return out
}

// sortPosts orders posts as chosen, the pinned ones first.
func (f *forumFilter) sortPosts(posts []discord.Channel) []discord.Channel {
	if f.sort == forumSortCreated {
		slices.SortStableFunc(posts, func(a, b discord.Channel) int {
			if a.ID > b.ID {
				return -1
			}
			if a.ID < b.ID {
				return 1
			}
			return 0
		})
	}
	return pinnedFirst(posts)
}

// openForumSort opens Sort & View: the order, and the posts as a list or as
// cards, how many across.
func (c *chatView) openForumSort() {
	f := &c.forum.filter
	cols := c.forumColumns()
	c.openMenu(c.pointerAt, 240, func() []menuItem {
		items := []menuItem{
			{title: true, text: "Sort by"},
			{key: "sortact", text: "Recently Active", check: checked(f.sort == forumSortActivity), act: func() { f.sort = forumSortActivity }},
			{key: "sortnew", text: "Date Posted", check: checked(f.sort == forumSortCreated), act: func() { f.sort = forumSortCreated }},
			{sep: true},
			{title: true, text: "View as"},
			{key: "viewlist", text: "List", check: checked(cols == 0), act: func() { c.setForumColumns(0) }},
			{key: "viewgrid", text: "Gallery", check: checked(cols > 0), act: func() { c.setForumColumns(max(cols, defaultForumColumns)) }},
		}
		if cols > 0 {
			items = append(items,
				menuItem{sep: true},
				menuItem{key: "colsmore", text: fmt.Sprintf(tr("More Columns (%d)"), cols), act: func() { c.setForumColumns(cols + 1) }},
				menuItem{key: "colsless", text: tr("Fewer Columns"), act: func() { c.setForumColumns(cols - 1) }},
			)
		}
		return items
	})
}

// layoutForumBar is the top of a forum: the box to search or start a post
// with New Post at its end, then Sort & View and the tags.
func (c *chatView) layoutForumBar(gtx layout.Context, forum discord.Channel) layout.Dimensions {
	th := c.u.th
	f := &c.forum.filter
	f.search.SingleLine = true
	if f.sortBtn.Clicked(gtx) {
		c.openForumSort()
	}
	if f.tagClick == nil {
		f.tagClick = map[discord.TagID]*widget.Clickable{}
		f.tags = map[discord.TagID]bool{}
	}
	for id, cl := range f.tagClick {
		if cl.Clicked(gtx) {
			if f.tags[id] {
				delete(f.tags, id)
			} else {
				f.tags[id] = true
			}
			c.forum.list.Position = layout.Position{}
		}
	}
	search := func(gtx layout.Context) layout.Dimensions {
		return rounded(gtx, colorInput, 8, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return layout.Inset{Left: unit.Dp(12), Right: unit.Dp(8), Top: unit.Dp(8), Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return dcIconSearch.Layout(gtx, 22, colorMuted) }),
					layout.Rigid(layout.Spacer{Width: unit.Dp(10)}.Layout),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						e := material.Editor(th, &f.search, tr("Search or create a post..."))
						e.TextSize, e.Color, e.HintColor = 17, colorText, colorMuted
						return e.Layout(gtx)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if !c.canPost(forum) {
							return layout.Dimensions{}
						}
						return layout.Inset{Left: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return smallButton(gtx, th, &c.forum.newPost, colorAccent, "New Post")
						})
					}),
				)
			})
		})
	}
	chip := func(gtx layout.Context, cl *widget.Clickable, on bool, w layout.Widget) layout.Dimensions {
		return layout.Inset{Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return cl.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				pointer.CursorPointer.Add(gtx.Ops)
				bg := colorCard
				if cl.Hovered() {
					bg = colorHover
				}
				if on {
					bg = withAlpha(colorAccent, 0x50)
				}
				return rounded(gtx, bg, 8, func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(6), Bottom: unit.Dp(6)}.Layout(gtx, w)
				})
			})
		})
	}
	tags := forum.AvailableTags
	f.tagList.Axis = layout.Horizontal
	row := func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return chip(gtx, &f.sortBtn, false, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(label(th, 14, colorText, tr("Sort & View")).Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions { return icon(gtx, iconMenuDown, 16, colorMuted) }),
					)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if len(tags) == 0 {
					return layout.Dimensions{}
				}
				h := gtx.Dp(28)
				paint.FillShape(gtx.Ops, colorHairline(), clip.Rect{Min: image.Pt(0, 4), Max: image.Pt(max(gtx.Dp(1), 1), h-4)}.Op())
				return layout.Dimensions{Size: image.Pt(gtx.Dp(9), h)}
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return f.tagList.Layout(gtx, len(tags), func(gtx layout.Context, i int) layout.Dimensions {
					t := tags[i]
					cl := clickOf(f.tagClick, t.ID)
					return chip(gtx, cl, f.tags[t.ID], func(gtx layout.Context) layout.Dimensions {
						return c.layoutTagLabel(gtx, t, 14)
					})
				})
			}),
		)
	}
	return layout.Inset{Left: unit.Dp(16), Right: unit.Dp(16), Top: unit.Dp(16), Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(search),
			layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
			layout.Rigid(row),
		)
	})
}

// layoutTagLabel is a forum tag: its emoji, then its name.
func (c *chatView) layoutTagLabel(gtx layout.Context, t discord.Tag, size unit.Sp) layout.Dimensions {
	th := c.u.th
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			px := unit.Dp(float32(size) + 2)
			switch {
			case t.EmojiID.IsValid():
				return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return c.u.picture(gtx, "https://cdn.discordapp.com/emojis/"+t.EmojiID.String()+".png?size=32", px, colorT{}, "", 0)
				})
			case t.EmojiName != nil && *t.EmojiName != "":
				return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, label(th, size, colorText, *t.EmojiName).Layout)
			}
			return layout.Dimensions{}
		}),
		layout.Rigid(medium(label(th, size, colorText, t.Name)).Layout),
	)
}

// postAgo is when a post was started, as Discord's cards say it.
func postAgo(id discord.ChannelID) string {
	d := time.Since(discord.Snowflake(id).Time())
	switch {
	case d >= 30*24*time.Hour:
		return ">30d ago"
	case d >= 24*time.Hour:
		return fmt.Sprintf(tr("Posted %dd ago"), int(d.Hours()/24))
	case d >= time.Hour:
		return fmt.Sprintf(tr("Posted %dh ago"), int(d.Hours()))
	}
	return fmt.Sprintf(tr("Posted %dm ago"), max(int(d.Minutes()), 1))
}

// layoutForumCard is a post as a card of the gallery, w by h.
func (c *chatView) layoutForumCard(gtx layout.Context, post discord.Channel, forum discord.Channel) layout.Dimensions {
	th := c.u.th
	size := gtx.Constraints.Max
	cl := c.forum.click(post.ID)
	first, hasFirst := c.forum.first[post.ID]
	if !hasFirst {
		c.needFirstMessage(post)
	}
	return cl.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		pointer.CursorPointer.Add(gtx.Ops)
		bg := colorCard
		if cl.Hovered() {
			bg = colorHover
		}
		r := image.Rectangle{Max: size}
		defer clip.UniformRRect(r, gtx.Dp(8)).Push(gtx.Ops).Pop()
		paint.FillShape(gtx.Ops, bg, clip.Rect(r).Op())
		gtx.Constraints = layout.Exact(size)
		return layout.UniformInset(unit.Dp(12)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			author := func(gtx layout.Context) layout.Dimensions {
				owner := post.OwnerID
				name := c.memberName(post.GuildID, owner, nil)
				look := c.memberRoleLook(post.GuildID, owner)
				col := colorHeader
				if look.colored() {
					col = rgb(uint32(look.color))
				}
				return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						gtx.Constraints.Max.X = gtx.Constraints.Max.X * 2 / 3
						return oneLine(bold(label(th, 13, col, name))).Layout(gtx)
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
					layout.Rigid(oneLine(label(th, 12, colorMuted, tr(postAgo(post.ID)))).Layout),
				)
			}
			nameCol := colorText
			if c.threadJoined(post.ID) {
				nameCol = colorHeader
			}
			title := func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(8)}.Layout(gtx, oneLine(bold(label(th, 16, nameCol, post.Name))).Layout)
			}
			body := func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min = gtx.Constraints.Max
				size := gtx.Constraints.Max
				if size.Y <= 0 {
					return layout.Dimensions{}
				}
				defer clip.UniformRRect(image.Rectangle{Max: size}, gtx.Dp(8)).Push(gtx.Ops).Pop()
				// The post's picture, or the start of what it says, as
				// Discord's cards.
				if proxy, url, ok := postPicture(first); hasFirst && ok {
					paint.FillShape(gtx.Ops, colorChat, clip.Rect{Max: size}.Op())
					if img := c.u.images.get(mediaURL(proxy, url, size.X, size.Y), max(size.X, size.Y)); img != nil {
						widget.Image{Src: *img, Fit: widget.Cover}.Layout(gtx)
					}
					return layout.Dimensions{Size: size}
				}
				paint.FillShape(gtx.Ops, colorChat, clip.Rect{Max: size}.Op())
				text := ""
				if hasFirst {
					text = c.renderContent(first)
				}
				return layout.UniformInset(unit.Dp(12)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					l := label(th, 15, colorMuted, text)
					l.MaxLines = max((size.Y-gtx.Dp(24))/gtx.Sp(21), 1)
					l.Truncator = "…"
					return l.Layout(gtx)
				})
			}
			tagRow := func(gtx layout.Context) layout.Dimensions {
				var chips []layout.FlexChild
				for _, id := range post.AppliedTags {
					i := slices.IndexFunc(forum.AvailableTags, func(t discord.Tag) bool { return t.ID == id })
					if i < 0 {
						continue
					}
					t := forum.AvailableTags[i]
					chips = append(chips, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return rounded(gtx, withAlpha(rgb(0x9a9aa1), 0x33), 8, func(gtx layout.Context) layout.Dimensions {
								return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(3), Bottom: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return c.layoutTagLabel(gtx, t, 12)
								})
							})
						})
					}))
				}
				if len(chips) == 0 {
					return layout.Dimensions{}
				}
				return layout.Inset{Top: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{}.Layout(gtx, chips...)
				})
			}
			footer := func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions { return icon(gtx, iconMenuThreads, 16, colorMuted) }),
						layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
						layout.Flexed(1, label(th, 14, colorMuted, fmt.Sprint(post.MessageCount)).Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions { return c.layoutPostReactions(gtx, first, 1, false) }),
					)
				})
			}
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(author),
				layout.Rigid(title),
				layout.Flexed(1, body),
				layout.Rigid(tagRow),
				layout.Rigid(footer),
			)
		})
	})
}
