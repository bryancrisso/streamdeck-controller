package main

import (
	"fmt"
	"image"
	"image/color"
	"log"
	"os/exec"
	"strings"
	"sync"
	"time"

	"streamdeck/config"
	"streamdeck/feeds"
	"streamdeck/statusapi"
	"streamdeck/ui"
)

type weatherWidget struct {
	mu      sync.RWMutex
	getData func() (*feeds.WeatherData, string)
	onTap   func()
	font    ui.Font
	valFont ui.Font
	pressed bool
}

func (w *weatherWidget) Render(ctx ui.RenderContext, rect ui.Rect, tiles []*image.RGBA) {
	if len(tiles) == 0 {
		return
	}
	w.mu.RLock()
	pressed := w.pressed
	w.mu.RUnlock()

	data, errStr := w.getData()
	bg := ctx.Theme.Surface
	if pressed {
		bg = ctx.Theme.SurfacePressed
	}

	if data == nil {
		for i, tile := range tiles {
			b := tile.Bounds().Inset(2)
			ui.FillRoundedRect(tile, b, 10, bg)
			ui.StrokeRoundedRect(tile, b, 10, 1, ctx.Theme.Border)
			if i == 0 {
				msg := "SET LOC"
				if errStr != "" {
					msg = "OFFLINE"
				}
				ui.DrawTextCentered(tile, image.Rect(b.Min.X+4, b.Min.Y+10, b.Max.X-4, b.Min.Y+28), w.font, "WEATHER", ctx.Theme.TextMuted)
				ui.DrawTextCentered(tile, image.Rect(b.Min.X+4, b.Min.Y+30, b.Max.X-4, b.Max.Y-10), w.font, msg, ctx.Theme.Warning)
			}
		}
		return
	}

	icon := ui.IconSun
	accent := ctx.Theme.Warning
	if data.Code >= 51 {
		icon = ui.IconThermometer
		accent = ctx.Theme.Accent
	}
	if data.Code >= 95 {
		icon = ui.IconAlert
		accent = ctx.Theme.Danger
	}
	tempStr := fmt.Sprintf("%.0f%s", data.Temp, data.Unit)
	hlStr := fmt.Sprintf("H%.0f L%.0f", data.High, data.Low)

	if len(tiles) == 1 {
		tile := tiles[0]
		b := tile.Bounds().Inset(2)
		ui.FillRoundedRect(tile, b, 10, bg)
		ui.StrokeRoundedRect(tile, b, 10, 1, accent)
		ui.DrawTextCentered(tile, image.Rect(b.Min.X+4, b.Min.Y+6, b.Max.X-4, b.Min.Y+20), w.font, data.Condition, accent)
		ui.DrawTextCentered(tile, image.Rect(b.Min.X+4, b.Min.Y+20, b.Max.X-4, b.Min.Y+48), w.valFont, tempStr, ctx.Theme.Text)
		ui.DrawTextCentered(tile, image.Rect(b.Min.X+4, b.Max.Y-20, b.Max.X-4, b.Max.Y-5), w.font, hlStr, ctx.Theme.TextMuted)
		return
	}

	// 2x1 layout: tile 0 icon + temp, tile 1 condition + high/low + precip.
	for _, tile := range tiles[:2] {
		b := tile.Bounds().Inset(2)
		ui.FillRoundedRect(tile, b, 10, bg)
		ui.StrokeRoundedRect(tile, b, 10, 1, accent)
	}
	b0 := tiles[0].Bounds().Inset(2)
	ui.DrawIcon(tiles[0], image.Rect(b0.Min.X+20, b0.Min.Y+6, b0.Max.X-20, b0.Min.Y+34), icon, accent)
	ui.DrawTextCentered(tiles[0], image.Rect(b0.Min.X+4, b0.Min.Y+36, b0.Max.X-4, b0.Max.Y-6), w.valFont, tempStr, ctx.Theme.Text)

	b1 := tiles[1].Bounds().Inset(2)
	ui.DrawTextCentered(tiles[1], image.Rect(b1.Min.X+4, b1.Min.Y+8, b1.Max.X-4, b1.Min.Y+24), w.font, data.Condition, accent)
	ui.DrawTextCentered(tiles[1], image.Rect(b1.Min.X+4, b1.Min.Y+26, b1.Max.X-4, b1.Min.Y+42), w.font, hlStr, ctx.Theme.Text)
	ui.DrawTextCentered(tiles[1], image.Rect(b1.Min.X+4, b1.Max.Y-20, b1.Max.X-4, b1.Max.Y-5), w.font, fmt.Sprintf("RAIN %d%%", data.PrecipPct), ctx.Theme.TextMuted)
}

