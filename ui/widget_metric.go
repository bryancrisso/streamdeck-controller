package ui

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"sync"
)

// GaugeStyle selects the visual visualization for MetricGauge.
type GaugeStyle int

const (
	GaugeBar GaugeStyle = iota
	GaugeRing
	GaugeSparkline
)

// MetricGauge renders a numeric value with optional unit, thresholds, and a
// progress bar, circular ring, or sliding sparkline across 1x1 or 2x1 tiles.
type MetricGauge struct {
	mu        sync.RWMutex
	Label     string
	Unit      string
	Style     GaugeStyle
	Min       float64
	Max       float64
	WarnAt    float64
	DangerAt  float64
	Precision int
	Font       Font
	ValueFont  Font
	OnTap      func()
	OnStep     func(delta int)

	value      float64
	history    []float64
	pressed    bool
	pressedCol int
}

// NewMetricGauge creates a MetricGauge with bounds [minVal, maxVal].
func NewMetricGauge(label, unit string, minVal, maxVal float64, style GaugeStyle) *MetricGauge {
	return &MetricGauge{
		Label:      label,
		Unit:       unit,
		Style:      style,
		Min:        minVal,
		Max:        maxVal,
		pressedCol: -1,
	}
}

// Value returns the latest metric reading.
func (g *MetricGauge) Value() float64 {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.value
}

// SetValue updates the current reading without appending to sparkline history.
func (g *MetricGauge) SetValue(v float64) {
	g.mu.Lock()
	g.value = v
	g.mu.Unlock()
}

// PushValue updates the current reading and appends it to the sparkline buffer.
func (g *MetricGauge) PushValue(v float64) {
	g.mu.Lock()
	g.value = v
	g.history = append(g.history, v)
	if len(g.history) > 32 {
		g.history = g.history[len(g.history)-32:]
	}
	g.mu.Unlock()
}

// Configure atomically updates the gauge metadata, thresholds, and history buffer.
func (g *MetricGauge) Configure(label, unit string, minVal, maxVal, warnAt, dangerAt float64, history []float64) {
	g.mu.Lock()
	g.Label = label
	g.Unit = unit
	g.Min = minVal
	g.Max = maxVal
	g.WarnAt = warnAt
	g.DangerAt = dangerAt
	if len(history) > 32 {
		history = history[len(history)-32:]
	}
	g.history = append([]float64(nil), history...)
	if len(g.history) > 0 {
		g.value = g.history[len(g.history)-1]
	}
	g.mu.Unlock()
}

