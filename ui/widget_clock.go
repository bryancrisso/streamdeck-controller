package ui

import (
	"fmt"
	"image"
	"image/color"
	"sync"
	"time"
)

var sharedClockSegFont = NewSevenSegFont(42, 56, 7)

// DigitalClock renders a large multi-key HH:MM clock across 4 or 5 horizontal keys.
// With 5 keys, the 5th key displays seconds, AM/PM (in 12h mode), and date or SubLabel.
type DigitalClock struct {
	mu         sync.RWMutex
	Use24Hour  bool
	BlinkColon bool
	DigitFont  Font
	LabelFont  Font
	SubLabel   string
	NowFunc    func() time.Time
	OnTap      func()
}

// NewDigitalClock creates a DigitalClock with 7-segment digits and blinking colon.
func NewDigitalClock(use24Hour bool) *DigitalClock {
	return &DigitalClock{
		Use24Hour:  use24Hour,
		BlinkColon: true,
	}
}

// SetSubLabel updates the secondary text shown on the 5th tile (e.g. "ALM 07:00").
func (c *DigitalClock) SetSubLabel(s string) {
	c.mu.Lock()
	c.SubLabel = s
	c.mu.Unlock()
}

// Render draws the clock digits across tiles[0..3] and details on tiles[4] if present.
func (c *DigitalClock) Render(ctx RenderContext, rect Rect, tiles []*image.RGBA) {
	if len(tiles) == 0 {
		return
	}
	c.mu.RLock()
	use24 := c.Use24Hour
	blink := c.BlinkColon
	df := c.DigitFont
	lf := c.LabelFont
	sub := c.SubLabel
	nowFn := c.NowFunc
	c.mu.RUnlock()

	now := ctx.Now
	if nowFn != nil {
		now = nowFn()
	}
	if now.IsZero() {
		now = time.Now()
	}

	if df == nil {
		seg := *sharedClockSegFont
		ghost := color.RGBA{
			R: ctx.Theme.Surface.R,
			G: ctx.Theme.Surface.G,
			B: ctx.Theme.Surface.B,
			A: 255,
		}
		seg.GhostColor = &ghost
		df = &seg
	}
	if lf == nil {
		lf = sharedLabelFont
	}

	hour := now.Hour()
	ampm := ""
	if !use24 {
		ampm = "AM"
		if hour >= 12 {
			ampm = "PM"
		}
		hour %= 12
		if hour == 0 {
			hour = 12
		}
	}
	digits := fmt.Sprintf("%02d%02d", hour, now.Minute())

	digitTiles := minInt(4, len(tiles))
	for i := 0; i < digitTiles; i++ {
		tile := tiles[i]
		Fill(tile, ctx.Theme.Background)
		b := tile.Bounds().Inset(2)
		FillRoundedRect(tile, b, 10, ctx.Theme.Surface)
		DrawTextCentered(tile, tile.Bounds(), df, digits[i:i+1], ctx.Theme.Text)
	}

	// Draw blinking colon at the seam between tile 1 and tile 2.
	colonOn := !blink || (now.UnixMilli()/500)%2 == 0
	if colonOn && digitTiles >= 3 {
		dotCol := ctx.Theme.Accent
		t1 := tiles[1]
		t2 := tiles[2]
		b1 := t1.Bounds()
		b2 := t2.Bounds()
		fillCircle(t1, b1.Max.X-5, b1.Min.Y+b1.Dy()/3, 4, dotCol)
		fillCircle(t1, b1.Max.X-5, b1.Min.Y+2*b1.Dy()/3, 4, dotCol)
		fillCircle(t2, b2.Min.X+4, b2.Min.Y+b2.Dy()/3, 4, dotCol)
		fillCircle(t2, b2.Min.X+4, b2.Min.Y+2*b2.Dy()/3, 4, dotCol)
	}

	if len(tiles) >= 5 {
		infoTile := tiles[4]
		Fill(infoTile, ctx.Theme.Background)
		b := infoTile.Bounds().Inset(2)
		FillRoundedRect(infoTile, b, 10, ctx.Theme.Surface)
		StrokeRoundedRect(infoTile, b, 10, 1, ctx.Theme.Border)

		secStr := fmt.Sprintf(":%02d", now.Second())
		if ampm != "" {
			secStr = fmt.Sprintf(":%02d %s", now.Second(), ampm)
		}
		DrawTextCentered(infoTile, image.Rect(b.Min.X+4, b.Min.Y+8, b.Max.X-4, b.Min.Y+30), sharedValueFont, fmt.Sprintf("%02d", now.Second()), ctx.Theme.Accent)
		if ampm != "" {
			DrawTextCentered(infoTile, image.Rect(b.Min.X+4, b.Min.Y+30, b.Max.X-4, b.Min.Y+44), lf, ampm, ctx.Theme.TextMuted)
		} else {
			DrawTextCentered(infoTile, image.Rect(b.Min.X+4, b.Min.Y+30, b.Max.X-4, b.Min.Y+44), lf, now.Format("MON 02"), ctx.Theme.TextMuted)
		}
		if sub != "" {
			DrawTextCentered(infoTile, image.Rect(b.Min.X+4, b.Max.Y-20, b.Max.X-4, b.Max.Y-4), lf, sub, ctx.Theme.Warning)
		} else if ampm != "" {
			_ = secStr
			DrawTextCentered(infoTile, image.Rect(b.Min.X+4, b.Max.Y-20, b.Max.X-4, b.Max.Y-4), lf, now.Format("MON 02"), ctx.Theme.TextMuted)
		}
	}
}

