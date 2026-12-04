package gui

import (
	"gioui.org/layout"
	"gioui.org/unit"
	"github.com/ayn2op/arikawa/v3/discord"
)

// voiceStateIcons are the mute and deafen icons of a voice state, as on
// Discord, Discord's own icons: gray when the person did it themselves, red
// when the server did. Deafened, they show both: the microphone, which
// deafening mutes, and the headset.
func voiceStateIcons(gtx layout.Context, vs discord.VoiceState, size unit.Dp) layout.Dimensions {
	type mark struct {
		ic  *svgIcon
		col colorT
	}
	var marks []mark
	switch {
	case vs.Mute:
		marks = append(marks, mark{dcIconStateMuted, colorRed})
	case vs.SelfMute || vs.SelfDeaf:
		marks = append(marks, mark{dcIconStateMuted, colorMuted})
	}
	switch {
	case vs.Deaf:
		marks = append(marks, mark{dcIconStateDeafened, colorRed})
	case vs.SelfDeaf:
		marks = append(marks, mark{dcIconStateDeafened, colorMuted})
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