func (w *weatherWidget) HandleGesture(ev ui.GestureEvent, localCol, localRow int) {
	w.mu.Lock()
	switch ev.Kind {
	case ui.GesturePress:
		w.pressed = true
		w.mu.Unlock()
	case ui.GestureRelease:
		w.pressed = false
		w.mu.Unlock()
	case ui.GestureTap:
		cb := w.onTap
		w.mu.Unlock()
		if cb != nil {
			cb()
		}
	default:
		w.mu.Unlock()
	}
}

type statusSlotWidget struct {
	mu       sync.RWMutex
	store    *statusapi.Store
	statusID string
	fallback string
	font     ui.Font
	valFont  ui.Font
	pressed  bool
}

func (w *statusSlotWidget) Render(ctx ui.RenderContext, rect ui.Rect, tiles []*image.RGBA) {
	if len(tiles) == 0 {
		return
	}
	w.mu.RLock()
	pressed := w.pressed
	w.mu.RUnlock()

	st, ok := w.store.Get(ctx.Now, w.statusID)
	if !ok {
		drawStatusCard(tiles[0], ctx.Theme, pressed, w.fallback, "--", "muted", false, w.font, w.valFont)
		return
	}
	drawStatusCard(tiles[0], ctx.Theme, pressed, st.Label, st.Value, st.Level, st.Stale, w.font, w.valFont)
}

func (w *statusSlotWidget) HandleGesture(ev ui.GestureEvent, localCol, localRow int) {
	w.mu.Lock()
	switch ev.Kind {
	case ui.GesturePress:
		w.pressed = true
		w.mu.Unlock()
		return
	case ui.GestureRelease:
		w.pressed = false
		w.mu.Unlock()
		return
	case ui.GestureTap:
		w.mu.Unlock()
	default:
		w.mu.Unlock()
		return
	}
	handleStatusTap(w.store, w.statusID)
}

type statusListWidget struct {
	mu         sync.RWMutex
	store      *statusapi.Store
	font       ui.Font
	valFont    ui.Font
	pressedCol int
	lastIDs    []string
}

func (w *statusListWidget) Render(ctx ui.RenderContext, rect ui.Rect, tiles []*image.RGBA) {
	if len(tiles) == 0 {
		return
	}
	list := w.store.List(ctx.Now)

	w.mu.Lock()
	pressedCol := w.pressedCol
	w.lastIDs = make([]string, len(tiles))
	for i := range tiles {
		if i < len(list) {
			w.lastIDs[i] = list[i].ID
		}
	}
	w.mu.Unlock()

	for i, tile := range tiles {
		if i < len(list) {
			st := list[i]
			drawStatusCard(tile, ctx.Theme, pressedCol == i, st.Label, st.Value, st.Level, st.Stale, w.font, w.valFont)
			continue
		}
		label := ""
		val := ""
		if i == 0 && len(list) == 0 {
			label = "STATUS"
			val = "IDLE"
		}
		drawStatusCard(tile, ctx.Theme, pressedCol == i, label, val, "muted", false, w.font, w.valFont)
	}
}

func (w *statusListWidget) HandleGesture(ev ui.GestureEvent, localCol, localRow int) {
	w.mu.Lock()
	switch ev.Kind {
	case ui.GesturePress:
		w.pressedCol = localCol
		w.mu.Unlock()
		return
	case ui.GestureRelease:
		w.pressedCol = -1
		w.mu.Unlock()
		return
	case ui.GestureTap:
		var id string
		if localCol >= 0 && localCol < len(w.lastIDs) {
			id = w.lastIDs[localCol]
		}
		w.mu.Unlock()
		if id != "" {
			handleStatusTap(w.store, id)
		}
	default:
		w.mu.Unlock()
	}
}

