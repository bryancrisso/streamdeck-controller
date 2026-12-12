package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"image"
	"log"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"streamdeck"
	"streamdeck/alarm"
	"streamdeck/audio"
	"streamdeck/config"
	"streamdeck/feeds"
	"streamdeck/statusapi"
	"streamdeck/sysstats"
	"streamdeck/ui"
	"streamdeck/web"
)

type fontPack struct {
	regSmall  ui.Font
	boldSmall ui.Font
	boldVal   ui.Font
}

type daemon struct {
	cfgPath     string
	fonts       fontPack
	pages       *ui.PageStack
	alertPage   *ui.Page
	alertBanner *ui.AlertBanner
	alarms      *alarm.Engine
	player      *audio.Player
	statusStore *statusapi.Store

	cfgMu sync.RWMutex
	cfg   config.Config

	appMu      sync.RWMutex
	app        *ui.App
	connected  bool
	modelName  string
	devicePath string
	inNight    bool

	widgetsMu sync.RWMutex
	clocks    []*ui.DigitalClock
	cpuGauges []*ui.MetricGauge
	memGauges []*ui.MetricGauge
	calendars []*ui.WeekCalendar

	statsMu     sync.Mutex
	showTemp    bool
	cpuPct      float64
	cpuTempC    float64
	memPct      float64
	cpuPctHist  []float64
	cpuTempHist []float64

	feedsMu    sync.RWMutex
	calEvents  []ui.CalendarEvent
	calUpdated time.Time
	calErr     string
	weather    *feeds.WeatherData
	weatherErr string
	syncCh     chan struct{}

	rootCtx context.Context
}

func newDaemon(ctx context.Context, cfgPath string, cfg config.Config) (*daemon, error) {
	regSmall, err := ui.NewGoRegular(10)
	if err != nil {
		return nil, err
	}
	boldSmall, err := ui.NewGoBold(11)
	if err != nil {
		return nil, err
	}
	boldVal, err := ui.NewGoBold(15)
	if err != nil {
		return nil, err
	}

	d := &daemon{
		cfgPath:     cfgPath,
		cfg:         cfg,
		fonts:       fontPack{regSmall: regSmall, boldSmall: boldSmall, boldVal: boldVal},
		pages:       ui.NewPageStack(),
		alarms:      alarm.NewEngine(cfg.Alarms),
		player:      audio.NewPlayer(),
		statusStore: statusapi.NewStore(cfg.StatusRules),
		syncCh:      make(chan struct{}, 1),
		rootCtx:     ctx,
	}

	d.alertPage = ui.NewPage("alert", 5, 3)
	d.alertBanner = ui.NewAlertBanner("ALARM", "",
		func() { d.SnoozeAlarm() },
		func() { d.StopAlarm() },
	)
	d.alertBanner.TitleFont = boldVal
	d.alertBanner.Font = boldSmall
	_ = d.alertPage.Add(ui.Rect{Col: 0, Row: 0, W: 5, H: 3}, d.alertBanner)

	built, err := d.buildPages(cfg)
	if err != nil {
		return nil, err
	}
	d.pages.ReplaceAll(built)
	return d, nil
}

// GetConfig implements web.Controller.
func (d *daemon) GetConfig() config.Config {
	d.cfgMu.RLock()
	defer d.cfgMu.RUnlock()
	return d.cfg
}

// ApplyConfig validates, persists, and hot-reloads cfg onto the live Stream Deck.
func (d *daemon) ApplyConfig(cfg config.Config) error {
	cfg.Normalize()
	if err := cfg.Validate(5, 3); err != nil {
		return err
	}
	if err := config.Save(d.cfgPath, cfg); err != nil {
		return err
	}

	d.cfgMu.Lock()
	d.cfg = cfg
	d.cfgMu.Unlock()

	d.alarms.SetAlarms(cfg.Alarms)
	d.statusStore.SetRules(cfg.StatusRules)

	built, err := d.buildPages(cfg)
	if err != nil {
		return err
	}
	d.pages.ReplaceAll(built)
	d.applySchedule(time.Now(), true)
	d.SyncFeedsNow()

	d.appMu.RLock()
	app := d.app
	d.appMu.RUnlock()
	if app != nil {
		app.Invalidate()
	}
	return nil
}

