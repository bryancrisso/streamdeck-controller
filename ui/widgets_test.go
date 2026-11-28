package ui

import (
	"image"
	"image/color"
	"testing"
	"time"
)

func makeTiles(n int) []*image.RGBA {
	tiles := make([]*image.RGBA, n)
	for i := range tiles {
		tiles[i] = image.NewRGBA(image.Rect(0, 0, 72, 72))
	}
	return tiles
}

func assertTilesLit(t *testing.T, name string, tiles []*image.RGBA) {
	t.Helper()
	for i, tile := range tiles {
		if px := countNonBlackPixels(tile); px == 0 {
			t.Fatalf("%s tile[%d] rendered 0 non-black pixels", name, i)
		}
	}
}

func TestAllTenWidgetsRenderAndInteract(t *testing.T) {
	now := time.Date(2026, 11, 28, 7, 30, 44, 0, time.UTC)
	themes := []struct {
		name  string
		theme Theme
		dim   bool
	}{
		{"Dark", ThemeDark, false},
		{"Night", ThemeNight, true},
	}

	for _, th := range themes {
		ctx := RenderContext{
			Theme:     th.theme,
			Now:       now,
			KeyWidth:  72,
			KeyHeight: 72,
			Cols:      5,
			Rows:      3,
			Dimmed:    th.dim,
		}

		// 1. ActionButton
		tapped, longPressed := false, false
		btn := &ActionButton{
			Icon:        IconBell,
			Label:       "ALARM",
			Badge:       "1",
			OnTap:       func() { tapped = true },
			OnLongPress: func() { longPressed = true },
		}
		tiles := makeTiles(1)
		btn.Render(ctx, Rect{W: 1, H: 1}, tiles)
		assertTilesLit(t, th.name+"/ActionButton", tiles)
		btn.HandleGesture(GestureEvent{Kind: GestureTap}, 0, 0)
		btn.HandleGesture(GestureEvent{Kind: GestureLongPress}, 0, 0)
		if !tapped || !longPressed {
			t.Fatalf("ActionButton callbacks failed: tap=%v long=%v", tapped, longPressed)
		}

		// 2. ToggleButton
		toggledVal := false
		tog := NewToggleButton("ARMED", false, func(on bool) { toggledVal = on })
		tiles = makeTiles(1)
		tog.Render(ctx, Rect{W: 1, H: 1}, tiles)
		assertTilesLit(t, th.name+"/ToggleButton", tiles)
		tog.HandleGesture(GestureEvent{Kind: GestureTap}, 0, 0)
		if !tog.On() || !toggledVal {
			t.Fatalf("ToggleButton did not flip on tap")
		}

		// 3. NavButton
		ps := NewPageStack()
		ps.Register(NewPage("p1", 5, 3))
		ps.Register(NewPage("p2", 5, 3))
		nav := &NavButton{Action: NavNext, Pages: ps, Label: "NEXT", ShowDots: true}
		tiles = makeTiles(1)
		nav.Render(ctx, Rect{W: 1, H: 1}, tiles)
		assertTilesLit(t, th.name+"/NavButton", tiles)
		nav.HandleGesture(GestureEvent{Kind: GestureTap}, 0, 0)
		if ps.Current().Name() != "p2" {
			t.Fatalf("NavButton expected p2, got %s", ps.Current().Name())
		}

		// 4. DigitalClock (5x1)
		clockTapped := false
		clk := NewDigitalClock(true)
		clk.SetSubLabel("07:00")
		clk.OnTap = func() { clockTapped = true }
		tiles = makeTiles(5)
		clk.Render(ctx, Rect{W: 5, H: 1}, tiles)
		assertTilesLit(t, th.name+"/DigitalClock", tiles)
		clk.HandleGesture(GestureEvent{Kind: GestureTap}, 2, 0)
		if !clockTapped {
			t.Fatal("DigitalClock OnTap did not fire")
		}

		// 5. TimerWidget (1x1 + finish)
		finished := false
		tmr := NewCountdownTimer("TEA", 2*time.Second, func() { finished = true })
		tmr.NowFunc = func() time.Time { return now }
		tiles = makeTiles(1)
		tmr.HandleGesture(GestureEvent{Kind: GestureTap}, 0, 0) // Start
		if !tmr.Running() {
			t.Fatal("TimerWidget did not start on tap")
		}
		tmr.Render(ctx, Rect{W: 1, H: 1}, tiles)
		assertTilesLit(t, th.name+"/TimerWidget", tiles)
		ctxLater := ctx
		ctxLater.Now = now.Add(3 * time.Second)
		tmr.Render(ctxLater, Rect{W: 1, H: 1}, tiles)
		if !finished {
			t.Fatal("TimerWidget OnFinish did not fire when elapsed >= duration")
		}
		tmr.HandleGesture(GestureEvent{Kind: GestureLongPress}, 0, 0)
		if tmr.Remaining(now) != 2*time.Second {
			t.Fatalf("TimerWidget did not reset on long-press: %v", tmr.Remaining(now))
		}

		// 6. MetricGauge (Bar, Ring, Sparkline + 2x1 OnStep)
		for _, style := range []GaugeStyle{GaugeBar, GaugeRing, GaugeSparkline} {
			g := NewMetricGauge("CPU", "C", 0, 100, style)
			g.WarnAt = 60
			g.DangerAt = 80
			g.PushValue(42)
			g.PushValue(58)
			g.PushValue(72)
			tiles = makeTiles(1)
			g.Render(ctx, Rect{W: 1, H: 1}, tiles)
			assertTilesLit(t, th.name+"/MetricGauge", tiles)
		}

		stepDelta := 0
		stepGauge := NewMetricGauge("BRT", "%", 0, 100, GaugeBar)
		stepGauge.SetValue(50)
		stepGauge.OnStep = func(d int) { stepDelta += d }
		tiles = makeTiles(2)
		stepGauge.Render(ctx, Rect{W: 2, H: 1}, tiles)
		assertTilesLit(t, th.name+"/MetricGauge(2x1)", tiles)
		stepGauge.HandleGesture(GestureEvent{Kind: GestureTap}, 0, 0)
		stepGauge.HandleGesture(GestureEvent{Kind: GestureRepeat, RepeatCount: 1}, 1, 0)
		stepGauge.HandleGesture(GestureEvent{Kind: GestureTap}, 1, 0)
		if stepDelta != 1 {
			t.Fatalf("MetricGauge OnStep delta = %d, want 1", stepDelta)
		}

		// 7. Stepper (3x1 with Tap + Repeat, plus wrap & 2x1 tests)
		stepVal := 0
		stp := NewStepper("MIN", 30, 0, 59, 5, func(v int) { stepVal = v })
		tiles = makeTiles(3)
		stp.Render(ctx, Rect{W: 3, H: 1}, tiles)
		assertTilesLit(t, th.name+"/Stepper", tiles)
		stp.HandleGesture(GestureEvent{Kind: GesturePress}, 2, 0)
		stp.HandleGesture(GestureEvent{Kind: GestureRepeat, RepeatCount: 1}, 2, 0)
		stp.HandleGesture(GestureEvent{Kind: GestureRelease}, 2, 0)
		if stp.GetValue() != 35 || stepVal != 35 {
			t.Fatalf("Stepper expected 35 after repeat, got %d", stp.GetValue())
		}
		// Middle tile on 3x1 must be a no-op even on repeat.
		stp.HandleGesture(GestureEvent{Kind: GestureRepeat, RepeatCount: 1}, 1, 0)
		if stp.GetValue() != 35 {
			t.Fatalf("Stepper middle tile repeat mutated value to %d", stp.GetValue())
		}
		stp.HandleGesture(GestureEvent{Kind: GestureTap}, 0, 0)
		if stp.GetValue() != 30 {
			t.Fatalf("Stepper expected 30 after minus tap, got %d", stp.GetValue())
		}

		// Wrap when span is not divisible by step (0..55 step 5).
		wrapMin := NewStepper("MIN", 0, 0, 55, 5, nil)
		wrapMin.Wrap = true
		wrapMin.Render(ctx, Rect{W: 3, H: 1}, tiles)
		wrapMin.HandleGesture(GestureEvent{Kind: GestureTap}, 0, 0)
		if wrapMin.GetValue() != 55 {
			t.Fatalf("wrapMin 0-5 = %d, want 55", wrapMin.GetValue())
		}
		wrapMin.HandleGesture(GestureEvent{Kind: GestureTap}, 2, 0)
		if wrapMin.GetValue() != 0 {
			t.Fatalf("wrapMin 55+5 = %d, want 0", wrapMin.GetValue())
		}

		// 24h alarm time stepper: 07:00 (420) - 5 -> 06:55 (415), 00:00 - 5 -> 23:55 (1435).
		alarmStp := NewStepper("ALARM", 7*60, 0, 24*60-1, 5, nil)
		alarmStp.Wrap = true
		alarmStp.Render(ctx, Rect{W: 3, H: 1}, tiles)
		alarmStp.HandleGesture(GestureEvent{Kind: GestureTap}, 0, 0)
		if alarmStp.GetValue() != 6*60+55 {
			t.Fatalf("alarm 07:00-5 = %d, want %d (06:55)", alarmStp.GetValue(), 6*60+55)
		}
		alarmStp.SetValue(0)
		alarmStp.HandleGesture(GestureEvent{Kind: GestureTap}, 0, 0)
		if alarmStp.GetValue() != 23*60+55 {
			t.Fatalf("alarm 00:00-5 = %d, want %d (23:55)", alarmStp.GetValue(), 23*60+55)
		}
		alarmStp.HandleGesture(GestureEvent{Kind: GestureTap}, 2, 0)
		if alarmStp.GetValue() != 0 {
			t.Fatalf("alarm 23:55+5 = %d, want 0 (00:00)", alarmStp.GetValue())
		}

		// 2x1 Stepper: tap col 0 decrements, tap col 1 increments.
		stp2 := NewStepper("", 10, 0, 20, 1, nil)
		tiles2 := makeTiles(2)
		stp2.Render(ctx, Rect{W: 2, H: 1}, tiles2)
		stp2.HandleGesture(GestureEvent{Kind: GesturePress}, 1, 0)
		stp2.HandleGesture(GestureEvent{Kind: GestureRelease}, 1, 0)
		stp2.HandleGesture(GestureEvent{Kind: GestureTap}, 1, 0)
		if stp2.GetValue() != 11 {
			t.Fatalf("2x1 Stepper expected 11, got %d", stp2.GetValue())
		}
		stp2.HandleGesture(GestureEvent{Kind: GestureTap}, 0, 0)
		if stp2.GetValue() != 10 {
			t.Fatalf("2x1 Stepper expected 10, got %d", stp2.GetValue())
		}

		// 8. AlertBanner (5x3)
		snoozed, stopped := false, false
		al := NewAlertBanner("07:00", "WAKE UP", func() { snoozed = true }, func() { stopped = true })
		tiles = makeTiles(15)
		al.Render(ctx, Rect{W: 5, H: 3}, tiles)
		assertTilesLit(t, th.name+"/AlertBanner", tiles)
		al.HandleGesture(GestureEvent{Kind: GestureTap}, 0, 2)
		al.HandleGesture(GestureEvent{Kind: GestureTap}, 4, 2)
		if !snoozed || !stopped {
			t.Fatalf("AlertBanner callbacks failed: snooze=%v stop=%v", snoozed, stopped)
		}

		// 9. MediaStrip (5x1)
		prevCalled, nextCalled, playState, volDelta, mutedState := false, false, false, 0, false
		ms := NewMediaStrip()
		ms.SetProgress(0.6)
		ms.OnPrev = func() { prevCalled = true }
		ms.OnPlayPause = func(p bool) { playState = p }
		ms.OnNext = func() { nextCalled = true }
		ms.OnVolumeDelta = func(d int) { volDelta += d }
		ms.OnMuteToggle = func(m bool) { mutedState = m }
		tiles = makeTiles(5)
		ms.Render(ctx, Rect{W: 5, H: 1}, tiles)
		assertTilesLit(t, th.name+"/MediaStrip", tiles)
		ms.HandleGesture(GestureEvent{Kind: GestureTap}, 0, 0)
		ms.HandleGesture(GestureEvent{Kind: GestureTap}, 1, 0)
		ms.HandleGesture(GestureEvent{Kind: GestureTap}, 2, 0)
		ms.HandleGesture(GestureEvent{Kind: GestureTap}, 4, 0)
		ms.HandleGesture(GestureEvent{Kind: GestureLongPress}, 3, 0)
		if !prevCalled || !playState || !nextCalled || volDelta != 5 || !mutedState {
			t.Fatalf("MediaStrip state mismatch: prev=%v play=%v next=%v vol=%d mute=%v",
				prevCalled, playState, nextCalled, volDelta, mutedState)
		}

		// 10. StatusBanner (segmented + marquee)
		bannerTapped := false
		sb := NewStatusBanner(
			BannerSegment{Icon: IconBell, Text: "07:00", Subtext: "ALARM"},
			BannerSegment{Icon: IconThermometer, Text: "14C", Subtext: "OUTSIDE"},
			BannerSegment{Icon: IconWifi, Text: "ONLINE", Subtext: "PI-CLOCK"},
		)
		sb.OnTap = func() { bannerTapped = true }
		tiles = makeTiles(3)
		sb.Render(ctx, Rect{W: 3, H: 1}, tiles)
		assertTilesLit(t, th.name+"/StatusBanner(seg)", tiles)
		sb.SetMarquee("NOW PLAYING: AMBIENT RAIN", 40)
		sb.Render(ctx, Rect{W: 3, H: 1}, tiles)
		ctxScroll := ctx
		ctxScroll.Now = now.Add(time.Second)
		sb.Render(ctxScroll, Rect{W: 3, H: 1}, tiles)
		sb.HandleGesture(GestureEvent{Kind: GestureTap}, 1, 0)
		if !bannerTapped {
			t.Fatal("StatusBanner OnTap did not fire")
		}
		_ = color.Black
	}
}
