package ui

import (
	"context"
	"sync"
	"testing"
	"time"

	"streamdeck"
)

type fakeBrightnessHW struct {
	mu         sync.Mutex
	brightness []uint8
	cleared    int
}

func (f *fakeBrightnessHW) SetBrightness(p uint8) error {
	f.mu.Lock()
	f.brightness = append(f.brightness, p)
	f.mu.Unlock()
	return nil
}

func (f *fakeBrightnessHW) ClearAll() error {
	f.mu.Lock()
	f.cleared++
	f.mu.Unlock()
	return nil
}

func TestPowerIdleProgressionAndWakeSwallow(t *testing.T) {
	hw := &fakeBrightnessHW{}
	cfg := PowerConfig{
		ActiveBrightness:  80,
		DimBrightness:     5,
		DimAfter:          10 * time.Second,
		SleepAfter:        30 * time.Second,
		WakeSwallowsPress: true,
	}
	pc := NewPowerController(hw, cfg)
	if err := pc.Apply(); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	t0 := time.Now()
	_ = pc.OnKeyEvent(streamdeck.KeyEvent{Key: 0, Pressed: false, Time: t0})

	// Before DimAfter: remains active.
	if changed, err := pc.Tick(t0.Add(5 * time.Second)); err != nil || changed {
		t.Fatalf("Tick(+5s) = (%v, %v), want (false, nil)", changed, err)
	}

	// At +11s: transitions to PowerDimmed.
	if changed, err := pc.Tick(t0.Add(11 * time.Second)); err != nil || !changed || pc.State() != PowerDimmed {
		t.Fatalf("Tick(+11s) = (%v, %v, %v), want PowerDimmed", changed, err, pc.State())
	}

	// At +31s: transitions to PowerAsleep and clears display.
	if changed, err := pc.Tick(t0.Add(31 * time.Second)); err != nil || !changed || pc.State() != PowerAsleep {
		t.Fatalf("Tick(+31s) = (%v, %v, %v), want PowerAsleep", changed, err, pc.State())
	}
	if hw.cleared != 1 {
		t.Fatalf("ClearAll called %d times, want 1", hw.cleared)
	}

	// Wake tap on key 3: press AND matching release are swallowed.
	if !pc.OnKeyEvent(streamdeck.KeyEvent{Key: 3, Pressed: true, Time: t0.Add(32 * time.Second)}) {
		t.Fatal("expected wake press to be swallowed")
	}
	if pc.State() != PowerActive || !pc.ConsumeWakeNeeded() {
		t.Fatal("expected PowerActive with wakePending after wake press")
	}
	if !pc.OnKeyEvent(streamdeck.KeyEvent{Key: 3, Pressed: false, Time: t0.Add(32*time.Second + 20*time.Millisecond)}) {
		t.Fatal("expected wake release to be swallowed")
	}

	// Subsequent press on key 3 passes through normally.
	if pc.OnKeyEvent(streamdeck.KeyEvent{Key: 3, Pressed: true, Time: t0.Add(33 * time.Second)}) {
		t.Fatal("subsequent press should not be swallowed")
	}
}

func TestPowerDimmedWakeDoesNotSwallowAndFade(t *testing.T) {
	hw := &fakeBrightnessHW{}
	pc := NewPowerController(hw, DefaultPowerConfig())

	if err := pc.Dim(); err != nil {
		t.Fatalf("Dim: %v", err)
	}
	if pc.State() != PowerDimmed || pc.Brightness() != 8 {
		t.Fatalf("unexpected dimmed state: %v %d", pc.State(), pc.Brightness())
	}

	if pc.OnKeyEvent(streamdeck.KeyEvent{Key: 1, Pressed: true, Time: time.Now()}) {
		t.Fatal("dimmed wake should not swallow press")
	}
	if pc.State() != PowerActive {
		t.Fatalf("expected PowerActive, got %v", pc.State())
	}

	if err := pc.FadeBrightness(context.Background(), 60, 40*time.Millisecond); err != nil {
		t.Fatalf("FadeBrightness: %v", err)
	}
	if pc.Brightness() != 60 {
		t.Fatalf("brightness after fade = %d, want 60", pc.Brightness())
	}

	if err := pc.SetActiveBrightness(35); err != nil {
		t.Fatalf("SetActiveBrightness: %v", err)
	}
	if pc.Brightness() != 35 {
		t.Fatalf("brightness after SetActiveBrightness = %d, want 35", pc.Brightness())
	}
}
