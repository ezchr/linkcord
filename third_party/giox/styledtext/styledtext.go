// Package styledtext provides rendering of text containing multiple fonts and styles.
package styledtext

import (
	"image"
	"image/color"
	"unicode/utf8"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"golang.org/x/image/math/fixed"
)

// SpanStyle describes the appearance of a span of styled text.
type SpanStyle struct {
	Font    font.Font
	Size    unit.Sp
	Color   color.NRGBA
	Content string
	// Background, if not transparent, is drawn under the span, rounded and
	// a little wider, as a mention's.
	Background color.NRGBA

	idx int
	// rune is where the content starts in the content of the span that
	// TextStyle.Styles has, in runes, once the span is broken across lines.
	rune int
}

// Caret is a place between two runes of a span laid out: X pixels from the
// left of its piece, after Rune runes of the span's content.
type Caret struct {
	X, Rune int
}

// SpanPiece is the part of a span laid out on one line, for selecting text.
type SpanPiece struct {
	// Index is the span's index in TextStyle.Styles.
	Index int
	// Rect is where the piece is, as tall as its line.
	Rect image.Rectangle
	// Carets are the places between its runes, the first at its left.
	Carets []Caret
}

// spanShape describes the text shaping of a single span.
type spanShape struct {
	offset image.Point
	call   op.CallOp
	size   image.Point
	ascent int
	idx    int
	carets []Caret
}

// Layout renders the span using the provided text shaping.
func (ss SpanStyle) Layout(gtx layout.Context, shape spanShape) layout.Dimensions {
	if ss.Background.A > 0 {
		pad := gtx.Dp(2)
		r := image.Rectangle{Min: image.Pt(-pad, 0), Max: image.Pt(shape.size.X+pad, shape.size.Y)}.Add(shape.offset)
		paint.FillShape(gtx.Ops, ss.Background, clip.UniformRRect(r, gtx.Dp(3)).Op(gtx.Ops))
	}
	paint.ColorOp{Color: ss.Color}.Add(gtx.Ops)
	defer op.Offset(shape.offset).Push(gtx.Ops).Pop()
	shape.call.Add(gtx.Ops)
	return layout.Dimensions{Size: shape.size}
}

// WrapPolicy defines line wrapping policies for styledtext. Due to complexities
// of the styledtext implementation, there are fewer options available than in
// [gioui.org/text.WrapPolicy].
type WrapPolicy uint8

const (
	// WrapWords implements behavior like [gioui.org/text/.WrapWords]. This is the default,
	// as it prevents words from being split across lines.
	WrapWords WrapPolicy = iota
	// WrapWords implements behavior like [gioui.org/text/.WrapGraphemes]. This often gives
	// unpleasant results, as it will choose to split words across lines whenever it can. Some
	// use-cases may still want this, however.
	WrapGraphemes
)

func (s WrapPolicy) textPolicy() text.WrapPolicy {
	switch s {
	case WrapWords:
		return text.WrapWords
	default:
		return text.WrapGraphemes
	}
}

// TextStyle presents rich text.
type TextStyle struct {
	Styles     []SpanStyle
	Alignment  text.Alignment
	WrapPolicy WrapPolicy
	// LineHeight controls the distance between the baselines of lines of text.
	// If zero, a sensible default will be used.
	LineHeight unit.Sp
	// LineHeightScale applies a scaling factor to the LineHeight. If zero, a
	// sensible default will be used.
	LineHeightScale float32
	// Pieces, if not nil, is given where every piece of every span is laid
	// out, and where its runes are.
	Pieces *[]SpanPiece

	*text.Shaper
}

// Text constructs a TextStyle.
func Text(shaper *text.Shaper, styles ...SpanStyle) TextStyle {
	return TextStyle{
		Styles: styles,
		Shaper: shaper,
	}
}

type spanResults struct {
	call             op.CallOp
	width            int
	height           int
	ascent           int
	runes            int
	multiLine        bool
	endedWithNewline bool
	carets           []Caret
}

func (t TextStyle) iterateSpan(gtx layout.Context, maxWidth int, span SpanStyle, truncate bool) (op.CallOp, textIterator) {
	var glyphs [32]text.Glyph
	maxLines := 0
	if truncate {
		maxLines = 1
	}
	lineHeight := fixed.I(gtx.Sp(t.LineHeight))
	// shape the text of the current span
	macro := op.Record(gtx.Ops)
	paint.ColorOp{Color: span.Color}.Add(gtx.Ops)
	t.Shaper.LayoutString(text.Parameters{
		Font:            span.Font,
		PxPerEm:         fixed.I(gtx.Sp(span.Size)),
		MaxLines:        maxLines,
		MaxWidth:        maxWidth,
		Truncator:       "\u200b", // Unicode zero-width space.
		Locale:          gtx.Locale,
		WrapPolicy:      t.WrapPolicy.textPolicy(),
		LineHeight:      lineHeight,
		LineHeightScale: t.LineHeightScale,
	}, span.Content)
	ti := textIterator{
		viewport: image.Rectangle{Max: gtx.Constraints.Max},
		maxLines: 1,
		color:    span.Color,
		collect:  t.Pieces != nil,
	}

	line := glyphs[:0]
	for g, ok := t.Shaper.NextGlyph(); ok; g, ok = t.Shaper.NextGlyph() {
		line, ok = ti.paintGlyph(gtx, t.Shaper, g, line)
		if !ok {
			break
		}
	}
	return macro.Stop(), ti
}

