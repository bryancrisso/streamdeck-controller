package ui

import (
	"fmt"
	"image"
	"image/color"
	"sort"
	"strings"
	"sync"
	"time"
)

// CalendarEvent represents a scheduled event suitable for populating from
// Google Calendar, iCal, or local reminders.
type CalendarEvent struct {
	ID     string
	Title  string
	Start  time.Time
	End    time.Time
	AllDay bool
	Color  color.RGBA // Optional accent color; zero uses Theme.Accent.
}

// WeekCalendar renders a 7-day week overview plus selected-day agenda cards
// across a 5x2 (10 keys) or 5x3 (15 keys) region.
type WeekCalendar struct {
	mu            sync.RWMutex
	StartOnMonday bool
	Font          Font
	TitleFont     Font
	NowFunc       func() time.Time
	OnSelectDay   func(day time.Time, events []CalendarEvent)
	OnWeekChange  func(start, end time.Time)

	events       []CalendarEvent
	weekOffset   int
	selectedDay  int // -1 means auto-select today when weekOffset == 0
	agendaOffset int
	pressedIdx   int
	lastRect     Rect
}

// NewWeekCalendar creates a Monday-first WeekCalendar defaulting to the current week.
func NewWeekCalendar() *WeekCalendar {
	return &WeekCalendar{
		StartOnMonday: true,
		selectedDay:   -1,
		pressedIdx:    -1,
	}
}

// SetEvents replaces the calendar's event list, copying and sorting entries
// chronologically with all-day events ordered first.
func (c *WeekCalendar) SetEvents(events []CalendarEvent) {
	copied := make([]CalendarEvent, len(events))
	copy(copied, events)
	sort.SliceStable(copied, func(i, j int) bool {
		if copied[i].AllDay != copied[j].AllDay {
			return copied[i].AllDay
		}
		return copied[i].Start.Before(copied[j].Start)
	})

	c.mu.Lock()
	c.events = copied
	c.agendaOffset = 0
	c.mu.Unlock()
}

// WeekRange returns the [start, end) 7-day bounds for the currently viewed week.
func (c *WeekCalendar) WeekRange(now time.Time) (start, end time.Time) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.weekRangeLocked(now)
}

func (c *WeekCalendar) weekRangeLocked(now time.Time) (start, end time.Time) {
	if now.IsZero() {
		now = time.Now()
	}
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	wd := int(dayStart.Weekday()) // Sun=0..Sat=6
	shift := wd
	if c.StartOnMonday {
		shift = (wd + 6) % 7 // Mon=0..Sun=6
	}
	start = dayStart.AddDate(0, 0, -shift+c.weekOffset*7)
	end = start.AddDate(0, 0, 7)
	return start, end
}

// PrevWeek shifts the displayed week backward by 7 days.
func (c *WeekCalendar) PrevWeek() {
	c.shiftWeek(-1)
}

// NextWeek shifts the displayed week forward by 7 days.
func (c *WeekCalendar) NextWeek() {
	c.shiftWeek(1)
}

// GoToday resets the view to the current week and highlights today.
func (c *WeekCalendar) GoToday() {
	c.mu.Lock()
	c.weekOffset = 0
	c.selectedDay = -1
	c.agendaOffset = 0
	now := c.nowLocked()
	start, end := c.weekRangeLocked(now)
	cb := c.OnWeekChange
	c.mu.Unlock()

	if cb != nil {
		cb(start, end)
	}
}

func (c *WeekCalendar) shiftWeek(delta int) {
	c.mu.Lock()
	c.weekOffset += delta
	c.selectedDay = 0
	c.agendaOffset = 0
	now := c.nowLocked()
	start, end := c.weekRangeLocked(now)
	cb := c.OnWeekChange
	c.mu.Unlock()

	if cb != nil {
		cb(start, end)
	}
}

// SelectDay selects day index 0..6 within the currently displayed week.
func (c *WeekCalendar) SelectDay(idx int) {
	if idx < 0 {
		idx = 0
	}
	if idx > 6 {
		idx = 6
	}
	c.mu.Lock()
	c.selectedDay = idx
	c.agendaOffset = 0
	c.mu.Unlock()
}