// Render draws the metric gauge across 1 or 2 tiles.
func (g *MetricGauge) Render(ctx RenderContext, rect Rect, tiles []*image.RGBA) {
	if len(tiles) == 0 {
		return
	}
	g.mu.RLock()
	label := g.Label
	unit := g.Unit
	style := g.Style
	minV := g.Min
	maxV := g.Max
	warnAt := g.WarnAt
	dangerAt := g.DangerAt
	prec := g.Precision
	lf := g.Font
	vf := g.ValueFont
	val := g.value
	hist := append([]float64(nil), g.history...)
	pressed := g.pressed
	pressedCol := g.pressedCol
	hasStep := g.OnStep != nil
	g.mu.RUnlock()

	if lf == nil {
		lf = sharedLabelFont
	}
	if vf == nil {
		vf = sharedValueFont
	}
	if maxV <= minV {
		maxV = minV + 100
	}
	frac := clamp01((val - minV) / (maxV - minV))

	accent := ctx.Theme.Accent
	if dangerAt > minV && val >= dangerAt {
		accent = ctx.Theme.Danger
	} else if warnAt > minV && val >= warnAt {
		accent = ctx.Theme.Warning
	}

	valStr := formatFloat(val, prec) + unit

	if len(tiles) == 1 {
		tile := tiles[0]
		drawTileCard(tile, ctx.Theme, pressed, nil, nil)
		b := tile.Bounds()

		switch style {
		case GaugeRing:
			DrawRingProgress(tile, b.Dx()/2, b.Dy()/2, 31, 26, frac, ctx.Theme.Border, accent)
			if label != "" {
				DrawTextCentered(tile, image.Rect(b.Min.X+8, b.Min.Y+14, b.Max.X-8, b.Min.Y+28), lf, label, ctx.Theme.TextMuted)
			}
			DrawTextCentered(tile, image.Rect(b.Min.X+6, b.Min.Y+28, b.Max.X-6, b.Max.Y-14), lf, valStr, ctx.Theme.Text)

		case GaugeSparkline:
			if label != "" {
				DrawTextAligned(tile, image.Rect(b.Min.X+8, b.Min.Y+8, b.Max.X-8, b.Min.Y+20), lf, label, ctx.Theme.TextMuted, AlignStart, AlignCenter)
			}
			DrawTextAligned(tile, image.Rect(b.Min.X+8, b.Min.Y+20, b.Max.X-8, b.Min.Y+38), lf, valStr, ctx.Theme.Text, AlignStart, AlignCenter)
			if len(hist) >= 2 {
				fillCol := color.RGBA{R: accent.R, G: accent.G, B: accent.B, A: 55}
				DrawSparkline(tile, image.Rect(b.Min.X+8, b.Min.Y+40, b.Max.X-8, b.Max.Y-8), hist, accent, fillCol)
			} else {
				DrawProgressBar(tile, image.Rect(b.Min.X+8, b.Max.Y-14, b.Max.X-8, b.Max.Y-8), frac, ctx.Theme.Border, accent)
			}

		default: // GaugeBar
			if label != "" {
				DrawTextCentered(tile, image.Rect(b.Min.X+6, b.Min.Y+8, b.Max.X-6, b.Min.Y+22), lf, label, ctx.Theme.TextMuted)
			}
			DrawTextCentered(tile, image.Rect(b.Min.X+6, b.Min.Y+24, b.Max.X-6, b.Max.Y-18), vf, valStr, ctx.Theme.Text)
			DrawProgressBar(tile, image.Rect(b.Min.X+8, b.Max.Y-14, b.Max.X-8, b.Max.Y-8), frac, ctx.Theme.Border, accent)
		}
		return
	}

	// 2x1 layout: tile 0 shows label + value, tile 1 shows large visualization.
	for i := 0; i < 2; i++ {
		isPressed := pressed && (pressedCol < 0 || pressedCol == i)
		drawTileCard(tiles[i], ctx.Theme, isPressed, nil, nil)
	}
	b0 := tiles[0].Bounds()
	b1 := tiles[1].Bounds()
	if hasStep {
		DrawTextAligned(tiles[0], image.Rect(b0.Min.X+7, b0.Min.Y+6, b0.Min.X+18, b0.Min.Y+18), lf, "-", ctx.Theme.TextMuted, AlignStart, AlignStart)
		DrawTextAligned(tiles[1], image.Rect(b1.Max.X-18, b1.Min.Y+6, b1.Max.X-7, b1.Min.Y+18), lf, "+", ctx.Theme.TextMuted, AlignEnd, AlignStart)
	}
	if label != "" {
		DrawTextCentered(tiles[0], image.Rect(b0.Min.X+6, b0.Min.Y+10, b0.Max.X-6, b0.Min.Y+26), lf, label, ctx.Theme.TextMuted)
	}
	DrawTextCentered(tiles[0], image.Rect(b0.Min.X+6, b0.Min.Y+28, b0.Max.X-6, b0.Max.Y-10), vf, valStr, ctx.Theme.Text)

	switch style {
	case GaugeRing:
		DrawRingProgress(tiles[1], b1.Dx()/2, b1.Dy()/2, 26, 20, frac, ctx.Theme.Border, accent)
		DrawTextCentered(tiles[1], b1, lf, fmt.Sprintf("%d%%", int(math.Round(frac*100))), ctx.Theme.Text)
	case GaugeSparkline:
		if len(hist) >= 2 {
			fillCol := color.RGBA{R: accent.R, G: accent.G, B: accent.B, A: 60}
			DrawSparkline(tiles[1], b1.Inset(10), hist, accent, fillCol)
		} else {
			DrawProgressBar(tiles[1], image.Rect(b1.Min.X+8, b1.Dy()/2-4, b1.Max.X-8, b1.Dy()/2+4), frac, ctx.Theme.Border, accent)
		}
	default:
		DrawProgressBar(tiles[1], image.Rect(b1.Min.X+8, b1.Dy()/2-5, b1.Max.X-8, b1.Dy()/2+5), frac, ctx.Theme.Border, accent)
	}
}

// HandleGesture invokes OnStep (when configured on multi-tile gauges) or OnTap.
func (g *MetricGauge) HandleGesture(ev GestureEvent, localCol, localRow int) {
	var (
		tapCb  func()
		stepCb func(int)
		delta  int
	)
	g.mu.Lock()
	switch ev.Kind {
	case GesturePress:
		g.pressed = true
		g.pressedCol = localCol
	case GestureRelease:
		g.pressed = false
		g.pressedCol = -1
	case GestureTap:
		if g.OnStep != nil {
			stepCb = g.OnStep
			if localCol == 0 {
				delta = -1
			} else {
				delta = 1
			}
		} else {
			tapCb = g.OnTap
		}
	case GestureRepeat:
		if g.OnStep != nil {
			stepCb = g.OnStep
			if localCol == 0 {
				delta = -1
			} else {
				delta = 1
			}
		}
	}
	g.mu.Unlock()
	if stepCb != nil {
		stepCb(delta)
		return
	}
	if tapCb != nil {
		tapCb()
	}
}

func formatFloat(v float64, prec int) string {
	if prec <= 0 {
		return fmt.Sprintf("%.0f", v)
	}
	return fmt.Sprintf("%.*f", prec, v)
}

