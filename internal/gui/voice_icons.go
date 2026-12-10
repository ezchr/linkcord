package gui

import (
	"image"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget/material"
	"github.com/ayn2op/arikawa/v3/discord"
)

// voiceStateIcons are the mute and deafen icons of a voice state on a tile
// of the call, as on Discord: white when the person did it themselves, red
// with the Deny icons when the server did. Deafened, they show both: the
// microphone, which deafening mutes, and the headset.
func voiceStateIcons(gtx layout.Context, vs discord.VoiceState, size unit.Dp) layout.Dimensions {
	type mark struct {
		ic  *svgIcon
		col colorT
	}
	var marks []mark
	// As in the channel list and Discord's call: what the server did in
	// red with its Deny icons, what the user did in white.
	switch {
	case vs.Mute:
		marks = append(marks, mark{dcIconMicrophoneDeny, colorRed})
	case vs.SelfMute || vs.SelfDeaf || vs.Suppress:
		marks = append(marks, mark{dcIconStateMuted, colorHeader})
	}
	switch {
	case vs.Deaf:
		marks = append(marks, mark{dcIconHeadphonesDeny, colorRed})
	case vs.SelfDeaf:
		marks = append(marks, mark{dcIconStateDeafened, colorHeader})
	}
	var children []layout.FlexChild
	for i, m := range marks {
		if i > 0 {
			children = append(children, layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout))
		}
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return m.ic.Layout(gtx, size, m.col)
		}))
	}
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx, children...)
}

// Discord's icons of who the server muted or deafened: the microphone and
// the headset with a no-entry sign (MicrophoneDenyIcon, HeadphonesDenyIcon).
var (
	dcIconMicrophoneDeny = &svgIcon{paths: []svgPath{
		{d: "M21.76.83a5.02 5.02 0 0 1 .78 7.7 5 5 0 0 1-7.07 0 5.02 5.02 0 0 1 0-7.07 5 5 0 0 1 6.29-.63Zm-4.88 2.05a3 3 0 0 1 3.41-.59l-4 4a3 3 0 0 1 .59-3.41Zm4.83.83-4 4a3 3 0 0 0 4-4Z", evenOdd: true},
		{d: "M12 2c.33 0 .51.35.4.66a6.99 6.99 0 0 0 3.04 8.37c.2.12.31.37.21.6A4 4 0 0 1 8 10V6a4 4 0 0 1 4-4Z"},
		{d: "M17.55 12.29c.1-.23.33-.37.58-.34.29.03.58.05.87.05h.04c.35 0 .63.32.51.65A8 8 0 0 1 13 17.94V20h2a1 1 0 1 1 0 2H9a1 1 0 1 1 0-2h2v-2.06A8 8 0 0 1 4 10a1 1 0 0 1 2 0 6 6 0 0 0 11.55 2.29Z"},
	}}
	dcIconHeadphonesDeny = &svgIcon{paths: []svgPath{
		{d: "M21.76.83a5.02 5.02 0 0 1 .78 7.7 5 5 0 0 1-7.07 0 5.02 5.02 0 0 1 0-7.07 5 5 0 0 1 6.29-.63Zm-4.88 2.05a3 3 0 0 1 3.41-.59l-4 4a3 3 0 0 1 .59-3.41Zm4.83.83-4 4a3 3 0 0 0 4-4Z", evenOdd: true},
		{d: "M12.38 1c.38.02.58.45.4.78-.15.3-.3.62-.4.95A.4.4 0 0 1 12 3a9 9 0 0 0-8.95 10h1.87a5 5 0 0 1 4.1 2.13l1.37 1.97a3.1 3.1 0 0 1-.17 3.78 2.85 2.85 0 0 1-3.55.74 11 11 0 0 1 5.71-20.61ZM22.22 11.22c.34-.18.76.02.77.4L23 12a11 11 0 0 1-5.67 9.62c-1.27.71-2.73.23-3.55-.74a3.1 3.1 0 0 1-.17-3.78l1.38-1.97a5 5 0 0 1 4.1-2.13h1.86c.03-.33.05-.66.05-1a.4.4 0 0 1 .27-.38c.33-.1.65-.25.95-.4Z"},
	}}
)

// voiceListIcons are the icons after the name of someone in a voice channel
// of the channel list, as Discord's: the microphone if they or the server
// muted them, or they may not speak, and the headset if deafened. What the
// server did is its red icon with a no-entry sign; what they did is crossed
// out, in col. Deafened alone shows only the headset.
func voiceListIcons(gtx layout.Context, vs discord.VoiceState, col colorT) layout.Dimensions {
	type mark struct {
		ic  *svgIcon
		col colorT
	}
	var marks []mark
	switch {
	case vs.Mute:
		marks = append(marks, mark{dcIconMicrophoneDeny, colorRed})
	case vs.SelfMute || vs.Suppress:
		marks = append(marks, mark{dcIconStateMuted, col})
	}
	switch {
	case vs.Deaf:
		marks = append(marks, mark{dcIconHeadphonesDeny, colorRed})
	case vs.SelfDeaf:
		marks = append(marks, mark{dcIconStateDeafened, col})
	}
	var children []layout.FlexChild
	for _, m := range marks {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return m.ic.Layout(gtx, 16, m.col)
			})
		}))
	}
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx, children...)
}

// livePill is Discord's LIVE of who shares their screen, in the channel
// list and the card of their stream: 16 high, round at the ends, white on
// red.
func livePill(gtx layout.Context, th *material.Theme) layout.Dimensions {
	h := gtx.Dp(16)
	macro := op.Record(gtx.Ops)
	lgtx := gtx
	lgtx.Constraints = layout.Constraints{Max: image.Pt(gtx.Constraints.Max.X, h)}
	txt := bold(label(th, 12, colorHeader, "LIVE"))
	txt.MaxLines = 1
	tdims := txt.Layout(lgtx)
	call := macro.Stop()
	pad := gtx.Dp(6)
	size := image.Pt(tdims.Size.X+2*pad, h)
	paint.FillShape(gtx.Ops, rgb(0xd22d39), clip.UniformRRect(image.Rectangle{Max: size}, h/2).Op(gtx.Ops))
	t := op.Offset(image.Pt(pad, (h-tdims.Size.Y)/2)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	t.Pop()
	return layout.Dimensions{Size: size, Baseline: tdims.Baseline}
}
