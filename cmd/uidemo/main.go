package main

import (
	"context"
	"flag"
	"fmt"
	"image/color"
	"log"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"streamdeck"
	"streamdeck/sysstats"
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

	cpuGauge := ui.NewMetricGauge("CPU", "%", 0, 100, ui.GaugeSparkline)
	cpuGauge.WarnAt = 70
	cpuGauge.DangerAt = 90
	cpuGauge.Font = goRegSmall

	memGauge := ui.NewMetricGauge("MEM", "%", 0, 100, ui.GaugeRing)
	memGauge.WarnAt = 75
	memGauge.DangerAt = 90
	memGauge.Font = goRegSmall

	var (
		statsMu     sync.Mutex
		showTemp    bool
		cpuPctHist  []float64
		cpuTempHist []float64
	)

	prevCPU, errCPU := sysstats.ReadCPUSample()
	if errCPU == nil {
		time.Sleep(150 * time.Millisecond)
		if curCPU, err := sysstats.ReadCPUSample(); err == nil {
			pct := sysstats.CPUPercent(prevCPU, curCPU)
			prevCPU = curCPU
			cpuPctHist = append(cpuPctHist, pct)
			cpuGauge.PushValue(pct)
		}
	}
	if tempC, err := sysstats.ReadCPUTempC(); err == nil {
		cpuTempHist = append(cpuTempHist, tempC)
	}
	if memPct, err := sysstats.ReadMemoryPercent(); err == nil {
		memGauge.SetValue(memPct)
	}

	cpuGauge.OnTap = func() {
		statsMu.Lock()
		showTemp = !showTemp
		isTemp := showTemp
		pctHist := append([]float64(nil), cpuPctHist...)
		tempHist := append([]float64(nil), cpuTempHist...)
		statsMu.Unlock()

		if isTemp {
			cpuGauge.Configure("TMP", "C", 20, 95, 65, 80, tempHist)
			fmt.Println("[home] cpu gauge -> temperature (C)")
		} else {
			cpuGauge.Configure("CPU", "%", 0, 100, 70, 90, pctHist)
			fmt.Println("[home] cpu gauge -> utilization (%)")
		}
	}
	mustAdd(home, ui.Rect{Col: 3, Row: 1, W: 1, H: 1}, cpuGauge)

	timer := ui.NewCountdownTimer("TEA", 3*time.Minute, func() {
		fmt.Println("[timer] finished -> showing alert overlay")
		pages.SetOverlay(alertPage)
	})
	timer.Font = goBoldSmall
	mustAdd(home, ui.Rect{Col: 4, Row: 1, W: 1, H: 1}, timer)

	var alarmTime *ui.Stepper
	formatAlarm := func(mins int) string {
		return fmt.Sprintf("%02d:%02d", mins/60, mins%60)
	}

	alarmToggle := ui.NewToggleButton("ALARM", true, func(on bool) {
		fmt.Printf("[home] alarm armed=%v\n", on)
		if on {
			if alarmTime != nil {
				clock.SetSubLabel(formatAlarm(alarmTime.GetValue()))
			} else {
				clock.SetSubLabel("07:00")
			}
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

	b := *brightness
	if b < 0 {
		b = 0
	} else if b > 100 {
		b = 100
	}

	curBrightness := b
	brightGauge := ui.NewMetricGauge("BRT", "%", 0, 100, ui.GaugeBar)
	brightGauge.Font = goRegSmall
	brightGauge.ValueFont = goBoldVal
	brightGauge.SetValue(float64(curBrightness))
	brightGauge.OnStep = func(delta int) {
		curBrightness += delta * 10
		if curBrightness < 5 {
			curBrightness = 5
		} else if curBrightness > 100 {
			curBrightness = 100
		}
		brightGauge.SetValue(float64(curBrightness))
		if app != nil {
			_ = app.Power().SetActiveBrightness(uint8(curBrightness))
		}
		fmt.Printf("[controls] brightness=%d%%\n", curBrightness)
	}
	mustAdd(controls, ui.Rect{Col: 3, Row: 1, W: 2, H: 1}, brightGauge)

	alarmTime = ui.NewStepper("ALARM", 7*60, 0, 24*60-1, 5, func(v int) {
		t := formatAlarm(v)
		fmt.Printf("[controls] alarm time=%s\n", t)
		alertBanner.SetTitle(t)
		if alarmToggle.On() {
			clock.SetSubLabel(t)
		}
	})
	alarmTime.Wrap = true
	alarmTime.Font = goRegSmall
	alarmTime.ValueFont = goBoldVal
	alarmTime.FormatFunc = formatAlarm
	mustAdd(controls, ui.Rect{Col: 0, Row: 1, W: 3, H: 1}, alarmTime)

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
	marquee.SetMarquee("LAYER 2 TOOLKIT  •  TAP BRT LEFT/RIGHT TO ADJUST BRIGHTNESS", 40)
	mustAdd(controls, ui.Rect{Col: 1, Row: 2, W: 2, H: 1}, marquee)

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
	mustAdd(controls, ui.Rect{Col: 3, Row: 2, W: 1, H: 1}, dimBtn)

	calNav := &ui.NavButton{
		Action:   ui.NavNext,
		Pages:    pages,
		Label:    "CAL",
		Font:     goRegSmall,
		ShowDots: true,
	}
	mustAdd(controls, ui.Rect{Col: 4, Row: 2, W: 1, H: 1}, calNav)

	// Page 3: Weekly calendar view (Google Calendar-ready WeekCalendar widget).
	calendar := ui.NewPage("calendar", m.Cols, m.Rows)
	cal := ui.NewWeekCalendar()
	cal.Font = goRegSmall
	cal.TitleFont = goBoldSmall
	cal.SetEvents(sampleWeekEvents(time.Now()))
	cal.OnSelectDay = func(day time.Time, events []ui.CalendarEvent) {
		fmt.Printf("[calendar] selected %s (%d events)\n", day.Format("Mon 02 Jan"), len(events))
	}
	cal.OnWeekChange = func(start, end time.Time) {
		fmt.Printf("[calendar] week %s..%s\n", start.Format("02 Jan"), end.AddDate(0, 0, -1).Format("02 Jan"))
	}
	mustAdd(calendar, ui.Rect{Col: 0, Row: 0, W: 5, H: 2}, cal)

	mustAdd(calendar, ui.Rect{Col: 0, Row: 2, W: 1, H: 1}, &ui.NavButton{
		Action:   ui.NavPrev,
		Pages:    pages,
		Label:    "MEDIA",
		Font:     goRegSmall,
		ShowDots: true,
	})
	mustAdd(calendar, ui.Rect{Col: 1, Row: 2, W: 1, H: 1}, &ui.ActionButton{
		Icon:  ui.IconLeft,
		Label: "-WK",
		Font:  goRegSmall,
		OnTap: cal.PrevWeek,
	})
	mustAdd(calendar, ui.Rect{Col: 2, Row: 2, W: 1, H: 1}, &ui.ActionButton{
		Icon:  ui.IconClock,
		Label: "TODAY",
		Font:  goRegSmall,
		OnTap: cal.GoToday,
	})
	mustAdd(calendar, ui.Rect{Col: 3, Row: 2, W: 1, H: 1}, &ui.ActionButton{
		Icon:  ui.IconRight,
		Label: "+WK",
		Font:  goRegSmall,
		OnTap: cal.NextWeek,
	})
	mustAdd(calendar, ui.Rect{Col: 4, Row: 2, W: 1, H: 1}, &ui.NavButton{
		Action:   ui.NavNext,
		Pages:    pages,
		Label:    "HOME",
		Font:     goRegSmall,
		ShowDots: true,
	})

	pages.Register(home)
	pages.Register(controls)
	pages.Register(calendar)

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
	statsMu.Lock()
	var initTemp float64
	if len(cpuTempHist) > 0 {
		initTemp = cpuTempHist[len(cpuTempHist)-1]
	}
	statsMu.Unlock()
	fmt.Printf("Live stats: CPU=%.1f%% TMP=%.1fC MEM=%.1f%%\n", cpuGauge.Value(), initTemp, memGauge.Value())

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

		_ = pages.Switch("calendar")
		if n, err := app.RenderFrame(time.Now()); err != nil {
			log.Fatalf("render calendar: %v", err)
		} else {
			fmt.Printf("Rendered calendar page (%d key uploads)\n", n)
		}
		time.Sleep(800 * time.Millisecond)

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

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				var (
					pctVal  float64
					hasPct  bool
					tempVal float64
					hasTemp bool
				)
				if curCPU, err := sysstats.ReadCPUSample(); err == nil {
					if errCPU == nil {
						pctVal = sysstats.CPUPercent(prevCPU, curCPU)
						hasPct = true
					}
					prevCPU = curCPU
					errCPU = nil
				}
				if tC, err := sysstats.ReadCPUTempC(); err == nil {
					tempVal = tC
					hasTemp = true
				}
				if memPct, err := sysstats.ReadMemoryPercent(); err == nil {
					memGauge.SetValue(memPct)
				}

				statsMu.Lock()
				if hasPct {
					cpuPctHist = appendSample(cpuPctHist, pctVal)
				}
				if hasTemp {
					cpuTempHist = appendSample(cpuTempHist, tempVal)
				}
				isTemp := showTemp
				statsMu.Unlock()

				if isTemp && hasTemp {
					cpuGauge.PushValue(tempVal)
				} else if !isTemp && hasPct {
					cpuGauge.PushValue(pctVal)
				}
			}
		}
	}()

	err = app.Run(ctx)
	stop()
	wg.Wait()
	if err != nil {
		log.Fatalf("app run: %v", err)
	}
}

