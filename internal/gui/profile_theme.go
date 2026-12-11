package gui

import (
	"image"
	"math"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
)

// A profile with its own two colors is drawn in Discord's custom profile
// theme: in its dark theme, or in its light one where the top color is light
// (study, module 543699: getDarkness(primary) > 0.5 is dark). Inside it the
// text is black or white at 96%, the muted text at 76%, and the surfaces are
// tinted with the theme's base color, the lighter color at full saturation
// and 90% lightness for a light theme, the darker one at 5% for a dark one
// (module 345815).

// profileThemed reports whether p's profile has its own colors, and whether
// they make it a light one.
func (p *profileView) profileThemed() (themed, light bool) {
	top, _, ok := p.data.themeFrame(p.guildID)
	return ok, ok && profileLight(top)
}

// themeBase is a theme's base color, which Discord mixes into its surfaces:
// for a light theme the lighter of the two colors, for a dark one the darker,
// fully saturated.
func themeBase(top, bottom colorT, light bool) colorT {
	lighter, darker := top, bottom
	if luminance(bottom) > luminance(top) {
		lighter, darker = bottom, top
	}
	if light {
		return hsl{h: toHSL(lighter).h, s: 1, l: 0.9}.rgb()
	}
	return hsl{h: toHSL(darker).h, s: 1, l: 0.05}.rgb()
}

// themeTextTint is the color Discord mixes into a theme's headings: for a
// light theme the darker color, darkened, for a dark one the lighter,
// lightened; blues and purples a little less.
func themeTextTint(top, bottom colorT, light bool) colorT {
	lighter, darker := top, bottom
	if luminance(bottom) > luminance(top) {
		lighter, darker = bottom, top
	}
	if h := toHSL(darker).h; h == 0 || math.IsNaN(h) {
		darker = lighter
	}
	c := lighter
	if light {
		c = darker
	}
	h := toHSL(c).h
	l := 0.95
	switch {
	case light && h >= 200 && h <= 300:
		l = 0.25
	case light:
		l = 0.15
	case h >= 200 && h <= 300:
		l = 0.8
	}
	return hsl{h: h, s: 1, l: l}.rgb()
}

// themeModalColor is the background of a themed full profile, Discord's
// --profile-gradient-modal-background-color: the two colors mixed half and
// half, kept dark, or light for a light theme (module 543699, v2).
func themeModalColor(top, bottom colorT, light bool) colorT {
	c := toHSL(mixSRGB(top, bottom, 0.5))
	l := math.Round(c.l*100) / 100
	if light {
		c.l = min(max(l, 0.8), 1)
	} else {
		c.l = min(max(l, 0), 0.1)
	}
	return c.rgb()
}

// profileColors are the interface's colors as a themed profile shows them,
// to stand in for Linkcord's own while it is drawn, or nil for a profile
// without colors. The text is Discord's black or white at 96% and 76% over
// the card, mixed here over its top color as Gio blends in linear light;
// the headings are --text-strong with a fifth of the theme's text tint. A
// light profile also turns the menus, buttons and fields light, as
// Discord's light theme.
func (c *chatView) profileColors(p *profileView) map[*colorT]colorT {
	themed, light := p.profileThemed()
	if !themed {
		return nil
	}
	top, bottom, _ := p.data.themeFrame(p.guildID)
	inner, _, _ := p.data.themeColors(p.guildID)
	tint := themeTextTint(top, bottom, light)
	ink := rgb(0xffffff)
	strong := rgb(0xfbfbfb)
	if light {
		ink = rgb(0x000000)
		// --neutral-76.
		strong = rgb(0x28282d)
	}
	set := map[*colorT]colorT{
		&colorHeader:  mixSRGB(strong, tint, 0.2),
		&colorText:    mixSRGB(inner, ink, 0.96),
		&colorMuted:   mixSRGB(inner, ink, 0.76),
		&colorChannel: mixSRGB(inner, ink, 0.88),
	}
	if !light {
		return set
	}
	base := themeBase(top, bottom, true)
	// --background-surface-higher: white with a third of the base color.
	menu := mixSRGB(rgb(0xffffff), base, 1.0/3)
	modal := themeModalColor(top, bottom, true)
	set[&colorMenu] = menu
	set[&colorHover] = mixSRGB(menu, profileGray, 0.16)
	set[&colorSelected] = mixSRGB(menu, profileGray, 0.24)
	set[&colorPopup] = modal
	set[&colorChat] = modal
	set[&colorPanel] = modal
	set[&colorSidebar] = mixSRGB(modal, rgb(0x000000), 0.04)
	set[&colorServers] = mixSRGB(inner, rgb(0x000000), 0.08)
	set[&colorInput] = mixSRGB(menu, rgb(0x000000), 0.04)
	set[&colorCode] = mixSRGB(menu, rgb(0x000000), 0.06)
	// The custom theme's secondary buttons are white at 72%.
	set[&colorSecondaryButton] = mixSRGB(inner, rgb(0xffffff), 0.72)
	// --text-link and the mentions of Discord's light theme.
	set[&colorLink] = rgb(0x006be0)
	set[&colorMention] = rgb(0x2e3c88)
	set[&colorMentionB] = mixSRGB(inner, rgb(0x5d6cf0), 0.24)
	return set
}

// useProfileColors draws what follows in the colors of p's profile, and
// returns what puts Linkcord's own back.
func (c *chatView) useProfileColors(p *profileView) func() {
	set := c.profileColors(p)
	if set == nil {
		return func() {}
	}
	old := make(map[*colorT]colorT, len(set))
	for k, v := range set {
		old[k] = *k
		*k = v
	}
	th := c.u.th
	fg := th.Palette.Fg
	th.Palette.Fg = colorText
	return func() {
		for k, v := range old {
			*k = v
		}
		th.Palette.Fg = fg
	}
}

// layoutThemedModal is the background of a themed full profile, as
// Discord's: its modal color, under its overlay color at 80% fading to 20%
// over the first 300.
func layoutThemedModal(gtx layout.Context, p *profileView, box image.Rectangle, radius int) bool {
	themed, light := p.profileThemed()
	if !themed {
		return false
	}
	top, bottom, _ := p.data.themeFrame(p.guildID)
	modal := themeModalColor(top, bottom, light)
	over := rgb(0x000000)
	if light {
		over = rgb(0xffffff)
	}
	// The overlay color is black or white at 60%.
	from, to := mixSRGB(modal, over, 0.48), mixSRGB(modal, over, 0.12)
	defer clip.UniformRRect(box, radius).Push(gtx.Ops).Pop()
	paint.Fill(gtx.Ops, to)
	end := float32(min(gtx.Dp(300), box.Dy()))
	paint.LinearGradientOp{Stop1: f32.Pt(0, 0), Color1: from, Stop2: f32.Pt(0, end), Color2: to}.Add(gtx.Ops)
	st := clip.Rect{Max: image.Pt(box.Dx(), int(end))}.Push(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	st.Pop()
	return true
}
