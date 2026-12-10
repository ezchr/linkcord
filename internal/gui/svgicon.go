package gui

import (
	"image"
	"math"
	"strconv"
	"sync"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
)

// svgIcon is an icon drawn from SVG paths on a 24 by 24 grid, as Discord
// draws its own, in one color at any size.
type svgIcon struct {
	paths []svgPath
	once  sync.Once
	// shapes are the paths read, each a list of closed outlines.
	shapes [][]svgSub
	// mat is a Material icon drawn instead, for the few things of
	// Linkcord's own that Discord has no icon for (see mustIcon).
	mat *widget.Icon
}

// svgPath is the d attribute of an SVG path, and whether it is filled by
// the even-odd rule, which makes holes of the outlines inside others.
type svgPath struct {
	d       string
	evenOdd bool
}

// svgSub is one outline: where it starts and the curves from there, each
// cubic, given by its two control points and its end.
type svgSub struct {
	start f32.Point
	segs  [][3]f32.Point
}

// Layout draws the icon size dp wide and high in col.
func (ic *svgIcon) Layout(gtx layout.Context, size unit.Dp, col colorT) layout.Dimensions {
	return ic.layoutPx(gtx, gtx.Dp(size), col)
}

// layoutPx draws the icon px pixels wide and high in col.
func (ic *svgIcon) layoutPx(gtx layout.Context, px int, col colorT) layout.Dimensions {
	if ic.mat != nil {
		gtx.Constraints = layout.Exact(image.Pt(px, px))
		return ic.mat.Layout(gtx, col)
	}
	ic.once.Do(ic.parse)
	k := float32(px) / 24
	for _, subs := range ic.shapes {
		var p clip.Path
		p.Begin(gtx.Ops)
		for _, s := range subs {
			p.MoveTo(s.start.Mul(k))
			for _, c := range s.segs {
				p.CubeTo(c[0].Mul(k), c[1].Mul(k), c[2].Mul(k))
			}
			p.Close()
		}
		paint.FillShape(gtx.Ops, col, clip.Outline{Path: p.End()}.Op())
	}
	return layout.Dimensions{Size: image.Pt(px, px)}
}

func (ic *svgIcon) parse() {
	for _, p := range ic.paths {
		subs := parseSVGPath(p.d)
		if p.evenOdd {
			evenOdd(subs)
		}
		ic.shapes = append(ic.shapes, subs)
	}
}

// evenOdd turns the outlines so that Gio, which fills by the non-zero
// rule, fills them as the even-odd rule would: each outline inside an odd
// number of others goes the other way round, and makes a hole.
func evenOdd(subs []svgSub) {
	polys := make([][]f32.Point, len(subs))
	for i, s := range subs {
		polys[i] = s.polygon()
	}
	for i := range subs {
		depth := 0
		for j := range subs {
			if i != j && inside(polys[i][0], polys[j]) {
				depth++
			}
		}
		positive := area(polys[i]) > 0
		if positive != (depth%2 == 0) {
			subs[i] = subs[i].reversed()
		}
	}
}

// polygon is the outline as points along it, enough to tell where it is
// and which way it goes.
func (s svgSub) polygon() []f32.Point {
	pts := []f32.Point{s.start}
	from := s.start
	for _, c := range s.segs {
		for t := float32(0.25); t <= 1; t += 0.25 {
			pts = append(pts, cubicAt(from, c[0], c[1], c[2], t))
		}
		from = c[2]
	}
	return pts
}

func (s svgSub) reversed() svgSub {
	if len(s.segs) == 0 {
		return s
	}
	end := s.segs[len(s.segs)-1][2]
	r := svgSub{start: end}
	for i := len(s.segs) - 1; i >= 0; i-- {
		from := s.start
		if i > 0 {
			from = s.segs[i-1][2]
		}
		c := s.segs[i]
		r.segs = append(r.segs, [3]f32.Point{c[1], c[0], from})
	}
	// The outline closes back to its start, which is now the old end.
	if r.segs[len(r.segs)-1][2] != end {
		r.segs = append(r.segs, line(r.segs[len(r.segs)-1][2], end))
	}
	return r
}

func cubicAt(p0, p1, p2, p3 f32.Point, t float32) f32.Point {
	u := 1 - t
	return p0.Mul(u * u * u).Add(p1.Mul(3 * u * u * t)).Add(p2.Mul(3 * u * t * t)).Add(p3.Mul(t * t * t))
}

func area(poly []f32.Point) float32 {
	var a float32
	for i := range poly {
		p, q := poly[i], poly[(i+1)%len(poly)]
		a += p.X*q.Y - q.X*p.Y
	}
	return a / 2
}