func (t TextStyle) layoutSpan(gtx layout.Context, maxWidth int, span SpanStyle) spanResults {
	call, ti := t.iterateSpan(gtx, maxWidth, span, true)
	runesDisplayed := ti.runes
	multiLine := runesDisplayed < utf8.RuneCountInString(span.Content)
	endedWithNewline := ti.hasNewline
	if multiLine {
		var i int
		for i = 0; i < runesDisplayed; {
			_, sz := utf8.DecodeRuneInString(span.Content[i:])
			i += sz
		}
		firstTruncatedRune, _ := utf8.DecodeRuneInString(span.Content[i:])
		if firstTruncatedRune == '\n' {
			endedWithNewline = true
			runesDisplayed++
		} else if runesDisplayed == 0 && t.WrapPolicy == WrapWords {
			// If we're only wrapping on word boundaries, we failed to display any runes whatsoever,
			// and it wasn't due to a hard newline, we need to line-wrap without truncation to discover
			// the word that doesn't fit on the line.
			// A word longer than the room left, such as a link, breaks at
			// the edge, as browsers break long words, rather than running
			// past it.
			g := t
			g.WrapPolicy = WrapGraphemes
			call, ti = g.iterateSpan(gtx, maxWidth, span, true)
			if ti.runes == 0 {
				call, ti = t.iterateSpan(gtx, maxWidth, span, false)
			}
			runesDisplayed = ti.runes
			multiLine = runesDisplayed < utf8.RuneCountInString(span.Content)
			endedWithNewline = ti.hasNewline
		}
	}
	var carets []Caret
	if t.Pieces != nil {
		// Runes in the content of the span, which they are counted from.
		carets = append(carets, Caret{Rune: span.rune})
		for _, c := range ti.carets {
			if c.Rune <= runesDisplayed {
				carets = append(carets, Caret{X: c.X, Rune: span.rune + c.Rune})
			}
		}
	}
	return spanResults{
		call:             call,
		width:            ti.bounds.Dx(),
		height:           ti.bounds.Dy(),
		ascent:           ti.baseline,
		runes:            runesDisplayed,
		multiLine:        multiLine,
		endedWithNewline: endedWithNewline,
		carets:           carets,
	}
}

