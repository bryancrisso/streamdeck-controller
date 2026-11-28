package ui

import (
	"context"
	"image"
	"image/color"
	"sync"
	"testing"
	"time"

	"streamdeck"
)

type fakeDeckTarget struct {
	mu         sync.Mutex
	model      streamdeck.Model
	uploads    map[int]int
	brightness []uint8
	clearedAll int
	eventsCh   chan streamdeck.KeyEvent
	errCh      chan error
}

func newFakeDeckTarget() *fakeDeckTarget {
	return &fakeDeckTarget{
		model:    streamdeck.ModelMK2,
		uploads:  make(map[int]int),
		eventsCh: make(chan streamdeck.KeyEvent, 32),
		errCh:    make(chan error, 1),
	}
}

func (f *fakeDeckTarget) Model() streamdeck.Model {
	return f.model
}

func (f *fakeDeckTarget) SetKeyImage(key int, img image.Image) error {
	f.mu.Lock()
	f.uploads[key]++
	f.mu.Unlock()
	return nil
}

func (f *fakeDeckTarget) SetBrightness(percent uint8) error {
	f.mu.Lock()
	f.brightness = append(f.brightness, percent)
	f.mu.Unlock()
	return nil
}

func (f *fakeDeckTarget) ClearKey(key int) error {
	return nil
}

func (f *fakeDeckTarget) ClearAll() error {
	f.mu.Lock()
	f.clearedAll++
	f.mu.Unlock()
	return nil
}

func (f *fakeDeckTarget) EventsWithOptions(ctx context.Context, opts streamdeck.EventOptions) (<-chan streamdeck.KeyEvent, <-chan error) {
	return f.eventsCh, f.errCh
}

func (f *fakeDeckTarget) uploadCount(key int) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.uploads[key]
}

type stubSpanWidget struct {
	mu         sync.Mutex
	color      color.RGBA
	lastCol    int
	lastRow    int
	tapCount   int
}

func (s *stubSpanWidget) Render(ctx RenderContext, rect Rect, tiles []*image.RGBA) {
	s.mu.Lock()
	col := s.color
	s.mu.Unlock()
	for _, tile := range tiles {
		Fill(tile, col)
	}
}

func (s *stubSpanWidget) HandleGesture(ev GestureEvent, localCol, localRow int) {
	if ev.Kind != GestureTap {
		return
	}
	s.mu.Lock()
	s.lastCol = localCol
	s.lastRow = localRow
	s.tapCount++
	s.mu.Unlock()
}

func TestAppDirtyKeyDiffingAndSpanRouting(t *testing.T) {
	deck := newFakeDeckTarget()
	pages := NewPageStack()
	p := NewPage("home", 5, 3)

	w1 := &stubSpanWidget{color: color.RGBA{R: 255, A: 255}}
	w2 := &stubSpanWidget{color: color.RGBA{G: 255, A: 255}}
	if err := p.Add(Rect{Col: 1, Row: 1, W: 3, H: 1}, w1); err != nil {
		t.Fatalf("Add w1: %v", err)
	}
	if err := p.Add(Rect{Col: 0, Row: 0, W: 1, H: 1}, w2); err != nil {
		t.Fatalf("Add w2: %v", err)
	}
	pages.Register(p)

	app := NewApp(deck, pages, AppConfig{})
	now := time.Now()

	// Frame 1: uploads all 15 keys.
	n, err := app.RenderFrame(now)
	if err != nil || n != 15 {
		t.Fatalf("frame 1 = (%d, %v), want (15, nil)", n, err)
	}

	// Frame 2: identical contents -> 0 uploads.
	n, err = app.RenderFrame(now)
	if err != nil || n != 0 {
		t.Fatalf("frame 2 = (%d, %v), want (0, nil)", n, err)
	}

	// Mutate only w2 (key 0) -> exactly 1 upload.
	w2.mu.Lock()
	w2.color = color.RGBA{B: 255, A: 255}
	w2.mu.Unlock()
	n, err = app.RenderFrame(now)
	if err != nil || n != 1 {
		t.Fatalf("frame 3 = (%d, %v), want (1, nil)", n, err)
	}
	if deck.uploadCount(0) != 2 || deck.uploadCount(6) != 1 {
		t.Fatalf("unexpected upload counts: key0=%d key6=%d", deck.uploadCount(0), deck.uploadCount(6))
	}
}

