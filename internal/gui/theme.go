package gui

import (
	_ "embed"
	"encoding/binary"
	"image/color"
	"slices"

	"gioui.org/widget/material"
)

// Colors of Discord's Darker theme, as its stylesheet sets them (study,
// site-pretty/css, .theme-darker): the server list and channels on
// --background-base-lowest, the chat and members on --background-base-lower,
// embeds and cards on --embed-background, the message box on
// --chat-background-default, the user panel on --background-base-low, and
// its text, muted text, channel names, headings and links.
var (
	colorServers  = rgb(0x121214)
	colorChannels = rgb(0x121214)
	colorSidebar  = rgb(0x1a1a1e)
	colorPanel    = rgb(0x202024)
	colorLink     = rgb(0x4d96ee)
	colorChat     = rgb(0x1a1a1e)
	colorCard     = rgb(0x242429)
	colorInput    = rgb(0x222327)
	colorHover    = rgb(0x222226)
	colorSelected = rgb(0x2c2c30)
	colorText     = rgb(0xefeff1)
	colorMuted    = rgb(0x96979e)
	colorChannel  = rgb(0x81828a)
	colorHeader   = rgb(0xfbfbfb)
	colorAccent   = rgb(0x5865f2)
	colorGreen    = rgb(0x23a55a)
	// colorPositive is Discord's positive green (--text-feedback-positive):
	// the icon of a voice channel with people in it, and how long they have
	// talked.
	colorPositive = rgb(0x5eb479)
	// colorGreenButton is the green of filled buttons, such as Add Friend.
	colorGreenButton = rgb(0x248046)
	// colorBoost is the pink of server boosts, and colorBoostChip the purple
	// of the boost goal's label.
	colorBoost     = rgb(0xff73fa)
	colorBoostChip = rgb(0x5b2d7d)
	// colorSecondaryButton is the gray of secondary and link buttons.
	colorSecondaryButton = rgb(0x4e5058)
	colorYellow          = rgb(0xf0b232)
	colorOffline         = rgb(0x80848e)
	colorPopup           = rgb(0x111214)
	colorMenu            = rgb(0x18181c)
	colorRed             = rgb(0xda373c)
	colorCode            = rgb(0x18181c)
	colorMention         = rgb(0xc9cdfb)
	colorMentionB        = rgb(0x3c4270)
	// colorMentioned marks the messages that mention the user, as Discord's
	// gold.
	colorMentioned = rgb(0xf0b232)
)

type colorT = color.NRGBA

func rgb(c uint32) color.NRGBA {
	return color.NRGBA{R: uint8(c >> 16), G: uint8(c >> 8), B: uint8(c), A: 0xff}
}

// colorEmoji is Noto Color Emoji, whose emoji are pictures, which the text
// shaper draws in color, unlike the vector color glyphs of Segoe UI Emoji.
// It is under the SIL Open Font License; see fonts/OFL.txt. The file kept
// has its space already narrowed by narrowSpace (TestEmojiFontNarrowed):
// embedded as a string it stays in the read-only part of the executable,
// shared with the file, where a []byte was 10 MB of private memory, and
// narrowing it at start copied another 10 MB.
//
//go:embed fonts/NotoColorEmoji.ttf
var colorEmoji string

// Selected Windows fonts cover common scripts, symbols, and mathematical
// alphabets without loading the full system font catalog. Noto supplies emoji.
// Its semibold and bold faces are there for bold text, as Discord's
// browser takes them for the letters gg sans lacks.
var fallbackFonts = []string{"segoeui.ttf", "seguisb.ttf", "segoeuib.ttf"}

// symbolFonts cover symbols and mathematical alphabets, such as the fancy
// letters of names: loaded once some text needs them, as each takes many
// megabytes once read.
var symbolFonts = []string{"seguisym.ttf", "cambria.ttc"}

// cjkFonts are Windows' fonts for Japanese, Korean and Chinese, which the
// fonts above lack: of each group, the first installed is used, the later
// ones for older Windows. They are loaded once some text needs them: read,
// they take hundreds of megabytes.
// The Japanese font also has the Chinese characters most used, which saves
// loading a Chinese one too.
var cjkFonts = []string{"YuGothM.ttc", "meiryo.ttc", "msgothic.ttc"}

