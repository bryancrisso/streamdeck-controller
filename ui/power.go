package ui

import (
	"context"
	"sync"
	"time"

	"streamdeck"
)

// PowerState represents the display backlight power mode.
type PowerState int

const (
	PowerActive PowerState = iota
	PowerDimmed
	PowerAsleep
)

// BrightnessSetter abstracts the hardware calls used by PowerController.
type BrightnessSetter interface {
	SetBrightness(percent uint8) error
	ClearAll() error
}

// PowerConfig configures display dimming, night sleep, and wake-on-tap behavior.
type PowerConfig struct {
	ActiveBrightness  uint8
	DimBrightness     uint8
	DimAfter          time.Duration
	SleepAfter        time.Duration
	FadeDuration      time.Duration
	WakeSwallowsPress bool
}

// DefaultPowerConfig returns bedside-friendly defaults for active and dimmed brightness.
func DefaultPowerConfig() PowerConfig {
	return PowerConfig{
		ActiveBrightness:  70,
		DimBrightness:     8,
		WakeSwallowsPress: true,
	}
}

// PowerController manages active/dimmed/asleep transitions, idle timeouts,
// smooth brightness fading, and wake-on-tap swallowing.
type PowerController struct {
	hw BrightnessSetter

	mu                sync.Mutex
	cfg               PowerConfig
	state             PowerState
	brightness        uint8
	lastActivity      time.Time
	swallowReleaseKey int
	wakePending       bool
}

// NewPowerController creates a PowerController initialized in PowerActive state.
func NewPowerController(hw BrightnessSetter, cfg PowerConfig) *PowerController {
	if cfg.ActiveBrightness > 100 {
		cfg.ActiveBrightness = 100
	}
	if cfg.DimBrightness > 100 {
		cfg.DimBrightness = 100
	}
	return &PowerController{
		hw:                hw,
		cfg:               cfg,
		state:             PowerActive,
		brightness:        cfg.ActiveBrightness,
		lastActivity:      time.Now(),
		swallowReleaseKey: -1,
	}
}

// State returns the current PowerState.
func (p *PowerController) State() PowerState {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.state
}

// Brightness returns the last configured backlight percentage.
func (p *PowerController) Brightness() uint8 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.brightness
}

// SetConfig updates the PowerConfig at runtime.
func (p *PowerController) SetConfig(cfg PowerConfig) {
	if cfg.ActiveBrightness > 100 {
		cfg.ActiveBrightness = 100
	}
	if cfg.DimBrightness > 100 {
		cfg.DimBrightness = 100
	}
	p.mu.Lock()
	p.cfg = cfg
	p.mu.Unlock()
}

// SetActiveBrightness updates ActiveBrightness (0..100) and applies it
// immediately to the hardware if the display is currently PowerActive.
func (p *PowerController) SetActiveBrightness(percent uint8) error {
	if percent > 100 {
		percent = 100
	}
	p.mu.Lock()
	p.cfg.ActiveBrightness = percent
	active := p.state == PowerActive
	hw := p.hw
	if active {
		p.brightness = percent
	}
	p.mu.Unlock()

	if active && hw != nil {
		return hw.SetBrightness(percent)
	}
	return nil
}

// Apply pushes the brightness for the current power state to the hardware.
func (p *PowerController) Apply() error {
	p.mu.Lock()
	target := p.targetBrightnessLocked(p.state)
	p.brightness = target
	hw := p.hw
	p.mu.Unlock()

	if hw == nil {
		return nil
	}
	return hw.SetBrightness(target)
}

// Wake transitions the display to PowerActive and restores ActiveBrightness.
func (p *PowerController) Wake() error {
	return p.transitionTo(PowerActive, time.Now())
}

// Dim transitions the display to PowerDimmed and lowers brightness to DimBrightness.
func (p *PowerController) Dim() error {
	return p.transitionTo(PowerDimmed, time.Now())
}

// Sleep blanks all keys and drops backlight brightness to 0.
func (p *PowerController) Sleep() error {
	return p.transitionTo(PowerAsleep, time.Now())
}