func (d *daemon) StatusStore() *statusapi.Store { return d.statusStore }

func (d *daemon) TriggerAlert(title, subtitle string, chime bool) {
	d.alertBanner.SetTitle(title)
	d.alertBanner.Subtitle = subtitle
	_ = d.SetPower("wake")
	d.pages.SetOverlay(d.alertPage)
	if chime {
		cfg := d.GetConfig()
		_ = d.player.StartLoop(d.rootCtx, cfg.AudioFile)
	}
	d.invalidateApp()
}

func (d *daemon) TriggerTestAlarm() {
	act := d.alarms.TriggerManual("TEST ALARM", time.Now().Format("15:04"))
	d.TriggerAlert(act.Time, act.Label, true)
}

func (d *daemon) SnoozeAlarm() bool {
	d.player.Stop()
	d.pages.ClearOverlay()
	d.invalidateApp()
	act := d.alarms.Active()
	if act == nil {
		return false
	}
	dur := d.alarms.SnoozeDurationFor(act.ID)
	ok := d.alarms.Snooze(time.Now(), dur)
	d.syncClockSubLabels(time.Now())
	return ok
}

func (d *daemon) StopAlarm() bool {
	d.player.Stop()
	d.pages.ClearOverlay()
	d.invalidateApp()
	ok := d.alarms.Stop()
	d.syncClockSubLabels(time.Now())
	return ok
}

func (d *daemon) ActiveAlarm() *alarm.ActiveAlarm {
	return d.alarms.Active()
}

func (d *daemon) SetPower(action string) error {
	d.appMu.RLock()
	app := d.app
	d.appMu.RUnlock()
	if app == nil {
		return nil
	}
	switch action {
	case "wake":
		err := app.Power().Wake()
		app.Invalidate()
		return err
	case "dim":
		err := app.Power().Dim()
		app.Invalidate()
		return err
	case "sleep":
		err := app.Power().Sleep()
		app.Invalidate()
		return err
	default:
		return fmt.Errorf("unknown power action %q (expected wake, dim, or sleep)", action)
	}
}

func (d *daemon) DeckState() web.DeckStatus {
	d.appMu.RLock()
	st := web.DeckStatus{
		Connected: d.connected,
		Model:     d.modelName,
		Path:      d.devicePath,
	}
	app := d.app
	d.appMu.RUnlock()

	if app != nil {
		switch app.Power().State() {
		case ui.PowerActive:
			st.PowerState = "active"
		case ui.PowerDimmed:
			st.PowerState = "dimmed"
		case ui.PowerAsleep:
			st.PowerState = "asleep"
		}
		st.Brightness = app.Power().Brightness()
	} else {
		st.PowerState = "offline"
	}
	if cur := d.pages.Current(); cur != nil {
		st.ActivePage = cur.Name()
	}

	d.statsMu.Lock()
	st.CPU = d.cpuPct
	st.TempC = d.cpuTempC
	st.Mem = d.memPct
	d.statsMu.Unlock()
	return st
}

func (d *daemon) TileSnapshot(key int) *image.RGBA {
	d.appMu.RLock()
	app := d.app
	d.appMu.RUnlock()
	if app == nil {
		return nil
	}
	return app.TileSnapshot(key)
}

func (d *daemon) SimulateTap(key int) error {
	d.appMu.RLock()
	app := d.app
	d.appMu.RUnlock()
	if app == nil {
		return errors.New("stream deck not connected")
	}
	return app.SimulateTap(key)
}

func (d *daemon) calendarNav(action string) {
	d.widgetsMu.RLock()
	cals := append([]*ui.WeekCalendar(nil), d.calendars...)
	d.widgetsMu.RUnlock()
	for _, cal := range cals {
		switch action {
		case "prev":
			cal.PrevWeek()
		case "today":
			cal.GoToday()
		case "next":
			cal.NextWeek()
		}
	}
}

func (d *daemon) cachedCalendarEvents() []ui.CalendarEvent {
	d.feedsMu.RLock()
	defer d.feedsMu.RUnlock()
	return append([]ui.CalendarEvent(nil), d.calEvents...)
}