func inside(pt f32.Point, poly []f32.Point) bool {
	in := false
	for i, j := 0, len(poly)-1; i < len(poly); j, i = i, i+1 {
		a, b := poly[i], poly[j]
		if (a.Y > pt.Y) != (b.Y > pt.Y) && pt.X < (b.X-a.X)*(pt.Y-a.Y)/(b.Y-a.Y)+a.X {
			in = !in
		}
	}
	return in
}

// line is a straight segment as a cubic curve.
func line(from, to f32.Point) [3]f32.Point {
	return [3]f32.Point{from.Add(to.Sub(from).Mul(1.0 / 3)), from.Add(to.Sub(from).Mul(2.0 / 3)), to}
}

// parseSVGPath reads the commands of an SVG path: moves, lines, curves and
// arcs, absolute and relative, into outlines of cubic curves.
func parseSVGPath(d string) []svgSub {
	var (
		subs     []svgSub
		cur      *svgSub
		pos, beg f32.Point
		lastCtl  f32.Point // the last control point, for S and T
		lastCmd  byte
		i        int
	)
	skip := func() {
		for i < len(d) && (d[i] == ' ' || d[i] == ',' || d[i] == '\n' || d[i] == '\t' || d[i] == '\r') {
			i++
		}
	}
	number := func() (float32, bool) {
		skip()
		j := i
		if j < len(d) && (d[j] == '-' || d[j] == '+') {
			j++
		}
		dot, digits := false, false
		for j < len(d) {
			c := d[j]
			switch {
			case c >= '0' && c <= '9':
				digits = true
			case c == '.' && !dot:
				dot = true
			case (c == 'e' || c == 'E') && digits:
				j++
				if j < len(d) && (d[j] == '-' || d[j] == '+') {
					j++
				}
				for j < len(d) && d[j] >= '0' && d[j] <= '9' {
					j++
				}
				goto done
			default:
				goto done
			}
			j++
		}
	done:
		if !digits {
			return 0, false
		}
		v, err := strconv.ParseFloat(d[i:j], 32)
		if err != nil {
			return 0, false
		}
		i = j
		return float32(v), true
	}
	flag := func() (bool, bool) {
		skip()
		if i < len(d) && (d[i] == '0' || d[i] == '1') {
			i++
			return d[i-1] == '1', true
		}
		return false, false
	}
	point := func(rel bool) (f32.Point, bool) {
		x, ok1 := number()
		y, ok2 := number()
		if !ok1 || !ok2 {
			return f32.Point{}, false
		}
		p := f32.Pt(x, y)
		if rel {
			p = p.Add(pos)
		}
		return p, true
	}
	add := func(c [3]f32.Point) {
		if cur == nil {
			subs = append(subs, svgSub{start: pos})
			cur = &subs[len(subs)-1]
		}
		cur.segs = append(cur.segs, c)
		pos = c[2]
	}
	closeSub := func() {
		if cur != nil && pos != beg {
			add(line(pos, beg))
		}
		cur = nil
		pos = beg
	}
	var cmd byte
	for {
		skip()
		if i >= len(d) {
			break
		}
		if c := d[i]; c >= 'A' && c <= 'z' && c != 'e' && c != 'E' {
			cmd = c
			i++
		} else if cmd == 0 {
			break
		}
		rel := cmd >= 'a'
		switch cmd | 0x20 {
		case 'm':
			p, ok := point(rel)
			if !ok {
				return subs
			}
			if cur != nil {
				closeSub()
			}
			pos, beg = p, p
			// Pairs after a move are lines.
			if rel {
				cmd = 'l'
			} else {
				cmd = 'L'
			}
			lastCmd = 'm'
			continue
		case 'z':
			closeSub()
		case 'l':
			p, ok := point(rel)
			if !ok {
				return subs
			}
			add(line(pos, p))
		case 'h':
			x, ok := number()
			if !ok {
				return subs
			}
			if rel {
				x += pos.X
			}
			add(line(pos, f32.Pt(x, pos.Y)))
		case 'v':
			y, ok := number()
			if !ok {
				return subs
			}
			if rel {
				y += pos.Y
			}
			add(line(pos, f32.Pt(pos.X, y)))
		case 'c':
			c1, ok1 := point(rel)
			c2, ok2 := point(rel)
			p, ok3 := point(rel)
			if !ok1 || !ok2 || !ok3 {
				return subs
			}
			add([3]f32.Point{c1, c2, p})
			lastCtl = c2
		case 's':
			c1 := pos
			if lastCmd == 'c' || lastCmd == 's' {
				c1 = pos.Mul(2).Sub(lastCtl)
			}
			c2, ok1 := point(rel)
			p, ok2 := point(rel)
			if !ok1 || !ok2 {
				return subs
			}
			add([3]f32.Point{c1, c2, p})
			lastCtl = c2
		case 'q':
			q, ok1 := point(rel)
			p, ok2 := point(rel)
			if !ok1 || !ok2 {
				return subs
			}
			add(quad(pos, q, p))
			lastCtl = q
		case 't':
			q := pos
			if lastCmd == 'q' || lastCmd == 't' {
				q = pos.Mul(2).Sub(lastCtl)
			}
			p, ok := point(rel)
			if !ok {
				return subs
			}
			add(quad(pos, q, p))
			lastCtl = q
		case 'a':
			rx, ok1 := number()
			ry, ok2 := number()
			rot, ok3 := number()
			large, ok4 := flag()
			sweep, ok5 := flag()
			p, ok6 := point(rel)
			if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 || !ok6 {
				return subs
			}
			for _, c := range arc(pos, p, rx, ry, rot, large, sweep) {
				add(c)
			}
		default:
			return subs
		}
		lastCmd = cmd | 0x20
	}
	if cur != nil {
		closeSub()
	}
	return subs
}

