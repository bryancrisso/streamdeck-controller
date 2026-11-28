package ui

import (
	"context"
	"testing"
	"time"

	"streamdeck"
)

func readGestures(t *testing.T, ch <-chan GestureEvent, count int, timeout time.Duration) []GestureEvent {
	t.Helper()
	var out []GestureEvent
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	for len(out) < count {
		select {
		case ev, ok := <-ch:
			if !ok {
				t.Fatalf("channel closed early after %d/%d events: %+v", len(out), count, out)
			}
			out = append(out, ev)
		case <-deadline.C:
			t.Fatalf("timed out waiting for %d gestures, got %d: %+v", count, len(out), out)
		}
	}
	return out
}

func TestRecognizeGesturesTapAndLongPress(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	in := make(chan streamdeck.KeyEvent, 8)
	out := RecognizeGestures(ctx, in, GestureConfig{
		LongPressDelay: 40 * time.Millisecond,
	})

	t0 := time.Now()
	// Quick tap on key 1.
	in <- streamdeck.KeyEvent{Key: 1, Pressed: true, Time: t0}
	in <- streamdeck.KeyEvent{Key: 1, Pressed: false, Time: t0.Add(15 * time.Millisecond)}

	got := readGestures(t, out, 3, time.Second)
	if got[0].Kind != GesturePress || got[1].Kind != GestureRelease || got[2].Kind != GestureTap {
		t.Fatalf("unexpected tap sequence: %+v", got)
	}

	// Long press on key 2 -> Press, LongPress, Release (and NO Tap).
	in <- streamdeck.KeyEvent{Key: 2, Pressed: true, Time: time.Now()}
	gotLP := readGestures(t, out, 2, time.Second)
	if gotLP[0].Kind != GesturePress || gotLP[1].Kind != GestureLongPress || gotLP[1].Key != 2 {
		t.Fatalf("unexpected long press sequence: %+v", gotLP)
	}

	in <- streamdeck.KeyEvent{Key: 2, Pressed: false, Time: time.Now()}
	gotRel := readGestures(t, out, 1, time.Second)
	if gotRel[0].Kind != GestureRelease {
		t.Fatalf("expected GestureRelease, got %+v", gotRel[0])
	}

	select {
	case extra := <-out:
		t.Fatalf("expected no Tap after LongPress, got %+v", extra)
	case <-time.After(30 * time.Millisecond):
	}
}

func TestRecognizeGesturesHoldToRepeat(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	in := make(chan streamdeck.KeyEvent, 8)
	out := RecognizeGestures(ctx, in, GestureConfig{
		LongPressDelay: -1,
		RepeatDelay:    25 * time.Millisecond,
		RepeatInterval: 15 * time.Millisecond,
	})

	in <- streamdeck.KeyEvent{Key: 0, Pressed: true, Time: time.Now()}
	got := readGestures(t, out, 4, time.Second) // Press + 3 Repeats
	if got[0].Kind != GesturePress {
		t.Fatalf("expected Press first, got %+v", got[0])
	}
	for i := 1; i <= 3; i++ {
		if got[i].Kind != GestureRepeat || got[i].RepeatCount != i {
			t.Fatalf("repeat[%d] = %+v, want RepeatCount=%d", i, got[i], i)
		}
	}

	in <- streamdeck.KeyEvent{Key: 0, Pressed: false, Time: time.Now()}
	rel := readGestures(t, out, 1, time.Second)
	if rel[0].Kind != GestureRelease || rel[0].RepeatCount != 3 {
		t.Fatalf("expected Release with RepeatCount=3, got %+v", rel[0])
	}

	cancel()
	for range out {
	}
}
