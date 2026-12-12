package ui

import (
	"image"
	"image/color"
	"image/draw"
	"math"
)

// Icon identifies a built-in vector/bitmap icon for 72x72 Stream Deck tiles.
type Icon int

const (
	IconNone Icon = iota
	IconBell
	IconBellOff
	IconPlay
	IconPause
	IconPrev
	IconNext
	IconStop
	IconVolumeUp
	IconVolumeDown
	IconVolumeMute
	IconSun
	IconMoon
	IconClock
	IconTimer
	IconThermometer
	IconWifi
	IconHome
	IconBack
	IconLeft
	IconRight
	IconPlus
	IconMinus
	IconPower
	IconCheck
	IconAlert
)

var iconByName = map[string]Icon{
	"none":        IconNone,
	"bell":        IconBell,
	"bell_off":    IconBellOff,
	"play":        IconPlay,
	"pause":       IconPause,
	"prev":        IconPrev,
	"next":        IconNext,
	"stop":        IconStop,
	"vol_up":      IconVolumeUp,
	"vol_down":    IconVolumeDown,
	"vol_mute":    IconVolumeMute,
	"sun":         IconSun,
	"moon":        IconMoon,
	"clock":       IconClock,
	"timer":       IconTimer,
	"thermometer": IconThermometer,
	"wifi":        IconWifi,
	"home":        IconHome,
	"back":        IconBack,
	"left":        IconLeft,
	"right":       IconRight,
	"plus":        IconPlus,
	"minus":       IconMinus,
	"power":       IconPower,
	"check":       IconCheck,
	"alert":       IconAlert,
}

// ParseIcon maps a string name (case-insensitive) to a built-in Icon.
func ParseIcon(name string) (Icon, bool) {
	if name == "" {
		return IconNone, false
	}
	// Normalize lowercase/underscores without importing strings.
	b := make([]byte, len(name))
	for i := 0; i < len(name); i++ {
		c := name[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		} else if c == '-' || c == ' ' {
			c = '_'
		}
		b[i] = c
	}
	ic, ok := iconByName[string(b)]
	return ic, ok
}

// Fill fills the entire destination image with c.
func Fill(dst *image.RGBA, c color.Color) {
	if dst == nil {
		return
	}
	draw.Draw(dst, dst.Bounds(), &image.Uniform{C: c}, image.Point{}, draw.Src)
}

// FillRect fills rectangle r on dst with c.
func FillRect(dst *image.RGBA, r image.Rectangle, c color.Color) {
	if dst == nil {
		return
	}
	r = r.Intersect(dst.Bounds())
	if r.Empty() {
		return
	}
	draw.Draw(dst, r, &image.Uniform{C: c}, image.Point{}, draw.Src)
}

// FillRoundedRect fills a rounded rectangle with the given corner radius.
func FillRoundedRect(dst *image.RGBA, r image.Rectangle, radius int, c color.Color) {
	if dst == nil {
		return
	}
	r = r.Intersect(dst.Bounds())
	if r.Empty() {
		return
	}
	if radius <= 0 {
		FillRect(dst, r, c)
		return
	}
	if maxR := minInt(r.Dx(), r.Dy()) / 2; radius > maxR {
		radius = maxR
	}

	rgba := color.RGBAModel.Convert(c).(color.RGBA)
	rSq := float64(radius * radius)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if insideRoundedRect(x, y, r, radius, rSq) {
				blendPixel(dst, x, y, rgba)
			}
		}
	}
}

// StrokeRoundedRect draws the outline of a rounded rectangle.
func StrokeRoundedRect(dst *image.RGBA, r image.Rectangle, radius, thickness int, c color.Color) {
	if dst == nil || thickness <= 0 {
		return
	}
	r = r.Intersect(dst.Bounds())
	if r.Empty() {
		return
	}
	if radius < 0 {
		radius = 0
	}
	if maxR := minInt(r.Dx(), r.Dy()) / 2; radius > maxR {
		radius = maxR
	}

	inner := r.Inset(thickness)
	innerR := radius - thickness
	if innerR < 0 {
		innerR = 0
	}
	outerSq := float64(radius * radius)
	innerSq := float64(innerR * innerR)
	rgba := color.RGBAModel.Convert(c).(color.RGBA)

	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if !insideRoundedRect(x, y, r, radius, outerSq) {
				continue
			}
			if !inner.Empty() && insideRoundedRect(x, y, inner, innerR, innerSq) {
				continue
			}
			blendPixel(dst, x, y, rgba)
		}
	}
}

