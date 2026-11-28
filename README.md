# streamdeck-controller

Zero-dependency Go library for talking directly to an **Elgato Stream Deck MK.2** (`0fd9:0080`) over Linux `/dev/hidraw`.

Built with the Go standard library only (no CGo, no `libhidapi`, no `libusb`), making it trivial to cross-compile to a headless Raspberry Pi.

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
