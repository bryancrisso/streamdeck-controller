package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Config is the root JSON configuration shared by the pideck daemon and Web UI.
type Config struct {
	ListenAddr    string         `json:"listen_addr"`
	DebounceMs    int            `json:"debounce_ms"`
	DebounceMode  string         `json:"debounce_mode"` // "leading" or "settle"
	AudioFile     string         `json:"audio_file,omitempty"`
	NightSchedule NightSchedule  `json:"night_schedule"`
	Calendar      CalendarConfig `json:"calendar"`
	Weather       WeatherConfig  `json:"weather"`
	Alarms        []AlarmConfig  `json:"alarms"`
	StatusRules   []StatusRule   `json:"status_rules"`
	Pages         []PageConfig   `json:"pages"`
}

// CalendarConfig configures one or more iCal (.ics) feeds (e.g. Google Calendar).
type CalendarConfig struct {
	Enabled       bool           `json:"enabled"`
	RefreshMins   int            `json:"refresh_mins"`
	StartOnMonday *bool          `json:"start_on_monday,omitempty"`
	Feeds         []CalendarFeed `json:"feeds"`
}

// CalendarFeed describes a single .ics calendar subscription.
type CalendarFeed struct {
	Name  string `json:"name"`
	URL   string `json:"url"`
	Color string `json:"color,omitempty"` // optional hex #RRGGBB
}

// WeatherConfig configures the zero-API-key Open-Meteo weather fetcher.
type WeatherConfig struct {
	Enabled     bool    `json:"enabled"`
	Location    string  `json:"location,omitempty"`
	Latitude    float64 `json:"latitude"`
	Longitude   float64 `json:"longitude"`
	Units       string  `json:"units"` // "c" or "f"
	RefreshMins int     `json:"refresh_mins"`
}

// NightSchedule controls automatic day/night brightness and sleep timeouts.
type NightSchedule struct {
	Enabled         bool   `json:"enabled"`
	Start           string `json:"start"`             // HH:MM (24h), e.g. "22:30"
	End             string `json:"end"`               // HH:MM (24h), e.g. "07:00"
	DayBrightness   uint8  `json:"day_brightness"`    // 0..100
	NightBrightness uint8  `json:"night_brightness"`  // 0..100
	DayDimAfter     string `json:"day_dim_after"`     // Go duration, e.g. "" or "5m"
	DaySleepAfter   string `json:"day_sleep_after"`   // Go duration
	NightDimAfter   string `json:"night_dim_after"`   // Go duration, e.g. "30s"
	NightSleepAfter string `json:"night_sleep_after"` // Go duration, e.g. "2m"
}

// AlarmConfig defines a persistent recurring or one-shot alarm.
type AlarmConfig struct {
	ID         string   `json:"id"`
	Label      string   `json:"label"`
	Time       string   `json:"time"` // HH:MM (24h)
	Enabled    bool     `json:"enabled"`
	Days       []string `json:"days,omitempty"` // Mon, Tue, Wed, Thu, Fri, Sat, Sun; empty = daily
	SnoozeMins int      `json:"snooze_mins"`
	SunriseSec int      `json:"sunrise_sec"` // fade 0 -> day brightness before alarm
}

// StatusRule defines how a pushed status ID (or "*" wildcard) is handled.
type StatusRule struct {
	ID            string   `json:"id"`              // exact status id or "*"
	WakeOnLevels  []string `json:"wake_on_levels"`  // e.g. ["warn", "error"]
	AlertOnLevels []string `json:"alert_on_levels"` // e.g. ["error"]
	ChimeOnAlert  bool     `json:"chime_on_alert"`
	OnExpire      string   `json:"on_expire"` // "hide", "stale", or "warn"
	TapCommand    string   `json:"tap_command,omitempty"`
	TapDismiss    bool     `json:"tap_dismiss"`
}

// PageConfig defines a named 5x3 Stream Deck page.
type PageConfig struct {
	Name    string         `json:"name"`
	Widgets []WidgetConfig `json:"widgets"`
}

// WidgetConfig places a widget on a page grid.
type WidgetConfig struct {
	Type       string `json:"type"` // clock, timer, cpu, mem, alarm_toggle, alarm_stepper, brightness, sleep, dim, media, calendar, cal_prev, cal_today, cal_next, nav, status_banner, status, status_list, command
	Col        int    `json:"col"`
	Row        int    `json:"row"`
	W          int    `json:"w"`
	H          int    `json:"h"`
	Label      string `json:"label,omitempty"`
	Icon       string `json:"icon,omitempty"`
	BgColor    string `json:"bg_color,omitempty"`    // optional hex #RRGGBB
	FgColor    string `json:"fg_color,omitempty"`    // optional hex #RRGGBB
	StatusID   string `json:"status_id,omitempty"`   // for type="status"
	Command    string `json:"command,omitempty"`     // for type="command"
	NavAction  string `json:"nav_action,omitempty"`  // next, prev, home, back, switch
	TargetPage string `json:"target_page,omitempty"` // for nav_action="switch"
	Duration   string `json:"duration,omitempty"`    // for type="timer", e.g. "5m"
	Use24Hour  *bool  `json:"use_24h,omitempty"`     // for type="clock"
}