func insideRoundedRect(x, y int, r image.Rectangle, radius int, rSq float64) bool {
	if x < r.Min.X || x >= r.Max.X || y < r.Min.Y || y >= r.Max.Y {
		return false
	}
	if radius <= 0 {
		return true
	}
	var cx, cy float64
	inCorner := false
	switch {
	case x < r.Min.X+radius && y < r.Min.Y+radius:
		cx = float64(r.Min.X + radius)
		cy = float64(r.Min.Y + radius)
		inCorner = true
	case x >= r.Max.X-radius && y < r.Min.Y+radius:
		cx = float64(r.Max.X - radius - 1)
		cy = float64(r.Min.Y + radius)
		inCorner = true
	case x < r.Min.X+radius && y >= r.Max.Y-radius:
		cx = float64(r.Min.X + radius)
		cy = float64(r.Max.Y - radius - 1)
		inCorner = true
	case x >= r.Max.X-radius && y >= r.Max.Y-radius:
		cx = float64(r.Max.X - radius - 1)
		cy = float64(r.Max.Y - radius - 1)
		inCorner = true
	}
	if !inCorner {
		return true
	}
	dx := float64(x) - cx
	dy := float64(y) - cy
	return dx*dx+dy*dy <= rSq+0.5
}

// DrawProgressBar renders a horizontal progress bar inside r.
func DrawProgressBar(dst *image.RGBA, r image.Rectangle, frac float64, bg, fg color.Color) {
	if dst == nil || r.Empty() {
		return
	}
	frac = clamp01(frac)
	radius := r.Dy() / 2
	FillRoundedRect(dst, r, radius, bg)
	if frac <= 0 {
		return
	}
	fillW := int(math.Round(float64(r.Dx()) * frac))
	if fillW <= 0 {
		return
	}
	if fillW > r.Dx() {
		fillW = r.Dx()
	}
	fgRect := image.Rect(r.Min.X, r.Min.Y, r.Min.X+fillW, r.Max.Y)
	FillRoundedRect(dst, fgRect, minInt(radius, fillW/2), fg)
}

// DrawRingProgress draws a circular progress ring centered at (cx, cy) starting
// from 12 o'clock and sweeping clockwise.
func DrawRingProgress(dst *image.RGBA, cx, cy, outerR, innerR int, frac float64, bg, fg color.Color) {
	if dst == nil || outerR <= 0 || innerR >= outerR {
		return
	}
	frac = clamp01(frac)
	bgCol := color.RGBAModel.Convert(bg).(color.RGBA)
	fgCol := color.RGBAModel.Convert(fg).(color.RGBA)

	outerSq := float64(outerR * outerR)
	innerSq := float64(innerR * innerR)
	sweepAngle := frac * 2 * math.Pi

	minX, maxX := cx-outerR, cx+outerR
	minY, maxY := cy-outerR, cy+outerR
	b := dst.Bounds()
	if minX < b.Min.X {
		minX = b.Min.X
	}
	if maxX >= b.Max.X {
		maxX = b.Max.X - 1
	}
	if minY < b.Min.Y {
		minY = b.Min.Y
	}
	if maxY >= b.Max.Y {
		maxY = b.Max.Y - 1
	}

	for y := minY; y <= maxY; y++ {
		dy := float64(y - cy)
		for x := minX; x <= maxX; x++ {
			dx := float64(x - cx)
			distSq := dx*dx + dy*dy
			if distSq > outerSq || distSq < innerSq {
				continue
			}
			// Clockwise angle from 12 o'clock (0, -1).
			ang := math.Atan2(dx, -dy)
			if ang < 0 {
				ang += 2 * math.Pi
			}
			if frac > 0 && ang <= sweepAngle {
				blendPixel(dst, x, y, fgCol)
			} else {
				blendPixel(dst, x, y, bgCol)
			}
		}
	}
}

