# streamdeck-controller

A self-contained Go stack for turning an **Elgato Stream Deck MK.2** (`0fd9:0080`) into a headless Linux / Raspberry Pi / Libre Computer Solitude bedside alarm clock and dashboard — with **zero CGo**, **zero external native libraries** (`libhidapi`/`libusb` not required), and an embedded Web Config UI.

## Architecture

| Layer | Packages | What It Provides |
| :--- | :--- | :--- |
| **Layer 1 — Raw Driver** | `streamdeck`, `hidraw` | Direct Linux `/dev/hidraw` I/O, sysfs discovery, feature reports (brightness, reset, sleep, firmware, serial), 180° rotated baseline JPEG chunking, and optional per-key software debouncing (`leading` / `settle`). |
| **Layer 2 — UI Toolkit** | `ui`, `sysstats` | FNV-1a dirty-key diffing renderer, `5×3` multi-key grid & page stack, dual fonts (built-in pixel & 7-segment + `golang.org/x/image` Go vector/TTF fonts), tap/long-press/repeat gestures, display power/night-sleep controller with wake-on-tap, live Linux CPU/temp/RAM stats, and 11 widgets. |
| **Layer 3 — Daemon & Web UI** | `cmd/pideck`, `config`, `alarm`, `audio`, `statusapi`, `feeds`, `web` | Headless daemon with USB hotplug/reconnect, JSON config + hot-reload, multi-alarm scheduler with sunrise ramp & synthesized WAV chime, Google Calendar (`.ics`) & Open-Meteo weather sync, Push-Status HTTP API, and an embedded Web Config UI on port `80`. |

---

## Layer 3 Daemon (`cmd/pideck`)

### Embedded Web Config UI (`http://<host>`)
Served directly by the single `pideck` binary (port `80` via `CAP_NET_BIND_SERVICE` when installed with `systemd`, plus a **Cockpit ↗** header link to `:9090`):
- **Layout (`5×3`):** Drag-and-drop widget palette, drag to move or swap same-size tiles, add/rename/reorder (`←`/`→`)/delete pages, pick custom icons & hex colors, and view a **Live Stream Deck Preview** where clicking any key simulates a tap.
- **Alarms:** Multiple recurring weekday alarms, snooze duration, sunrise backlight ramp, and **Test / Snooze / Stop** controls.
- **Calendar & Weather:**
  - **Google Calendar:** Subscribe to one or more `.ics` feeds with per-feed colors (in Google Calendar → *Settings and sharing* → *Integrate calendar* → **Secret address in iCal format** for private calendars; supports all-day events, timezones, `EXDATE`, and `RRULE` recurrences).
  - **Open-Meteo Weather:** Free, zero-API-key forecasts with built-in city geocoding lookup (`°C` or `°F`).
- **Push Statuses & Rules:** Live table of pushed external statuses, **Test Push** form, and per-ID routing rules.
- **Night & Power:** Automatic day/night brightness & auto-sleep schedule, debounce tuning, and manual Wake/Dim/Sleep buttons.
- **Raw JSON:** Direct `~/.config/pideck/config.json` editor with validation and instant hot-reload (`SIGHUP` also reloads from disk).

### Available Layout Widgets
`clock`, `weather` (`1×1`/`2×1`), `calendar` (`5×2`), `cal_prev`, `cal_today`, `cal_next`, `cpu` (sparkline; tap toggles `%` ↔ `°C`), `mem` (ring), `timer`, `alarm_toggle`, `alarm_stepper` (24h `HH:MM`), `brightness` (`2×1` `-`/`+` bar), `sleep`, `dim`, `media` (`playerctl` + `wpctl`/`amixer`), `nav` (`next`/`prev`/`home`/`back`/`switch`), `status` (pinned ID), `status_list` (auto-filling strip), and `command` (runs a shell command on tap).

---

## Pushing Custom Statuses from External Scripts

Any cron job, `systemd` timer, backup script, or remote host over Tailscale can push live status updates or alerts to `pideck` over HTTP JSON.

### 1. Push or Update a Status (`POST /api/status`)

```bash
curl -X POST http://solitude/api/status \
  -H 'Content-Type: application/json' \
  -d '{
    "id": "backup",
    "label": "BACKUP",
    "value": "OK",
    "level": "ok",
    "ttl": "24h"
  }'
```

| Field | Required | Description |
| :--- | :---: | :--- |
| `id` | Yes | Unique key for this status (re-pushing the same `id` updates it in place). |
| `label` | No | Top caption on the tile (defaults to uppercased `id`). |
| `value` | Yes | Short value shown in the center (e.g. `"OK"`, `"FAIL"`, `"92%"`). |
| `level` | No | `"ok"` (green), `"info"` (cyan, default), `"warn"` (amber), or `"error"` (red). |
| `ttl` | No | Go duration string (e.g. `"30m"`, `"24h"`). Omit or `"0"` for no expiry. |

