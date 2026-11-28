package streamdeck

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"io"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"streamdeck/hidraw"
)

var (
	// ErrNoDevice is returned when no matching Stream Deck device is found.
	ErrNoDevice = errors.New("streamdeck: no supported Stream Deck device found")
	// ErrUnsupportedDevice is returned when a hidraw device is not a supported Stream Deck model.
	ErrUnsupportedDevice = errors.New("streamdeck: unsupported hidraw device")
	// ErrInvalidKey is returned when a key index is outside the model's valid range.
	ErrInvalidKey = errors.New("streamdeck: invalid key index")
	// ErrClosed is returned when an operation is attempted on a closed Deck.
	ErrClosed = errors.New("streamdeck: device closed")
)

// DeviceInfo describes a discovered Stream Deck device and its hardware model.
type DeviceInfo struct {
	hidraw.DeviceInfo
	Model Model
}

// KeyEvent represents a physical key state transition on the Stream Deck.
type KeyEvent struct {
	Key     int
	Pressed bool
	Time    time.Time
}

// EventOptions configures optional event-stream processing such as software debouncing.
type EventOptions struct {
	Debounce DebounceConfig
}

// Deck represents an open Stream Deck device.
type Deck struct {
	transport hidraw.Transport
	info      DeviceInfo
	blackJPEG []byte

	writeMu   sync.Mutex
	closed    atomic.Bool
	closeOnce sync.Once
	closeErr  error
}

// Discover enumerates all connected, supported Stream Deck devices.
func Discover() ([]DeviceInfo, error) {
	raws, err := hidraw.Discover()
	if err != nil {
		return nil, err
	}
	var devs []DeviceInfo
	for _, raw := range raws {
		model, ok := LookupModel(raw.VendorID, raw.ProductID)
		if !ok {
			continue
		}
		devs = append(devs, DeviceInfo{
			DeviceInfo: raw,
			Model:      model,
		})
	}
	return devs, nil
}

// Open opens the Stream Deck at the given /dev/hidraw* path.
func Open(path string) (*Deck, error) {
	raws, err := hidraw.Discover()
	if err != nil {
		return nil, err
	}
	for _, raw := range raws {
		if raw.Path != path {
			continue
		}
		model, ok := LookupModel(raw.VendorID, raw.ProductID)
		if !ok {
			return nil, fmt.Errorf("%w: %04x:%04x at %s", ErrUnsupportedDevice, raw.VendorID, raw.ProductID, path)
		}
		dev, err := hidraw.Open(path)
		if err != nil {
			return nil, err
		}
		return NewDeck(dev, DeviceInfo{DeviceInfo: raw, Model: model}), nil
	}
	return nil, fmt.Errorf("%w: %s", ErrNoDevice, path)
}

// OpenFirst opens the first discovered Stream Deck device.
func OpenFirst() (*Deck, error) {
	devs, err := Discover()
	if err != nil {
		return nil, err
	}
	if len(devs) == 0 {
		return nil, ErrNoDevice
	}
	dev, err := hidraw.Open(devs[0].Path)
	if err != nil {
		return nil, err
	}
	return NewDeck(dev, devs[0]), nil
}

// NewDeck wraps an existing hidraw.Transport with high-level Stream Deck controls.
func NewDeck(transport hidraw.Transport, info DeviceInfo) *Deck {
	black, _ := EncodeKeyImage(
		info.Model,
		SolidColorImage(info.Model.KeyWidth, info.Model.KeyHeight, color.Black),
		defaultJPEGQuality,
	)
	return &Deck{
		transport: transport,
		info:      info,
		blackJPEG: black,
	}
}

// Info returns discovery metadata and model details for the device.
func (d *Deck) Info() DeviceInfo {
	return d.info
}

// Model returns the hardware Model definition for the device.
func (d *Deck) Model() Model {
	return d.info.Model
}

// Close closes the underlying transport. Calling Close multiple times is safe.
func (d *Deck) Close() error {
	d.closeOnce.Do(func() {
		d.closed.Store(true)
		d.closeErr = d.transport.Close()
	})
	return d.closeErr
}

// Reset resets the Stream Deck display to the built-in boot logo.
func (d *Deck) Reset() error {
	return d.sendFeature(buildResetReport(d.info.Model))
}

// SetBrightness sets the key LCD backlight brightness (0..100).
func (d *Deck) SetBrightness(percent uint8) error {
	return d.sendFeature(buildBrightnessReport(d.info.Model, percent))
}

// SetSleepTimeout configures the hardware idle sleep timeout. A duration <= 0
// disables automatic hardware sleep.
func (d *Deck) SetSleepTimeout(timeout time.Duration) error {
	var secs uint32
	if timeout > 0 {
		secs = uint32(timeout / time.Second)
	}
	return d.sendFeature(buildSleepTimeoutReport(d.info.Model, secs))
}

// FirmwareVersion queries the application processor firmware version string.
func (d *Deck) FirmwareVersion() (string, error) {
	buf, err := d.getFeature(reportIDFirmware)
	if err != nil {
		return "", err
	}
	return parseFirmwareReport(buf)
}