// Layout renders the TextStyle.
//
// The spanFn function, if not nil, gets called for each span after it has been
// drawn, with the offset set to the span's top left corner. This can be used to
// set up input handling, for example.
//
// The context's maximum constraint is set to the span's dimensions, while the
// dims argument additionally provides the text's baseline. The idx argument is
// the span's index in TextStyle.Styles. The function may get called multiple
// times with the same index if a span has to be broken across multiple lines.
func (t TextStyle) Layout(gtx layout.Context, spanFn func(gtx layout.Context, idx int, dims layout.Dimensions)) layout.Dimensions {
	spans := make([]SpanStyle, len(t.Styles))
	copy(spans, t.Styles)
	for i := range spans {
		spans[i].idx = i
	}

	// Compute the effective line height following the same logic as
	// text.Shaper.layoutParagraph: use LineHeight if set, otherwise
	// fall back to the largest span size, then scale by LineHeightScale
	// (defaulting to 1.2 if zero).
	lineHeightScale := t.LineHeightScale
	lineHeightPx := gtx.Sp(t.LineHeight)
	if lineHeightScale == 0 {
		lineHeightScale = 1.2
	}

	var (
		lineDims       image.Point
		lineAscent     int
		lineDescent    int
		overallSize    image.Point
		lineShapes     []spanShape
		lineStartIndex int
	)

	for i := 0; i < len(spans); i++ {
		// grab the next span
		span := spans[i]

		// constrain the width of the line to the remaining space
		maxWidth := gtx.Constraints.Max.X - lineDims.X

		res := t.layoutSpan(gtx, maxWidth, span)

		// forceToNextLine handles the case in which the first segment of the new span does not fit
		// AND there is already content on the current line. If there is no content on the line,
		// we should display the content that doesn't fit anyway, as it won't fit on the next
		// line either.
		forceToNextLine := lineDims.X > 0 && res.width > maxWidth

		if !forceToNextLine {
			// store the text shaping results for the line
			lineShapes = append(lineShapes, spanShape{
				offset: image.Point{X: lineDims.X},
				size:   image.Point{X: res.width, Y: res.height},
				call:   res.call,
				ascent: res.ascent,
				idx:    span.idx,
				carets: res.carets,
			})
			// update the dimensions of the current line
			lineDims.X += res.width
			if lineDims.Y < res.height {
				lineDims.Y = res.height
			}
			if lineAscent < res.ascent {
				lineAscent = res.ascent
			}
			// The spans of a line share its baseline: the line is as tall
			// as the highest ascent and the deepest descent.
			if d := res.height - res.ascent; lineDescent < d {
				lineDescent = d
			}
			if lineDims.Y < lineAscent+lineDescent {
				lineDims.Y = lineAscent + lineDescent
			}

			// update the width of the overall text
			if overallSize.X < lineDims.X {
				overallSize.X = lineDims.X
			}

		}

		// if we are breaking the current span across lines or we are on the
		// last span, lay out all of the spans for the line.
		if res.multiLine || res.endedWithNewline || i == len(spans)-1 || forceToNextLine {
			// When we have lineHeight set, use it as the line height.
			// Otherwise, use the largest span size, then scale by LineHeightScale.
			effectiveLineHeight := lineDims.Y
			if t.LineHeight != 0 {
				effectiveLineHeight = lineHeightPx
			}
			effectiveLineHeight = int(float32(effectiveLineHeight) * lineHeightScale)
			// A line with something taller than the height asked for, as a
			// picture, is not cut; one shorter has the room left above and
			// below it, as CSS's line-height.
			lead := 0
			if t.LineHeight != 0 {
				if effectiveLineHeight < lineDims.Y {
					effectiveLineHeight = lineDims.Y
				}
				lead = (effectiveLineHeight - lineDims.Y) / 2
			}
			lineMacro := op.Record(gtx.Ops)
			for i, shape := range lineShapes {
				// lay out this span
				span = spans[i+lineStartIndex]
				// On the line's baseline, as browsers put text of
				// different sizes.
				shape.offset.Y = overallSize.Y + lead + lineAscent - shape.ascent
				span.Layout(gtx, shape)

				if spanFn == nil {
					continue
				}
				offStack := op.Offset(shape.offset).Push(gtx.Ops)
				fnGtx := gtx
				fnGtx.Constraints.Min = image.Point{}
				fnGtx.Constraints.Max = shape.size
				spanFn(fnGtx, span.idx, layout.Dimensions{Size: shape.size, Baseline: shape.ascent})
				offStack.Pop()
			}
			lineCall := lineMacro.Stop()

			// Compute padding to align line. If the line is longer than can be displayed then padding is implicitly
			// limited to zero.
			finalShape := lineShapes[len(lineShapes)-1]
			lineWidth := finalShape.offset.X + finalShape.size.X
			var pad int
			if lineWidth < gtx.Constraints.Max.X {
				switch t.Alignment {
				case text.Start:
					pad = 0
				case text.Middle:
					pad = (gtx.Constraints.Max.X - lineWidth) / 2
				case text.End:
					pad = gtx.Constraints.Max.X - lineWidth
				}
			}

			stack := op.Offset(image.Pt(pad, 0)).Push(gtx.Ops)
			lineCall.Add(gtx.Ops)
			stack.Pop()

			if t.Pieces != nil {
				for _, shape := range lineShapes {
					x := pad + shape.offset.X
					*t.Pieces = append(*t.Pieces, SpanPiece{
						Index:  shape.idx,
						Rect:   image.Rect(x, overallSize.Y, x+shape.size.X, overallSize.Y+effectiveLineHeight),
						Carets: shape.carets,
					})
				}
			}

			// reset line shaping data and update overall vertical dimensions
			lineShapes = lineShapes[:0]
			overallSize.Y += effectiveLineHeight
			lineDims = image.Point{}
			lineAscent = 0
			lineDescent = 0
		}

		// if the current span breaks across lines
		if res.multiLine && !forceToNextLine {
			// mark where the next line to be laid out starts
			lineStartIndex = i + 1

			// ensure the spans slice has room for another span
			spans = append(spans, SpanStyle{})
			// shift existing spans further
			for k := len(spans) - 1; k > i+1; k-- {
				spans[k] = spans[k-1]
			}
			// synthesize and insert a new span
			byteLen := 0
			for i := 0; i < res.runes; i++ {
				_, n := utf8.DecodeRuneInString(span.Content[byteLen:])
				byteLen += n
			}
			span.Content = span.Content[byteLen:]
			span.rune += res.runes
			spans[i+1] = span
		} else if forceToNextLine {
			// mark where the next line to be laid out starts
			lineStartIndex = i
			i--
		} else if res.endedWithNewline {
			// mark where the next line to be laid out starts
			lineStartIndex = i + 1
		}
	}

	return layout.Dimensions{Size: gtx.Constraints.Constrain(overallSize)}
}