func (d *daemon) cachedWeather() (*feeds.WeatherData, string) {
	d.feedsMu.RLock()
	defer d.feedsMu.RUnlock()
	if d.weather == nil {
		return nil, d.weatherErr
	}
	cp := *d.weather
	return &cp, d.weatherErr
}

func (d *daemon) FeedsState() web.FeedsStatus {
	d.feedsMu.RLock()
	defer d.feedsMu.RUnlock()
	st := web.FeedsStatus{
		CalendarEvents:  len(d.calEvents),
		CalendarUpdated: d.calUpdated,
		CalendarErr:     d.calErr,
		WeatherErr:      d.weatherErr,
	}
	if d.weather != nil {
		cp := *d.weather
		st.Weather = &cp
	}
	return st
}

func (d *daemon) SyncFeedsNow() {
	select {
	case d.syncCh <- struct{}{}:
	default:
	}
}

func (d *daemon) syncFeedsOnce(ctx context.Context) {
	cfg := d.GetConfig()
	now := time.Now()

	if cfg.Calendar.Enabled && len(cfg.Calendar.Feeds) > 0 {
		winStart := now.AddDate(0, 0, -14)
		winEnd := now.AddDate(0, 0, 60)
		evs, err := feeds.FetchCalendarFeeds(ctx, nil, cfg.Calendar.Feeds, winStart, winEnd)
		d.feedsMu.Lock()
		if err != nil {
			d.calErr = err.Error()
		} else {
			d.calEvents = evs
			d.calUpdated = time.Now()
			d.calErr = ""
		}
		d.feedsMu.Unlock()

		if err == nil {
			d.widgetsMu.RLock()
			cals := append([]*ui.WeekCalendar(nil), d.calendars...)
			d.widgetsMu.RUnlock()
			for _, cal := range cals {
				cal.SetEvents(evs)
			}
		}
	}

	if cfg.Weather.Enabled {
		w, err := feeds.FetchWeather(ctx, nil, cfg.Weather)
		d.feedsMu.Lock()
		if err != nil {
			d.weatherErr = err.Error()
		} else {
			d.weather = &w
			d.weatherErr = ""
		}
		d.feedsMu.Unlock()
	}
}

func (d *daemon) runFeedsLoop(ctx context.Context) {
	d.syncFeedsOnce(ctx)
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()

	lastCal := time.Now()
	lastWeather := time.Now()

	for {
		select {
		case <-ctx.Done():
			return
		case <-d.syncCh:
			d.syncFeedsOnce(ctx)
			lastCal = time.Now()
			lastWeather = time.Now()
		case now := <-ticker.C:
			cfg := d.GetConfig()
			calDue := cfg.Calendar.Enabled && len(cfg.Calendar.Feeds) > 0 && now.Sub(lastCal) >= time.Duration(cfg.Calendar.RefreshMins)*time.Minute
			wDue := cfg.Weather.Enabled && now.Sub(lastWeather) >= time.Duration(cfg.Weather.RefreshMins)*time.Minute
			if calDue || wDue {
				d.syncFeedsOnce(ctx)
				if calDue {
					lastCal = now
				}
				if wDue {
					lastWeather = now
				}
			}
		}
	}
}

func (d *daemon) invalidateApp() {
	d.appMu.RLock()
	app := d.app
	d.appMu.RUnlock()
	if app != nil {
		app.Invalidate()
	}
}

func (d *daemon) powerConfigFor(cfg config.Config, night bool) ui.PowerConfig {
	ns := cfg.NightSchedule
	if night {
		dimAfter, _ := config.ParseOptionalDuration(ns.NightDimAfter)
		sleepAfter, _ := config.ParseOptionalDuration(ns.NightSleepAfter)
		return ui.PowerConfig{
			ActiveBrightness:  ns.NightBrightness,
			DimBrightness:     ns.NightBrightness,
			DimAfter:          dimAfter,
			SleepAfter:        sleepAfter,
			WakeSwallowsPress: true,
		}
	}
	dimAfter, _ := config.ParseOptionalDuration(ns.DayDimAfter)
	sleepAfter, _ := config.ParseOptionalDuration(ns.DaySleepAfter)
	return ui.PowerConfig{
		ActiveBrightness:  ns.DayBrightness,
		DimBrightness:     ns.NightBrightness,
		DimAfter:          dimAfter,
		SleepAfter:        sleepAfter,
		WakeSwallowsPress: true,
	}
}

