package feeds

import (
	"context"
	"fmt"
	"image/color"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"streamdeck/config"
	"streamdeck/ui"
)

// FetchCalendarFeeds fetches and merges all configured .ics feeds within [windowStart, windowEnd].
func FetchCalendarFeeds(ctx context.Context, client *http.Client, feeds []config.CalendarFeed, windowStart, windowEnd time.Time) ([]ui.CalendarEvent, error) {
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	var (
		all     []ui.CalendarEvent
		lastErr error
		okCount int
	)
	for _, f := range feeds {
		url := strings.TrimSpace(f.URL)
		if url == "" {
			continue
		}
		var col color.RGBA
		if c, ok := config.ParseHexColor(f.Color); ok {
			col = c
		}
		evs, err := FetchICS(ctx, client, url, col, windowStart, windowEnd)
		if err != nil {
			lastErr = fmt.Errorf("feed %q: %w", f.Name, err)
			continue
		}
		okCount++
		all = append(all, evs...)
	}
	if okCount == 0 && lastErr != nil {
		return nil, lastErr
	}
	return all, nil
}

// FetchICS downloads and parses a single iCalendar (.ics) URL.
func FetchICS(ctx context.Context, client *http.Client, url string, col color.RGBA, windowStart, windowEnd time.Time) ([]ui.CalendarEvent, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "pideck-streamdeck/1.0")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	return ParseICS(string(raw), col, windowStart, windowEnd, time.Local), nil
}

type rawVEvent struct {
	uid     string
	summary string
	start   time.Time
	end     time.Time
	allDay  bool
	hasStart bool
	hasEnd  bool
	rrule   string
	exdates map[string]bool
}

// ParseICS parses RFC 5545 VEVENT entries (including basic RRULE expansion for
// DAILY, WEEKLY, MONTHLY, and YEARLY recurrences) overlapping [windowStart, windowEnd].
func ParseICS(icsText string, col color.RGBA, windowStart, windowEnd time.Time, loc *time.Location) []ui.CalendarEvent {
	if loc == nil {
		loc = time.Local
	}
	lines := unfoldICSLines(icsText)

	var (
		events []ui.CalendarEvent
		cur    *rawVEvent
	)

	for _, line := range lines {
		switch line {
		case "BEGIN:VEVENT":
			cur = &rawVEvent{exdates: make(map[string]bool)}
			continue
		case "END:VEVENT":
			if cur != nil && cur.hasStart {
				if !cur.hasEnd {
					if cur.allDay {
						cur.end = cur.start.AddDate(0, 0, 1)
					} else {
						cur.end = cur.start.Add(time.Hour)
					}
				}
				events = append(events, expandVEvent(cur, col, windowStart, windowEnd)...)
			}
			cur = nil
			continue
		}
		if cur == nil {
			continue
		}

		nameParams, val, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		propName, params := splitPropParams(nameParams)
		switch propName {
		case "UID":
			cur.uid = strings.TrimSpace(val)
		case "SUMMARY":
			cur.summary = unescapeICS(val)
		case "DTSTART":
			if t, allDay, ok := parseICSTime(val, params, loc); ok {
				cur.start = t
				cur.allDay = allDay
				cur.hasStart = true
			}
		case "DTEND":
			if t, _, ok := parseICSTime(val, params, loc); ok {
				cur.end = t
				cur.hasEnd = true
			}
		case "RRULE":
			cur.rrule = strings.TrimSpace(val)
		case "EXDATE":
			for _, part := range strings.Split(val, ",") {
				if t, _, ok := parseICSTime(part, params, loc); ok {
					cur.exdates[t.Format("20060102")] = true
				}
			}
		}
	}
	return events
}

func unfoldICSLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	rawLines := strings.Split(s, "\n")
	var out []string
	for _, line := range rawLines {
		if len(line) > 0 && (line[0] == ' ' || line[0] == '\t') && len(out) > 0 {
			out[len(out)-1] += line[1:]
		} else {
			out = append(out, line)
		}
	}
	return out
}

func splitPropParams(s string) (string, map[string]string) {
	parts := strings.Split(s, ";")
	name := strings.ToUpper(strings.TrimSpace(parts[0]))
	params := make(map[string]string)
	for _, p := range parts[1:] {
		k, v, ok := strings.Cut(p, "=")
		if ok {
			params[strings.ToUpper(strings.TrimSpace(k))] = strings.Trim(strings.TrimSpace(v), `"`)
		}
	}
	return name, params
}

func parseICSTime(val string, params map[string]string, loc *time.Location) (time.Time, bool, bool) {
	val = strings.TrimSpace(val)
	if val == "" {
		return time.Time{}, false, false
	}
	if strings.EqualFold(params["VALUE"], "DATE") || len(val) == 8 {
		t, err := time.ParseInLocation("20060102", val[:min(8, len(val))], loc)
		if err != nil {
			return time.Time{}, false, false
		}
		return t, true, true
	}
	if strings.HasSuffix(val, "Z") {
		t, err := time.Parse("20060102T150405Z", val)
		if err != nil {
			return time.Time{}, false, false
		}
		return t.In(loc), false, true
	}
	targetLoc := loc
	if tzid := params["TZID"]; tzid != "" {
		if loaded, err := time.LoadLocation(tzid); err == nil {
			targetLoc = loaded
		}
	}
	t, err := time.ParseInLocation("20060102T150405", val, targetLoc)
	if err != nil {
		return time.Time{}, false, false
	}
	return t.In(loc), false, true
}