// cjkBoldFonts are their bold faces, for bold text such as server tags in
// full-width letters, which Discord's browser draws in Yu Gothic's bold:
// about 40 MB more, loaded with the others. Where none is installed, the
// shaper thickens the regular face's letters instead.
var cjkBoldFonts = []string{"YuGothB.ttc", "meiryob.ttc"}

// koreanFonts are for Hangul, loaded once Korean is shown.
var koreanFonts = []string{"malgun.ttf", "gulim.ttc"}

// koreanBoldFonts are their bold faces.
var koreanBoldFonts = []string{"malgunbd.ttf"}

// scriptFonts are for the scripts Segoe UI lacks, each loaded once its
// text is shown: the first of each group that Windows has.
var scriptFonts = map[uint64][]string{
	needIndic:    {"Nirmala.ttc", "Nirmala.ttf", "mangal.ttf"},
	needThai:     {"LeelawUI.ttf", "leelawad.ttf", "tahoma.ttf"},
	needMyanmar:  {"mmrtext.ttf"},
	needEthiopic: {"ebrima.ttf"},
}

// narrowSpace returns a copy of a font whose space glyph is a quarter of an
// em wide, as in text fonts. Noto Color Emoji has a space as wide as an
// emoji, and the shaper keeps the spaces that follow an emoji in its font,
// which left wide gaps after emoji.
func narrowSpace(font []byte) []byte {
	font = slices.Clone(font)
	be := binary.BigEndian
	table := func(tag string) int {
		if len(font) < 12 {
			return -1
		}
		for i := range int(be.Uint16(font[4:])) {
			rec := 12 + 16*i
			if rec+16 <= len(font) && string(font[rec:rec+4]) == tag {
				return int(be.Uint32(font[rec+8:]))
			}
		}
		return -1
	}
	cmap, head, hhea, hmtx := table("cmap"), table("head"), table("hhea"), table("hmtx")
	if cmap < 0 || head < 0 || hhea < 0 || hmtx < 0 || head+20 > len(font) || hhea+36 > len(font) {
		return font
	}
	// Find the glyph of the space in the format 12 character map.
	spaceGlyph := -1
	for j := range int(be.Uint16(font[cmap+2:])) {
		sub := cmap + int(be.Uint32(font[cmap+4+8*j+4:]))
		if sub+16 > len(font) || be.Uint16(font[sub:]) != 12 {
			continue
		}
		for g := range int(be.Uint32(font[sub+12:])) {
			grp := sub + 16 + 12*g
			if grp+12 > len(font) {
				break
			}
			if start, end := be.Uint32(font[grp:]), be.Uint32(font[grp+4:]); start <= ' ' && ' ' <= end {
				spaceGlyph = int(be.Uint32(font[grp+8:])) + int(' '-start)
			}
		}
	}
	unitsPerEm := int(be.Uint16(font[head+18:]))
	numMetrics := int(be.Uint16(font[hhea+34:]))
	if spaceGlyph < 0 || spaceGlyph >= numMetrics || hmtx+4*spaceGlyph+2 > len(font) {
		return font
	}
	be.PutUint16(font[hmtx+4*spaceGlyph:], uint16(unitsPerEm/4))
	return font
}

// newTheme uses bundled and selected fonts, with full system fallback
// for scripts not covered by the explicit collection.
func newTheme() *material.Theme { return newThemeFont("") }

// newThemeFont is newTheme writing in the font chosen, see newShaper.
func newThemeFont(font string) *material.Theme {
	th := material.NewTheme()
	th.Shaper = newShaper(font)
	th.Palette = material.Palette{
		Fg:         colorText,
		Bg:         colorChat,
		ContrastBg: colorAccent,
		ContrastFg: colorHeader,
	}
	// The typeface stays unset: naming one keeps bold text from falling
	// back to the fonts above.
	th.TextSize = 15
	return th
}
