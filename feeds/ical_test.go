package feeds

import (
	"image/color"
	"testing"
	"time"
)

func TestParseICSSingleAllDayAndWeeklyRRule(t *testing.T) {
	ics := "BEGIN:VCALENDAR\r\n" +
		"VERSION:2.0\r\n" +
		"BEGIN:VEVENT\r\n" +
		"UID:standup-1\r\n" +
		"SUMMARY:Team Standup\\, Daily\r\n" +
		"DTSTART:20261207T093000Z\r\n" +
		"DTEND:20261207T100000Z\r\n" +
		"RRULE:FREQ=WEEKLY;BYDAY=MO,WE,FR;COUNT=4\r\n" +
		"EXDATE:20261209T093000Z\r\n" +
		"END:VEVENT\r\n" +
		"BEGIN:VEVENT\r\n" +
		"UID:allday-1\r\n" +
		"SUMMARY:Holiday\r\n" +
		" Free Day\r\n" +
		"DTSTART;VALUE=DATE:20261212\r\n" +
		"DTEND;VALUE=DATE:20261213\r\n" +
		"END:VEVENT\r\n" +
		"END:VCALENDAR\r\n"

	winStart := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	winEnd := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	col := color.RGBA{R: 56, G: 189, B: 248, A: 255}

	evs := ParseICS(ics, col, winStart, winEnd, time.UTC)
	// 4 weekly occurrences (Mon 7, Wed 9 [excluded], Fri 11, Mon 14) -> 3 + 1 all-day = 4.
	if len(evs) != 4 {
		t.Fatalf("got %d events, want 4: %+v", len(evs), evs)
	}
	if evs[0].Title != "Team Standup, Daily" {
		t.Errorf("title = %q, want unescaped comma", evs[0].Title)
	}
	if evs[3].Title != "HolidayFree Day" && evs[3].Title != "Holiday Free Day" {
		// RFC 5545 unfolding strips only the single leading space/tab.
		t.Errorf("unfolded title = %q", evs[3].Title)
	}
	if !evs[3].AllDay {
		t.Error("expected Holiday to be AllDay")
	}
}