func unescapeICS(s string) string {
	r := strings.NewReplacer(
		`\,`, ",",
		`\;`, ";",
		`\n`, " ",
		`\N`, " ",
		`\\`, `\`,
	)
	return strings.TrimSpace(r.Replace(s))
}

func expandVEvent(ev *rawVEvent, col color.RGBA, winStart, winEnd time.Time) []ui.CalendarEvent {
	dur := ev.end.Sub(ev.start)
	if dur < 0 {
		dur = 0
	}

	makeEntry := func(st time.Time, idx int) ui.CalendarEvent {
		id := ev.uid
		if idx > 0 {
			id = fmt.Sprintf("%s#%d", ev.uid, idx)
		}
		return ui.CalendarEvent{
			ID:     id,
			Title:  ev.summary,
			Start:  st,
			End:    st.Add(dur),
			AllDay: ev.allDay,
			Color:  col,
		}
	}

	if ev.rrule == "" {
		if ev.end.After(winStart) && ev.start.Before(winEnd) {
			return []ui.CalendarEvent{makeEntry(ev.start, 0)}
		}
		return nil
	}

	rule := parseRRule(ev.rrule)
	if rule.freq == "" {
		if ev.end.After(winStart) && ev.start.Before(winEnd) {
			return []ui.CalendarEvent{makeEntry(ev.start, 0)}
		}
		return nil
	}

	limitEnd := winEnd
	if !rule.until.IsZero() && rule.until.Before(limitEnd) {
		limitEnd = rule.until.Add(time.Second)
	}

	var out []ui.CalendarEvent
	count := 0
	maxIter := 2000

	switch rule.freq {
	case "DAILY":
		for i := 0; i < maxIter; i++ {
			cand := ev.start.AddDate(0, 0, i*rule.interval)
			if !cand.Before(limitEnd) {
				break
			}
			count++
			if rule.count > 0 && count > rule.count {
				break
			}
			if !ev.exdates[cand.Format("20060102")] && cand.Add(dur).After(winStart) && cand.Before(winEnd) {
				out = append(out, makeEntry(cand, count))
			}
		}

	case "WEEKLY":
		days := rule.byDay
		if len(days) == 0 {
			days = []time.Weekday{ev.start.Weekday()}
		}
		// Start from Sunday of ev.start's week.
		weekBase := ev.start.AddDate(0, 0, -int(ev.start.Weekday()))
		for w := 0; w < maxIter; w++ {
			wb := weekBase.AddDate(0, 0, w*7*rule.interval)
			if !wb.Before(limitEnd) {
				break
			}
			for _, wd := range days {
				cand := wb.AddDate(0, 0, int(wd))
				if cand.Before(ev.start) {
					continue
				}
				if !cand.Before(limitEnd) {
					return out
				}
				count++
				if rule.count > 0 && count > rule.count {
					return out
				}
				if !ev.exdates[cand.Format("20060102")] && cand.Add(dur).After(winStart) && cand.Before(winEnd) {
					out = append(out, makeEntry(cand, count))
				}
			}
		}

	case "MONTHLY":
		for i := 0; i < maxIter; i++ {
			cand := ev.start.AddDate(0, i*rule.interval, 0)
			if !cand.Before(limitEnd) {
				break
			}
			count++
			if rule.count > 0 && count > rule.count {
				break
			}
			if !ev.exdates[cand.Format("20060102")] && cand.Add(dur).After(winStart) && cand.Before(winEnd) {
				out = append(out, makeEntry(cand, count))
			}
		}

	case "YEARLY":
		for i := 0; i < maxIter; i++ {
			cand := ev.start.AddDate(i*rule.interval, 0, 0)
			if !cand.Before(limitEnd) {
				break
			}
			count++
			if rule.count > 0 && count > rule.count {
				break
			}
			if !ev.exdates[cand.Format("20060102")] && cand.Add(dur).After(winStart) && cand.Before(winEnd) {
				out = append(out, makeEntry(cand, count))
			}
		}
	}

	return out
}

type rruleSpec struct {
	freq     string
	interval int
	count    int
	until    time.Time
	byDay    []time.Weekday
}

func parseRRule(s string) rruleSpec {
	spec := rruleSpec{interval: 1}
	for _, part := range strings.Split(s, ";") {
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		switch strings.ToUpper(strings.TrimSpace(k)) {
		case "FREQ":
			spec.freq = strings.ToUpper(strings.TrimSpace(v))
		case "INTERVAL":
			if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > 0 {
				spec.interval = n
			}
		case "COUNT":
			if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > 0 {
				spec.count = n
			}
		case "UNTIL":
			if t, _, ok := parseICSTime(v, nil, time.Local); ok {
				spec.until = t
			}
		case "BYDAY":
			for _, d := range strings.Split(v, ",") {
				if wd, ok := parseICSWeekday(d); ok {
					spec.byDay = append(spec.byDay, wd)
				}
			}
		}
	}
	return spec
}

func parseICSWeekday(s string) (time.Weekday, bool) {
	s = strings.ToUpper(strings.TrimSpace(s))
	if len(s) > 2 {
		s = s[len(s)-2:]
	}
	switch s {
	case "SU":
		return time.Sunday, true
	case "MO":
		return time.Monday, true
	case "TU":
		return time.Tuesday, true
	case "WE":
		return time.Wednesday, true
	case "TH":
		return time.Thursday, true
	case "FR":
		return time.Friday, true
	case "SA":
		return time.Saturday, true
	default:
		return 0, false
	}
}