// DrawSparkline renders a series of normalized or arbitrary values inside r.
func DrawSparkline(dst *image.RGBA, r image.Rectangle, values []float64, lineCol, fillCol color.Color) {
	if dst == nil || len(values) < 2 || r.Dx() < 2 || r.Dy() < 2 {
		return
	}
	r = r.Intersect(dst.Bounds())
	if r.Empty() {
		return
	}

	minV, maxV := values[0], values[0]
	for _, v := range values[1:] {
		if v < minV {
			minV = v
		}
		if v > maxV {
			maxV = v
		}
	}
	span := maxV - minV
	if span < 1e-6 {
		span = 1
		minV -= 0.5
	}

	pts := make([]image.Point, len(values))
	for i, v := range values {
		t := float64(i) / float64(len(values)-1)
		norm := (v - minV) / span
		px := r.Min.X + int(math.Round(t*float64(r.Dx()-1)))
		py := r.Max.Y - 1 - int(math.Round(norm*float64(r.Dy()-1)))
		pts[i] = image.Pt(px, py)
	}

	fillRGBA := color.RGBAModel.Convert(fillCol).(color.RGBA)
	if fillRGBA.A > 0 {
		for i := 0; i < len(pts)-1; i++ {
			p0, p1 := pts[i], pts[i+1]
			if p1.X == p0.X {
				continue
			}
			for x := p0.X; x <= p1.X; x++ {
				u := float64(x-p0.X) / float64(p1.X-p0.X)
				topY := int(math.Round(float64(p0.Y)*(1-u) + float64(p1.Y)*u))
				for y := topY; y < r.Max.Y; y++ {
					blendPixel(dst, x, y, fillRGBA)
				}
			}
		}
	}

	lineRGBA := color.RGBAModel.Convert(lineCol).(color.RGBA)
	for i := 0; i < len(pts)-1; i++ {
		drawThickLine(dst, pts[i].X, pts[i].Y, pts[i+1].X, pts[i+1].Y, 2, lineRGBA)
	}
}