func (d *daemon) applySchedule(now time.Time, force bool) {
	cfg := d.GetConfig()
	night := cfg.NightSchedule.IsNightAt(now)

	d.appMu.Lock()
	changed := force || night != d.inNight
	d.inNight = night
	app := d.app
	d.appMu.Unlock()

	if !changed || app == nil {
		return
	}
	pc := d.powerConfigFor(cfg, night)
	app.Power().SetConfig(pc)
	if night {
		_ = app.Power().Dim()
	} else {
		_ = app.Power().Wake()
	}
	app.Invalidate()
}

func (d *daemon) stepBrightness(delta int) uint8 {
	cfg := d.GetConfig()
	v := int(cfg.NightSchedule.DayBrightness) + delta
	if v < 5 {
		v = 5
	} else if v > 100 {
		v = 100
	}
	cfg.NightSchedule.DayBrightness = uint8(v)
	d.cfgMu.Lock()
	d.cfg = cfg
	d.cfgMu.Unlock()
	_ = config.Save(d.cfgPath, cfg)

	d.appMu.RLock()
	app := d.app
	d.appMu.RUnlock()
	if app != nil {
		_ = app.Power().SetActiveBrightness(uint8(v))
	}
	return uint8(v)
}

func (d *daemon) togglePrimaryAlarm(on bool) {
	cfg := d.GetConfig()
	if len(cfg.Alarms) == 0 {
		cfg.Alarms = append(cfg.Alarms, config.AlarmConfig{
			ID: "alarm-1", Label: "WAKE UP", Time: "07:00", Enabled: on, SnoozeMins: 9, SunriseSec: 60,
		})
	} else {
		cfg.Alarms[0].Enabled = on
	}
	_ = d.ApplyConfig(cfg)
}

func (d *daemon) updatePrimaryAlarmTime(hhmm string) {
	cfg := d.GetConfig()
	if len(cfg.Alarms) == 0 {
		cfg.Alarms = append(cfg.Alarms, config.AlarmConfig{
			ID: "alarm-1", Label: "WAKE UP", Time: hhmm, Enabled: true, SnoozeMins: 9, SunriseSec: 60,
		})
	} else {
		cfg.Alarms[0].Time = hhmm
	}
	d.cfgMu.Lock()
	d.cfg = cfg
	d.cfgMu.Unlock()
	d.alarms.SetAlarms(cfg.Alarms)
	_ = config.Save(d.cfgPath, cfg)
	d.syncClockSubLabels(time.Now())
}

func (d *daemon) syncClockSubLabels(now time.Time) {
	sub := d.alarms.NextAlarmSummary(now)
	d.widgetsMu.RLock()
	clocks := append([]*ui.DigitalClock(nil), d.clocks...)
	d.widgetsMu.RUnlock()
	for _, clk := range clocks {
		clk.SetSubLabel(sub)
	}
}

func (d *daemon) toggleCPUGaugeMode() {
	d.statsMu.Lock()
	d.showTemp = !d.showTemp
	isTemp := d.showTemp
	pctHist := append([]float64(nil), d.cpuPctHist...)
	tempHist := append([]float64(nil), d.cpuTempHist...)
	d.statsMu.Unlock()

	d.widgetsMu.RLock()
	gauges := append([]*ui.MetricGauge(nil), d.cpuGauges...)
	d.widgetsMu.RUnlock()
	for _, g := range gauges {
		if isTemp {
			g.Configure("TMP", "C", 20, 95, 65, 80, tempHist)
		} else {
			g.Configure("CPU", "%", 0, 100, 70, 90, pctHist)
		}
	}
}

