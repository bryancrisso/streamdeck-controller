package alarm

import (
	"math"
	"testing"
	"time"

	"streamdeck/config"
)

func TestEngineTriggerSunriseSnoozeAndStop(t *testing.T) {
	loc := time.UTC
	eng := NewEngine([]config.AlarmConfig{
		{
			ID:         "wake",
			Label:      "WAKE UP",
			Time:       "07:00",
			Enabled:    true,
			Days:       []string{"Mon"},
			SnoozeMins: 5,
			SunriseSec: 60,
		},
	})

	// Monday 2026-12-14 06:59:30 -> halfway through 60s sunrise ramp.
	mon := time.Date(2026, 12, 14, 6, 59, 30, 0, loc)
	res := eng.Tick(mon)
	if res.Triggered != nil {
		t.Fatal("should not trigger before 07:00")
	}
	if !res.SunriseActive || math.Abs(res.SunriseFraction-0.5) > 0.02 {
		t.Fatalf("sunrise = (%v, %.2f), want (true, ~0.50)", res.SunriseActive, res.SunriseFraction)
	}

	// Trigger at 07:00:00.
	t7 := time.Date(2026, 12, 14, 7, 0, 0, 0, loc)
	res = eng.Tick(t7)
	if res.Triggered == nil || res.Triggered.ID != "wake" {
		t.Fatalf("expected wake alarm to trigger at 07:00, got %+v", res)
	}

	// Snooze for 5 minutes -> should re-trigger at 07:05:00.
	if !eng.Snooze(t7, 5*time.Minute) {
		t.Fatal("Snooze returned false")
	}
	if got := eng.NextAlarmSummary(t7.Add(time.Minute)); got != "SNZ 07:05" {
		t.Fatalf("NextAlarmSummary = %q, want SNZ 07:05", got)
	}
	if res := eng.Tick(t7.Add(4 * time.Minute)); res.Triggered != nil {
		t.Fatal("snooze fired early")
	}
	if res := eng.Tick(t7.Add(5 * time.Minute)); res.Triggered == nil || !res.Triggered.Ringing {
		t.Fatal("snooze did not re-trigger at 07:05")
	}

	// Stop clears active alarm; same minute must not double-fire.
	if !eng.Stop() {
		t.Fatal("Stop returned false")
	}
	if res := eng.Tick(t7.Add(15 * time.Second)); res.Triggered != nil {
		t.Fatal("alarm double-fired in same minute")
	}

	// Tuesday 07:00 should not fire Monday-only alarm.
	tue := time.Date(2026, 12, 15, 7, 0, 0, 0, loc)
	if res := eng.Tick(tue); res.Triggered != nil {
		t.Fatal("Monday-only alarm fired on Tuesday")
	}
}
