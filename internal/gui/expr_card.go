package gui

import (
	"encoding/json"
	"fmt"
	"image"
	"log/slog"
	"strings"
	"sync"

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
)

// An expression card is the small card that clicking an emoji or a sticker
// in a message opens by it, as on Discord: the emoji or sticker large, its
// name, where it is from, and the server it comes from, with a button to
// join it when the user is not in it. Discord's texts that sell Nitro are
// left out: the card says what it would to someone with Nitro. See
// discord-study, docs/02-messages-and-notifications.md §8.

// exprKind is what an expression card shows.
type exprKind int

const (
	exprUnicode exprKind = iota // one of Discord's own emoji
	exprEmoji                   // a server's emoji
	exprSticker
)

// metaExpr marks an emoji in a message's text whose card opens when it is
// clicked: "e|<emoji>" for Discord's own, "c|<id>|<name>|<a>" for a
// server's, a for animated.
const metaExpr = "expr"

// exprGuild is the server an emoji or a sticker is from, as Discord tells
// of it to those not in it.
type exprGuild struct {
	ID          discord.GuildID `json:"id"`
	Name        string          `json:"name"`
	Icon        string          `json:"icon"`
	Description string          `json:"description"`
	Features    []string        `json:"features"`
	// Discord gives the counts under either name, by where the server
	// comes from.
	Members      uint64 `json:"approximate_member_count"`
	Online       uint64 `json:"approximate_presence_count"`
	MembersAlt   uint64 `json:"member_count"`
	OnlineAlt    uint64 `json:"presence_count"`
	discoverable bool
}

func (g *exprGuild) counts() (online, members uint64) {
	return max(g.Online, g.OnlineAlt), max(g.Members, g.MembersAlt)
}

// exprSource is what GET /emojis/{id}/source answers.
type exprSource struct {
	Type        string     `json:"type"`
	Guild       *exprGuild `json:"guild"`
	Application *struct {
		Name string `json:"name"`
	} `json:"application"`
	Pack *struct {
		Name string `json:"name"`
	} `json:"pack"`
}

// exprCard is the open card.
type exprCard struct {
	kind     exprKind
	id       string // the emoji's or the sticker's
	name     string // with the colons for an emoji
	text     string // Discord's own emoji
	picture  string // what is drawn large
	animated bool
	anchor   image.Point

	// What is known of where it is from, filled once loaded.
	loading  bool
	guildID  discord.GuildID
	guild    *exprGuild
	app      string
	pack     string
	packGone bool

	joining        bool
	backdrop, join widget.Clickable
	openGuild      widget.Clickable
	cardTag        bool
	err            string
}

// exprCache keeps what was loaded of each emoji and sticker, as Discord
// asks once.
var exprCache sync.Map // id → *exprCard (the loaded fields only)

// openEmojiCard opens the card of an emoji clicked in a message: spec is
// its metaExpr.
func (c *chatView) openEmojiCard(spec string) {
	f := strings.Split(spec, "|")
	card := &exprCard{anchor: c.pointerAt}
	switch {
	case len(f) == 2 && f[0] == "e":
		card.kind, card.text = exprUnicode, f[1]
		card.name = emojiShortcode(f[1])
		card.picture = twemojiURL(f[1], 96)
	case len(f) == 4 && f[0] == "c":
		card.kind, card.id, card.name, card.animated = exprEmoji, f[1], ":"+f[2]+":", f[3] == "a"
		card.picture = emojiURL(f[1], card.animated, 96)
	default:
		return
	}
	c.expr = card
	if card.kind == exprEmoji {
		c.loadExpr(card)
	}
}

// openStickerCard opens the card of a sticker clicked in a message.
func (c *chatView) openStickerCard(s discord.StickerItem, picture string) {
	card := &exprCard{kind: exprSticker, id: s.ID.String(), name: s.Name, picture: picture, anchor: c.pointerAt}
	c.expr = card
	c.loadExpr(card)
}