// SerialNumber queries the hardware serial number string.
func (d *Deck) SerialNumber() (string, error) {
	buf, err := d.getFeature(reportIDSerial)
	if err != nil {
		return "", err
	}
	return parseSerialReport(buf)
}

// SetKeyJPEG uploads a pre-encoded, hardware-oriented baseline JPEG to key.
func (d *Deck) SetKeyJPEG(key int, rotatedJPEG []byte) error {
	reports, err := buildImageReports(d.info.Model, key, rotatedJPEG)
	if err != nil {
		return err
	}

	d.writeMu.Lock()
	defer d.writeMu.Unlock()

	if d.closed.Load() {
		return ErrClosed
	}
	for _, pkt := range reports {
		n, err := d.transport.Write(pkt)
		if err != nil {
			return err
		}
		if n != len(pkt) {
			return fmt.Errorf("%w: wrote %d of %d bytes", io.ErrShortWrite, n, len(pkt))
		}
	}
	return nil
}

// SetKeyImage scales img to the key's dimensions, rotates it if required by the
// hardware, encodes it as a baseline JPEG, and uploads it to key.
func (d *Deck) SetKeyImage(key int, img image.Image) error {
	data, err := EncodeKeyImage(d.info.Model, img, defaultJPEGQuality)
	if err != nil {
		return err
	}
	return d.SetKeyJPEG(key, data)
}

// SetKeyColor fills key with a solid color.
func (d *Deck) SetKeyColor(key int, c color.Color) error {
	img := SolidColorImage(d.info.Model.KeyWidth, d.info.Model.KeyHeight, c)
	return d.SetKeyImage(key, img)
}

// ClearKey blanks a single key to black.
func (d *Deck) ClearKey(key int) error {
	if len(d.blackJPEG) > 0 {
		return d.SetKeyJPEG(key, d.blackJPEG)
	}
	return d.SetKeyColor(key, color.Black)
}

// ClearAll blanks all keys on the device to black.
func (d *Deck) ClearAll() error {
	for k := 0; k < d.info.Model.Keys; k++ {
		if err := d.ClearKey(k); err != nil {
			return err
		}
	}
	return nil
}

// Events starts reading HID input reports and emits KeyEvent values whenever
// any key transitions between pressed and released. Canceling ctx or closing
// the Deck terminates the reader and closes both returned channels.
func (d *Deck) Events(ctx context.Context) (<-chan KeyEvent, <-chan error) {
	return d.EventsWithOptions(ctx, EventOptions{})
}

// EventsWithOptions behaves like Events while applying optional event-stream
// processing such as per-key software debouncing.
func (d *Deck) EventsWithOptions(ctx context.Context, opts EventOptions) (<-chan KeyEvent, <-chan error) {
	rawEvents := make(chan KeyEvent, d.info.Model.Keys*2)
	errs := make(chan error, 1)
	done := make(chan struct{})

	// Clear any prior deadline before starting the read loop.
	_ = d.transport.SetReadDeadline(time.Time{})

	go func() {
		select {
		case <-ctx.Done():
			_ = d.transport.SetReadDeadline(time.Now())
		case <-done:
		}
	}()

	go func() {
		defer close(done)
		defer close(rawEvents)
		defer close(errs)

		buf := make([]byte, d.info.Model.InputReportLen)
		prev := make([]bool, d.info.Model.Keys)

		for {
			if ctx.Err() != nil || d.closed.Load() {
				return
			}

			n, err := d.transport.Read(buf)
			if err != nil {
				if ctx.Err() != nil || d.closed.Load() || errors.Is(err, os.ErrClosed) || errors.Is(err, io.EOF) {
					return
				}
				if errors.Is(err, os.ErrDeadlineExceeded) {
					continue
				}
				select {
				case errs <- err:
				default:
				}
				return
			}

			states, ok := parseKeyStates(d.info.Model, buf[:n])
			if !ok {
				continue
			}

			now := time.Now()
			for key, pressed := range states {
				if pressed == prev[key] {
					continue
				}
				prev[key] = pressed
				ev := KeyEvent{
					Key:     key,
					Pressed: pressed,
					Time:    now,
				}
				select {
				case rawEvents <- ev:
				case <-ctx.Done():
					return
				}
			}
		}
	}()

	if opts.Debounce.enabled() {
		return Debounce(ctx, rawEvents, opts.Debounce), errs
	}
	return rawEvents, errs
}

func (d *Deck) sendFeature(report []byte) error {
	d.writeMu.Lock()
	defer d.writeMu.Unlock()

	if d.closed.Load() {
		return ErrClosed
	}
	return d.transport.SendFeatureReport(report)
}

func (d *Deck) getFeature(reportID byte) ([]byte, error) {
	d.writeMu.Lock()
	defer d.writeMu.Unlock()

	if d.closed.Load() {
		return nil, ErrClosed
	}
	buf := make([]byte, d.info.Model.FeatureReportLen)
	buf[0] = reportID
	if _, err := d.transport.GetFeatureReport(buf); err != nil {
		return nil, err
	}
	return buf, nil
}
