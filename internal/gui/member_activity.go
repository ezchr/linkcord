package gui

import (
	"fmt"
	"image"
	"strings"

	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"github.com/ayn2op/arikawa/v3/discord"
)

// Discord's ids that its activity rules single out.
const (
	// xboxAppID is Xbox's own application, whose activity is no game.
	xboxAppID discord.AppID = 438122941302046720
	// crunchyrollAppID watches show the episode as their short text.
	crunchyrollAppID discord.AppID = 981509069309354054
	// embeddedActivityFlag marks an Activity launched in a voice channel.
	embeddedActivityFlag discord.ActivityFlags = 1 << 8
	// hangStatusActivity is a voice channel's hang status, never shown.
	hangStatusActivity discord.ActivityType = 6
)

// memberSubtext is the line under a name in the member list, as Discord's
// ActivityStatus builds it: what they do first (the stream, the first
// activity, or the voice channel), "+N" for the rest, then "•" and the
// custom status.
type memberSubtext struct {
	// icon is the glyph of what they do, green; nil for none.
	icon *svgIcon
	// text is what they do; empty when the custom status's text takes
	// the line, which leaves only the icon.
	text string
	// more is how many more things they do, shown as "+more".
	more int
	// moreGreen colors "+N" green, as when the custom status has text.
	moreGreen bool
	// custom is the custom status, shown after "•" when anything precedes it.
	custom *discord.Activity
	// dot is the "•" between what they do and the custom status.
	dot bool
}

// activityShortText is the short text of an activity, as Discord's member
// list and voice rows show it.
func activityShortText(a discord.Activity) string {
	name, details, state := a.Name, a.Details, a.State
	text := name
	if a.Type == discord.StreamingActivity && details != "" {
		text = details
	}
	if t := a.StatusDisplayType; t != nil {
		switch {
		case *t == 0 && name != "":
			text = name
		case *t == 1 && state != "":
			text = state
		case *t == 2 && details != "":
			text = details
		}
	}
	if a.Flags&embeddedActivityFlag != 0 {
		return name
	}
	switch {
	case a.Type == discord.GameActivity:
		return text
	case isSpotify(a) && state != "":
		return strings.ReplaceAll(state, "; ", ", ")
	case a.Type == discord.ListeningActivity:
		return text
	case a.AppID == crunchyrollAppID && details != "":
		return details
	case a.Type == discord.WatchingActivity, a.Type == discord.CompetingActivity, a.Type == discord.StreamingActivity:
		return text
	}
	return ""
}

// isSpotify reports whether a is Spotify's own listening activity.
func isSpotify(a discord.Activity) bool {
	return a.Type == discord.ListeningActivity && a.Name == "Spotify" && a.Party != nil && strings.HasPrefix(a.Party.ID, "spotify:")
}

// activityGlyph is Discord's icon for the kind of an activity.
func activityGlyph(a discord.Activity) *svgIcon {
	if a.Flags&embeddedActivityFlag != 0 {
		return actIconApps
	}
	switch a.Type {
	case discord.GameActivity, discord.CompetingActivity:
		return dcIconGameController
	case discord.ListeningActivity:
		return actIconMusic
	case discord.WatchingActivity, discord.StreamingActivity:
		return actIconTv
	}
	return nil
}

// buildMemberSubtext works out the line under a member's name from their
// presence, whether they stream, the voice channel they are seen in (nil if
// none) and whether they are a bot; ok is false when there is no line.
func buildMemberSubtext(p *discord.Presence, streaming bool, voice *discord.Channel, bot bool) (s memberSubtext, ok bool) {
	var acts []discord.Activity
	if p != nil {
		acts = p.Activities
	}
	for i := range acts {
		if acts[i].Type == discord.CustomActivity {
			if strings.TrimSpace(acts[i].State) != "" || acts[i].Emoji != nil {
				s.custom = &acts[i]
			}
			break
		}
	}
	// The game streamed shows as the stream, not apart.
	streamGame := ""
	if streaming {
		for _, a := range acts {
			if a.Type == discord.GameActivity {
				streamGame = a.Name
				break
			}
		}
	}
	var listed []discord.Activity
	for _, a := range acts {
		if a.Type == discord.CustomActivity || a.Type == hangStatusActivity || streamGame != "" && a.Name == streamGame {
			continue
		}
		dup := false
		for _, b := range listed {
			if a.AppID.IsValid() && a.AppID == b.AppID || a.Name != "" && a.Name == b.Name {
				dup = true
				break
			}
		}
		if !dup {
			listed = append(listed, a)
		}
	}
	inVoice := !streaming && voice != nil
	count := len(listed)
	if streaming || inVoice {
		count++
	}
	if count == 0 && s.custom == nil {
		return s, false
	}
	hideText := s.custom != nil && s.custom.State != ""
	switch {
	case streaming:
		s.icon, s.text = actIconTv, streamGame
		if s.text == "" {
			s.text = tr("Sharing their screen")
		}
	case len(listed) > 0:
		s.icon, s.text = activityGlyph(listed[0]), activityShortText(listed[0])
	case inVoice:
		s.icon, s.text = dcIconVoice, tr("In voice")
		if voice.Type == discord.GuildStageVoice {
			s.text = tr("In a stage")
		}
	}
	// A bot's stream or activity has no glyph; its voice channel keeps it.
	if bot && (streaming || len(listed) > 0) {
		s.icon = nil
	}
	if hideText {
		s.text = ""
	}
	if count > 1 && !bot {
		s.more, s.moreGreen = count-1, hideText
	}
	s.dot = s.custom != nil && count > 0
	return s, true
}

