# streamdeck-controller

Zero-dependency Layer 1 Go library for talking directly to an **Elgato Stream Deck MK.2** (`0fd9:0080`) over Linux `/dev/hidraw`, paired with a Layer 2 `ui` toolkit for dashboards and bedside alarm clocks.

Layer 1 uses the Go standard library only (no CGo, no `libhidapi`, no `libusb`), and Layer 2 adds `golang.org/x/image` embedded Go fonts alongside built-in pixel and 7-segment fonts — still compiling to a single static binary for Raspberry Pi.

## Features
- Sysfs `/sys/class/hidraw` device discovery (`Discover`, `Open`, `OpenFirst`)
- Control feature reports: `Reset`, `SetBrightness`, `SetSleepTimeout`, `FirmwareVersion`, `SerialNumber`
- Thread-safe key image uploads (`SetKeyImage`, `SetKeyJPEG`, `SetKeyColor`, `ClearKey`, `ClearAll`) with automatic resize, 180° hardware rotation, and baseline JPEG chunking
- Context-cancellable key press/release event stream (`Events`, plus `EventsWithOptions` with optional configurable software debouncing)

## Quick Start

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

events, errs := deck.Events(ctx)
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

## Demo CLI

Run a quick hardware probe (prints device info, draws 15 numbered tiles, waits 1s, resets):

```bash
go run ./cmd/demo -probe
```

Run the interactive demo (logs key presses and highlights keys while held, `Ctrl+C` to reset & exit):

```bash
go run ./cmd/demo
```

Optionally enable software button debouncing (`leading` or `settle` mode):

```bash
go run ./cmd/demo -debounce 30ms -debounce-mode leading
```

## Software Debouncing

`Events` performs zero buffering by default. To enable per-key debouncing, use `EventsWithOptions`:

```go
events, errs := deck.EventsWithOptions(ctx, streamdeck.EventOptions{
	Debounce: streamdeck.DebounceConfig{
		Delay: 30 * time.Millisecond,
		Mode:  streamdeck.DebounceLeading, // or streamdeck.DebounceSettle
	},
})
```

You can also configure `PressDelay` and `ReleaseDelay` independently.

## Layer 2 UI Toolkit (`ui`)

The `ui` package builds a dashboard/alarm-clock runtime on top of Layer 1:
- **Dirty-key diffing:** hashes each `72×72` RGBA tile and only uploads keys whose pixels changed.
- **Multi-key layout & page stack:** `Page`, `PageStack` (navigation history + modal overlays).
- **Dual font system:** built-in `PixelFont` + geometric `SevenSegFont`, plus `VectorFont` (`NewGoRegular`, `NewGoBold`, `NewGoMono`, `LoadOpenTypeFile`).
- **Gestures & display power:** `RecognizeGestures` (tap, long-press, hold-to-repeat) and `PowerController` (`Active` / `Dimmed` / `Asleep`, brightness fading, wake-on-tap).
- **Widgets:** `ActionButton`, `ToggleButton`, `NavButton`, `DigitalClock`, `TimerWidget`, `MetricGauge` (bar/ring/sparkline, plus optional 2×1 step buttons), `Stepper`, `AlertBanner`, `MediaStrip`, `StatusBanner` (segmented + scrolling marquee), `WeekCalendar` (`CalendarEvent`, Google Calendar–ready).

Run the Layer 2 interactive demo:

```bash
go run ./cmd/uidemo
# or non-interactive hardware probe:
go run ./cmd/uidemo -probe
```

## Layer 3 Daemon (`cmd/pideck`)

`pideck` is the headless Raspberry Pi / Libre Computer Solitude alarm clock & dashboard daemon:
- **JSON config + embedded Web UI (`:80`):** Edit the `5×3` page layout, alarms, night schedule, and status routing rules visually in your browser or directly in `~/.config/pideck/config.json` (hot-reloads immediately or on `SIGHUP`), with a direct header link to Cockpit (`:9090`).
- **Persistent Alarm Engine + Audio:** Multiple recurring alarms, snooze, sunrise brightness ramp, and looping alarm audio (`aplay`/`paplay`/`mpv` with built-in synthesized WAV chime).
- **USB Hotplug & Reconnect:** Automatically waits for or reconnects to the Stream Deck if unplugged/replugged.
- **Push-Status API for external scripts:**
  ```bash
  # Push a status with TTL expiry
  curl -X POST http://solitude/api/status \
    -H 'Content-Type: application/json' \
    -d '{"id":"backup","label":"BACKUP","value":"OK","level":"ok","ttl":"24h"}'

  # Trigger a one-shot full-deck alert
  curl -X POST http://solitude/api/alert \
    -H 'Content-Type: application/json' \
    -d '{"title":"BUILD","subtitle":"FAILED","chime":true}'
  ```

### Deploying to ARM64 SBC (e.g. Libre Computer Solitude over Tailscale)

```bash
# One-time setup (udev rules + systemd template unit visible in Cockpit)
make install-udev HOST=user@solitude
make install-service HOST=user@solitude

# Build linux/arm64 static binary & deploy
make deploy HOST=user@solitude
```

## Raspberry Pi Setup

Install the `udev` rule on your Pi so a non-root user can access `/dev/hidraw*`:

```bash
sudo cp udev/99-streamdeck.rules /etc/udev/rules.d/
sudo udevadm control --reload-rules
sudo udevadm trigger
```

Cross-compile from your workstation (zero CGo required):

```bash
# 64-bit Raspberry Pi OS (Pi 3/4/5/Zero 2 W)
GOOS=linux GOARCH=arm64 go build -o streamdeck-demo ./cmd/demo

# 32-bit Raspberry Pi OS
GOOS=linux GOARCH=arm GOARM=7 go build -o streamdeck-demo ./cmd/demo
```