func appendSample(hist []float64, v float64) []float64 {
	hist = append(hist, v)
	if len(hist) > 32 {
		hist = hist[len(hist)-32:]
	}
	return hist
}

func mustAdd(p *ui.Page, r ui.Rect, w ui.Widget) {
	if err := p.Add(r, w); err != nil {
		log.Fatalf("add widget: %v", err)
	}
}

func sampleWeekEvents(now time.Time) []ui.CalendarEvent {
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	cyan := color.RGBA{R: 56, G: 189, B: 248, A: 255}
	green := color.RGBA{R: 52, G: 211, B: 153, A: 255}
	amber := color.RGBA{R: 251, G: 191, B: 36, A: 255}
	coral := color.RGBA{R: 244, G: 63, B: 94, A: 255}

	return []ui.CalendarEvent{
		{
			ID:     "today-1",
			Title:  "Morning Coffee",
			Start:  today.Add(9*time.Hour + 30*time.Minute),
			End:    today.Add(10*time.Hour + 15*time.Minute),
			Color:  amber,
		},
		{
			ID:     "today-2",
			Title:  "Pi Clock Build",
			Start:  today.Add(14 * time.Hour),
			End:    today.Add(16 * time.Hour),
			Color:  cyan,
		},
		{
			ID:     "today-3",
			Title:  "Dinner Out",
			Start:  today.Add(19 * time.Hour),
			End:    today.Add(21 * time.Hour),
			Color:  coral,
		},
		{
			ID:     "tomorrow-1",
			Title:  "Sunday Run",
			Start:  today.AddDate(0, 0, 1).Add(10 * time.Hour),
			End:    today.AddDate(0, 0, 1).Add(11 * time.Hour),
			Color:  green,
		},
		{
			ID:     "yesterday-1",
			Title:  "Team Sync",
			Start:  today.AddDate(0, 0, -1).Add(11 * time.Hour),
			End:    today.AddDate(0, 0, -1).Add(12 * time.Hour),
			Color:  cyan,
		},
		{
			ID:     "mon-allday",
			Title:  "Sprint Week",
			Start:  today.AddDate(0, 0, -2),
			End:    today.AddDate(0, 0, -1),
			AllDay: true,
			Color:  green,
		},
	}
}