// SelectedDate returns the date currently highlighted in the week view.
func (c *WeekCalendar) SelectedDate(now time.Time) time.Time {
	c.mu.RLock()
	defer c.mu.RUnlock()
	start, _ := c.weekRangeLocked(now)
	idx := c.selectedIdxLocked(now, start)
	return start.AddDate(0, 0, idx)
}

// EventsForDay returns all events overlapping the given calendar day.
func (c *WeekCalendar) EventsForDay(day time.Time) []CalendarEvent {
	c.mu.RLock()
	events := append([]CalendarEvent(nil), c.events...)
	c.mu.RUnlock()
	return filterEventsForDay(events, day)
}

func filterEventsForDay(events []CalendarEvent, day time.Time) []CalendarEvent {
	dayStart := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, day.Location())
	dayEnd := dayStart.AddDate(0, 0, 1)

	var out []CalendarEvent
	for _, ev := range events {
		if !ev.End.After(ev.Start) {
			if !ev.Start.Before(dayStart) && ev.Start.Before(dayEnd) {
				out = append(out, ev)
			}
			continue
		}
		if ev.Start.Before(dayEnd) && ev.End.After(dayStart) {
			out = append(out, ev)
		}
	}
	return out
}

func (c *WeekCalendar) nowLocked() time.Time {
	if c.NowFunc != nil {
		return c.NowFunc()
	}
	return time.Now()
}

func (c *WeekCalendar) selectedIdxLocked(now, weekStart time.Time) int {
	if c.selectedDay >= 0 && c.selectedDay <= 6 {
		return c.selectedDay
	}
	if c.weekOffset == 0 {
		today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		diff := int(today.Sub(weekStart) / (24 * time.Hour))
		if diff >= 0 && diff <= 6 {
			return diff
		}
	}
	return 0
}

