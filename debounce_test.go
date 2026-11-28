package streamdeck

import (
	"context"
	"testing"
	"time"
)

func collectEvents(t *testing.T, ch <-chan KeyEvent, timeout time.Duration) []KeyEvent {
	t.Helper()
	var got []KeyEvent
	timer := time.NewTimer(timeout)
	defer timer.Stop()

	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				return got
			}
			got = append(got, ev)
		case <-timer.C:
			t.Fatalf("timed out waiting for channel close; got %d events: %+v", len(got), got)
		}
	}
}

func TestDebounceDisabledPassThrough(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	in := make(chan KeyEvent, 4)
	out := Debounce(ctx, in, DebounceConfig{})

	now := time.Now()
	in <- KeyEvent{Key: 0, Pressed: true, Time: now}
	in <- KeyEvent{Key: 0, Pressed: false, Time: now.Add(time.Millisecond)}
	in <- KeyEvent{Key: 0, Pressed: true, Time: now.Add(2 * time.Millisecond)}
	close(in)

	got := collectEvents(t, out, time.Second)
	if len(got) != 3 {
		t.Fatalf("got %d events, want 3: %+v", len(got), got)
	}
}

func TestDebounceLeadingChatterAndReconcile(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	in := make(chan KeyEvent, 16)
	out := Debounce(ctx, in, DebounceConfig{
		Delay: 30 * time.Millisecond,
		Mode:  DebounceLeading,
	})

	// Initial press emits immediately; chatter within window is suppressed.
	in <- KeyEvent{Key: 2, Pressed: true, Time: time.Now()}
	select {
	case ev := <-out:
		if ev.Key != 2 || !ev.Pressed {
			t.Fatalf("first event = %+v, want key 2 pressed", ev)
		}
	case <-time.After(15 * time.Millisecond):
		t.Fatal("leading press was not emitted immediately")
	}

	// Independent key 5 must not be blocked by key 2's lockout window.
	in <- KeyEvent{Key: 5, Pressed: true, Time: time.Now()}
	select {
	case ev := <-out:
		if ev.Key != 5 || !ev.Pressed {
			t.Fatalf("key 5 event = %+v, want key 5 pressed", ev)
		}
	case <-time.After(15 * time.Millisecond):
		t.Fatal("independent key 5 was delayed by key 2 debounce")
	}

	// Chatter on key 2 ending in released state reconciles after window.
	in <- KeyEvent{Key: 2, Pressed: false, Time: time.Now()}
	in <- KeyEvent{Key: 2, Pressed: true, Time: time.Now()}
	in <- KeyEvent{Key: 2, Pressed: false, Time: time.Now()}
	close(in)

	got := collectEvents(t, out, time.Second)
	if len(got) != 1 || got[0].Key != 2 || got[0].Pressed {
		t.Fatalf("expected single reconciled release for key 2, got %+v", got)
	}
}

func TestDebounceSettleRejectsSpikesAndSupportsOverrides(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	in := make(chan KeyEvent, 16)
	out := Debounce(ctx, in, DebounceConfig{
		PressDelay:   35 * time.Millisecond,
		ReleaseDelay: 10 * time.Millisecond,
		Mode:         DebounceSettle,
	})

	// Brief 5ms noise spike on key 1 should produce zero events.
	in <- KeyEvent{Key: 1, Pressed: true, Time: time.Now()}
	time.Sleep(5 * time.Millisecond)
	in <- KeyEvent{Key: 1, Pressed: false, Time: time.Now()}

	select {
	case ev := <-out:
		t.Fatalf("expected spike to be suppressed, got %+v", ev)
	case <-time.After(50 * time.Millisecond):
	}

	// Stable press on key 1 should emit after ~35ms, then fast release after ~10ms.
	in <- KeyEvent{Key: 1, Pressed: true, Time: time.Now()}
	select {
	case ev := <-out:
		if ev.Key != 1 || !ev.Pressed {
			t.Fatalf("got %+v, want key 1 pressed", ev)
		}
	case <-time.After(100 * time.Millisecond):
		t.Fatal("timed out waiting for settled press")
	}

	in <- KeyEvent{Key: 1, Pressed: false, Time: time.Now()}
	select {
	case ev := <-out:
		if ev.Key != 1 || ev.Pressed {
			t.Fatalf("got %+v, want key 1 released", ev)
		}
	case <-time.After(50 * time.Millisecond):
		t.Fatal("timed out waiting for release override")
	}

	close(in)
	if rest := collectEvents(t, out, time.Second); len(rest) != 0 {
		t.Fatalf("unexpected trailing events: %+v", rest)
	}
}

func TestDebounceCancelWithPendingTimers(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	in := make(chan KeyEvent, 4)
	out := Debounce(ctx, in, DebounceConfig{
		Delay: 500 * time.Millisecond,
		Mode:  DebounceSettle,
	})

	in <- KeyEvent{Key: 0, Pressed: true, Time: time.Now()}
	time.Sleep(10 * time.Millisecond)
	cancel()

	got := collectEvents(t, out, time.Second)
	if len(got) != 0 {
		t.Fatalf("expected 0 events after cancel, got %+v", got)
	}
}

func TestDeckEventsWithOptionsDebounce(t *testing.T) {
	ft := newFakeTransport()
	d := testDeck(ft)
	defer d.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	events, errs := d.EventsWithOptions(ctx, EventOptions{
		Debounce: DebounceConfig{
			Delay: 35 * time.Millisecond,
			Mode:  DebounceSettle,
		},
	})

	mkReport := func(pressed ...int) []byte {
		r := make([]byte, ModelMK2.InputReportLen)
		r[0] = 0x01
		r[1] = 0x00
		for _, k := range pressed {
			r[ModelMK2.KeyStateOffset+k] = 1
		}
		return r
	}

	// Send a 5ms bounce spike on key 4 -> should be ignored.
	ft.pushInput(mkReport(4))
	time.Sleep(5 * time.Millisecond)
	ft.pushInput(mkReport())

	select {
	case ev := <-events:
		t.Fatalf("expected bounced press to be filtered, got %+v", ev)
	case <-time.After(55 * time.Millisecond):
	}

	// Send a held press on key 4 -> should emit once settled.
	ft.pushInput(mkReport(4))
	select {
	case ev := <-events:
		if ev.Key != 4 || !ev.Pressed {
			t.Fatalf("got %+v, want key 4 pressed", ev)
		}
	case <-time.After(150 * time.Millisecond):
		t.Fatal("timed out waiting for settled press from Deck.EventsWithOptions")
	}

	cancel()
	for range events {
	}
	if err := <-errs; err != nil {
		t.Fatalf("unexpected error from EventsWithOptions: %v", err)
	}
}