// memberSubtext is the line under a member's name in the server guildID.
func (c *chatView) memberSubtext(guildID discord.GuildID, u discord.User, p *discord.Presence) (memberSubtext, bool) {
	// Discord shows nothing of whom the user blocked.
	if !c.demo && c.st.UserIsBlocked(u.ID) {
		return memberSubtext{}, false
	}
	var voice *discord.Channel
	streaming := false
	if guildID.IsValid() {
		if vs, err := c.st.Cabinet.VoiceState(guildID, u.ID); err == nil && vs.ChannelID.IsValid() {
			if ch, err := c.st.Cabinet.Channel(vs.ChannelID); err == nil && c.can(ch.ID, discord.PermissionViewChannel) {
				voice = ch
				streaming = vs.SelfStream
			}
		}
	}
	return buildMemberSubtext(p, streaming, voice, u.Bot)
}

// layoutMemberSubtext draws the line under a name: the green glyph of what
// they do, its text, "+N", "•" and the custom status, its emoji 14 high.
func (c *chatView) layoutMemberSubtext(gtx layout.Context, s memberSubtext) layout.Dimensions {
	th := c.u.th
	var children []layout.FlexChild
	gap := func(w unit.Dp) {
		if len(children) > 0 {
			children = append(children, layout.Rigid(layout.Spacer{Width: w}.Layout))
		}
	}
	if s.icon != nil {
		ic := s.icon
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return ic.Layout(gtx, 12, colorGreen) }))
	}
	if s.text != "" {
		gap(4)
		flex := layout.Rigid
		if s.custom == nil {
			flex = func(w layout.Widget) layout.FlexChild { return layout.Flexed(1, w) }
		}
		children = append(children, flex(oneLine(label(th, 12, colorMuted, s.text)).Layout))
	}
	if s.more > 0 {
		gap(1)
		if s.text != "" {
			gap(3)
		}
		col := colorMuted
		if s.moreGreen {
			col = colorGreen
		}
		children = append(children, layout.Rigid(label(th, 12, col, fmt.Sprintf("+%d", s.more)).Layout))
	}
	if s.dot {
		gap(4)
		children = append(children, layout.Rigid(label(th, 12, colorMuted, "•").Layout))
	}
	if cs := s.custom; cs != nil {
		if cs.Emoji != nil {
			gap(4)
			e := *cs.Emoji
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return c.layoutEmoji(gtx, e, 14) }))
		}
		if cs.State != "" {
			gap(4)
			children = append(children, layout.Flexed(1, oneLine(label(th, 12, colorMuted, strings.TrimSpace(cs.State))).Layout))
		}
	}
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx, children...)
}

// voiceGame is the game Discord marks beside someone in a voice channel:
// their first game with an application, not launched in the channel and
// not Xbox's, reported by one of their sessions.
func voiceGame(p *discord.Presence) *discord.Activity {
	if p == nil {
		return nil
	}
	for i, a := range p.Activities {
		if a.AppID.IsValid() && a.Type == discord.GameActivity && a.Flags&embeddedActivityFlag == 0 && a.AppID != xboxAppID {
			if a.SessionID == "" {
				return nil
			}
			return &p.Activities[i]
		}
	}
	return nil
}

// voiceEmbedded is the Activity someone runs in a voice channel, if any.
func voiceEmbedded(p *discord.Presence) *discord.Activity {
	if p == nil {
		return nil
	}
	for i, a := range p.Activities {
		if a.Flags&embeddedActivityFlag != 0 {
			return &p.Activities[i]
		}
	}
	return nil
}

// layoutVoiceApps is the Apps glyph Discord shows in a voice row, among
// the marks before LIVE, for someone running an Activity in the channel.
func (c *chatView) layoutVoiceApps(gtx layout.Context, guildID discord.GuildID, id discord.UserID, col colorT) layout.Dimensions {
	if voiceEmbedded(c.presence(guildID, id)) == nil {
		return layout.Dimensions{}
	}
	return layout.Inset{Left: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return actIconApps.Layout(gtx, 16, col) })
}

// layoutVoiceGame is the game's own icon Discord shows at the end of a
// voice row, apart from the other marks, for someone playing: 16 square
// with rounded corners.
func (c *chatView) layoutVoiceGame(gtx layout.Context, guildID discord.GuildID, id discord.UserID, col colorT) layout.Dimensions {
	g := voiceGame(c.presence(guildID, id))
	if g == nil {
		return layout.Dimensions{}
	}
	app, name := g.AppID, g.Name
	return layout.Inset{Left: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		if url := c.appIconURL(app); url != "" {
			return c.u.picture(gtx, url, 16, colorSidebar, name, gtx.Dp(4))
		}
		px := gtx.Dp(16)
		defer clip.UniformRRect(image.Rectangle{Max: image.Pt(px, px)}, gtx.Dp(4)).Push(gtx.Ops).Pop()
		return dcIconGameController.Layout(gtx, 16, col)
	})
}
