package main

import (
	"context"
	"image"
	"path/filepath"
	"testing"
	"time"

	"streamdeck/config"
	"streamdeck/statusapi"
	"streamdeck/ui"
)

func TestDaemonBuildPagesAndStatusWidgets(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	cfg := config.DefaultConfig()

	d, err := newDaemon(context.Background(), cfgPath, cfg)
	if err != nil {
		t.Fatalf("newDaemon: %v", err)
	}
	if d.pages.Count() != 3 {
		t.Fatalf("pages.Count = %d, want 3", d.pages.Count())
	}

	// Push a status and render the home page's status_list widget.
	now := time.Now()
	if _, err := d.statusStore.Upsert(now, statusapi.PushRequest{
		ID: "backup", Label: "BACKUP", Value: "OK", Level: "ok", TTL: "1h",
	}); err != nil {
		t.Fatalf("Upsert: %v", err)
	}

	home := d.pages.Current()
	pl, ok := home.WidgetAt(0, 1)
	if !ok {
		t.Fatal("expected status_list widget at (0,1)")
	}
	tiles := []*image.RGBA{
		image.NewRGBA(image.Rect(0, 0, 72, 72)),
		image.NewRGBA(image.Rect(0, 0, 72, 72)),
		image.NewRGBA(image.Rect(0, 0, 72, 72)),
	}
	pl.Widget.Render(ui.RenderContext{Theme: ui.ThemeDark, Now: now, KeyWidth: 72, KeyHeight: 72, Cols: 5, Rows: 3}, pl.Rect, tiles)

	// Hot-reload config with a pinned status widget.
	cfg.Pages[0].Widgets = []config.WidgetConfig{
		{Type: "clock", Col: 0, Row: 0, W: 5, H: 1},
		{Type: "status", Col: 0, Row: 1, W: 1, H: 1, StatusID: "backup"},
	}
	if err := d.ApplyConfig(cfg); err != nil {
		t.Fatalf("ApplyConfig: %v", err)
	}
	if _, ok := d.pages.Current().WidgetAt(0, 1); !ok {
		t.Fatal("expected pinned status widget after hot-reload")
	}
}