func TestAppRunSleepWakeSwallowAndOverlay(t *testing.T) {
	deck := newFakeDeckTarget()
	pages := NewPageStack()
	home := NewPage("home", 5, 3)
	w := &stubSpanWidget{color: color.RGBA{R: 120, G: 200, B: 80, A: 255}}
	if err := home.Add(Rect{Col: 1, Row: 1, W: 3, H: 1}, w); err != nil {
		t.Fatal(err)
	}
	pages.Register(home)

	app := NewApp(deck, pages, AppConfig{
		FrameInterval: 15 * time.Millisecond,
		Power: PowerConfig{
			ActiveBrightness:  70,
			DimBrightness:     10,
			WakeSwallowsPress: true,
		},
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	runErr := make(chan error, 1)
	go func() {
		runErr <- app.Run(ctx)
	}()

	// Wait for initial render.
	deadline := time.After(time.Second)
	for app.UploadCount() < 15 {
		select {
		case <-deadline:
			t.Fatal("timed out waiting for initial render")
		default:
			time.Sleep(5 * time.Millisecond)
		}
	}

	// Put display to sleep and send a wake tap on key 7 (middle of span widget at col 2, row 1).
	if err := app.Power().Sleep(); err != nil {
		t.Fatalf("Sleep: %v", err)
	}
	deck.eventsCh <- streamdeck.KeyEvent{Key: 7, Pressed: true, Time: time.Now()}
	deck.eventsCh <- streamdeck.KeyEvent{Key: 7, Pressed: false, Time: time.Now().Add(10 * time.Millisecond)}

	time.Sleep(50 * time.Millisecond)
	w.mu.Lock()
	tapsAfterWake := w.tapCount
	w.mu.Unlock()
	if tapsAfterWake != 0 {
		t.Fatalf("wake tap was not swallowed: tapCount=%d", tapsAfterWake)
	}
	if app.Power().State() != PowerActive {
		t.Fatalf("expected PowerActive after wake tap, got %v", app.Power().State())
	}

	// Now send a real tap on key 8 (col 3, row 1 -> localCol=2, localRow=0).
	deck.eventsCh <- streamdeck.KeyEvent{Key: 8, Pressed: true, Time: time.Now()}
	deck.eventsCh <- streamdeck.KeyEvent{Key: 8, Pressed: false, Time: time.Now().Add(10 * time.Millisecond)}

	time.Sleep(50 * time.Millisecond)
	w.mu.Lock()
	if w.tapCount != 1 || w.lastCol != 2 || w.lastRow != 0 {
		t.Fatalf("unexpected gesture delivery: count=%d local=(%d,%d)", w.tapCount, w.lastCol, w.lastRow)
	}
	w.mu.Unlock()

	// Test overlay takeover and dismissal.
	overlay := NewPage("alert", 5, 3)
	ow := &stubSpanWidget{color: color.RGBA{R: 255, A: 255}}
	_ = overlay.Add(Rect{Col: 0, Row: 0, W: 5, H: 3}, ow)
	pages.SetOverlay(overlay)
	if pages.Current() != overlay {
		t.Fatal("expected overlay to be active")
	}
	pages.ClearOverlay()
	if pages.Current() != home {
		t.Fatal("expected home page after ClearOverlay")
	}

	cancel()
	if err := <-runErr; err != nil {
		t.Fatalf("App.Run returned error: %v", err)
	}
}