// Render draws the 7 day tiles (tiles[0..6]), selected day header (tiles[7]),
// and agenda event cards (tiles[8..]).
func (c *WeekCalendar) Render(ctx RenderContext, rect Rect, tiles []*image.RGBA) {
	if len(tiles) == 0 {
		return
	}

	c.mu.Lock()
	c.lastRect = rect
	f := c.Font
	tf := c.TitleFont
	now := ctx.Now
	if c.NowFunc != nil {
		now = c.NowFunc()
	}
	if now.IsZero() {
		now = time.Now()
	}
	weekStart, _ := c.weekRangeLocked(now)
	selIdx := c.selectedIdxLocked(now, weekStart)
	agendaOff := c.agendaOffset
	pressedIdx := c.pressedIdx
	events := append([]CalendarEvent(nil), c.events...)
	c.mu.Unlock()

	if f == nil {
		f = sharedLabelFont
	}
	if tf == nil {
		tf = sharedValueFont
	}

	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())

	// Tiles 0..6: 7 days of the week.
	dayCount := minInt(7, len(tiles))
	var selectedEvents []CalendarEvent
	for i := 0; i < dayCount; i++ {
		day := weekStart.AddDate(0, 0, i)
		dayEvents := filterEventsForDay(events, day)
		if i == selIdx {
			selectedEvents = dayEvents
		}

		tile := tiles[i]
		isToday := day.Equal(today)
		isSelected := i == selIdx

		var borderOverride *color.RGBA
		if isSelected {
			bCol := ctx.Theme.Accent
			borderOverride = &bCol
		}
		drawTileCard(tile, ctx.Theme, pressedIdx == i, nil, borderOverride)
		b := tile.Bounds().Inset(2)
		if isSelected {
			StrokeRoundedRect(tile, b, 10, 2, ctx.Theme.Accent)
		}

		wkLabel := strings.ToUpper(day.Format("Mon"))
		wkCol := ctx.Theme.TextMuted
		if isToday {
			wkCol = ctx.Theme.Accent
		}
		DrawTextCentered(tile, image.Rect(b.Min.X+4, b.Min.Y+5, b.Max.X-4, b.Min.Y+18), f, wkLabel, wkCol)

		dayStr := fmt.Sprintf("%d", day.Day())
		numRect := image.Rect(b.Min.X+14, b.Min.Y+20, b.Max.X-14, b.Min.Y+46)
		if isToday {
			FillRoundedRect(tile, numRect, 8, ctx.Theme.Accent)
			DrawTextCentered(tile, numRect, tf, dayStr, ctx.Theme.Background)
		} else {
			DrawTextCentered(tile, numRect, tf, dayStr, ctx.Theme.Text)
		}

		// Event dots at bottom of day tile.
		if len(dayEvents) > 0 {
			maxDots := minInt(4, len(dayEvents))
			gap := 10
			totalW := (maxDots - 1) * gap
			cx0 := b.Min.X + (b.Dx()-totalW)/2
			if len(dayEvents) > 4 {
				cx0 -= 6
			}
			cy := b.Max.Y - 10
			for d := 0; d < maxDots; d++ {
				dotCol := dayEvents[d].Color
				if dotCol.A == 0 {
					dotCol = ctx.Theme.Accent
				}
				fillCircle(tile, cx0+d*gap, cy, 3, dotCol)
			}
			if len(dayEvents) > 4 {
				DrawTextAligned(tile, image.Rect(b.Min.X, cy-5, b.Max.X-5, cy+6), sharedLabelFont, fmt.Sprintf("+%d", len(dayEvents)-4), ctx.Theme.TextMuted, AlignEnd, AlignCenter)
			}
		}
	}

	if len(tiles) <= 7 {
		return
	}

	// Tile 7: Selected day summary card.
	selDay := weekStart.AddDate(0, 0, selIdx)
	sumTile := tiles[7]
	drawTileCard(sumTile, ctx.Theme, pressedIdx == 7, nil, &ctx.Theme.Accent)
	bs := sumTile.Bounds().Inset(2)
	DrawTextCentered(sumTile, image.Rect(bs.Min.X+4, bs.Min.Y+6, bs.Max.X-4, bs.Min.Y+20), f, strings.ToUpper(selDay.Format("Mon")), ctx.Theme.Accent)
	DrawTextCentered(sumTile, image.Rect(bs.Min.X+4, bs.Min.Y+20, bs.Max.X-4, bs.Min.Y+44), tf, selDay.Format("2 Jan"), ctx.Theme.Text)

	countLabel := "FREE"
	countCol := ctx.Theme.TextMuted
	if len(selectedEvents) == 1 {
		countLabel = "1 EVENT"
		countCol = ctx.Theme.Success
	} else if len(selectedEvents) > 1 {
		countLabel = fmt.Sprintf("%d EVENTS", len(selectedEvents))
		countCol = ctx.Theme.Success
	}
	DrawTextCentered(sumTile, image.Rect(bs.Min.X+4, bs.Max.Y-20, bs.Max.X-4, bs.Max.Y-5), sharedLabelFont, countLabel, countCol)

	// Tiles 8..: Agenda event cards for selected day.
	agendaSlots := len(tiles) - 8
	if agendaOff >= len(selectedEvents) {
		agendaOff = 0
	}
	for slot := 0; slot < agendaSlots; slot++ {
		tileIdx := 8 + slot
		tile := tiles[tileIdx]
		evIdx := agendaOff + slot
		if evIdx >= len(selectedEvents) {
			drawTileCard(tile, ctx.Theme, pressedIdx == tileIdx, nil, nil)
			if slot == 0 && len(selectedEvents) == 0 {
				DrawTextCentered(tile, tile.Bounds().Inset(6), f, "NO EVENTS", ctx.Theme.TextMuted)
			}
			continue
		}

		ev := selectedEvents[evIdx]
		accent := ev.Color
		if accent.A == 0 {
			accent = ctx.Theme.Accent
		}

		drawTileCard(tile, ctx.Theme, pressedIdx == tileIdx, nil, nil)
		b := tile.Bounds().Inset(3)

		// Left colored stripe like Google Calendar event chips.
		FillRoundedRect(tile, image.Rect(b.Min.X+3, b.Min.Y+4, b.Min.X+7, b.Max.Y-4), 2, accent)

		timeLabel := ev.Start.Format("15:04")
		if ev.AllDay {
			timeLabel = "ALL DAY"
		}
		DrawTextAligned(tile, image.Rect(b.Min.X+11, b.Min.Y+5, b.Max.X-5, b.Min.Y+18), sharedLabelFont, timeLabel, accent, AlignStart, AlignCenter)

		lines := wrapTitleLines(f, ev.Title, b.Dx()-16, 2)
		lineY := b.Min.Y + 22
		for _, line := range lines {
			DrawTextAligned(tile, image.Rect(b.Min.X+11, lineY, b.Max.X-4, lineY+15), f, line, ctx.Theme.Text, AlignStart, AlignStart)
			lineY += 15
		}

		remaining := len(selectedEvents) - (agendaOff + agendaSlots)
		if slot == agendaSlots-1 && remaining > 0 {
			drawBadge(tile, fmt.Sprintf("+%d", remaining), ctx.Theme.Accent, ctx.Theme.Background)
		}
	}
}

