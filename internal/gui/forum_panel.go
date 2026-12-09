package gui

import (
	"image"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
)

// forumPanelClose closes the post beside the forum.
var forumPanelClose widget.Clickable

// layoutForumWithPost is the forum with the post open in a panel at its
// right, as Discord shows a post: the forum keeps its place, the post has
// its messages and its box. It reports false where there is no room for
// both, and the post then takes the whole chat.
func (c *chatView) layoutForumWithPost(gtx layout.Context) (layout.Dimensions, bool) {
	th := c.u.th
	size := gtx.Constraints.Max
	panelW := min(max(size.X*45/100, gtx.Dp(380)), gtx.Dp(620))
	if size.X-panelW < gtx.Dp(380) {
		return layout.Dimensions{}, false
	}
	forum := c.forumPanel
	post := *c.selChannel
	if forumPanelClose.Clicked(gtx) {
		c.u.post(func() { c.selectChannel(forum) })
	}
	leftW := size.X - panelW
	lgtx := gtx
	lgtx.Constraints = layout.Exact(image.Pt(leftW, size.Y))
	layout.Flex{Axis: layout.Vertical}.Layout(lgtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return c.chatHeaderOf(gtx, forum) }),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return c.layoutForumOf(gtx, forum) }),
	)
	// The panel, apart by a line.
	t := op.Offset(image.Pt(leftW, 0)).Push(gtx.Ops)
	pgtx := gtx
	pgtx.Constraints = layout.Exact(image.Pt(panelW, size.Y))
	paint.FillShape(gtx.Ops, colorHairline(), clip.Rect{Max: image.Pt(max(gtx.Dp(1), 1), size.Y)}.Op())
	layout.Flex{Axis: layout.Vertical}.Layout(pgtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			h := gtx.Dp(48)
			gtx.Constraints = layout.Exact(image.Pt(gtx.Constraints.Max.X, h))
			paint.FillShape(gtx.Ops, colorHairline(), clip.Rect{Min: image.Pt(0, h-1), Max: image.Pt(gtx.Constraints.Max.X, h)}.Op())
			return layout.Inset{Left: unit.Dp(16), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return vcenter(gtx, oneLine(bold(label(th, 16, colorHeader, post.Name))).Layout)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return vcenter(gtx, c.layoutThreadButtons)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return vcenter(gtx, func(gtx layout.Context) layout.Dimensions {
							return iconButton(gtx, &forumPanelClose, iconClose, colorMuted, colorHeader)
						})
					}),
				)
			})
		}),
		layout.Flexed(1, c.layoutHistory),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(16), Right: unit.Dp(16), Top: unit.Dp(4)}.Layout(gtx, c.layoutJumpBar)
		}),
		layout.Rigid(c.layoutComposer),
	)
	t.Pop()
	return layout.Dimensions{Size: size}, true
}