// DrawIcon draws a crisp built-in icon centered and scaled within r.
func DrawIcon(dst *image.RGBA, r image.Rectangle, icon Icon, col color.Color) {
	if dst == nil || icon == IconNone || r.Empty() {
		return
	}
	rgba := color.RGBAModel.Convert(col).(color.RGBA)
	// Map unit coordinates [0..24] into square box inside r.
	side := minInt(r.Dx(), r.Dy())
	if side <= 0 {
		return
	}
	ox := float64(r.Min.X) + float64(r.Dx()-side)/2
	oy := float64(r.Min.Y) + float64(r.Dy()-side)/2
	s := float64(side) / 24.0
	stroke := maxInt(1, int(math.Round(2.0*s)))

	px := func(u float64) int { return int(math.Round(ox + u*s)) }
	py := func(v float64) int { return int(math.Round(oy + v*s)) }
	pt := func(u, v float64) image.Point { return image.Pt(px(u), py(v)) }
	rect := func(u0, v0, u1, v1 float64) image.Rectangle {
		return image.Rect(px(u0), py(v0), px(u1), py(v1))
	}

	switch icon {
	case IconPlay:
		fillPolygon(dst, []image.Point{pt(7, 4), pt(19, 12), pt(7, 20)}, rgba)

	case IconPause:
		FillRoundedRect(dst, rect(6, 4, 10, 20), maxInt(1, stroke/2), rgba)
		FillRoundedRect(dst, rect(14, 4, 18, 20), maxInt(1, stroke/2), rgba)

	case IconStop:
		FillRoundedRect(dst, rect(5, 5, 19, 19), maxInt(2, stroke), rgba)

	case IconPrev:
		FillRect(dst, rect(5, 5, 8, 19), rgba)
		fillPolygon(dst, []image.Point{pt(19, 5), pt(9, 12), pt(19, 19)}, rgba)

	case IconNext:
		fillPolygon(dst, []image.Point{pt(5, 5), pt(15, 12), pt(5, 19)}, rgba)
		FillRect(dst, rect(16, 5, 19, 19), rgba)

	case IconPlus:
		FillRoundedRect(dst, rect(10.5, 4, 13.5, 20), 1, rgba)
		FillRoundedRect(dst, rect(4, 10.5, 20, 13.5), 1, rgba)

	case IconMinus:
		FillRoundedRect(dst, rect(4, 10.5, 20, 13.5), 1, rgba)

	case IconLeft, IconBack:
		drawThickLine(dst, px(16), py(5), px(8), py(12), stroke, rgba)
		drawThickLine(dst, px(8), py(12), px(16), py(19), stroke, rgba)
		if icon == IconBack {
			drawThickLine(dst, px(9), py(12), px(20), py(12), stroke, rgba)
		}

	case IconRight:
		drawThickLine(dst, px(8), py(5), px(16), py(12), stroke, rgba)
		drawThickLine(dst, px(16), py(12), px(8), py(19), stroke, rgba)

	case IconHome:
		fillPolygon(dst, []image.Point{pt(3, 12), pt(12, 4), pt(21, 12)}, rgba)
		FillRect(dst, rect(6, 11, 18, 20), rgba)
		// Carve door using darkened/transparent? No, draw solid silhouette with base.
		FillRect(dst, rect(10, 14, 14, 20), color.RGBA{R: rgba.R / 4, G: rgba.G / 4, B: rgba.B / 4, A: rgba.A})

	case IconCheck:
		drawThickLine(dst, px(4), py(13), px(9.5), py(18), stroke, rgba)
		drawThickLine(dst, px(9.5), py(18), px(20), py(6), stroke, rgba)

	case IconAlert:
		fillPolygon(dst, []image.Point{pt(12, 3), pt(22, 20), pt(2, 20)}, rgba)
		cut := color.RGBA{R: 20, G: 20, B: 20, A: 255}
		FillRect(dst, rect(11, 9, 13, 15), cut)
		FillRect(dst, rect(11, 16.5, 13, 18.5), cut)

	case IconBell, IconBellOff:
		fillCircle(dst, px(12), py(8), int(math.Round(5*s)), rgba)
		FillRect(dst, rect(7, 8, 17, 16), rgba)
		FillRoundedRect(dst, rect(4, 15, 20, 18), maxInt(1, stroke/2), rgba)
		fillCircle(dst, px(12), py(19.5), maxInt(2, int(math.Round(2*s))), rgba)
		if icon == IconBellOff {
			drawThickLine(dst, px(4), py(4), px(20), py(20), stroke, rgba)
		}

	case IconVolumeDown, IconVolumeUp, IconVolumeMute:
		FillRect(dst, rect(3, 9, 7, 15), rgba)
		fillPolygon(dst, []image.Point{pt(7, 9), pt(12, 5), pt(12, 19), pt(7, 15)}, rgba)
		switch icon {
		case IconVolumeDown:
			drawArc(dst, px(13), py(12), int(math.Round(4.5*s)), -0.9, 0.9, stroke, rgba)
		case IconVolumeUp:
			drawArc(dst, px(13), py(12), int(math.Round(4*s)), -0.9, 0.9, stroke, rgba)
			drawArc(dst, px(13), py(12), int(math.Round(7.5*s)), -0.9, 0.9, stroke, rgba)
		case IconVolumeMute:
			drawThickLine(dst, px(15), py(9), px(21), py(15), stroke, rgba)
			drawThickLine(dst, px(21), py(9), px(15), py(15), stroke, rgba)
		}

	case IconSun:
		fillCircle(dst, px(12), py(12), maxInt(2, int(math.Round(4.5*s))), rgba)
		for i := 0; i < 8; i++ {
			a := float64(i) * math.Pi / 4
			x0 := px(12 + 7*math.Cos(a))
			y0 := py(12 + 7*math.Sin(a))
			x1 := px(12 + 9.5*math.Cos(a))
			y1 := py(12 + 9.5*math.Sin(a))
			drawThickLine(dst, x0, y0, x1, y1, maxInt(1, stroke-1), rgba)
		}

	case IconMoon:
		rOuter := 7.5 * s
		rCut := 6.0 * s
		cxO, cyO := ox+11.5*s, oy+12*s
		cxC, cyC := ox+15.0*s, oy+9.5*s
		outerSq := rOuter * rOuter
		cutSq := rCut * rCut
		minX, maxX := int(math.Floor(cxO-rOuter)), int(math.Ceil(cxO+rOuter))
		minY, maxY := int(math.Floor(cyO-rOuter)), int(math.Ceil(cyO+rOuter))
		for y := minY; y <= maxY; y++ {
			for x := minX; x <= maxX; x++ {
				dxO, dyO := float64(x)-cxO, float64(y)-cyO
				if dxO*dxO+dyO*dyO > outerSq {
					continue
				}
				dxC, dyC := float64(x)-cxC, float64(y)-cyC
				if dxC*dxC+dyC*dyC <= cutSq {
					continue
				}
				blendPixel(dst, x, y, rgba)
			}
		}

	case IconClock, IconTimer:
		strokeCircle(dst, px(12), py(12), maxInt(3, int(math.Round(8*s))), stroke, rgba)
		drawThickLine(dst, px(12), py(12), px(12), py(7), maxInt(1, stroke-1), rgba)
		drawThickLine(dst, px(12), py(12), px(16), py(14), maxInt(1, stroke-1), rgba)
		if icon == IconTimer {
			FillRect(dst, rect(9, 2, 15, 4), rgba)
		}

	case IconThermometer:
		FillRoundedRect(dst, rect(10, 3, 14, 15), stroke, rgba)
		fillCircle(dst, px(12), py(17), maxInt(2, int(math.Round(4*s))), rgba)

	case IconWifi:
		fillCircle(dst, px(12), py(19), maxInt(1, int(math.Round(1.8*s))), rgba)
		drawArc(dst, px(12), py(19), int(math.Round(5*s)), -2.35, -0.79, stroke, rgba)
		drawArc(dst, px(12), py(19), int(math.Round(9*s)), -2.35, -0.79, stroke, rgba)
		drawArc(dst, px(12), py(19), int(math.Round(13*s)), -2.35, -0.79, stroke, rgba)

	case IconPower:
		drawArc(dst, px(12), py(13), int(math.Round(7*s)), -1.1, 4.24, stroke, rgba)
		FillRoundedRect(dst, rect(10.8, 3, 13.2, 12), 1, rgba)
	}
}