func (d *daemon) pushLatestStatsToGauges() {
	d.statsMu.Lock()
	isTemp := d.showTemp
	pctHist := append([]float64(nil), d.cpuPctHist...)
	tempHist := append([]float64(nil), d.cpuTempHist...)
	mem := d.memPct
	d.statsMu.Unlock()

	d.widgetsMu.RLock()
	cpuGs := append([]*ui.MetricGauge(nil), d.cpuGauges...)
	memGs := append([]*ui.MetricGauge(nil), d.memGauges...)
	d.widgetsMu.RUnlock()

	for _, g := range cpuGs {
		if isTemp {
			g.Configure("TMP", "C", 20, 95, 65, 80, tempHist)
		} else {
			g.Configure("CPU", "%", 0, 100, 70, 90, pctHist)
		}
	}
	for _, g := range memGs {
		g.SetValue(mem)
	}
}

func (d *daemon) runBackground(ctx context.Context) {
	prevCPU, errCPU := sysstats.ReadCPUSample()
	if tC, err := sysstats.ReadCPUTempC(); err == nil {
		d.statsMu.Lock()
		d.cpuTempC = tC
		d.cpuTempHist = appendHist(d.cpuTempHist, tC)
		d.statsMu.Unlock()
	}
	if memPct, err := sysstats.ReadMemoryPercent(); err == nil {
		d.statsMu.Lock()
		d.memPct = memPct
		d.statsMu.Unlock()
	}
	d.pushLatestStatsToGauges()

	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			d.player.Stop()
			return
		case now := <-ticker.C:
			// 1. Poll Linux sysstats.
			var pctVal, tempVal, memVal float64
			var hasPct, hasTemp, hasMem bool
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
			if mPct, err := sysstats.ReadMemoryPercent(); err == nil {
				memVal = mPct
				hasMem = true
			}

			d.statsMu.Lock()
			if hasPct {
				d.cpuPct = pctVal
				d.cpuPctHist = appendHist(d.cpuPctHist, pctVal)
			}
			if hasTemp {
				d.cpuTempC = tempVal
				d.cpuTempHist = appendHist(d.cpuTempHist, tempVal)
			}
			if hasMem {
				d.memPct = memVal
			}
			isTemp := d.showTemp
			d.statsMu.Unlock()

			d.widgetsMu.RLock()
			cpuGs := append([]*ui.MetricGauge(nil), d.cpuGauges...)
			memGs := append([]*ui.MetricGauge(nil), d.memGauges...)
			d.widgetsMu.RUnlock()
			for _, g := range cpuGs {
				if isTemp && hasTemp {
					g.PushValue(tempVal)
				} else if !isTemp && hasPct {
					g.PushValue(pctVal)
				}
			}
			if hasMem {
				for _, g := range memGs {
					g.SetValue(memVal)
				}
			}

			// 2. Tick alarms + sunrise ramp.
			res := d.alarms.Tick(now)
			if res.Triggered != nil {
				d.TriggerAlert(res.Triggered.Time, res.Triggered.Label, true)
			} else if res.SunriseActive {
				d.appMu.RLock()
				app := d.app
				d.appMu.RUnlock()
				if app != nil {
					cfg := d.GetConfig()
					target := uint8(float64(cfg.NightSchedule.DayBrightness) * res.SunriseFraction)
					if target < 1 {
						target = 1
					}
					_ = app.Power().SetActiveBrightness(target)
					if app.Power().State() != ui.PowerActive {
						_ = app.Power().Wake()
					}
				}
			}

			// 3. Prune expired statuses + evaluate day/night schedule periodically.
			d.statusStore.Prune(now)
			if now.Second()%15 == 0 {
				d.applySchedule(now, false)
				d.syncClockSubLabels(now)
			}
		}
	}
}

func appendHist(h []float64, v float64) []float64 {
	h = append(h, v)
	if len(h) > 32 {
		h = h[len(h)-32:]
	}
	return h
}