func handleStatusTap(store *statusapi.Store, id string) {
	rule := store.RuleFor(id)
	if rule.TapCommand != "" {
		runShellAsync(rule.TapCommand)
	}
	if rule.TapDismiss {
		store.Delete(id)
	}
}

func drawStatusCard(tile *image.RGBA, theme ui.Theme, pressed bool, label, value, level string, stale bool, f, vf ui.Font) {
	b := tile.Bounds().Inset(2)
	bg := theme.Surface
	if pressed {
		bg = theme.SurfacePressed
	}
	accent := levelColor(theme, level, stale)
	ui.FillRoundedRect(tile, b, 10, bg)
	ui.StrokeRoundedRect(tile, b, 10, 1, accent)

	if label != "" {
		ui.DrawTextCentered(tile, image.Rect(b.Min.X+4, b.Min.Y+8, b.Max.X-4, b.Min.Y+24), f, label, theme.TextMuted)
	}
	if value != "" {
		valCol := theme.Text
		if stale || level == "muted" {
			valCol = theme.TextMuted
		}
		ui.DrawTextCentered(tile, image.Rect(b.Min.X+4, b.Min.Y+24, b.Max.X-4, b.Max.Y-14), vf, value, valCol)
	}
	bar := image.Rect(b.Min.X+10, b.Max.Y-9, b.Max.X-10, b.Max.Y-5)
	ui.FillRoundedRect(tile, bar, 2, accent)
}

func levelColor(theme ui.Theme, level string, stale bool) color.RGBA {
	if stale {
		return theme.TextMuted
	}
	switch strings.ToLower(level) {
	case "ok":
		return theme.Success
	case "info":
		return theme.Accent
	case "warn":
		return theme.Warning
	case "error":
		return theme.Danger
	default:
		return theme.Border
	}
}

func runShellAsync(cmdline string) {
	cmdline = strings.TrimSpace(cmdline)
	if cmdline == "" {
		return
	}
	go func() {
		cmd := exec.Command("sh", "-c", cmdline)
		if out, err := cmd.CombinedOutput(); err != nil {
			log.Printf("[cmd] %q failed: %v (%s)", cmdline, err, strings.TrimSpace(string(out)))
		}
	}()
}

func (d *daemon) buildPages(cfg config.Config) ([]*ui.Page, error) {
	var (
		builtPages []*ui.Page
		clocks     []*ui.DigitalClock
		cpuGauges  []*ui.MetricGauge
		memGauges  []*ui.MetricGauge
		calendars  []*ui.WeekCalendar
	)

	for _, pc := range cfg.Pages {
		page := ui.NewPage(pc.Name, 5, 3)
		for _, wc := range pc.Widgets {
			w := d.buildWidget(cfg, wc, &clocks, &cpuGauges, &memGauges, &calendars)
			if w == nil {
				continue
			}
			rect := ui.Rect{Col: wc.Col, Row: wc.Row, W: wc.W, H: wc.H}
			if err := page.Add(rect, w); err != nil {
				return nil, err
			}
		}
		builtPages = append(builtPages, page)
	}

	d.widgetsMu.Lock()
	d.clocks = clocks
	d.cpuGauges = cpuGauges
	d.memGauges = memGauges
	d.calendars = calendars
	d.widgetsMu.Unlock()

	d.syncClockSubLabels(time.Now())
	d.pushLatestStatsToGauges()

	return builtPages, nil
}

func applyButtonStyle(btn *ui.ActionButton, wc config.WidgetConfig, defaultIcon ui.Icon) *ui.ActionButton {
	if ic, ok := ui.ParseIcon(wc.Icon); ok {
		btn.Icon = ic
	} else {
		btn.Icon = defaultIcon
	}
	if bg, ok := config.ParseHexColor(wc.BgColor); ok {
		btn.BgColor = &bg
	}
	if fg, ok := config.ParseHexColor(wc.FgColor); ok {
		btn.FgColor = &fg
	}
	return btn
}