// Stepper is a 2x1 or 3x1 numeric value control with '-' and '+' buttons
// supporting both tap and hold-to-repeat acceleration.
type Stepper struct {
	mu         sync.RWMutex
	Label      string
	Value      int
	Min        int
	Max        int
	Step       int
	Wrap       bool
	FormatFunc func(int) string
	Font       Font
	ValueFont  Font
	OnChange   func(int)

	pressedCol int
	lastWidth  int
}

// NewStepper creates a Stepper bounded by [minVal, maxVal].
func NewStepper(label string, initial, minVal, maxVal, step int, onChange func(int)) *Stepper {
	if step <= 0 {
		step = 1
	}
	return &Stepper{
		Label:      label,
		Value:      initial,
		Min:        minVal,
		Max:        maxVal,
		Step:       step,
		OnChange:   onChange,
		pressedCol: -1,
	}
}

// GetValue returns the current stepper value.
func (s *Stepper) GetValue() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.Value
}

// SetValue clamps and sets the stepper value.
func (s *Stepper) SetValue(v int) {
	s.mu.Lock()
	if v < s.Min {
		v = s.Min
	}
	if v > s.Max {
		v = s.Max
	}
	s.Value = v
	s.mu.Unlock()
}

// Render draws the stepper across 2 or 3 horizontal tiles.
func (s *Stepper) Render(ctx RenderContext, rect Rect, tiles []*image.RGBA) {
	if len(tiles) == 0 {
		return
	}
	s.mu.Lock()
	s.lastWidth = rect.W
	label := s.Label
	val := s.Value
	fmtFn := s.FormatFunc
	lf := s.Font
	vf := s.ValueFont
	pCol := s.pressedCol
	s.mu.Unlock()

	if lf == nil {
		lf = sharedLabelFont
	}
	if vf == nil {
		vf = sharedValueFont
	}

	valText := fmt.Sprintf("%d", val)
	if fmtFn != nil {
		valText = fmtFn(val)
	}

	if len(tiles) == 2 {
		drawTileCard(tiles[0], ctx.Theme, pCol == 0, nil, nil)
		drawTileCard(tiles[1], ctx.Theme, pCol == 1, nil, nil)
		DrawIcon(tiles[0], tiles[0].Bounds().Inset(18), IconMinus, ctx.Theme.Text)
		DrawIcon(tiles[1], tiles[1].Bounds().Inset(18), IconPlus, ctx.Theme.Text)
		return
	}

	// 3+ tiles: [ - ] [ Value ] [ + ]
	drawTileCard(tiles[0], ctx.Theme, pCol == 0, nil, nil)
	DrawIcon(tiles[0], tiles[0].Bounds().Inset(18), IconMinus, ctx.Theme.Text)

	valTile := tiles[1]
	bVal := valTile.Bounds()
	drawTileCard(valTile, ctx.Theme, false, nil, &ctx.Theme.Accent)
	if label != "" {
		DrawTextCentered(valTile, image.Rect(bVal.Min.X+4, bVal.Min.Y+8, bVal.Max.X-4, bVal.Min.Y+24), lf, label, ctx.Theme.TextMuted)
		DrawTextCentered(valTile, image.Rect(bVal.Min.X+4, bVal.Min.Y+24, bVal.Max.X-4, bVal.Max.Y-8), vf, valText, ctx.Theme.Text)
	} else {
		DrawTextCentered(valTile, bVal.Inset(4), vf, valText, ctx.Theme.Text)
	}

	lastIdx := len(tiles) - 1
	drawTileCard(tiles[lastIdx], ctx.Theme, pCol == lastIdx, nil, nil)
	DrawIcon(tiles[lastIdx], tiles[lastIdx].Bounds().Inset(18), IconPlus, ctx.Theme.Text)
}

// HandleGesture steps the value down on col 0 or up on the rightmost col.
func (s *Stepper) HandleGesture(ev GestureEvent, localCol, localRow int) {
	var (
		cb     func(int)
		newVal int
		fire   bool
	)

	s.mu.Lock()
	switch ev.Kind {
	case GesturePress:
		s.pressedCol = localCol
	case GestureRelease:
		s.pressedCol = -1
	case GestureTap, GestureRepeat:
		w := s.lastWidth
		if w <= 0 {
			w = 3
		}
		step := s.Step
		if step <= 0 {
			step = 1
		}
		delta := 0
		if localCol == 0 {
			delta = -step
		} else if localCol == w-1 {
			delta = step
		}
		if delta != 0 {
			next := s.Value + delta
			span := s.Max - s.Min + 1
			if s.Wrap && span > 0 {
				if span%step == 0 {
					for next < s.Min {
						next += span
					}
					for next > s.Max {
						next -= span
					}
				} else {
					if next < s.Min {
						next = s.Min + ((s.Max-s.Min)/step)*step
					} else if next > s.Max {
						next = s.Min
					}
				}
			} else {
				if next < s.Min {
					next = s.Min
				}
				if next > s.Max {
					next = s.Max
				}
			}
			if next != s.Value {
				s.Value = next
				newVal = next
				cb = s.OnChange
				fire = true
			}
		}
	}
	s.mu.Unlock()

	if fire && cb != nil {
		cb(newVal)
	}
}