func fillCircle(dst *image.RGBA, cx, cy, r int, col color.RGBA) {
	if r <= 0 {
		return
	}
	rSq := float64(r * r)
	for y := cy - r; y <= cy+r; y++ {
		for x := cx - r; x <= cx+r; x++ {
			dx, dy := float64(x-cx), float64(y-cy)
			if dx*dx+dy*dy <= rSq+0.5 {
				blendPixel(dst, x, y, col)
			}
		}
	}
}

func strokeCircle(dst *image.RGBA, cx, cy, r, thickness int, col color.RGBA) {
	if r <= 0 || thickness <= 0 {
		return
	}
	outerSq := float64(r * r)
	inner := r - thickness
	if inner < 0 {
		inner = 0
	}
	innerSq := float64(inner * inner)
	for y := cy - r; y <= cy+r; y++ {
		for x := cx - r; x <= cx+r; x++ {
			dx, dy := float64(x-cx), float64(y-cy)
			d := dx*dx + dy*dy
			if d <= outerSq+0.5 && d >= innerSq-0.5 {
				blendPixel(dst, x, y, col)
			}
		}
	}
}

func drawArc(dst *image.RGBA, cx, cy, r int, startRad, endRad float64, thickness int, col color.RGBA) {
	if r <= 0 || thickness <= 0 {
		return
	}
	outerSq := float64(r * r)
	inner := r - thickness
	if inner < 0 {
		inner = 0
	}
	innerSq := float64(inner * inner)
	for y := cy - r; y <= cy+r; y++ {
		for x := cx - r; x <= cx+r; x++ {
			dx, dy := float64(x-cx), float64(y-cy)
			d := dx*dx + dy*dy
			if d > outerSq+0.5 || d < innerSq-0.5 {
				continue
			}
			a := math.Atan2(dy, dx)
			if angleInRange(a, startRad, endRad) {
				blendPixel(dst, x, y, col)
			}
		}
	}
}