// FadeBrightness smoothly steps hardware brightness from the current level to target.
func (p *PowerController) FadeBrightness(ctx context.Context, target uint8, duration time.Duration) error {
	if target > 100 {
		target = 100
	}
	p.mu.Lock()
	start := p.brightness
	hw := p.hw
	p.mu.Unlock()

	if hw == nil {
		p.mu.Lock()
		p.brightness = target
		p.mu.Unlock()
		return nil
	}
	if duration <= 0 || start == target {
		p.mu.Lock()
		p.brightness = target
		p.mu.Unlock()
		return hw.SetBrightness(target)
	}

	steps := int(maxInt(1, int(duration/(25*time.Millisecond))))
	if steps > 20 {
		steps = 20
	}
	stepDur := duration / time.Duration(steps)
	ticker := time.NewTicker(stepDur)
	defer ticker.Stop()

	for i := 1; i <= steps; i++ {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			frac := float64(i) / float64(steps)
			val := uint8(float64(start) + (float64(target)-float64(start))*frac + 0.5)
			if err := hw.SetBrightness(val); err != nil {
				return err
			}
			p.mu.Lock()
			p.brightness = val
			p.mu.Unlock()
		}
	}
	return nil
}

// OnKeyEvent updates activity timestamps and handles wake-on-tap. If true is
// returned, the caller should swallow the event rather than passing it to widgets.
func (p *PowerController) OnKeyEvent(ev streamdeck.KeyEvent) (swallow bool) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.lastActivity = ev.Time
	if p.lastActivity.IsZero() {
		p.lastActivity = time.Now()
	}

	if !ev.Pressed && p.swallowReleaseKey == ev.Key {
		p.swallowReleaseKey = -1
		return true
	}

	switch p.state {
	case PowerAsleep:
		if ev.Pressed {
			p.state = PowerActive
			p.wakePending = true
			if p.cfg.WakeSwallowsPress {
				p.swallowReleaseKey = ev.Key
				return true
			}
		}
		return false

	case PowerDimmed:
		if ev.Pressed {
			p.state = PowerActive
			p.wakePending = true
		}
		return false

	default:
		return false
	}
}

// ConsumeWakeNeeded reports whether a key event triggered a wake transition
// whose brightness change has not yet been pushed to the hardware.
func (p *PowerController) ConsumeWakeNeeded() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.wakePending {
		return false
	}
	p.wakePending = false
	return true
}

// Tick evaluates idle timeouts at now and transitions between Active, Dimmed,
// and Asleep when configured thresholds elapse.
func (p *PowerController) Tick(now time.Time) (changed bool, err error) {
	p.mu.Lock()
	idle := now.Sub(p.lastActivity)
	cur := p.state
	cfg := p.cfg

	next := cur
	if cfg.SleepAfter > 0 && idle >= cfg.SleepAfter {
		next = PowerAsleep
	} else if cfg.DimAfter > 0 && idle >= cfg.DimAfter && cur == PowerActive {
		next = PowerDimmed
	}
	p.mu.Unlock()

	if next == cur {
		return false, nil
	}
	if err := p.transitionTo(next, now); err != nil {
		return false, err
	}
	return true, nil
}

func (p *PowerController) transitionTo(next PowerState, now time.Time) error {
	p.mu.Lock()
	p.state = next
	p.wakePending = false
	if next == PowerActive {
		p.lastActivity = now
	}
	target := p.targetBrightnessLocked(next)
	hw := p.hw
	p.brightness = target
	p.mu.Unlock()

	if hw == nil {
		return nil
	}
	if next == PowerAsleep {
		if err := hw.SetBrightness(0); err != nil {
			return err
		}
		return hw.ClearAll()
	}
	return hw.SetBrightness(target)
}

func (p *PowerController) targetBrightnessLocked(state PowerState) uint8 {
	switch state {
	case PowerActive:
		return p.cfg.ActiveBrightness
	case PowerDimmed:
		return p.cfg.DimBrightness
	case PowerAsleep:
		return 0
	default:
		return p.cfg.ActiveBrightness
	}
}
