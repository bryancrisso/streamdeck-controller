package streamdeck

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"sync"
	"testing"
	"time"

	"streamdeck/hidraw"
)

type fakeTransport struct {
	mu           sync.Mutex
	closed       bool
	writes       [][]byte
	sentFeatures [][]byte
	getFeatureFn func(reportID byte, buf []byte) (int, error)

	readCh   chan []byte
	deadline time.Time
	wakeCh   chan struct{}
}

func newFakeTransport() *fakeTransport {
	return &fakeTransport{
		readCh: make(chan []byte, 32),
		wakeCh: make(chan struct{}, 1),
	}
}

func (f *fakeTransport) Read(p []byte) (int, error) {
	for {
		f.mu.Lock()
		if f.closed {
			f.mu.Unlock()
			return 0, os.ErrClosed
		}
		dl := f.deadline
		wake := f.wakeCh
		f.mu.Unlock()

		var timer <-chan time.Time
		if !dl.IsZero() {
			rem := time.Until(dl)
			if rem <= 0 {
				return 0, os.ErrDeadlineExceeded
			}
			t := time.NewTimer(rem)
			defer t.Stop()
			timer = t.C
		}

		select {
		case data, ok := <-f.readCh:
			if !ok {
				return 0, os.ErrClosed
			}
			n := copy(p, data)
			return n, nil
		case <-timer:
			return 0, os.ErrDeadlineExceeded
		case <-wake:
		}
	}
}

func (f *fakeTransport) Write(p []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return 0, os.ErrClosed
	}
	cp := append([]byte(nil), p...)
	f.writes = append(f.writes, cp)
	return len(p), nil
}

func (f *fakeTransport) SetReadDeadline(t time.Time) error {
	f.mu.Lock()
	f.deadline = t
	select {
	case f.wakeCh <- struct{}{}:
	default:
	}
	f.mu.Unlock()
	return nil
}

func (f *fakeTransport) SendFeatureReport(data []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return os.ErrClosed
	}
	f.sentFeatures = append(f.sentFeatures, append([]byte(nil), data...))
	return nil
}

func (f *fakeTransport) GetFeatureReport(data []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return 0, os.ErrClosed
	}
	if f.getFeatureFn != nil {
		return f.getFeatureFn(data[0], data)
	}
	return len(data), nil
}

func (f *fakeTransport) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.closed {
		f.closed = true
		close(f.readCh)
	}
	return nil
}

func (f *fakeTransport) pushInput(report []byte) {
	f.readCh <- report
}

func testDeck(ft *fakeTransport) *Deck {
	return NewDeck(ft, DeviceInfo{
		DeviceInfo: hidraw.DeviceInfo{
			Path:      "/dev/hidraw7",
			VendorID:  VendorElgato,
			ProductID: ProductMK2,
			Name:      "Elgato Stream Deck MK.2",
			Serial:    "A00SA4122J75WL",
		},
		Model: ModelMK2,
	})
}

func TestDeckControlAndInfo(t *testing.T) {
	ft := newFakeTransport()
	ft.getFeatureFn = func(id byte, buf []byte) (int, error) {
		switch id {
		case 0x05:
			buf[1] = 0x0C
			copy(buf[6:], "1.03.005\x00")
		case 0x06:
			buf[1] = 14
			copy(buf[2:], "A00SA4122J75WL")
		}
		return len(buf), nil
	}

	d := testDeck(ft)
	defer d.Close()

	if err := d.Reset(); err != nil {
		t.Fatalf("Reset: %v", err)
	}
	if err := d.SetBrightness(75); err != nil {
		t.Fatalf("SetBrightness: %v", err)
	}
	if err := d.SetSleepTimeout(5 * time.Minute); err != nil {
		t.Fatalf("SetSleepTimeout: %v", err)
	}

	if len(ft.sentFeatures) != 3 {
		t.Fatalf("sentFeatures len = %d, want 3", len(ft.sentFeatures))
	}
	if ft.sentFeatures[0][1] != cmdReset {
		t.Errorf("feature[0] cmd = 0x%02x, want 0x%02x", ft.sentFeatures[0][1], cmdReset)
	}
	if ft.sentFeatures[1][1] != cmdBrightness || ft.sentFeatures[1][2] != 75 {
		t.Errorf("feature[1] = %x, want brightness 75", ft.sentFeatures[1][:4])
	}
	if got := binary.LittleEndian.Uint32(ft.sentFeatures[2][2:6]); got != 300 {
		t.Errorf("sleep timeout secs = %d, want 300", got)
	}

	fw, err := d.FirmwareVersion()
	if err != nil || fw != "1.03.005" {
		t.Errorf("FirmwareVersion = %q, %v; want 1.03.005", fw, err)
	}
	sn, err := d.SerialNumber()
	if err != nil || sn != "A00SA4122J75WL" {
		t.Errorf("SerialNumber = %q, %v; want A00SA4122J75WL", sn, err)
	}
}