Example wrapper at the end of a backup script:
```bash
if restic backup /data; then
  curl -sf -X POST http://solitude/api/status -H 'Content-Type: application/json' \
    -d '{"id":"backup","label":"BACKUP","value":"OK","level":"ok","ttl":"26h"}'
else
  curl -sf -X POST http://solitude/api/status -H 'Content-Type: application/json' \
    -d '{"id":"backup","label":"BACKUP","value":"FAIL","level":"error","ttl":"26h"}'
fi
```

### 2. List or Clear Statuses
```bash
# List active statuses and rules
curl http://solitude/api/status

# Clear a specific status by ID
curl -X DELETE http://solitude/api/status/backup
```

### 3. Trigger a One-Shot Full-Deck Alert (`POST /api/alert`)
Wakes the display and shows the pulsing **SNOOZE / STOP** overlay (with optional alarm chime):
```bash
curl -X POST http://solitude/api/alert \
  -H 'Content-Type: application/json' \
  -d '{"title":"BUILD","subtitle":"FAILED","chime":true}'
```

### 4. Displaying & Customizing Handling Rules
- **On the Stream Deck:**
  - Place a **`status_list`** widget (`1×1`–`5×1`) to automatically display active pushed statuses in order.
  - Place a **`status`** widget (`1×1`) with `status_id` set (e.g. `"backup"`) to pin that specific status to a fixed tile.
- **Per-ID Routing Rules** (configured in the Web UI under **Push Statuses & Rules** or in `config.json` under `status_rules`, matching exact `id` first and falling back to `"*"`):
  - `wake_on_levels`: levels that wake a sleeping screen (default `["warn", "error"]`).
  - `alert_on_levels`: levels that trigger the full-deck pulsing alert overlay (default `["error"]`).
  - `chime_on_alert`: play the alarm chime when an alert triggers.
  - `on_expire`: behavior after `ttl` elapses — `"stale"` (muted gray), `"hide"` (remove), or `"warn"` (escalate to amber).
  - `tap_dismiss` / `tap_command`: dismiss the status and/or run a shell command when the tile is tapped on the Stream Deck.

---

## Deploying to an ARM64 SBC (Libre Computer Solitude / Raspberry Pi)

Cross-compile locally on your workstation (no Go toolchain needed on the board) and deploy over SSH / Tailscale using the included [Makefile](Makefile) and [deploy/pideck.service](deploy/pideck.service):

```bash
# 1. One-time setup: udev permissions + systemd unit (visible in Cockpit → Services)
make install-udev HOST=admin@solitude
make install-service HOST=admin@solitude

# 2. Build static linux/arm64 binary and deploy/restart
make deploy HOST=admin@solitude
```

*(Unplug/replug the Stream Deck once or reboot after `install-udev` so `plugdev` group membership takes effect. Config persists at `~/.config/pideck/config.json` across deploys.)*

For 32-bit Raspberry Pi OS, run `make build-armv7`.

---

## Local Development & Library Usage

Run all tests (with race detector) and `go vet`:
```bash
make test
```

Run the standalone demos directly on a Linux workstation with a Stream Deck MK.2 connected:
```bash
go run ./cmd/demo -probe        # Layer 1 raw hardware smoke test
go run ./cmd/demo -debounce 30ms # Layer 1 interactive key/color demo
go run ./cmd/uidemo             # Layer 2 widget toolkit demo
go run ./cmd/pideck -listen :8787 # Layer 3 daemon locally on non-privileged port
```

### Layer 1 Go Library Quick Start
```go
deck, err := streamdeck.OpenFirst()
if err != nil {
	log.Fatal(err)
}
defer deck.Close()

_ = deck.SetBrightness(60)
_ = deck.SetKeyColor(0, color.RGBA{R: 0, G: 180, B: 255, A: 255})

ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
defer cancel()

events, errs := deck.EventsWithOptions(ctx, streamdeck.EventOptions{
	Debounce: streamdeck.DebounceConfig{
		Delay: 25 * time.Millisecond,
		Mode:  streamdeck.DebounceLeading, // or streamdeck.DebounceSettle
	},
})
for {
	select {
	case ev, ok := <-events:
		if !ok {
			return
		}
		fmt.Printf("key=%d pressed=%v\n", ev.Key, ev.Pressed)
	case err := <-errs:
		if err != nil {
			log.Fatal(err)
		}
	}
}
```