func (d *daemon) runUSBHotplugLoop(ctx context.Context) {
	waitingLogged := false
	for {
		if ctx.Err() != nil {
			return
		}

		deck, err := streamdeck.OpenFirst()
		if err != nil {
			if !waitingLogged {
				log.Printf("Waiting for Stream Deck USB device (%v)...", err)
				waitingLogged = true
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
				continue
			}
		}

		waitingLogged = false
		info := deck.Info()
		log.Printf("Connected: %s at %s", info.Model.Name, info.Path)

		cfg := d.GetConfig()
		debounceMode := streamdeck.DebounceLeading
		if cfg.DebounceMode == "settle" {
			debounceMode = streamdeck.DebounceSettle
		}
		night := cfg.NightSchedule.IsNightAt(time.Now())

		app := ui.NewApp(deck, d.pages, ui.AppConfig{
			Theme:         ui.ThemeDark,
			NightTheme:    ui.ThemeNight,
			FrameInterval: 100 * time.Millisecond,
			EventOptions: streamdeck.EventOptions{
				Debounce: streamdeck.DebounceConfig{
					Delay: time.Duration(cfg.DebounceMs) * time.Millisecond,
					Mode:  debounceMode,
				},
			},
			Gestures: ui.GestureConfig{
				LongPressDelay: 500 * time.Millisecond,
				RepeatDelay:    350 * time.Millisecond,
				RepeatInterval: 120 * time.Millisecond,
			},
			Power: d.powerConfigFor(cfg, night),
		})

		d.appMu.Lock()
		d.app = app
		d.connected = true
		d.modelName = info.Model.Name
		d.devicePath = info.Path
		d.inNight = night
		d.appMu.Unlock()

		runErr := app.Run(ctx)

		d.appMu.Lock()
		d.app = nil
		d.connected = false
		d.appMu.Unlock()

		_ = deck.Reset()
		_ = deck.Close()

		if ctx.Err() != nil {
			return
		}
		log.Printf("Stream Deck disconnected (%v); reconnecting...", runErr)
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

func main() {
	cfgPath := flag.String("config", config.DefaultPath(), "path to JSON config file")
	listenOverride := flag.String("listen", "", "override HTTP listen address (e.g. :8787 or 127.0.0.1:8787)")
	probe := flag.Bool("probe", false, "run non-interactive daemon probe on connected Stream Deck and exit")
	flag.Parse()

	cfg, err := config.LoadOrCreate(*cfgPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}
	if *listenOverride != "" {
		cfg.ListenAddr = *listenOverride
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	d, err := newDaemon(ctx, *cfgPath, cfg)
	if err != nil {
		log.Fatalf("init daemon: %v", err)
	}

	if *probe {
		deck, err := streamdeck.OpenFirst()
		if err != nil {
			log.Fatalf("probe open deck: %v", err)
		}
		defer func() {
			_ = deck.Reset()
			_ = deck.Close()
		}()
		_, _ = d.statusStore.Upsert(time.Now(), statusapi.PushRequest{
			ID: "backup", Label: "BACKUP", Value: "OK", Level: "ok", TTL: "1h",
		})
		app := ui.NewApp(deck, d.pages, ui.AppConfig{
			Power: d.powerConfigFor(cfg, false),
		})
		_ = app.Power().Apply()
		n, err := app.RenderFrame(time.Now())
		if err != nil {
			log.Fatalf("probe render: %v", err)
		}
		fmt.Printf("pideck probe OK: %s (%s), config=%s, uploaded=%d keys\n", deck.Info().Model.Name, deck.Info().Path, *cfgPath, n)
		time.Sleep(600 * time.Millisecond)
		return
	}

	// Start HTTP Web Config UI + Push Status API.
	webSrv := web.NewServer(d)
	httpSrv := &http.Server{
		Addr:    cfg.ListenAddr,
		Handler: webSrv.Handler(),
	}
	go func() {
		log.Printf("Web UI & Push Status API listening on %s (config: %s)", cfg.ListenAddr, *cfgPath)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("HTTP server error: %v", err)
		}
	}()

	// SIGHUP hot-reloads config.json from disk.
	hupCh := make(chan os.Signal, 1)
	signal.Notify(hupCh, syscall.SIGHUP)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-hupCh:
				reloaded, err := config.LoadOrCreate(*cfgPath)
				if err != nil {
					log.Printf("SIGHUP reload failed: %v", err)
					continue
				}
				if err := d.ApplyConfig(reloaded); err != nil {
					log.Printf("SIGHUP apply failed: %v", err)
					continue
				}
				log.Printf("Reloaded config from %s", *cfgPath)
			}
		}
	}()

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		d.runBackground(ctx)
	}()
	go func() {
		defer wg.Done()
		d.runFeedsLoop(ctx)
	}()

	d.runUSBHotplugLoop(ctx)

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(shutdownCtx)
	wg.Wait()
}