func TestDeckSetKeyImageRotationAndJPEG(t *testing.T) {
	ft := newFakeTransport()
	d := testDeck(ft)
	defer d.Close()

	// Create a 72x72 image with a bright red top-left quadrant and dark blue elsewhere.
	src := SolidColorImage(72, 72, color.RGBA{R: 0, G: 0, B: 200, A: 255})
	for y := 0; y < 20; y++ {
		for x := 0; x < 20; x++ {
			src.Set(x, y, color.RGBA{R: 255, G: 0, B: 0, A: 255})
		}
	}

	if err := d.SetKeyImage(4, src); err != nil {
		t.Fatalf("SetKeyImage: %v", err)
	}
	if len(ft.writes) == 0 {
		t.Fatal("no HID writes recorded")
	}

	var jpegBytes []byte
	for idx, pkt := range ft.writes {
		if pkt[0] != 0x02 || pkt[1] != 0x07 || pkt[2] != 4 {
			t.Fatalf("unexpected write header at %d: %x", idx, pkt[:8])
		}
		size := binary.LittleEndian.Uint16(pkt[4:6])
		jpegBytes = append(jpegBytes, pkt[8:8+size]...)
	}

	if len(jpegBytes) < 2 || jpegBytes[0] != 0xFF || jpegBytes[1] != 0xD8 {
		t.Fatalf("reassembled payload does not start with JPEG SOI: %x", jpegBytes[:4])
	}

	decoded, err := jpeg.Decode(bytes.NewReader(jpegBytes))
	if err != nil {
		t.Fatalf("jpeg.Decode failed: %v", err)
	}
	if decoded.Bounds().Dx() != 72 || decoded.Bounds().Dy() != 72 {
		t.Fatalf("decoded bounds = %v, want 72x72", decoded.Bounds())
	}

	// Because MK.2 rotates 180°, the red block originally at (5,5) must land near (66,66).
	rTL, _, bTL, _ := decoded.At(5, 5).RGBA()
	rBR, _, bBR, _ := decoded.At(66, 66).RGBA()
	if rBR <= bBR {
		t.Errorf("bottom-right expected red after 180 rotation, got R=%d B=%d", rBR>>8, bBR>>8)
	}
	if bTL <= rTL {
		t.Errorf("top-left expected blue after 180 rotation, got R=%d B=%d", rTL>>8, bTL>>8)
	}
}

func TestDeckConcurrentWritesDoNotInterleave(t *testing.T) {
	ft := newFakeTransport()
	d := testDeck(ft)
	defer d.Close()

	// Large multi-chunk payload (~2500 bytes -> 3 packets per SetKeyJPEG call).
	payloadA := bytes.Repeat([]byte{0xAA}, 2500)
	payloadB := bytes.Repeat([]byte{0xBB}, 2500)

	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			if err := d.SetKeyJPEG(1, payloadA); err != nil {
				t.Errorf("SetKeyJPEG(1): %v", err)
			}
		}()
		go func() {
			defer wg.Done()
			if err := d.SetKeyJPEG(2, payloadB); err != nil {
				t.Errorf("SetKeyJPEG(2): %v", err)
			}
		}()
	}
	wg.Wait()

	// Verify packets for a multi-chunk key transfer always appear contiguously.
	for i := 0; i < len(ft.writes); {
		key := ft.writes[i][2]
		for chunk := 0; chunk < 3; chunk++ {
			pkt := ft.writes[i+chunk]
			if pkt[2] != key {
				t.Fatalf("interleaved packet at %d: got key %d inside transfer for key %d", i+chunk, pkt[2], key)
			}
			if gotIdx := binary.LittleEndian.Uint16(pkt[6:8]); gotIdx != uint16(chunk) {
				t.Fatalf("out-of-order chunk at %d: got %d, want %d", i+chunk, gotIdx, chunk)
			}
		}
		i += 3
	}
}

func TestDeckClearAndClosed(t *testing.T) {
	ft := newFakeTransport()
	d := testDeck(ft)

	if err := d.ClearKey(0); err != nil {
		t.Fatalf("ClearKey: %v", err)
	}
	if err := d.ClearAll(); err != nil {
		t.Fatalf("ClearAll: %v", err)
	}
	if err := d.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := d.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if err := d.SetBrightness(50); !errors.Is(err, ErrClosed) {
		t.Errorf("SetBrightness after Close = %v, want ErrClosed", err)
	}
	if err := d.SetKeyImage(0, image.NewRGBA(image.Rect(0, 0, 10, 10))); !errors.Is(err, ErrClosed) {
		t.Errorf("SetKeyImage after Close = %v, want ErrClosed", err)
	}
}

func TestDeckEventsDiffAndCancel(t *testing.T) {
	ft := newFakeTransport()
	d := testDeck(ft)
	defer d.Close()

	ctx, cancel := context.WithCancel(context.Background())
	events, errs := d.Events(ctx)

	mkReport := func(pressed ...int) []byte {
		r := make([]byte, ModelMK2.InputReportLen)
		r[0] = 0x01
		r[1] = 0x00
		for _, k := range pressed {
			r[ModelMK2.KeyStateOffset+k] = 1
		}
		return r
	}

	// Press key 3.
	ft.pushInput(mkReport(3))
	// Duplicate report with key 3 still pressed (must be suppressed).
	ft.pushInput(mkReport(3))
	// Release key 3 and press key 10.
	ft.pushInput(mkReport(10))

	var got []KeyEvent
	for i := 0; i < 3; i++ {
		select {
		case ev := <-events:
			got = append(got, ev)
		case <-time.After(time.Second):
			t.Fatalf("timed out waiting for event %d", i)
		}
	}

	if got[0].Key != 3 || !got[0].Pressed {
		t.Errorf("event 0 = %+v, want key 3 pressed", got[0])
	}
	if got[1].Key != 3 || got[1].Pressed {
		t.Errorf("event 1 = %+v, want key 3 released", got[1])
	}
	if got[2].Key != 10 || !got[2].Pressed {
		t.Errorf("event 2 = %+v, want key 10 pressed", got[2])
	}

	cancel()

	select {
	case _, ok := <-events:
		if ok {
			t.Fatal("events channel still open after cancel")
		}
	case <-time.After(time.Second):
		t.Fatal("events channel did not close after cancel")
	}

	select {
	case err, ok := <-errs:
		if ok && err != nil {
			t.Fatalf("unexpected event error: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("errs channel did not close after cancel")
	}
}