// loadExpr finds where the card's emoji or sticker is from.
func (c *chatView) loadExpr(card *exprCard) {
	key := fmt.Sprint(card.kind, card.id)
	if v, ok := exprCache.Load(key); ok {
		done := v.(*exprCard)
		card.guildID, card.guild, card.app, card.pack, card.packGone = done.guildID, done.guild, done.app, done.pack, done.packGone
		return
	}
	if c.demo || c.st == nil {
		return
	}
	card.loading = true
	client := c.st.Client
	inGuild := func(id discord.GuildID) bool {
		_, err := c.st.Cabinet.Guild(id)
		return err == nil
	}
	go func() {
		var got exprCard
		var err error
		switch card.kind {
		case exprEmoji:
			var src exprSource
			src, err = client.RequestJSON[exprSource]("GET", api.Endpoint+"emojis/"+card.id+"/source")
			switch {
			case err != nil:
			case src.Type == "GUILD" && src.Guild != nil:
				got.guildID, got.guild = src.Guild.ID, src.Guild
				got.guild.discoverable = hasFeature(src.Guild.Features, "DISCOVERABLE")
			case src.Type == "APPLICATION" && src.Application != nil:
				got.app = src.Application.Name
			case src.Type == "PACK" && src.Pack != nil:
				got.pack = src.Pack.Name
			}
		case exprSticker:
			var st discord.Sticker
			st, err = client.RequestJSON[discord.Sticker]("GET", api.Endpoint+"stickers/"+card.id)
			switch {
			case err != nil:
			case st.PackID.IsValid():
				var pack struct {
					Name string `json:"name"`
				}
				pack, err = client.RequestJSON[struct {
					Name string `json:"name"`
				}]("GET", api.Endpoint+"sticker-packs/"+st.PackID.String())
				got.pack = pack.Name
				// A pack no longer offered is not found.
				if err != nil {
					got.pack, got.packGone, err = "Discord", true, nil
				}
			case st.GuildID.IsValid():
				got.guildID = st.GuildID
				// The server is asked for when the user is not in it.
				if !inGuild(st.GuildID) {
					var raw json.RawMessage
					raw, err = client.RequestJSON[json.RawMessage]("GET", api.Endpoint+"stickers/"+card.id+"/guild")
					var g exprGuild
					if err == nil && len(raw) > 0 && string(raw) != "null" && json.Unmarshal(raw, &g) == nil && g.ID.IsValid() {
						g.discoverable = true
						got.guild = &g
					}
					// No server given: it is invite-only or gone.
					err = nil
				}
			}
		}
		c.u.post(func() {
			card.loading = false
			if err != nil {
				slog.Warn("failed to load where an emoji or sticker is from", "err", err, "id", card.id)
				return
			}
			card.guildID, card.guild, card.app, card.pack, card.packGone = got.guildID, got.guild, got.app, got.pack, got.packGone
			exprCache.Store(key, &got)
		})
	}()
}

func hasFeature(features []string, f string) bool {
	for _, x := range features {
		if x == f {
			return true
		}
	}
	return false
}

// exprDescription is the line under the name, as Discord writes it to
// someone with Nitro.
func (c *chatView) exprDescription(card *exprCard) string {
	here := c.selChannel != nil && card.guildID.IsValid() && c.selChannel.GuildID == card.guildID
	member := false
	if card.guildID.IsValid() {
		_, err := c.st.Cabinet.Guild(card.guildID)
		member = err == nil
	}
	what := "emoji"
	if card.kind == exprSticker {
		what = "sticker"
	}
	switch {
	case card.kind == exprUnicode:
		return tr("A default emoji. You can use this emoji everywhere on Discord.")
	case card.loading:
		return tr("Loading…")
	case card.app != "":
		return fmt.Sprintf(tr("This emoji is from the %s app."), card.app)
	case card.kind == exprSticker && card.pack != "" && card.packGone:
		return fmt.Sprintf(tr("This is a %s sticker. They are no longer available."), card.pack)
	case card.kind == exprSticker && card.pack != "":
		return fmt.Sprintf(tr("This is a %s sticker."), card.pack)
	case card.pack != "":
		return tr("This emoji is from a pack that is no longer available.")
	case member && here:
		return tr("This " + what + " is from this server. You can use it everywhere.")
	case member:
		return tr("This " + what + " is from one of your servers. Type its name in the chat bar to use it.")
	case card.guild != nil && card.guild.discoverable:
		return tr("Want to use this " + what + " everywhere? Join the server.")
	}
	return tr("This " + what + " is from a server that is either invite-only or unavailable.")
}

