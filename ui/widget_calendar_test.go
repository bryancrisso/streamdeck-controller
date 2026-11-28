package ui

import (
	"image/color"
	"testing"
	"time"
)

func TestWeekCalendarWeekRangeAndNavigation(t *testing.T) {
	loc := time.UTC
	now := time.Date(2026, 11, 28, 16, 0, 0, 0, loc) // Saturday, Nov 28 2026

	cal := NewWeekCalendar()
	cal.NowFunc = func() time.Time { return now }

	var weekCallbacks int
	cal.OnWeekChange = func(start, end time.Time) {
		weekCallbacks++
	}

	// Monday-start week containing Sat Nov 28 -> Mon Nov 23 .. Mon Nov 30.
	start, end := cal.WeekRange(now)
	wantStart := time.Date(2026, 11, 23, 0, 0, 0, 0, loc)
	wantEnd := time.Date(2026, 11, 30, 0, 0, 0, 0, loc)
	if !start.Equal(wantStart) || !end.Equal(wantEnd) {
		t.Fatalf("WeekRange(Mon) = (%v, %v), want (%v, %v)", start, end, wantStart, wantEnd)
	}
	// Auto-selected day defaults to today (Nov 28).
	if got := cal.SelectedDate(now); !got.Equal(time.Date(2026, 11, 28, 0, 0, 0, 0, loc)) {
		t.Fatalf("SelectedDate = %v, want 2026-11-28", got)
	}

	cal.NextWeek()
	startNext, _ := cal.WeekRange(now)
	if !startNext.Equal(wantStart.AddDate(0, 0, 7)) {
		t.Fatalf("NextWeek start = %v, want 2026-11-30", startNext)
	}

	cal.PrevWeek()
	cal.PrevWeek()
	startPrev, _ := cal.WeekRange(now)
	if !startPrev.Equal(wantStart.AddDate(0, 0, -7)) {
		t.Fatalf("PrevWeek start = %v, want 2026-11-16", startPrev)
	}

	cal.GoToday()
	startToday, _ := cal.WeekRange(now)
	if !startToday.Equal(wantStart) || weekCallbacks != 4 {
		t.Fatalf("GoToday = %v, callbacks = %d, want %v and 4", startToday, weekCallbacks, wantStart)
	}

	// Sunday-start week containing Sat Nov 28 -> Sun Nov 22 .. Sun Nov 29.
	cal.StartOnMonday = false
	sunStart, _ := cal.WeekRange(now)
	if !sunStart.Equal(time.Date(2026, 11, 22, 0, 0, 0, 0, loc)) {
		t.Fatalf("WeekRange(Sun) = %v, want 2026-11-22", sunStart)
	}
}

func TestWeekCalendarEventsSortingAndOverlap(t *testing.T) {
	loc := time.UTC
	cal := NewWeekCalendar()

	day := time.Date(2026, 11, 28, 0, 0, 0, 0, loc)
	cal.SetEvents([]CalendarEvent{
		{
			ID:    "late",
			Title: "Dinner",
			Start: time.Date(2026, 11, 28, 19, 0, 0, 0, loc),
			End:   time.Date(2026, 11, 28, 20, 30, 0, 0, loc),
		},
		{
			ID:     "allday",
			Title:  "Weekend Trip",
			Start:  time.Date(2026, 11, 28, 0, 0, 0, 0, loc),
			End:    time.Date(2026, 11, 30, 0, 0, 0, 0, loc),
			AllDay: true,
		},
		{
			ID:    "early",
			Title: "Coffee",
			Start: time.Date(2026, 11, 28, 9, 0, 0, 0, loc),
			End:   time.Date(2026, 11, 28, 9, 45, 0, 0, loc),
		},
		{
			ID:    "other",
			Title: "Next Day",
			Start: time.Date(2026, 11, 29, 10, 0, 0, 0, loc),
			End:   time.Date(2026, 11, 29, 11, 0, 0, 0, loc),
		},
	})

	got := cal.EventsForDay(day)
	if len(got) != 3 {
		t.Fatalf("EventsForDay(Nov 28) = %d, want 3: %+v", len(got), got)
	}
	if got[0].ID != "allday" || got[1].ID != "early" || got[2].ID != "late" {
		t.Fatalf("unexpected sort order: %+v", got)
	}

	// Multi-day all-day event overlaps Nov 29 as well.
	gotNext := cal.EventsForDay(day.AddDate(0, 0, 1))
	if len(gotNext) != 2 || gotNext[0].ID != "allday" || gotNext[1].ID != "other" {
		t.Fatalf("EventsForDay(Nov 29) = %+v", gotNext)
	}
}

func TestWeekCalendarRenderAndGestures(t *testing.T) {
	loc := time.UTC
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, loc) // Sat -> index 5 (Mon=0)

	cal := NewWeekCalendar()
	cal.NowFunc = func() time.Time { return now }
	cal.SetEvents([]CalendarEvent{
		{ID: "1", Title: "Standup Meeting", Start: now.Add(-3 * time.Hour), End: now.Add(-2 * time.Hour), Color: color.RGBA{R: 56, G: 189, B: 248, A: 255}},
		{ID: "2", Title: "Lunch with Alex", Start: now.Add(time.Hour), End: now.Add(2 * time.Hour), Color: color.RGBA{R: 52, G: 211, B: 153, A: 255}},
		{ID: "3", Title: "Gym Session", Start: now.Add(5 * time.Hour), End: now.Add(6 * time.Hour), Color: color.RGBA{R: 251, G: 191, B: 36, A: 255}},
		{ID: "4", Title: "Monday Sync", Start: time.Date(2026, 11, 23, 10, 0, 0, 0, loc), End: time.Date(2026, 11, 23, 11, 0, 0, 0, loc)},
	})

	for _, tc := range []struct {
		name  string
		theme Theme
		dim   bool
	}{
		{"Dark", ThemeDark, false},
		{"Night", ThemeNight, true},
	} {
		ctx := RenderContext{
			Theme:     tc.theme,
			Now:       now,
			KeyWidth:  72,
			KeyHeight: 72,
			Cols:      5,
			Rows:      3,
			Dimmed:    tc.dim,
		}
		tiles := makeTiles(10)
		cal.Render(ctx, Rect{Col: 0, Row: 0, W: 5, H: 2}, tiles)
		assertTilesLit(t, tc.name+"/WeekCalendar", tiles)
	}

	// Cycle agenda by tapping agenda tile (col 3, row 1).
	cal.HandleGesture(GestureEvent{Kind: GestureTap}, 3, 1)
	if cal.agendaOffset != 2 {
		t.Fatalf("agendaOffset = %d, want 2 after cycling 3 events across 2 slots", cal.agendaOffset)
	}
	cal.HandleGesture(GestureEvent{Kind: GestureTap}, 3, 1)
	if cal.agendaOffset != 0 {
		t.Fatalf("agendaOffset = %d, want wrap back to 0", cal.agendaOffset)
	}

	// Select Monday (col 0, row 0).
	var selectedDay time.Time
	var selectedEvs []CalendarEvent
	cal.OnSelectDay = func(day time.Time, evs []CalendarEvent) {
		selectedDay = day
		selectedEvs = evs
	}
	cal.HandleGesture(GestureEvent{Kind: GestureTap}, 0, 0)
	if !selectedDay.Equal(time.Date(2026, 11, 23, 0, 0, 0, 0, loc)) || len(selectedEvs) != 1 || selectedEvs[0].ID != "4" {
		t.Fatalf("OnSelectDay got (%v, %+v)", selectedDay, selectedEvs)
	}
}
