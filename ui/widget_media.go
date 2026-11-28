package ui

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"sync"
)

// AlertBanner is a high-visibility pulsing alarm/timer alert banner supporting
// 5x1 or full 5x3 overlay takeover with SNOOZE and STOP zones.
type AlertBanner struct {
	mu        sync.RWMutex
	Title     string
	Subtitle  string
	Font      Font
	TitleFont Font
	OnSnooze  func()
	OnStop    func()
	lastRect  Rect
}

// NewAlertBanner creates an AlertBanner with SNOOZE and STOP callbacks.
func NewAlertBanner(title, subtitle string, onSnooze, onStop func()) *AlertBanner {
	return &AlertBanner{
		Title:    title,
		Subtitle: subtitle,
		OnSnooze: onSnooze,
		OnStop:   onStop,
	}
}

// SetTitle updates the alert banner's primary heading.
func (a *AlertBanner) SetTitle(title string) {
	a.mu.Lock()
	a.Title = title
	a.mu.Unlock()
}

// Render draws the pulsing alert layout across 5x1 or 5x3 tiles.
func (a *AlertBanner) Render(ctx RenderContext, rect Rect, tiles []*image.RGBA) {
	if len(tiles) == 0 {
		return
	}
	a.mu.Lock()
	a.lastRect = rect
	title := a.Title
	sub := a.Subtitle
	f := a.Font
	tf := a.TitleFont
	a.mu.Unlock()

	if f == nil {
		f = sharedLabelFont
	}
	if tf == nil {
		tf = sharedValueFont
	}

	pulse := (ctx.Now.UnixMilli()/400)%2 == 0
	alertBg := ctx.Theme.Danger
	if !pulse {
		alertBg = color.RGBA{R: ctx.Theme.Danger.R / 2, G: ctx.Theme.Danger.G / 2, B: ctx.Theme.Danger.B / 2, A: 255}
	}
	snoozeBg := ctx.Theme.Warning
	stopBg := ctx.Theme.Danger

	if rect.H == 1 {
		for col := 0; col < len(tiles); col++ {
			tile := tiles[col]
			b := tile.Bounds().Inset(2)
			switch {
			case col <= 1:
				FillRoundedRect(tile, b, 10, snoozeBg)
				DrawTextCentered(tile, b, f, "SNOOZE", color.Black)
			case col == len(tiles)-1 || col >= len(tiles)-2:
				FillRoundedRect(tile, b, 10, stopBg)
				DrawTextCentered(tile, b, f, "STOP", color.White)
			default:
				FillRoundedRect(tile, b, 10, alertBg)
				DrawTextCentered(tile, b, f, title, color.White)
			}
		}
		return
	}

	// Multi-row (e.g. 5x3) takeover layout.
	for row := 0; row < rect.H; row++ {
		for col := 0; col < rect.W; col++ {
			idx := row*rect.W + col
			if idx >= len(tiles) {
				continue
			}
			tile := tiles[idx]
			b := tile.Bounds().Inset(2)
			if row == 0 {
				FillRoundedRect(tile, b, 10, alertBg)
				switch col {
				case 0:
					DrawIcon(tile, b.Inset(12), IconBell, color.White)
				case 1, 2, 3:
					if col == 2 {
						DrawTextCentered(tile, image.Rect(b.Min.X, b.Min.Y+8, b.Max.X, b.Min.Y+36), tf, title, color.White)
						if sub != "" {
							DrawTextCentered(tile, image.Rect(b.Min.X, b.Min.Y+38, b.Max.X, b.Max.Y-6), f, sub, color.White)
						}
					}
				case 4:
					DrawIcon(tile, b.Inset(12), IconBell, color.White)
				}
				continue
			}

			switch {
			case col < 2:
				FillRoundedRect(tile, b, 10, snoozeBg)
				if row == 1 && col == 0 {
					DrawIcon(tile, b.Inset(14), IconClock, color.Black)
				} else if row == 1 && col == 1 {
					DrawTextCentered(tile, b, f, "SNOOZE", color.Black)
				} else {
					DrawTextCentered(tile, b, f, "+9 MIN", color.Black)
				}
			case col >= rect.W-2:
				FillRoundedRect(tile, b, 10, stopBg)
				if row == 1 && col == rect.W-1 {
					DrawIcon(tile, b.Inset(14), IconStop, color.White)
				} else {
					DrawTextCentered(tile, b, f, "STOP", color.White)
				}
			default:
				FillRoundedRect(tile, b, 10, ctx.Theme.Surface)
				DrawIcon(tile, b.Inset(14), IconAlert, ctx.Theme.Danger)
			}
		}
	}
}