func angleInRange(a, start, end float64) bool {
	twoPi := 2 * math.Pi
	for a < start {
		a += twoPi
	}
	for a >= start+twoPi {
		a -= twoPi
	}
	return a <= end
}

func drawThickLine(dst *image.RGBA, x0, y0, x1, y1, thickness int, col color.RGBA) {
	rad := thickness / 2
	dx := x1 - x0
	if dx < 0 {
		dx = -dx
	}
	dy := y1 - y0
	if dy < 0 {
		dy = -dy
	}
	sx := -1
	if x0 < x1 {
		sx = 1
	}
	sy := -1
	if y0 < y1 {
		sy = 1
	}
	err := dx - dy
	for {
		if rad <= 0 {
			blendPixel(dst, x0, y0, col)
		} else {
			for oy := -rad; oy <= rad; oy++ {
				for ox := -rad; ox <= rad; ox++ {
					if ox*ox+oy*oy <= rad*rad+1 {
						blendPixel(dst, x0+ox, y0+oy, col)
					}
				}
			}
		}
		if x0 == x1 && y0 == y1 {
			break
		}
		e2 := 2 * err
		if e2 > -dy {
			err -= dy
			x0 += sx
		}
		if e2 < dx {
			err += dx
			y0 += sy
		}
	}
}

func fillPolygon(dst *image.RGBA, pts []image.Point, col color.RGBA) {
	if len(pts) < 3 {
		return
	}
	minY, maxY := pts[0].Y, pts[0].Y
	for _, p := range pts[1:] {
		if p.Y < minY {
			minY = p.Y
		}
		if p.Y > maxY {
			maxY = p.Y
		}
	}
	b := dst.Bounds()
	if minY < b.Min.Y {
		minY = b.Min.Y
	}
	if maxY >= b.Max.Y {
		maxY = b.Max.Y - 1
	}

	var xs []int
	for y := minY; y <= maxY; y++ {
		xs = xs[:0]
		n := len(pts)
		for i := 0; i < n; i++ {
			p0, p1 := pts[i], pts[(i+1)%n]
			if (p0.Y <= y && p1.Y > y) || (p1.Y <= y && p0.Y > y) {
				x := p0.X + (y-p0.Y)*(p1.X-p0.X)/(p1.Y-p0.Y)
				xs = append(xs, x)
			}
		}
		// Simple insertion sort for small vertex counts.
		for i := 1; i < len(xs); i++ {
			for j := i; j > 0 && xs[j] < xs[j-1]; j-- {
				xs[j], xs[j-1] = xs[j-1], xs[j]
			}
		}
		for i := 0; i+1 < len(xs); i += 2 {
			for x := xs[i]; x <= xs[i+1]; x++ {
				blendPixel(dst, x, y, col)
			}
		}
	}
}

func blendPixel(dst *image.RGBA, x, y int, src color.RGBA) {
	if !image.Pt(x, y).In(dst.Bounds()) || src.A == 0 {
		return
	}
	if src.A == 255 {
		dst.SetRGBA(x, y, src)
		return
	}
	bg := dst.RGBAAt(x, y)
	a := uint32(src.A)
	inv := 255 - a
	dst.SetRGBA(x, y, color.RGBA{
		R: uint8((uint32(src.R)*a + uint32(bg.R)*inv) / 255),
		G: uint8((uint32(src.G)*a + uint32(bg.G)*inv) / 255),
		B: uint8((uint32(src.B)*a + uint32(bg.B)*inv) / 255),
		A: 255,
	})
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
