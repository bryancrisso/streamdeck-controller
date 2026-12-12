package config

import (
	"path/filepath"
	"testing"
	"time"
)

func TestLoadOrCreateAndSaveRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pideck", "config.json")

	cfg, err := LoadOrCreate(path)
	if err != nil {
		t.Fatalf("LoadOrCreate: %v", err)
	}
	if len(cfg.Pages) != 3 || len(cfg.Alarms) != 1 {
		t.Fatalf("unexpected default config: pages=%d alarms=%d", len(cfg.Pages), len(cfg.Alarms))
	}

	cfg.ListenAddr = "127.0.0.1:9000"
	if err := Save(path, cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}

	reloaded, err := LoadOrCreate(path)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if reloaded.ListenAddr != "127.0.0.1:9000" {
		t.Fatalf("ListenAddr = %q, want 127.0.0.1:9000", reloaded.ListenAddr)
	}
}

func TestConfigValidation(t *testing.T) {
	cfg := DefaultConfig()
	if err := cfg.Validate(5, 3); err != nil {
		t.Fatalf("default config failed validation: %v", err)
	}

	// Overlapping widgets should fail.
	bad := DefaultConfig()
	bad.Pages[0].Widgets = append(bad.Pages[0].Widgets, WidgetConfig{Type: "sleep", Col: 0, Row: 0, W: 1, H: 1})
	if err := bad.Validate(5, 3); err == nil {
		t.Fatal("expected overlap validation error")
	}

	// Out-of-bounds widget should fail.
	oob := DefaultConfig()
	oob.Pages[0].Widgets = []WidgetConfig{{Type: "clock", Col: 2, Row: 0, W: 4, H: 1}}
	if err := oob.Validate(5, 3); err == nil {
		t.Fatal("expected out-of-bounds validation error")
	}

	// Hex color parsing & validation.
	if c, ok := ParseHexColor("#38bdf8"); !ok || c.R != 0x38 || c.G != 0xbd || c.B != 0xf8 {
		t.Fatalf("ParseHexColor(#38bdf8) = (%+v, %v)", c, ok)
	}
	badCol := DefaultConfig()
	badCol.Pages[0].Widgets = []WidgetConfig{{Type: "sleep", Col: 0, Row: 0, W: 1, H: 1, BgColor: "not-a-color"}}
	if err := badCol.Validate(5, 3); err == nil {
		t.Fatal("expected invalid bg_color validation error")
	}
}

func TestNightScheduleIsNightAt(t *testing.T) {
	ns := NightSchedule{Enabled: true, Start: "22:30", End: "07:00"}
	mk := func(h, m int) time.Time { return time.Date(2026, 12, 12, h, m, 0, 0, time.UTC) }

	if !ns.IsNightAt(mk(23, 0)) {
		t.Error("23:00 should be night")
	}
	if !ns.IsNightAt(mk(3, 15)) {
		t.Error("03:15 should be night")
	}
	if ns.IsNightAt(mk(7, 0)) {
		t.Error("07:00 should be day")
	}
	if ns.IsNightAt(mk(14, 0)) {
		t.Error("14:00 should be day")
	}
}