func (d *daemon) buildWidget(cfg config.Config, wc config.WidgetConfig, clocks *[]*ui.DigitalClock, cpuGauges, memGauges *[]*ui.MetricGauge, calendars *[]*ui.WeekCalendar) ui.Widget {
	switch wc.Type {
	case "clock":
		use24 := true
		if wc.Use24Hour != nil {
			use24 = *wc.Use24Hour
		}
		clk := ui.NewDigitalClock(use24)
		clk.LabelFont = d.fonts.regSmall
		clk.SetSubLabel(d.alarms.NextAlarmSummary(time.Now()))
		*clocks = append(*clocks, clk)
		return clk

	case "timer":
		dur, err := config.ParseOptionalDuration(wc.Duration)
		if err != nil || dur <= 0 {
			dur = 5 * time.Minute
		}
		label := wc.Label
		if label == "" {
			label = "TIMER"
		}
		tmr := ui.NewCountdownTimer(label, dur, func() {
			d.TriggerAlert(label, "DONE", true)
		})
		tmr.Font = d.fonts.boldSmall
		return tmr

	case "cpu":
		label := wc.Label
		if label == "" {
			label = "CPU"
		}
		g := ui.NewMetricGauge(label, "%", 0, 100, ui.GaugeSparkline)
		g.WarnAt = 70
		g.DangerAt = 90
		g.Font = d.fonts.regSmall
		g.OnTap = func() {
			d.toggleCPUGaugeMode()
		}
		*cpuGauges = append(*cpuGauges, g)
		return g

	case "mem":
		label := wc.Label
		if label == "" {
			label = "MEM"
		}
		g := ui.NewMetricGauge(label, "%", 0, 100, ui.GaugeRing)
		g.WarnAt = 75
		g.DangerAt = 90
		g.Font = d.fonts.regSmall
		*memGauges = append(*memGauges, g)
		return g

	case "alarm_toggle":
		label := wc.Label
		if label == "" {
			label = "ALARM"
		}
		initial := false
		for _, a := range cfg.Alarms {
			if a.Enabled {
				initial = true
				break
			}
		}
		tog := ui.NewToggleButton(label, initial, func(on bool) {
			d.togglePrimaryAlarm(on)
		})
		tog.OnIcon = ui.IconBell
		tog.OffIcon = ui.IconBellOff
		if ic, ok := ui.ParseIcon(wc.Icon); ok {
			tog.OnIcon = ic
		}
		if col, ok := config.ParseHexColor(wc.BgColor); ok {
			tog.OnColor = &col
		}
		tog.Font = d.fonts.regSmall
		return tog

	case "alarm_stepper":
		label := wc.Label
		if label == "" {
			label = "ALARM"
		}
		initMins := 7 * 60
		if len(cfg.Alarms) > 0 {
			if h, m, err := config.ParseHHMM(cfg.Alarms[0].Time); err == nil {
				initMins = h*60 + m
			}
		}
		fmtTime := func(v int) string { return fmt.Sprintf("%02d:%02d", v/60, v%60) }
		stp := ui.NewStepper(label, initMins, 0, 24*60-1, 5, func(v int) {
			d.updatePrimaryAlarmTime(fmtTime(v))
		})
		stp.Wrap = true
		stp.Font = d.fonts.regSmall
		stp.ValueFont = d.fonts.boldVal
		stp.FormatFunc = fmtTime
		return stp

	case "brightness":
		label := wc.Label
		if label == "" {
			label = "BRT"
		}
		g := ui.NewMetricGauge(label, "%", 0, 100, ui.GaugeBar)
		g.Font = d.fonts.regSmall
		g.ValueFont = d.fonts.boldVal
		g.SetValue(float64(cfg.NightSchedule.DayBrightness))
		g.OnStep = func(delta int) {
			val := d.stepBrightness(delta * 10)
			g.SetValue(float64(val))
		}
		return g

	case "sleep":
		label := wc.Label
		if label == "" {
			label = "SLEEP"
		}
		return applyButtonStyle(&ui.ActionButton{
			Label: label,
			Font:  d.fonts.regSmall,
			OnTap: func() { _ = d.SetPower("sleep") },
		}, wc, ui.IconMoon)

	case "dim":
		label := wc.Label
		if label == "" {
			label = "DIM"
		}
		return applyButtonStyle(&ui.ActionButton{
			Label: label,
			Font:  d.fonts.regSmall,
			OnTap: func() {
				if d.DeckState().PowerState == "dimmed" {
					_ = d.SetPower("wake")
				} else {
					_ = d.SetPower("dim")
				}
			},
		}, wc, ui.IconSun)

	case "media":
		ms := ui.NewMediaStrip()
		ms.Font = d.fonts.regSmall
		ms.OnPrev = func() { runShellAsync("playerctl previous") }
		ms.OnPlayPause = func(bool) { runShellAsync("playerctl play-pause") }
		ms.OnNext = func() { runShellAsync("playerctl next") }
		ms.OnVolumeDelta = func(delta int) {
			if delta > 0 {
				runShellAsync("wpctl set-volume @DEFAULT_AUDIO_SINK@ 5%+ || amixer -q sset Master 5%+")
			} else {
				runShellAsync("wpctl set-volume @DEFAULT_AUDIO_SINK@ 5%- || amixer -q sset Master 5%-")
			}
		}
		ms.OnMuteToggle = func(bool) {
			runShellAsync("wpctl set-mute @DEFAULT_AUDIO_SINK@ toggle || amixer -q sset Master toggle")
		}
		return ms

	case "calendar":
		cal := ui.NewWeekCalendar()
		cal.Font = d.fonts.regSmall
		cal.TitleFont = d.fonts.boldSmall
		if cfg.Calendar.StartOnMonday != nil {
			cal.StartOnMonday = *cfg.Calendar.StartOnMonday
		}
		cal.SetEvents(d.cachedCalendarEvents())
		*calendars = append(*calendars, cal)
		return cal

	case "weather":
		return &weatherWidget{
			getData: d.cachedWeather,
			onTap:   d.SyncFeedsNow,
			font:    d.fonts.regSmall,
			valFont: d.fonts.boldVal,
		}

	case "cal_prev":
		label := wc.Label
		if label == "" {
			label = "-WK"
		}
		return applyButtonStyle(&ui.ActionButton{
			Label: label,
			Font:  d.fonts.regSmall,
			OnTap: func() { d.calendarNav("prev") },
		}, wc, ui.IconLeft)

	case "cal_today":
		label := wc.Label
		if label == "" {
			label = "TODAY"
		}
		return applyButtonStyle(&ui.ActionButton{
			Label: label,
			Font:  d.fonts.regSmall,
			OnTap: func() { d.calendarNav("today") },
		}, wc, ui.IconClock)

	case "cal_next":
		label := wc.Label
		if label == "" {
			label = "+WK"
		}
		return applyButtonStyle(&ui.ActionButton{
			Label: label,
			Font:  d.fonts.regSmall,
			OnTap: func() { d.calendarNav("next") },
		}, wc, ui.IconRight)

	case "nav":
		act := ui.NavNext
		switch strings.ToLower(wc.NavAction) {
		case "prev":
			act = ui.NavPrev
		case "home":
			act = ui.NavHome
		case "back":
			act = ui.NavBack
		case "switch":
			act = ui.NavSwitch
		}
		navBtn := &ui.NavButton{
			Action:     act,
			TargetPage: wc.TargetPage,
			Pages:      d.pages,
			Label:      wc.Label,
			Font:       d.fonts.regSmall,
			ShowDots:   true,
		}
		if ic, ok := ui.ParseIcon(wc.Icon); ok {
			navBtn.Icon = ic
		}
		return navBtn

	case "status":
		fallback := wc.Label
		if fallback == "" {
			fallback = strings.ToUpper(wc.StatusID)
		}
		return &statusSlotWidget{
			store:    d.statusStore,
			statusID: wc.StatusID,
			fallback: fallback,
			font:     d.fonts.regSmall,
			valFont:  d.fonts.boldSmall,
		}

	case "status_list", "status_banner":
		return &statusListWidget{
			store:      d.statusStore,
			font:       d.fonts.regSmall,
			valFont:    d.fonts.boldSmall,
			pressedCol: -1,
		}

	case "command":
		label := wc.Label
		if label == "" {
			label = "RUN"
		}
		cmd := wc.Command
		return applyButtonStyle(&ui.ActionButton{
			Label: label,
			Font:  d.fonts.regSmall,
			OnTap: func() { runShellAsync(cmd) },
		}, wc, ui.IconPower)

	default:
		return &ui.ActionButton{
			Label: wc.Type,
			Font:  d.fonts.regSmall,
		}
	}
}