// layoutExprCard draws the open card by where it was clicked.
func (c *chatView) layoutExprCard(gtx layout.Context) {
	card := c.expr
	th := c.u.th
	size := gtx.Constraints.Max
	if card.backdrop.Clicked(gtx) {
		c.expr = nil
		return
	}
	if card.openGuild.Clicked(gtx) && card.guildID.IsValid() {
		c.expr = nil
		c.selectGuildIfNot(card.guildID)
		return
	}
	if card.join.Clicked(gtx) && !card.joining && card.guild != nil {
		card.joining = true
		id := card.guild.ID
		go func() {
			err := c.st.Client.FastRequest("PUT", api.EndpointGuilds+id.String()+"/members/@me?lurker=false", httputil.WithJSONBody(map[string]any{}))
			c.u.post(func() {
				card.joining = false
				if err != nil {
					card.err = tr("Could not join the server: ") + err.Error()
					return
				}
				if c.expr == card {
					c.expr = nil
				}
				c.showNotice(fmt.Sprintf(tr("You joined %s."), card.guild.Name))
			})
		}()
	}
	card.backdrop.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Dimensions{Size: size}
	})

	// Where it is from: the server the user is in, or as Discord told.
	var gName, gIcon string
	var online, members uint64
	member := false
	if card.guildID.IsValid() {
		if g, err := c.st.Cabinet.Guild(card.guildID); err == nil {
			member = true
			gName, gIcon = g.Name, cdnSize(g.IconURLWithType(discord.PNGImage))
			online, members = g.ApproximatePresences, g.ApproximateMembers
		}
	}
	if g := card.guild; g != nil && !member {
		gName = g.Name
		if g.Icon != "" {
			gIcon = "https://cdn.discordapp.com/icons/" + g.ID.String() + "/" + g.Icon + ".png?size=64"
		}
		online, members = g.counts()
	}
	showGuild := gName != ""
	canJoin := !member && card.guild != nil && card.guild.discoverable && !c.demo

	margin := gtx.Dp(12)
	cardW := min(gtx.Dp(280), size.X-2*margin)
	cgtx := gtx
	cgtx.Constraints = layout.Constraints{Min: image.Pt(cardW, 0), Max: image.Pt(cardW, size.Y-2*margin)}
	macro := op.Record(gtx.Ops)
	dims := rounded(cgtx, colorPopup, 8, func(gtx layout.Context) layout.Dimensions {
		return layout.UniformInset(unit.Dp(16)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			rows := []layout.FlexChild{
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					px := 48
					if card.kind == exprSticker {
						px = 96
					}
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return c.exprPicture(gtx, card, px)
						}),
						layout.Rigid(layout.Spacer{Width: unit.Dp(12)}.Layout),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
								layout.Rigid(bold(label(th, 15, colorHeader, card.name)).Layout),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return layout.Inset{Top: unit.Dp(4)}.Layout(gtx, label(th, 13, colorMuted, c.exprDescription(card)).Layout)
								}),
							)
						}),
					)
				}),
			}
			if showGuild {
				from := tr("This emoji is from")
				if card.kind == exprSticker {
					from = tr("This sticker is from")
				}
				rows = append(rows,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Top: unit.Dp(14), Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							gtx.Constraints.Min.X = gtx.Constraints.Max.X
							paint.FillShape(gtx.Ops, withAlpha(colorText, 0x20), clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, gtx.Dp(1))}.Op())
							return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, gtx.Dp(1))}
						})
					}),
					layout.Rigid(label(th, 12, colorMuted, from).Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						row := func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Top: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return c.u.picture(gtx, gIcon, 40, colorSidebar, gName, gtx.Dp(12))
									}),
									layout.Rigid(layout.Spacer{Width: unit.Dp(10)}.Layout),
									layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
										ch := []layout.FlexChild{layout.Rigid(oneLine(bold(label(th, 14, colorHeader, gName))).Layout)}
										if members > 0 {
											ch = append(ch, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
												return layout.Inset{Top: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
													return memberCounts(gtx, th, online, members)
												})
											}))
										}
										return layout.Flex{Axis: layout.Vertical}.Layout(gtx, ch...)
									}),
								)
							})
						}
						if !member {
							return row(gtx)
						}
						// The user's own server opens when clicked.
						return card.openGuild.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							pointer.CursorPointer.Add(gtx.Ops)
							return row(gtx)
						})
					}),
				)
			}
			if canJoin {
				rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Top: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return card.join.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							pointer.CursorPointer.Add(gtx.Ops)
							gtx.Constraints.Min.X = gtx.Constraints.Max.X
							text := tr("Join Server")
							if card.joining {
								text = tr("Joining…")
							}
							return rounded(gtx, colorGreenButton, 6, func(gtx layout.Context) layout.Dimensions {
								return layout.Inset{Top: unit.Dp(9), Bottom: unit.Dp(9)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return layout.Center.Layout(gtx, bold(label(th, 14, colorHeader, text)).Layout)
								})
							})
						})
					})
				}))
			}
			if card.err != "" {
				rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Top: unit.Dp(8)}.Layout(gtx, label(th, 12, colorMuted, card.err).Layout)
				}))
			}
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
		})
	})
	call := macro.Stop()
	// Right of what was clicked, or left of it where there is no room, its
	// top by the click, as the small profile.
	gap := gtx.Dp(12)
	x := card.anchor.X + gap
	if x+cardW > size.X-margin {
		x = card.anchor.X - cardW - gap
	}
	y := card.anchor.Y - gtx.Dp(24)
	pos := image.Pt(min(max(x, margin), max(size.X-cardW-margin, margin)), min(max(y, margin), max(size.Y-dims.Size.Y-margin, margin)))
	t := op.Offset(pos).Push(gtx.Ops)
	// Clicks on the card stay on it, under its buttons.
	solid(gtx, &card.cardTag, dims)
	call.Add(gtx.Ops)
	t.Pop()
}

