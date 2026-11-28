package streamdeck

import (
	"context"
	"time"
)

// DebounceMode controls how button state transitions are filtered.
type DebounceMode int

const (
	// DebounceLeading emits the first edge immediately for low-latency response,
	// suppresses bounce chatter for the debounce window, and reconciles the final
	// settled state when the window expires.
	DebounceLeading DebounceMode = iota

	// DebounceSettle waits until a key's state remains unchanged for the full
	// debounce window before emitting an event, rejecting brief noise spikes.
	DebounceSettle
)

// DebounceConfig configures optional per-key software debouncing.
// A zero-value DebounceConfig disables debouncing.
type DebounceConfig struct {
	// Delay is the default debounce window for both press and release edges.
	Delay time.Duration
	// PressDelay optionally overrides Delay for press (false -> true) edges.
	PressDelay time.Duration
	// ReleaseDelay optionally overrides Delay for release (true -> false) edges.
	ReleaseDelay time.Duration
	// Mode selects leading-edge (default) or trailing/settle debouncing.
	Mode DebounceMode
}

func (c DebounceConfig) enabled() bool {
	return c.Delay > 0 || c.PressDelay > 0 || c.ReleaseDelay > 0
}

func (c DebounceConfig) delayFor(pressed bool) time.Duration {
	d := c.Delay
	if pressed && c.PressDelay > 0 {
		d = c.PressDelay
	} else if !pressed && c.ReleaseDelay > 0 {
		d = c.ReleaseDelay
	}
	if d < 0 {
		return 0
	}
	return d
}

type keyDebounceState struct {
	emitted     bool
	latest      bool
	latestTime  time.Time
	timer       *time.Timer
	gen         uint64
	timerActive bool
}

type timerTick struct {
	key int
	gen uint64
}

// Debounce filters raw KeyEvents per key according to cfg. When debouncing is
// disabled (all delays <= 0), events are forwarded without buffering.
// The returned channel closes when in closes and all pending timers finish,
// or when ctx is canceled.
func Debounce(ctx context.Context, in <-chan KeyEvent, cfg DebounceConfig) <-chan KeyEvent {
	out := make(chan KeyEvent, cap(in))

	if !cfg.enabled() {
		go func() {
			defer close(out)
			for {
				select {
				case <-ctx.Done():
					return
				case ev, ok := <-in:
					if !ok {
						return
					}
					select {
					case out <- ev:
					case <-ctx.Done():
						return
					}
				}
			}
		}()
		return out
	}

	done := make(chan struct{})
	timerCh := make(chan timerTick, 64)

	go func() {
		states := make(map[int]*keyDebounceState)
		activeTimers := 0

		defer func() {
			for _, st := range states {
				if st.timer != nil {
					st.timer.Stop()
				}
			}
			close(done)
			close(out)
		}()

		emit := func(ev KeyEvent) bool {
			select {
			case out <- ev:
				return true
			case <-ctx.Done():
				return false
			}
		}

		armTimer := func(key int, st *keyDebounceState, d time.Duration) {
			if st.timer != nil {
				st.timer.Stop()
			}
			st.gen++
			if !st.timerActive {
				st.timerActive = true
				activeTimers++
			}
			gen := st.gen
			st.timer = time.AfterFunc(d, func() {
				select {
				case timerCh <- timerTick{key: key, gen: gen}:
				case <-done:
				}
			})
		}

		cancelTimer := func(st *keyDebounceState) {
			if st.timer != nil {
				st.timer.Stop()
				st.timer = nil
			}
			st.gen++
			if st.timerActive {
				st.timerActive = false
				activeTimers--
			}
		}

		getState := func(key int) *keyDebounceState {
			st, ok := states[key]
			if !ok {
				st = &keyDebounceState{}
				states[key] = st
			}
			return st
		}

		for in != nil || activeTimers > 0 {
			select {
			case <-ctx.Done():
				return

			case ev, ok := <-in:
				if !ok {
					in = nil
					continue
				}
				st := getState(ev.Key)
				d := cfg.delayFor(ev.Pressed)

				if cfg.Mode == DebounceSettle {
					st.latest = ev.Pressed
					st.latestTime = ev.Time
					if d <= 0 {
						cancelTimer(st)
						if st.latest != st.emitted {
							st.emitted = st.latest
							if !emit(KeyEvent{Key: ev.Key, Pressed: st.latest, Time: st.latestTime}) {
								return
							}
						}
						continue
					}
					armTimer(ev.Key, st, d)
					continue
				}

				// DebounceLeading (default)
				if !st.timerActive {
					if ev.Pressed == st.emitted {
						continue
					}
					st.emitted = ev.Pressed
					st.latest = ev.Pressed
					st.latestTime = ev.Time
					if !emit(ev) {
						return
					}
					if d > 0 {
						armTimer(ev.Key, st, d)
					}
				} else {
					st.latest = ev.Pressed
					st.latestTime = ev.Time
				}

			case tick := <-timerCh:
				st, ok := states[tick.key]
				if !ok || !st.timerActive || tick.gen != st.gen {
					continue
				}
				st.timerActive = false
				st.timer = nil
				activeTimers--

				if st.latest != st.emitted {
					st.emitted = st.latest
					if !emit(KeyEvent{Key: tick.key, Pressed: st.latest, Time: st.latestTime}) {
						return
					}
					if cfg.Mode == DebounceLeading {
						if d := cfg.delayFor(st.latest); d > 0 {
							armTimer(tick.key, st, d)
						}
					}
				}
			}
		}
	}()

	return out
}