// HandleGesture routes taps on the left side to OnSnooze and right side to OnStop.
func (a *AlertBanner) HandleGesture(ev GestureEvent, localCol, localRow int) {
	if ev.Kind != GestureTap {
		return
	}
	a.mu.RLock()
	w := a.lastRect.W
	if w <= 0 {
		w = 5
	}
	onSnooze := a.OnSnooze
	onStop := a.OnStop
	a.mu.RUnlock()

	if localCol < 2 {
		if onSnooze != nil {
			onSnooze()
		}
		return
	}
	if localCol >= w-2 {
		if onStop != nil {
			onStop()
		}
	}
}

// MediaStrip is a linked 3x1 (Prev, Play/Pause, Next) or 5x1 (+ Vol-, Vol+)
// media transport bar with a shared bottom progress bar.
type MediaStrip struct {
	mu            sync.RWMutex
	Font          Font
	OnPrev        func()
	OnPlayPause   func(playing bool)
	OnNext        func()
	OnVolumeDelta func(delta int)
	OnMuteToggle  func(muted bool)

	playing    bool
	muted      bool
	progress   float64
	volume     int
	pressedCol int
}

// NewMediaStrip creates a MediaStrip starting paused at 50% volume.
func NewMediaStrip() *MediaStrip {
	return &MediaStrip{
		volume:     50,
		pressedCol: -1,
	}
}

// SetPlaying updates the play/pause state.
func (m *MediaStrip) SetPlaying(playing bool) {
	m.mu.Lock()
	m.playing = playing
	m.mu.Unlock()
}

// Playing reports whether media is currently playing.
func (m *MediaStrip) Playing() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.playing
}

// SetProgress sets the shared track progress in [0, 1].
func (m *MediaStrip) SetProgress(frac float64) {
	m.mu.Lock()
	m.progress = clamp01(frac)
	m.mu.Unlock()
}

// SetVolume updates the displayed volume percentage (0..100).
func (m *MediaStrip) SetVolume(vol int) {
	if vol < 0 {
		vol = 0
	}
	if vol > 100 {
		vol = 100
	}
	m.mu.Lock()
	m.volume = vol
	m.mu.Unlock()
}

// SetMuted updates the mute icon state.
func (m *MediaStrip) SetMuted(muted bool) {
	m.mu.Lock()
	m.muted = muted
	m.mu.Unlock()
}

// Render draws the transport buttons and continuous track progress bar across all tiles.
func (m *MediaStrip) Render(ctx RenderContext, rect Rect, tiles []*image.RGBA) {
	if len(tiles) == 0 {
		return
	}
	m.mu.RLock()
	f := m.Font
	playing := m.playing
	muted := m.muted
	progress := m.progress
	vol := m.volume
	pCol := m.pressedCol
	m.mu.RUnlock()

	if f == nil {
		f = sharedLabelFont
	}

	n := len(tiles)
	for i, tile := range tiles {
		drawTileCard(tile, ctx.Theme, pCol == i, nil, nil)
		b := tile.Bounds()
		iconBox := image.Rect(b.Min.X+18, b.Min.Y+10, b.Max.X-18, b.Max.Y-20)

		switch i {
		case 0:
			DrawIcon(tile, iconBox, IconPrev, ctx.Theme.Text)
		case 1:
			ic := IconPlay
			col := ctx.Theme.Accent
			if playing {
				ic = IconPause
				col = ctx.Theme.Success
			}
			DrawIcon(tile, iconBox, ic, col)
		case 2:
			DrawIcon(tile, iconBox, IconNext, ctx.Theme.Text)
		case 3:
			ic := IconVolumeDown
			if muted {
				ic = IconVolumeMute
			}
			DrawIcon(tile, iconBox, ic, ctx.Theme.Text)
			DrawTextCentered(tile, image.Rect(b.Min.X+4, b.Max.Y-24, b.Max.X-4, b.Max.Y-12), f, fmt.Sprintf("%d%%", vol), ctx.Theme.TextMuted)
		case 4:
			DrawIcon(tile, iconBox, IconVolumeUp, ctx.Theme.Text)
		}

		// Shared bottom progress bar spanning all tiles seamlessly.
		segFrac := clamp01(progress*float64(n) - float64(i))
		barRect := image.Rect(b.Min.X+5, b.Max.Y-10, b.Max.X-5, b.Max.Y-6)
		DrawProgressBar(tile, barRect, segFrac, ctx.Theme.Border, ctx.Theme.Accent)
	}
}