// exprPicture draws the card's emoji or sticker px across.
func (c *chatView) exprPicture(gtx layout.Context, card *exprCard, px int) layout.Dimensions {
	d := gtx.Dp(unit.Dp(px))
	gtx.Constraints = layout.Exact(image.Pt(d, d))
	if card.kind == exprSticker {
		if card.picture == "" {
			return layout.Center.Layout(gtx, label(c.u.th, 12, colorMuted, "Sticker").Layout)
		}
		img := c.u.images.frame(gtx, card.picture, d)
		if img == nil {
			return layout.Dimensions{Size: image.Pt(d, d)}
		}
		return widget.Image{Src: *img, Fit: widget.Contain}.Layout(gtx)
	}
	// Discord's own emoji Twemoji has no picture of, with the font.
	if card.kind == exprUnicode && c.u.images.failed(card.picture, d) {
		return layout.Center.Layout(gtx, label(c.u.th, unit.Sp(float32(d)/gtx.Metric.PxPerSp*0.75), colorHeader, card.text).Layout)
	}
	return c.u.picture(gtx, card.picture, unit.Dp(px), colorT{}, "", 0)
}

var (
	shortcodesOnce sync.Once
	shortcodes     map[string]string
)

// emojiShortcode is Discord's name of one of its own emoji, with the
// colons, or the emoji itself when it has none.
func emojiShortcode(e string) string {
	shortcodesOnce.Do(func() {
		shortcodes = make(map[string]string)
		for _, cat := range emojiCategories {
			for _, entry := range cat.entries {
				emoji, words, _ := strings.Cut(entry, " ")
				name, _, _ := strings.Cut(words, " ")
				if _, ok := shortcodes[emoji]; !ok && name != "" {
					shortcodes[emoji] = ":" + name + ":"
				}
			}
		}
	})
	if n, ok := shortcodes[e]; ok {
		return n
	}
	if n, ok := shortcodes[strings.TrimSuffix(e, "️")]; ok {
		return n
	}
	return e
}
