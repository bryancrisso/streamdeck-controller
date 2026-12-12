package alarm

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"streamdeck/config"
)

// ActiveAlarm represents an alarm currently ringing or snoozed.
type ActiveAlarm struct {
	ID         string    `json:"id"`
	Label      string    `json:"label"`
	Time       string    `json:"time"`
	Ringing    bool      `json:"ringing"`
	SnoozeUntil time.Time `json:"snooze_until,omitempty"`
}

// TickResult reports state changes computed during Engine.Tick.
type TickResult struct {
	Triggered       *ActiveAlarm
	SunriseActive   bool
	SunriseFraction float64 // 0..1 progress during sunrise ramp
}

// Engine evaluates configured alarms, snooze timers, and sunrise wake ramps.
type Engine struct {
	mu           sync.RWMutex
	alarms       []config.AlarmConfig
	active       *ActiveAlarm
	lastFiredKey map[string]string // alarmID -> "YYYY-MM-DD HH:MM"
}

// NewEngine creates an alarm Engine with initial alarms.
func NewEngine(alarms []config.AlarmConfig) *Engine {
	e := &Engine{
		lastFiredKey: make(map[string]string),
	}
	e.SetAlarms(alarms)
	return e
}

// SetAlarms replaces the scheduled alarm list.
func (e *Engine) SetAlarms(alarms []config.AlarmConfig) {
	cp := make([]config.AlarmConfig, len(alarms))
	copy(cp, alarms)
	e.mu.Lock()
	e.alarms = cp
	e.mu.Unlock()
}

// Active returns a copy of the currently ringing or snoozed alarm, if any.
func (e *Engine) Active() *ActiveAlarm {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if e.active == nil {
		return nil
	}
	cp := *e.active
	return &cp
}

// TriggerManual immediately fires a test/manual alarm.
func (e *Engine) TriggerManual(label, timeStr string) ActiveAlarm {
	if label == "" {
		label = "ALARM"
	}
	a := ActiveAlarm{
		ID:      "manual",
		Label:   label,
		Time:    timeStr,
		Ringing: true,
	}
	e.mu.Lock()
	e.active = &a
	e.mu.Unlock()
	return a
}

// Snooze silences the currently ringing alarm and schedules it to ring again after dur.
func (e *Engine) Snooze(now time.Time, dur time.Duration) bool {
	if dur <= 0 {
		dur = 9 * time.Minute
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.active == nil || !e.active.Ringing {
		return false
	}
	e.active.Ringing = false
	e.active.SnoozeUntil = now.Add(dur)
	return true
}

// Stop dismisses any ringing or snoozed alarm.
func (e *Engine) Stop() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.active == nil {
		return false
	}
	e.active = nil
	return true
}

// NextAlarmSummary returns a compact label for the next enabled alarm (e.g. "07:00" or "OFF").
func (e *Engine) NextAlarmSummary(now time.Time) string {
	e.mu.RLock()
	defer e.mu.RUnlock()

	if e.active != nil && !e.active.Ringing && !e.active.SnoozeUntil.IsZero() {
		return "SNZ " + e.active.SnoozeUntil.Format("15:04")
	}

	var (
		bestDelta time.Duration
		bestTime  string
		found     bool
	)
	for _, a := range e.alarms {
		if !a.Enabled {
			continue
		}
		nextAt, ok := nextOccurrence(a, now)
		if !ok {
			continue
		}
		delta := nextAt.Sub(now)
		if !found || delta < bestDelta {
			bestDelta = delta
			bestTime = a.Time
			found = true
		}
	}
	if !found {
		return "OFF"
	}
	return bestTime
}

// Tick evaluates snoozed alarms, scheduled alarms, and sunrise wake ramps at now.
func (e *Engine) Tick(now time.Time) TickResult {
	e.mu.Lock()
	defer e.mu.Unlock()

	// Check snoozed alarm first.
	if e.active != nil && !e.active.Ringing && !e.active.SnoozeUntil.IsZero() && !now.Before(e.active.SnoozeUntil) {
		e.active.Ringing = true
		e.active.SnoozeUntil = time.Time{}
		cp := *e.active
		return TickResult{Triggered: &cp}
	}

	if e.active != nil && e.active.Ringing {
		return TickResult{}
	}

	minuteKey := now.Format("2006-01-02 15:04")
	var (
		sunriseActive bool
		sunriseFrac   float64
	)

	for _, a := range e.alarms {
		if !a.Enabled {
			continue
		}
		h, m, err := config.ParseHHMM(a.Time)
		if err != nil {
			continue
		}

		// Trigger when weekday + HH:MM matches and hasn't fired this minute.
		if matchesWeekday(a.Days, now.Weekday()) && now.Hour() == h && now.Minute() == m {
			if e.lastFiredKey[a.ID] != minuteKey {
				e.lastFiredKey[a.ID] = minuteKey
				act := ActiveAlarm{
					ID:      a.ID,
					Label:   a.Label,
					Time:    a.Time,
					Ringing: true,
				}
				e.active = &act
				cp := act
				return TickResult{Triggered: &cp}
			}
		}

		// Check sunrise wake ramp window before next occurrence.
		if a.SunriseSec > 0 {
			nextAt, ok := nextOccurrence(a, now)
			if ok {
				rem := nextAt.Sub(now)
				ramp := time.Duration(a.SunriseSec) * time.Second
				if rem > 0 && rem <= ramp {
					frac := 1.0 - float64(rem)/float64(ramp)
					if frac > sunriseFrac {
						sunriseActive = true
						sunriseFrac = frac
					}
				}
			}
		}
	}

	return TickResult{
		SunriseActive:   sunriseActive,
		SunriseFraction: sunriseFrac,
	}
}

func nextOccurrence(a config.AlarmConfig, now time.Time) (time.Time, bool) {
	h, m, err := config.ParseHHMM(a.Time)
	if err != nil {
		return time.Time{}, false
	}
	base := time.Date(now.Year(), now.Month(), now.Day(), h, m, 0, 0, now.Location())
	for offset := 0; offset <= 7; offset++ {
		cand := base.AddDate(0, 0, offset)
		if !cand.After(now) {
			continue
		}
		if matchesWeekday(a.Days, cand.Weekday()) {
			return cand, true
		}
	}
	return time.Time{}, false
}

func matchesWeekday(days []string, wd time.Weekday) bool {
	if len(days) == 0 {
		return true
	}
	short := strings.ToLower(wd.String()[:3])
	for _, d := range days {
		d = strings.ToLower(strings.TrimSpace(d))
		if len(d) >= 3 && d[:3] == short {
			return true
		}
	}
	return false
}

// SnoozeDurationFor returns the configured snooze duration for alarmID (default 9m).
func (e *Engine) SnoozeDurationFor(alarmID string) time.Duration {
	e.mu.RLock()
	defer e.mu.RUnlock()
	for _, a := range e.alarms {
		if a.ID == alarmID && a.SnoozeMins > 0 {
			return time.Duration(a.SnoozeMins) * time.Minute
		}
	}
	return 9 * time.Minute
}

func (a ActiveAlarm) String() string {
	return fmt.Sprintf("%s (%s)", a.Label, a.Time)
}