// HandleGesture dispatches transport actions and volume adjustments by column.
func (m *MediaStrip) HandleGesture(ev GestureEvent, localCol, localRow int) {
	var (
		prevCb   func()
		playCb   func(bool)
		nextCb   func()
		volCb    func(int)
		muteCb   func(bool)
		newPlay  bool
		newMuted bool
		volDelta int
	)

	m.mu.Lock()
	switch ev.Kind {
	case GesturePress:
		m.pressedCol = localCol
	case GestureRelease:
		m.pressedCol = -1
	case GestureTap:
		switch localCol {
		case 0:
			prevCb = m.OnPrev
		case 1:
			m.playing = !m.playing
			newPlay = m.playing
			playCb = m.OnPlayPause
		case 2:
			nextCb = m.OnNext
		case 3:
			volDelta = -5
			m.volume = maxInt(0, m.volume+volDelta)
			volCb = m.OnVolumeDelta
		case 4:
			volDelta = 5
			m.volume = minInt(100, m.volume+volDelta)
			volCb = m.OnVolumeDelta
		}
	case GestureRepeat:
		switch localCol {
		case 3:
			volDelta = -5
			m.volume = maxInt(0, m.volume+volDelta)
			volCb = m.OnVolumeDelta
		case 4:
			volDelta = 5
			m.volume = minInt(100, m.volume+volDelta)
			volCb = m.OnVolumeDelta
		}
	case GestureLongPress:
		if localCol == 3 {
			m.muted = !m.muted
			newMuted = m.muted
			muteCb = m.OnMuteToggle
		}
	}
	m.mu.Unlock()

	if prevCb != nil {
		prevCb()
	}
	if playCb != nil {
		playCb(newPlay)
	}
	if nextCb != nil {
		nextCb()
	}
	if volCb != nil {
		volCb(volDelta)
	}
	if muteCb != nil {
		muteCb(newMuted)
	}
}

// BannerSegment describes one tile cell in a segmented StatusBanner.
type BannerSegment struct {
	Icon    Icon
	Text    string
	Subtext string
	Accent  *color.RGBA
}

// StatusBanner renders either per-key aligned status segments or smoothly
// scrolling marquee text across 2..5 horizontal keys.
type StatusBanner struct {
	mu      sync.RWMutex
	Font    Font
	SubFont Font
	OnTap   func()

	segments     []BannerSegment
	marqueeText  string
	marqueeSpeed float64
	marqueeStart int64
	pressed      bool
}

// NewStatusBanner creates a segmented StatusBanner.
func NewStatusBanner(segments ...BannerSegment) *StatusBanner {
	return &StatusBanner{
		segments: append([]BannerSegment(nil), segments...),
	}
}

// SetSegments switches the banner into segmented mode with one segment per tile.
func (s *StatusBanner) SetSegments(segments ...BannerSegment) {
	s.mu.Lock()
	s.segments = append([]BannerSegment(nil), segments...)
	s.marqueeText = ""
	s.mu.Unlock()
}

