package ui

import (
	"context"
	"time"

	"streamdeck"
)

// GestureKind classifies high-level button gestures derived from key press/release edges.
type GestureKind int

const (
	GesturePress GestureKind = iota
	GestureRelease
	GestureTap
	GestureLongPress
	GestureRepeat
)

// GestureEvent represents a recognized physical button gesture.
type GestureEvent struct {
	Key          int
	Kind         GestureKind
	Time         time.Time
	HoldDuration time.Duration
	RepeatCount  int
}

// GestureConfig configures thresholds for long-press and hold-to-repeat detection.
type GestureConfig struct {
	// LongPressDelay sets how long a key must be held to emit GestureLongPress.
	// Zero uses the default 500ms; a negative value disables long-press detection.
	LongPressDelay time.Duration
	// RepeatDelay sets the initial delay before emitting GestureRepeat events
	// when RepeatInterval > 0. Zero uses 400ms.
	RepeatDelay time.Duration
	// RepeatInterval sets the interval between GestureRepeat events.
	// Values <= 0 disable hold-to-repeat.
	RepeatInterval time.Duration
}

func (c GestureConfig) normalized() GestureConfig {
	if c.LongPressDelay == 0 {
		c.LongPressDelay = 500 * time.Millisecond
	}
	if c.RepeatDelay == 0 {
		c.RepeatDelay = 400 * time.Millisecond
	}
	return c
}

type keyGestureState struct {
	pressed     bool
	pressTime   time.Time
	longFired   bool
	repeatCount int

	longTimer   *time.Timer
	longGen     uint64
	repeatTimer *time.Timer
	repeatGen   uint64
}

type gestureTick struct {
	key    int
	gen    uint64
	isLong bool
}

// RecognizeGestures converts raw press/release KeyEvents into high-level
// GestureEvents (press, release, tap, long-press, and optional repeat).
func RecognizeGestures(ctx context.Context, in <-chan streamdeck.KeyEvent, cfg GestureConfig) <-chan GestureEvent {
	cfg = cfg.normalized()
	out := make(chan GestureEvent, maxInt(cap(in)*2, 16))
	done := make(chan struct{})
	tickCh := make(chan gestureTick, 64)

	go func() {
		states := make(map[int]*keyGestureState)

		defer func() {
			for _, st := range states {
				if st.longTimer != nil {
					st.longTimer.Stop()
				}
				if st.repeatTimer != nil {
					st.repeatTimer.Stop()
				}
			}
			close(done)
			close(out)
		}()

		emit := func(ev GestureEvent) bool {
			select {
			case out <- ev:
				return true
			case <-ctx.Done():
				return false
			}
		}

		armLong := func(key int, st *keyGestureState, d time.Duration) {
			if st.longTimer != nil {
				st.longTimer.Stop()
			}
			st.longGen++
			gen := st.longGen
			st.longTimer = time.AfterFunc(d, func() {
				select {
				case tickCh <- gestureTick{key: key, gen: gen, isLong: true}:
				case <-done:
				}
			})
		}

		armRepeat := func(key int, st *keyGestureState, d time.Duration) {
			if st.repeatTimer != nil {
				st.repeatTimer.Stop()
			}
			st.repeatGen++
			gen := st.repeatGen
			st.repeatTimer = time.AfterFunc(d, func() {
				select {
				case tickCh <- gestureTick{key: key, gen: gen, isLong: false}:
				case <-done:
				}
			})
		}

		cancelTimers := func(st *keyGestureState) {
			if st.longTimer != nil {
				st.longTimer.Stop()
				st.longTimer = nil
			}
			st.longGen++
			if st.repeatTimer != nil {
				st.repeatTimer.Stop()
				st.repeatTimer = nil
			}
			st.repeatGen++
		}

		for {
			select {
			case <-ctx.Done():
				return

			case ev, ok := <-in:
				if !ok {
					return
				}
				st, exists := states[ev.Key]
				if !exists {
					st = &keyGestureState{}
					states[ev.Key] = st
				}

				if ev.Pressed {
					if st.pressed {
						continue
					}
					st.pressed = true
					st.pressTime = ev.Time
					st.longFired = false
					st.repeatCount = 0

					if !emit(GestureEvent{Key: ev.Key, Kind: GesturePress, Time: ev.Time}) {
						return
					}
					if cfg.LongPressDelay > 0 {
						armLong(ev.Key, st, cfg.LongPressDelay)
					}
					if cfg.RepeatInterval > 0 {
						initial := cfg.RepeatDelay
						if initial <= 0 {
							initial = cfg.RepeatInterval
						}
						armRepeat(ev.Key, st, initial)
					}
				} else {
					if !st.pressed {
						continue
					}
					cancelTimers(st)
					st.pressed = false
					held := ev.Time.Sub(st.pressTime)
					if held < 0 {
						held = 0
					}

					if !emit(GestureEvent{
						Key:          ev.Key,
						Kind:         GestureRelease,
						Time:         ev.Time,
						HoldDuration: held,
						RepeatCount:  st.repeatCount,
					}) {
						return
					}
					if !st.longFired && st.repeatCount == 0 {
						if !emit(GestureEvent{
							Key:          ev.Key,
							Kind:         GestureTap,
							Time:         ev.Time,
							HoldDuration: held,
						}) {
							return
						}
					}
				}

			case tick := <-tickCh:
				st, ok := states[tick.key]
				if !ok || !st.pressed {
					continue
				}
				now := time.Now()
				held := now.Sub(st.pressTime)
				if held < 0 {
					held = 0
				}

				if tick.isLong {
					if tick.gen != st.longGen {
						continue
					}
					st.longTimer = nil
					st.longFired = true
					if !emit(GestureEvent{
						Key:          tick.key,
						Kind:         GestureLongPress,
						Time:         now,
						HoldDuration: held,
					}) {
						return
					}
				} else {
					if tick.gen != st.repeatGen {
						continue
					}
					st.repeatCount++
					if !emit(GestureEvent{
						Key:          tick.key,
						Kind:         GestureRepeat,
						Time:         now,
						HoldDuration: held,
						RepeatCount:  st.repeatCount,
					}) {
						return
					}
					armRepeat(tick.key, st, cfg.RepeatInterval)
				}
			}
		}
	}()

	return out
}