// HandleGesture selects a day when tiles 0..6 are tapped, or cycles agenda
// events when the summary/agenda tiles are tapped.
func (c *WeekCalendar) HandleGesture(ev GestureEvent, localCol, localRow int) {
	c.mu.Lock()
	w := c.lastRect.W
	if w <= 0 {
		w = 5
	}
	idx := localRow*w + localCol

	switch ev.Kind {
	case GesturePress:
		c.pressedIdx = idx
		c.mu.Unlock()
		return
	case GestureRelease:
		c.pressedIdx = -1
		c.mu.Unlock()
		return
	case GestureTap:
	default:
		c.mu.Unlock()
		return
	}

	if idx >= 0 && idx < 7 {
		c.selectedDay = idx
		c.agendaOffset = 0
		now := c.nowLocked()
		weekStart, _ := c.weekRangeLocked(now)
		day := weekStart.AddDate(0, 0, idx)
		dayEvents := filterEventsForDay(c.events, day)
		cb := c.OnSelectDay
		c.mu.Unlock()
		if cb != nil {
			cb(day, dayEvents)
		}
		return
	}

	// Tapping summary or agenda slots cycles through extra events if > visible slots.
	now := c.nowLocked()
	weekStart, _ := c.weekRangeLocked(now)
	selIdx := c.selectedIdxLocked(now, weekStart)
	day := weekStart.AddDate(0, 0, selIdx)
	dayEvents := filterEventsForDay(c.events, day)

	totalTiles := c.lastRect.W * c.lastRect.H
	if totalTiles <= 8 {
		totalTiles = 10
	}
	slots := totalTiles - 8
	if slots > 0 && len(dayEvents) > slots {
		c.agendaOffset += slots
		if c.agendaOffset >= len(dayEvents) {
			c.agendaOffset = 0
		}
	}
	c.mu.Unlock()
}

func wrapTitleLines(f Font, text string, maxWidth, maxLines int) []string {
	text = strings.TrimSpace(text)
	if text == "" || maxLines <= 0 {
		return nil
	}
	words := strings.Fields(text)
	if len(words) == 0 {
		return nil
	}

	var lines []string
	cur := ""
	for _, word := range words {
		cand := word
		if cur != "" {
			cand = cur + " " + word
		}
		w, _ := f.Measure(cand)
		if w <= maxWidth || cur == "" {
			cur = cand
			continue
		}
		lines = append(lines, fitText(f, cur, maxWidth))
		if len(lines) == maxLines {
			return lines
		}
		cur = word
	}
	if cur != "" && len(lines) < maxLines {
		lines = append(lines, fitText(f, cur, maxWidth))
	}
	return lines
}

func fitText(f Font, s string, maxWidth int) string {
	w, _ := f.Measure(s)
	if w <= maxWidth {
		return s
	}
	runes := []rune(s)
	for len(runes) > 1 {
		runes = runes[:len(runes)-1]
		cand := string(runes) + ".."
		cw, _ := f.Measure(cand)
		if cw <= maxWidth {
			return cand
		}
	}
	return string(runes)
}