// SetMarquee enables continuous horizontal scrolling text across all spanned keys.
func (s *StatusBanner) SetMarquee(text string, speedPxPerSec float64) {
	if speedPxPerSec <= 0 {
		speedPxPerSec = 36
	}
	s.mu.Lock()
	s.marqueeText = text
	s.marqueeSpeed = speedPxPerSec
	s.marqueeStart = 0
	s.mu.Unlock()
}

// Render draws either segmented cells or the scrolling marquee strip across tiles.
func (s *StatusBanner) Render(ctx RenderContext, rect Rect, tiles []*image.RGBA) {
	if len(tiles) == 0 {
		return
	}
	s.mu.Lock()
	f := s.Font
	sf := s.SubFont
	marquee := s.marqueeText
	speed := s.marqueeSpeed
	startNs := s.marqueeStart
	if marquee != "" && startNs == 0 {
		startNs = ctx.Now.UnixNano()
		s.marqueeStart = startNs
	}
	segs := append([]BannerSegment(nil), s.segments...)
	pressed := s.pressed
	s.mu.Unlock()

	if f == nil {
		f = sharedLabelFont
	}
	if sf == nil {
		sf = sharedLabelFont
	}

	if marquee != "" {
		totalW := len(tiles) * ctx.KeyWidth
		textW, textH := f.Measure(marquee)
		span := totalW + textW + 24
		elapsed := float64(ctx.Now.UnixNano()-startNs) / float64(1e9)
		if elapsed < 0 {
			elapsed = 0
		}
		offset := int(math.Round(elapsed*speed)) % maxInt(1, span)
		globalX := totalW - offset
		y := (ctx.KeyHeight - textH) / 2

		for i, tile := range tiles {
			drawTileCard(tile, ctx.Theme, pressed, nil, nil)
			localX := globalX - i*ctx.KeyWidth
			f.Draw(tile, localX, y, marquee, ctx.Theme.Text)
		}
		return
	}

	for i, tile := range tiles {
		drawTileCard(tile, ctx.Theme, pressed, nil, nil)
		if i >= len(segs) {
			continue
		}
		seg := segs[i]
		accent := ctx.Theme.Accent
		if seg.Accent != nil {
			accent = *seg.Accent
		}
		b := tile.Bounds()
		switch {
		case seg.Icon != IconNone && seg.Text != "":
			DrawIcon(tile, image.Rect(b.Min.X+20, b.Min.Y+8, b.Max.X-20, b.Min.Y+38), seg.Icon, accent)
			DrawTextCentered(tile, image.Rect(b.Min.X+4, b.Min.Y+40, b.Max.X-4, b.Max.Y-14), f, seg.Text, ctx.Theme.Text)
			if seg.Subtext != "" {
				DrawTextCentered(tile, image.Rect(b.Min.X+4, b.Max.Y-16, b.Max.X-4, b.Max.Y-4), sf, seg.Subtext, ctx.Theme.TextMuted)
			}
		case seg.Text != "" && seg.Subtext != "":
			DrawTextCentered(tile, image.Rect(b.Min.X+4, b.Min.Y+12, b.Max.X-4, b.Min.Y+28), sf, seg.Subtext, ctx.Theme.TextMuted)
			DrawTextCentered(tile, image.Rect(b.Min.X+4, b.Min.Y+30, b.Max.X-4, b.Max.Y-10), f, seg.Text, accent)
		case seg.Text != "":
			DrawTextCentered(tile, b.Inset(6), f, seg.Text, ctx.Theme.Text)
		case seg.Icon != IconNone:
			DrawIcon(tile, b.Inset(18), seg.Icon, accent)
		}
	}
}

// HandleGesture triggers OnTap when any tile in the banner is tapped.
func (s *StatusBanner) HandleGesture(ev GestureEvent, localCol, localRow int) {
	var cb func()
	s.mu.Lock()
	switch ev.Kind {
	case GesturePress:
		s.pressed = true
	case GestureRelease:
		s.pressed = false
	case GestureTap:
		cb = s.OnTap
	}
	s.mu.Unlock()
	if cb != nil {
		cb()
	}
}