// HandleGesture invokes OnTap when the clock strip is tapped.
func (c *DigitalClock) HandleGesture(ev GestureEvent, localCol, localRow int) {
	if ev.Kind != GestureTap {
		return
	}
	c.mu.RLock()
	cb := c.OnTap
	c.mu.RUnlock()
	if cb != nil {
		cb()
	}
}

// TimerWidget acts as a countdown timer (when Duration > 0) or stopwatch (Duration == 0).
// Tap toggles start/pause; long-press resets.
type TimerWidget struct {
	mu       sync.RWMutex
	Label    string
	Duration time.Duration
	Font     Font
	NowFunc  func() time.Time
	OnFinish func()

	running  bool
	started  time.Time
	elapsed  time.Duration
	finished bool
	pressed  bool
}

// NewCountdownTimer creates a countdown TimerWidget for the given duration.
func NewCountdownTimer(label string, d time.Duration, onFinish func()) *TimerWidget {
	return &TimerWidget{
		Label:    label,
		Duration: d,
		OnFinish: onFinish,
	}
}

// Running reports whether the timer is currently advancing.
func (t *TimerWidget) Running() bool {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.running
}

// Start resumes or begins the timer.
func (t *TimerWidget) Start() {
	t.startAt(t.now())
}

func (t *TimerWidget) startAt(now time.Time) {
	t.mu.Lock()
	if !t.running {
		if t.finished {
			t.elapsed = 0
			t.finished = false
		}
		t.started = now
		t.running = true
	}
	t.mu.Unlock()
}

// Pause pauses the timer without resetting elapsed progress.
func (t *TimerWidget) Pause() {
	t.pauseAt(t.now())
}

func (t *TimerWidget) pauseAt(now time.Time) {
	t.mu.Lock()
	if t.running {
		if d := now.Sub(t.started); d > 0 {
			t.elapsed += d
		}
		t.running = false
	}
	t.mu.Unlock()
}

// Toggle alternates between running and paused.
func (t *TimerWidget) Toggle() {
	now := t.now()
	t.mu.Lock()
	running := t.running
	t.mu.Unlock()
	if running {
		t.pauseAt(now)
	} else {
		t.startAt(now)
	}
}

// Reset stops the timer and resets elapsed time to zero.
func (t *TimerWidget) Reset() {
	t.mu.Lock()
	t.running = false
	t.elapsed = 0
	t.finished = false
	t.mu.Unlock()
}

// Remaining returns the remaining countdown duration (or elapsed stopwatch time if Duration <= 0).
func (t *TimerWidget) Remaining(now time.Time) time.Duration {
	t.mu.RLock()
	defer t.mu.RUnlock()
	tot := t.elapsedLocked(now)
	if t.Duration <= 0 {
		return tot
	}
	rem := t.Duration - tot
	if rem < 0 {
		return 0
	}
	return rem
}

func (t *TimerWidget) now() time.Time {
	t.mu.RLock()
	fn := t.NowFunc
	t.mu.RUnlock()
	if fn != nil {
		return fn()
	}
	return time.Now()
}

