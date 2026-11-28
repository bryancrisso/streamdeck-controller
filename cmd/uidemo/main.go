package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os/signal"
	"syscall"
	"time"

	"streamdeck"
	"streamdeck/ui"
)

func main() {
	probe := flag.Bool("probe", false, "run non-interactive Layer 2 hardware smoke test and exit")
	brightness := flag.Int("brightness", 65, "active backlight brightness percentage (0..100)")
	dimAfter := flag.Duration("dim-after", 0, "optional idle duration before night dim mode (e.g. 20s)")
	sleepAfter := flag.Duration("sleep-after", 0, "optional idle duration before display sleep (e.g. 60s)")
	debounce := flag.Duration("debounce", 25*time.Millisecond, "software button debounce window")
	flag.Parse()

	deck, err := streamdeck.OpenFirst()
	if err != nil {
		log.Fatalf("open stream deck: %v", err)
	}
	defer func() {
		_ = deck.Reset()
		_ = deck.Close()
	}()

	goBoldSmall, err := ui.NewGoBold(11)
	if err != nil {
		log.Fatalf("load Go Bold font: %v", err)
	}
	goRegSmall, err := ui.NewGoRegular(10)
	if err != nil {
		log.Fatalf("load Go Regular font: %v", err)
	}
	goBoldVal, err := ui.NewGoBold(16)
	if err != nil {
		log.Fatalf("load Go Bold value font: %v", err)
	}

	m := deck.Model()
	pages := ui.NewPageStack()

	alertPage := ui.NewPage("alert", m.Cols, m.Rows)
	alertBanner := ui.NewAlertBanner("07:00", "ALARM",
		func() {
			fmt.Println("[alert] SNOOZE pressed")
			pages.ClearOverlay()
		},
		func() {
			fmt.Println("[alert] STOP pressed")
			pages.ClearOverlay()
		},
	)
	alertBanner.TitleFont = goBoldVal
	alertBanner.Font = goBoldSmall
	mustAdd(alertPage, ui.Rect{Col: 0, Row: 0, W: 5, H: 3}, alertBanner)

	// Page 1: Home clock + status + quick actions.
	home := ui.NewPage("home", m.Cols, m.Rows)

	clock := ui.NewDigitalClock(true)
	clock.SetSubLabel("07:00")
	clock.LabelFont = goRegSmall
	clock.OnTap = func() {
		fmt.Println("[home] clock tapped")
	}
	mustAdd(home, ui.Rect{Col: 0, Row: 0, W: 5, H: 1}, clock)

	status := ui.NewStatusBanner(
		ui.BannerSegment{Icon: ui.IconBell, Text: "07:00", Subtext: "ALARM"},
		ui.BannerSegment{Icon: ui.IconThermometer, Text: "14C", Subtext: "OUTSIDE"},
		ui.BannerSegment{Icon: ui.IconWifi, Text: "OK", Subtext: "PI-DECK"},
	)
	status.Font = goBoldSmall
	status.SubFont = goRegSmall
	marqueeOn := false
	status.OnTap = func() {
		marqueeOn = !marqueeOn
		if marqueeOn {
			status.SetMarquee("NEXT ALARM 07:00  •  14C CLEAR  •  TAP TO RESTORE", 44)
		} else {
			status.SetSegments(
				ui.BannerSegment{Icon: ui.IconBell, Text: "07:00", Subtext: "ALARM"},
				ui.BannerSegment{Icon: ui.IconThermometer, Text: "14C", Subtext: "OUTSIDE"},
				ui.BannerSegment{Icon: ui.IconWifi, Text: "OK", Subtext: "PI-DECK"},
			)
		}
	}
	mustAdd(home, ui.Rect{Col: 0, Row: 1, W: 3, H: 1}, status)

	cpuGauge := ui.NewMetricGauge("CPU", "C", 20, 90, ui.GaugeSparkline)
	cpuGauge.WarnAt = 65
	cpuGauge.DangerAt = 80
	cpuGauge.Font = goRegSmall
	for _, v := range []float64{42, 44, 43, 46, 48, 45, 47} {
		cpuGauge.PushValue(v)
	}
	mustAdd(home, ui.Rect{Col: 3, Row: 1, W: 1, H: 1}, cpuGauge)

	timer := ui.NewCountdownTimer("TEA", 3*time.Minute, func() {
		fmt.Println("[timer] finished -> showing alert overlay")
		pages.SetOverlay(alertPage)
	})
	timer.Font = goBoldSmall
	mustAdd(home, ui.Rect{Col: 4, Row: 1, W: 1, H: 1}, timer)

	alarmToggle := ui.NewToggleButton("ALARM", true, func(on bool) {
		fmt.Printf("[home] alarm armed=%v\n", on)
		if on {
			clock.SetSubLabel("07:00")
		} else {
			clock.SetSubLabel("OFF")
		}
	})
	alarmToggle.OnIcon = ui.IconBell
	alarmToggle.OffIcon = ui.IconBellOff
	alarmToggle.Font = goRegSmall
	mustAdd(home, ui.Rect{Col: 0, Row: 2, W: 1, H: 1}, alarmToggle)

	var app *ui.App
	sleepBtn := &ui.ActionButton{
		Icon:  ui.IconMoon,
		Label: "SLEEP",
		Font:  goRegSmall,
		OnTap: func() {
			fmt.Println("[home] entering software sleep (tap any key to wake)")
			if app != nil {
				_ = app.Power().Sleep()
			}
		},
	}
	mustAdd(home, ui.Rect{Col: 1, Row: 2, W: 1, H: 1}, sleepBtn)

	alertBtn := &ui.ActionButton{
		Icon:  ui.IconAlert,
		Label: "ALERT",
		Font:  goRegSmall,
		OnTap: func() {
			fmt.Println("[home] triggering alert overlay")
			pages.SetOverlay(alertPage)
		},
	}
	mustAdd(home, ui.Rect{Col: 2, Row: 2, W: 1, H: 1}, alertBtn)

	memGauge := ui.NewMetricGauge("MEM", "%", 0, 100, ui.GaugeRing)
	memGauge.Font = goRegSmall
	memGauge.SetValue(38)
	mustAdd(home, ui.Rect{Col: 3, Row: 2, W: 1, H: 1}, memGauge)

	nextNav := &ui.NavButton{
		Action:   ui.NavNext,
		Pages:    pages,
		Label:    "MEDIA",
		Font:     goRegSmall,
		ShowDots: true,
	}
	mustAdd(home, ui.Rect{Col: 4, Row: 2, W: 1, H: 1}, nextNav)

	// Page 2: Media transport + stepper + marquee + dim toggle.
	controls := ui.NewPage("controls", m.Cols, m.Rows)

	media := ui.NewMediaStrip()
	media.Font = goRegSmall
	media.SetProgress(0.35)
	media.OnPrev = func() { fmt.Println("[media] prev") }
	media.OnPlayPause = func(playing bool) { fmt.Printf("[media] playing=%v\n", playing) }
	media.OnNext = func() { fmt.Println("[media] next") }
	media.OnVolumeDelta = func(delta int) { fmt.Printf("[media] volume delta=%+d\n", delta) }
	media.OnMuteToggle = func(muted bool) { fmt.Printf("[media] muted=%v\n", muted) }
	mustAdd(controls, ui.Rect{Col: 0, Row: 0, W: 5, H: 1}, media)

	brightGauge := ui.NewMetricGauge("BRT", "%", 0, 100, ui.GaugeBar)
	brightGauge.Font = goRegSmall
	brightGauge.ValueFont = goBoldVal
	brightGauge.SetValue(float64(*brightness))
	mustAdd(controls, ui.Rect{Col: 3, Row: 1, W: 2, H: 1}, brightGauge)

	alarmMin := ui.NewStepper("MIN", 0, 0, 55, 5, func(v int) {
		fmt.Printf("[controls] alarm minute=%02d\n", v)
		clock.SetSubLabel(fmt.Sprintf("07:%02d", v))
	})
	alarmMin.Wrap = true
	alarmMin.Font = goRegSmall
	alarmMin.ValueFont = goBoldVal
	alarmMin.FormatFunc = func(v int) string { return fmt.Sprintf("07:%02d", v) }
	mustAdd(controls, ui.Rect{Col: 0, Row: 1, W: 3, H: 1}, alarmMin)

	prevNav := &ui.NavButton{
		Action:   ui.NavPrev,
		Pages:    pages,
		Label:    "HOME",
		Font:     goRegSmall,
		ShowDots: true,
	}
	mustAdd(controls, ui.Rect{Col: 0, Row: 2, W: 1, H: 1}, prevNav)

	marquee := ui.NewStatusBanner()
	marquee.Font = goBoldSmall
	marquee.SetMarquee("LAYER 2 TOOLKIT  •  7-SEG + GO VECTOR FONTS  •  DIRTY DIFFING", 40)
	mustAdd(controls, ui.Rect{Col: 1, Row: 2, W: 3, H: 1}, marquee)

	dimBtn := &ui.ActionButton{
		Icon:  ui.IconSun,
		Label: "DIM",
		Font:  goRegSmall,
		OnTap: func() {
			if app == nil {
				return
			}
			if app.Power().State() == ui.PowerDimmed {
				_ = app.Power().Wake()
			} else {
				_ = app.Power().Dim()
			}
			app.Invalidate()
		},
	}
	mustAdd(controls, ui.Rect{Col: 4, Row: 2, W: 1, H: 1}, dimBtn)

	pages.Register(home)
	pages.Register(controls)

	b := *brightness
	if b < 0 {
		b = 0
	} else if b > 100 {
		b = 100
	}

	app = ui.NewApp(deck, pages, ui.AppConfig{
		Theme:         ui.ThemeDark,
		NightTheme:    ui.ThemeNight,
		FrameInterval: 100 * time.Millisecond,
		EventOptions: streamdeck.EventOptions{
			Debounce: streamdeck.DebounceConfig{
				Delay: *debounce,
				Mode:  streamdeck.DebounceLeading,
			},
		},
		Gestures: ui.GestureConfig{
			LongPressDelay: 500 * time.Millisecond,
			RepeatDelay:    350 * time.Millisecond,
			RepeatInterval: 120 * time.Millisecond,
		},
		Power: ui.PowerConfig{
			ActiveBrightness:  uint8(b),
			DimBrightness:     8,
			DimAfter:          *dimAfter,
			SleepAfter:        *sleepAfter,
			WakeSwallowsPress: true,
		},
	})

	info := deck.Info()
	fmt.Printf("Connected: %s (%s)\n", info.Model.Name, info.Path)

	if *probe {
		if err := app.Power().Apply(); err != nil {
			log.Fatalf("apply power: %v", err)
		}
		if n, err := app.RenderFrame(time.Now()); err != nil {
			log.Fatalf("render home: %v", err)
		} else {
			fmt.Printf("Rendered home page (%d key uploads)\n", n)
		}
		if n, err := app.RenderFrame(time.Now()); err != nil {
			log.Fatalf("render home cached: %v", err)
		} else {
			fmt.Printf("Dirty-diff re-render uploaded %d keys\n", n)
		}
		time.Sleep(800 * time.Millisecond)

		_ = pages.Switch("controls")
		if n, err := app.RenderFrame(time.Now()); err != nil {
			log.Fatalf("render controls: %v", err)
		} else {
			fmt.Printf("Rendered controls page (%d key uploads)\n", n)
		}
		time.Sleep(600 * time.Millisecond)

		pages.SetOverlay(alertPage)
		if n, err := app.RenderFrame(time.Now()); err != nil {
			log.Fatalf("render alert overlay: %v", err)
		} else {
			fmt.Printf("Rendered alert overlay (%d key uploads)\n", n)
		}
		time.Sleep(500 * time.Millisecond)

		pages.ClearOverlay()
		fmt.Printf("Probe complete (total uploads=%d); resetting device.\n", app.UploadCount())
		return
	}

	fmt.Println("Running Layer 2 UI demo (Ctrl+C to exit)...")
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if err := app.Run(ctx); err != nil {
		log.Fatalf("app run: %v", err)
	}
}

func mustAdd(p *ui.Page, r ui.Rect, w ui.Widget) {
	if err := p.Add(r, w); err != nil {
		log.Fatalf("add widget: %v", err)
	}
}