// DefaultPath returns ~/.config/pideck/config.json.
func DefaultPath() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "pideck-config.json"
	}
	return filepath.Join(home, ".config", "pideck", "config.json")
}

// DefaultConfig returns a ready-to-run 3-page alarm clock & dashboard layout.
func DefaultConfig() Config {
	use24 := true
	startMon := true
	return Config{
		ListenAddr:   ":80",
		DebounceMs:   25,
		DebounceMode: "leading",
		NightSchedule: NightSchedule{
			Enabled:         true,
			Start:           "22:30",
			End:             "07:00",
			DayBrightness:   70,
			NightBrightness: 6,
			NightDimAfter:   "20s",
			NightSleepAfter: "2m",
		},
		Calendar: CalendarConfig{
			Enabled:       false,
			RefreshMins:   15,
			StartOnMonday: &startMon,
			Feeds:         []CalendarFeed{},
		},
		Weather: WeatherConfig{
			Enabled:     false,
			Units:       "c",
			RefreshMins: 15,
		},
		Alarms: []AlarmConfig{
			{
				ID:         "weekday-wake",
				Label:      "WAKE UP",
				Time:       "07:00",
				Enabled:    true,
				Days:       []string{"Mon", "Tue", "Wed", "Thu", "Fri"},
				SnoozeMins: 9,
				SunriseSec: 60,
			},
		},
		StatusRules: []StatusRule{
			{
				ID:            "*",
				WakeOnLevels:  []string{"warn", "error"},
				AlertOnLevels: []string{"error"},
				ChimeOnAlert:  false,
				OnExpire:      "stale",
				TapDismiss:    true,
			},
		},
		Pages: []PageConfig{
			{
				Name: "home",
				Widgets: []WidgetConfig{
					{Type: "clock", Col: 0, Row: 0, W: 5, H: 1, Use24Hour: &use24},
					{Type: "status_list", Col: 0, Row: 1, W: 3, H: 1},
					{Type: "cpu", Col: 3, Row: 1, W: 1, H: 1, Label: "CPU"},
					{Type: "timer", Col: 4, Row: 1, W: 1, H: 1, Label: "TIMER", Duration: "5m"},
					{Type: "alarm_toggle", Col: 0, Row: 2, W: 1, H: 1, Label: "ALARM"},
					{Type: "sleep", Col: 1, Row: 2, W: 1, H: 1, Label: "SLEEP"},
					{Type: "dim", Col: 2, Row: 2, W: 1, H: 1, Label: "DIM"},
					{Type: "mem", Col: 3, Row: 2, W: 1, H: 1, Label: "MEM"},
					{Type: "nav", Col: 4, Row: 2, W: 1, H: 1, Label: "CTRL", NavAction: "next"},
				},
			},
			{
				Name: "controls",
				Widgets: []WidgetConfig{
					{Type: "media", Col: 0, Row: 0, W: 5, H: 1},
					{Type: "alarm_stepper", Col: 0, Row: 1, W: 3, H: 1, Label: "ALARM"},
					{Type: "brightness", Col: 3, Row: 1, W: 2, H: 1, Label: "BRT"},
					{Type: "nav", Col: 0, Row: 2, W: 1, H: 1, Label: "HOME", NavAction: "prev"},
					{Type: "status_list", Col: 1, Row: 2, W: 3, H: 1},
					{Type: "nav", Col: 4, Row: 2, W: 1, H: 1, Label: "CAL", NavAction: "next"},
				},
			},
			{
				Name: "calendar",
				Widgets: []WidgetConfig{
					{Type: "calendar", Col: 0, Row: 0, W: 5, H: 2},
					{Type: "nav", Col: 0, Row: 2, W: 1, H: 1, Label: "CTRL", NavAction: "prev"},
					{Type: "cal_prev", Col: 1, Row: 2, W: 1, H: 1, Label: "-WK"},
					{Type: "cal_today", Col: 2, Row: 2, W: 1, H: 1, Label: "TODAY"},
					{Type: "cal_next", Col: 3, Row: 2, W: 1, H: 1, Label: "+WK"},
					{Type: "nav", Col: 4, Row: 2, W: 1, H: 1, Label: "HOME", NavAction: "next"},
				},
			},
		},
	}
}