func quad(from, q, to f32.Point) [3]f32.Point {
	return [3]f32.Point{from.Add(q.Sub(from).Mul(2.0 / 3)), to.Add(q.Sub(to).Mul(2.0 / 3)), to}
}

// arc is an SVG elliptical arc as cubic curves of at most a quarter turn
// each, after the SVG specification's conversion to a center.
func arc(from, to f32.Point, rx, ry, rotDeg float32, large, sweep bool) [][3]f32.Point {
	if from == to {
		return nil
	}
	if rx == 0 || ry == 0 {
		return [][3]f32.Point{line(from, to)}
	}
	x1, y1, x2, y2 := float64(from.X), float64(from.Y), float64(to.X), float64(to.Y)
	rX, rY := math.Abs(float64(rx)), math.Abs(float64(ry))
	phi := float64(rotDeg) * math.Pi / 180
	sin, cos := math.Sincos(phi)
	dx, dy := (x1-x2)/2, (y1-y2)/2
	x1p, y1p := cos*dx+sin*dy, -sin*dx+cos*dy
	// Radii too small for the ends are scaled up, as browsers do.
	if l := x1p*x1p/(rX*rX) + y1p*y1p/(rY*rY); l > 1 {
		s := math.Sqrt(l)
		rX, rY = rX*s, rY*s
	}
	num := rX*rX*rY*rY - rX*rX*y1p*y1p - rY*rY*x1p*x1p
	den := rX*rX*y1p*y1p + rY*rY*x1p*x1p
	co := 0.0
	if den != 0 && num > 0 {
		co = math.Sqrt(num / den)
	}
	if large == sweep {
		co = -co
	}
	cxp, cyp := co*rX*y1p/rY, -co*rY*x1p/rX
	cx, cy := cos*cxp-sin*cyp+(x1+x2)/2, sin*cxp+cos*cyp+(y1+y2)/2
	angle := func(ux, uy, vx, vy float64) float64 {
		a := math.Atan2(ux*vy-uy*vx, ux*vx+uy*vy)
		return a
	}
	t1 := angle(1, 0, (x1p-cxp)/rX, (y1p-cyp)/rY)
	dt := angle((x1p-cxp)/rX, (y1p-cyp)/rY, (-x1p-cxp)/rX, (-y1p-cyp)/rY)
	if !sweep && dt > 0 {
		dt -= 2 * math.Pi
	} else if sweep && dt < 0 {
		dt += 2 * math.Pi
	}
	n := int(math.Ceil(math.Abs(dt) / (math.Pi / 2)))
	n = max(n, 1)
	step := dt / float64(n)
	k := 4.0 / 3 * math.Tan(step/4)
	pt := func(t float64) (float64, float64, float64, float64) {
		st, ct := math.Sincos(t)
		x := cx + rX*ct*cos - rY*st*sin
		y := cy + rX*ct*sin + rY*st*cos
		// The derivative, along the curve.
		ddx := -rX*st*cos - rY*ct*sin
		ddy := -rX*st*sin + rY*ct*cos
		return x, y, ddx, ddy
	}
	var out [][3]f32.Point
	t := t1
	for range n {
		ax, ay, adx, ady := pt(t)
		bx, by, bdx, bdy := pt(t + step)
		out = append(out, [3]f32.Point{
			f32.Pt(float32(ax+k*adx), float32(ay+k*ady)),
			f32.Pt(float32(bx-k*bdx), float32(by-k*bdy)),
			f32.Pt(float32(bx), float32(by)),
		})
		t += step
	}
	// The last point is the end exactly.
	out[len(out)-1][2] = to
	return out
}