func (t *TimerWidget) elapsedLocked(now time.Time) time.Duration {
	tot := t.elapsed
	if t.running {
		if d := now.Sub(t.started); d > 0 {
			tot += d
		}
	}
	return tot
}

// Render draws the timer readout and progress indicator, firing OnFinish when a countdown expires.
func (t *TimerWidget) Render(ctx RenderContext, rect Rect, tiles []*image.RGBA) {
	if len(tiles) == 0 {
		return
	}
	now := ctx.Now
	if now.IsZero() {
		now = t.now()
	}

	var fireFinish func()
	t.mu.Lock()
	label := t.Label
	dur := t.Duration
	f := t.Font
	running := t.running
	pressed := t.pressed
	tot := t.elapsedLocked(now)
	if dur > 0 && running && tot >= dur && !t.finished {
		t.finished = true
		t.running = false
		t.elapsed = dur
		running = false
		fireFinish = t.OnFinish
	}
	finished := t.finished
	t.mu.Unlock()

	if fireFinish != nil {
		fireFinish()
	}
	if f == nil {
		f = sharedLabelFont
	}

	disp := tot
	frac := 0.0
	if dur > 0 {
		disp = dur - tot
		if disp < 0 {
			disp = 0
		}
		frac = float64(disp) / float64(dur)
	}

	secs := int(disp.Seconds())
	if disp > 0 && disp%time.Second > 0 && dur > 0 {
		secs++
	}
	timeText := fmt.Sprintf("%02d:%02d", secs/60, secs%60)

	ringCol := ctx.Theme.Accent
	if finished {
		ringCol = ctx.Theme.Danger
	} else if !running {
		ringCol = ctx.Theme.Warning
	}

	if len(tiles) == 1 {
		tile := tiles[0]
		drawTileCard(tile, ctx.Theme, pressed, nil, nil)
		b := tile.Bounds()
		if dur > 0 {
			DrawRingProgress(tile, b.Dx()/2, b.Dy()/2, 31, 27, frac, ctx.Theme.Border, ringCol)
		}
		if label != "" {
			DrawTextCentered(tile, image.Rect(b.Min.X+8, b.Min.Y+14, b.Max.X-8, b.Min.Y+28), f, label, ctx.Theme.TextMuted)
		}
		DrawTextCentered(tile, image.Rect(b.Min.X+6, b.Min.Y+28, b.Max.X-6, b.Max.Y-16), f, timeText, ctx.Theme.Text)
		return
	}

	// Multi-key 2x1 layout: tile 0 shows label + icon, tile 1 shows readout, bottom bar across both.
	for i := 0; i < 2; i++ {
		drawTileCard(tiles[i], ctx.Theme, pressed, nil, nil)
	}
	b0 := tiles[0].Bounds()
	b1 := tiles[1].Bounds()
	icon := IconTimer
	if running {
		icon = IconPause
	} else if finished {
		icon = IconAlert
	}
	DrawIcon(tiles[0], image.Rect(b0.Min.X+18, b0.Min.Y+10, b0.Max.X-18, b0.Min.Y+42), icon, ringCol)
	if label != "" {
		DrawTextCentered(tiles[0], image.Rect(b0.Min.X+4, b0.Min.Y+42, b0.Max.X-4, b0.Max.Y-14), f, label, ctx.Theme.TextMuted)
	}
	DrawTextCentered(tiles[1], image.Rect(b1.Min.X+4, b1.Min.Y+14, b1.Max.X-4, b1.Max.Y-18), sharedValueFont, timeText, ctx.Theme.Text)

	if dur > 0 {
		for i := 0; i < 2; i++ {
			b := tiles[i].Bounds()
			segFrac := clamp01(frac*2 - float64(i))
			DrawProgressBar(tiles[i], image.Rect(b.Min.X+6, b.Max.Y-11, b.Max.X-6, b.Max.Y-6), segFrac, ctx.Theme.Border, ringCol)
		}
	}
}

// HandleGesture toggles start/pause on tap and resets on long-press.
func (t *TimerWidget) HandleGesture(ev GestureEvent, localCol, localRow int) {
	switch ev.Kind {
	case GesturePress:
		t.mu.Lock()
		t.pressed = true
		t.mu.Unlock()
	case GestureRelease:
		t.mu.Lock()
		t.pressed = false
		t.mu.Unlock()
	case GestureTap:
		t.Toggle()
	case GestureLongPress:
		t.Reset()
	}
}