// LoadOrCreate loads JSON config from path, creating it with DefaultConfig if missing.
func LoadOrCreate(path string) (Config, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		cfg := DefaultConfig()
		if saveErr := Save(path, cfg); saveErr != nil {
			return cfg, fmt.Errorf("config create %s: %w", path, saveErr)
		}
		return cfg, nil
	}
	if err != nil {
		return Config{}, fmt.Errorf("config read %s: %w", path, err)
	}

	var cfg Config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return Config{}, fmt.Errorf("config parse %s: %w", path, err)
	}
	cfg.Normalize()
	if err := cfg.Validate(5, 3); err != nil {
		return Config{}, fmt.Errorf("config validate %s: %w", path, err)
	}
	return cfg, nil
}

// Save atomically writes cfg as indented JSON to path.
func Save(path string, cfg Config) error {
	cfg.Normalize()
	if err := cfg.Validate(5, 3); err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Normalize fills in sensible defaults for omitted fields.
func (c *Config) Normalize() {
	if strings.TrimSpace(c.ListenAddr) == "" {
		c.ListenAddr = ":80"
	}
	if c.DebounceMode == "" {
		c.DebounceMode = "leading"
	}
	if c.NightSchedule.DayBrightness == 0 {
		c.NightSchedule.DayBrightness = 70
	}
	if c.NightSchedule.DayBrightness > 100 {
		c.NightSchedule.DayBrightness = 100
	}
	if c.NightSchedule.NightBrightness > 100 {
		c.NightSchedule.NightBrightness = 100
	}
	if c.Calendar.RefreshMins <= 0 {
		c.Calendar.RefreshMins = 15
	}
	if c.Weather.RefreshMins <= 0 {
		c.Weather.RefreshMins = 15
	}
	c.Weather.Units = strings.ToLower(strings.TrimSpace(c.Weather.Units))
	if c.Weather.Units == "" {
		c.Weather.Units = "c"
	}
	for i := range c.Alarms {
		if c.Alarms[i].ID == "" {
			c.Alarms[i].ID = fmt.Sprintf("alarm-%d", i+1)
		}
		if c.Alarms[i].SnoozeMins <= 0 {
			c.Alarms[i].SnoozeMins = 9
		}
	}
	for i := range c.StatusRules {
		if c.StatusRules[i].OnExpire == "" {
			c.StatusRules[i].OnExpire = "stale"
		}
	}
	for pi := range c.Pages {
		for wi := range c.Pages[pi].Widgets {
			if c.Pages[pi].Widgets[wi].W <= 0 {
				c.Pages[pi].Widgets[wi].W = 1
			}
			if c.Pages[pi].Widgets[wi].H <= 0 {
				c.Pages[pi].Widgets[wi].H = 1
			}
		}
	}
}

// Validate checks times, durations, debounce settings, and grid bounds/overlaps.
func (c Config) Validate(cols, rows int) error {
	if c.DebounceMode != "leading" && c.DebounceMode != "settle" {
		return fmt.Errorf("invalid debounce_mode %q (expected leading or settle)", c.DebounceMode)
	}
	if c.NightSchedule.Enabled {
		if _, _, err := ParseHHMM(c.NightSchedule.Start); err != nil {
			return fmt.Errorf("invalid night_schedule.start: %w", err)
		}
		if _, _, err := ParseHHMM(c.NightSchedule.End); err != nil {
			return fmt.Errorf("invalid night_schedule.end: %w", err)
		}
	}
	for _, pair := range []struct {
		name string
		val  string
	}{
		{"day_dim_after", c.NightSchedule.DayDimAfter},
		{"day_sleep_after", c.NightSchedule.DaySleepAfter},
		{"night_dim_after", c.NightSchedule.NightDimAfter},
		{"night_sleep_after", c.NightSchedule.NightSleepAfter},
	} {
		if _, err := ParseOptionalDuration(pair.val); err != nil {
			return fmt.Errorf("invalid night_schedule.%s: %w", pair.name, err)
		}
	}
	for _, a := range c.Alarms {
		if _, _, err := ParseHHMM(a.Time); err != nil {
			return fmt.Errorf("alarm %q invalid time: %w", a.ID, err)
		}
	}
	for _, f := range c.Calendar.Feeds {
		if f.Color != "" {
			if _, ok := ParseHexColor(f.Color); !ok {
				return fmt.Errorf("calendar feed %q invalid color %q", f.Name, f.Color)
			}
		}
	}
	if c.Weather.Units != "" && c.Weather.Units != "c" && c.Weather.Units != "f" {
		return fmt.Errorf("invalid weather.units %q (expected c or f)", c.Weather.Units)
	}
	if c.Weather.Enabled {
		if c.Weather.Latitude < -90 || c.Weather.Latitude > 90 || c.Weather.Longitude < -180 || c.Weather.Longitude > 180 {
			return fmt.Errorf("invalid weather coordinates (%.4f, %.4f)", c.Weather.Latitude, c.Weather.Longitude)
		}
	}
	for _, r := range c.StatusRules {
		switch r.OnExpire {
		case "", "hide", "stale", "warn":
		default:
			return fmt.Errorf("status rule %q invalid on_expire %q", r.ID, r.OnExpire)
		}
	}
	if len(c.Pages) == 0 {
		return errors.New("at least one page is required")
	}
	seenPages := make(map[string]bool)
	for _, p := range c.Pages {
		if strings.TrimSpace(p.Name) == "" {
			return errors.New("page name cannot be empty")
		}
		if seenPages[p.Name] {
			return fmt.Errorf("duplicate page name %q", p.Name)
		}
		seenPages[p.Name] = true

		grid := make([][]string, rows)
		for r := range grid {
			grid[r] = make([]string, cols)
		}
		for _, w := range p.Widgets {
			if w.Type == "" {
				return fmt.Errorf("page %q has widget with empty type", p.Name)
			}
			if w.Col < 0 || w.Row < 0 || w.W <= 0 || w.H <= 0 || w.Col+w.W > cols || w.Row+w.H > rows {
				return fmt.Errorf("page %q widget %q (%d,%d %dx%d) out of %dx%d bounds", p.Name, w.Type, w.Col, w.Row, w.W, w.H, cols, rows)
			}
			if w.BgColor != "" {
				if _, ok := ParseHexColor(w.BgColor); !ok {
					return fmt.Errorf("page %q widget %q invalid bg_color %q", p.Name, w.Type, w.BgColor)
				}
			}
			if w.FgColor != "" {
				if _, ok := ParseHexColor(w.FgColor); !ok {
					return fmt.Errorf("page %q widget %q invalid fg_color %q", p.Name, w.Type, w.FgColor)
				}
			}
			for r := w.Row; r < w.Row+w.H; r++ {
				for col := w.Col; col < w.Col+w.W; col++ {
					if grid[r][col] != "" {
						return fmt.Errorf("page %q widget %q overlaps %q at (%d,%d)", p.Name, w.Type, grid[r][col], col, r)
					}
					grid[r][col] = w.Type
				}
			}
		}
	}
	return nil
}

// IsNightAt reports whether now falls inside the configured night window.
func (n NightSchedule) IsNightAt(now time.Time) bool {
	if !n.Enabled {
		return false
	}
	sh, sm, err1 := ParseHHMM(n.Start)
	eh, em, err2 := ParseHHMM(n.End)
	if err1 != nil || err2 != nil {
		return false
	}
	cur := now.Hour()*60 + now.Minute()
	start := sh*60 + sm
	end := eh*60 + em
	if start == end {
		return false
	}
	if start < end {
		return cur >= start && cur < end
	}
	// Overnight range, e.g. 22:30 -> 07:00.
	return cur >= start || cur < end
}

// ParseHHMM parses a 24-hour "HH:MM" string.
func ParseHHMM(s string) (hour, min int, err error) {
	t, err := time.Parse("15:04", strings.TrimSpace(s))
	if err != nil {
		return 0, 0, fmt.Errorf("expected HH:MM, got %q", s)
	}
	return t.Hour(), t.Minute(), nil
}

// ParseOptionalDuration parses a Go duration string, treating empty string as 0.
func ParseOptionalDuration(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if s == "" || s == "0" {
		return 0, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, err
	}
	if d < 0 {
		return 0, fmt.Errorf("negative duration %q", s)
	}
	return d, nil
}

// ParseHexColor parses "#RRGGBB" or "#RGB" into an opaque color.RGBA.
func ParseHexColor(s string) (color.RGBA, bool) {
	s = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "#"))
	switch len(s) {
	case 3:
		r, err1 := strconv.ParseUint(s[0:1]+s[0:1], 16, 8)
		g, err2 := strconv.ParseUint(s[1:2]+s[1:2], 16, 8)
		b, err3 := strconv.ParseUint(s[2:3]+s[2:3], 16, 8)
		if err1 != nil || err2 != nil || err3 != nil {
			return color.RGBA{}, false
		}
		return color.RGBA{R: uint8(r), G: uint8(g), B: uint8(b), A: 255}, true
	case 6:
		r, err1 := strconv.ParseUint(s[0:2], 16, 8)
		g, err2 := strconv.ParseUint(s[2:4], 16, 8)
		b, err3 := strconv.ParseUint(s[4:6], 16, 8)
		if err1 != nil || err2 != nil || err3 != nil {
			return color.RGBA{}, false
		}
		return color.RGBA{R: uint8(r), G: uint8(g), B: uint8(b), A: 255}, true
	default:
		return color.RGBA{}, false
	}
}
