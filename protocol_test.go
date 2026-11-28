package streamdeck

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"
)

func TestFeatureReportBuilders(t *testing.T) {
	m := ModelMK2

	reset := buildResetReport(m)
	if len(reset) != 32 || reset[0] != 0x03 || reset[1] != 0x02 {
		t.Fatalf("unexpected reset report: %x", reset[:4])
	}

	bright := buildBrightnessReport(m, 65)
	if len(bright) != 32 || bright[0] != 0x03 || bright[1] != 0x08 || bright[2] != 65 {
		t.Fatalf("unexpected brightness report: %x", bright[:4])
	}

	clamped := buildBrightnessReport(m, 250)
	if clamped[2] != 100 {
		t.Fatalf("brightness not clamped: got %d, want 100", clamped[2])
	}

	sleep := buildSleepTimeoutReport(m, 300)
	if len(sleep) != 32 || sleep[0] != 0x03 || sleep[1] != 0x0D {
		t.Fatalf("unexpected sleep header: %x", sleep[:4])
	}
	if got := binary.LittleEndian.Uint32(sleep[2:6]); got != 300 {
		t.Fatalf("sleep seconds = %d, want 300", got)
	}
}

func TestParseFirmwareAndSerialReports(t *testing.T) {
	fw := make([]byte, 32)
	fw[0] = 0x05
	fw[1] = 0x0C
	copy(fw[6:], "1.03.004\x00\x00")
	gotFW, err := parseFirmwareReport(fw)
	if err != nil {
		t.Fatalf("parseFirmwareReport failed: %v", err)
	}
	if gotFW != "1.03.004" {
		t.Errorf("firmware = %q, want %q", gotFW, "1.03.004")
	}

	if _, err := parseFirmwareReport([]byte{0x04, 0, 0, 0, 0, 0, '1'}); err == nil {
		t.Error("expected error for wrong firmware report ID")
	}

	sn := make([]byte, 32)
	sn[0] = 0x06
	sn[1] = 14
	copy(sn[2:], "A00SA4122J75WL")
	sn[16] = 'X' // past declared length; must be ignored
	gotSN, err := parseSerialReport(sn)
	if err != nil {
		t.Fatalf("parseSerialReport failed: %v", err)
	}
	if gotSN != "A00SA4122J75WL" {
		t.Errorf("serial = %q, want %q", gotSN, "A00SA4122J75WL")
	}
}

func TestParseKeyStates(t *testing.T) {
	m := ModelMK2
	buf := make([]byte, m.InputReportLen)
	buf[0] = 0x01
	buf[1] = 0x00
	binary.LittleEndian.PutUint16(buf[2:4], uint16(m.Keys))
	buf[4] = 1
	buf[11] = 1
	buf[18] = 1

	states, ok := parseKeyStates(m, buf)
	if !ok {
		t.Fatal("parseKeyStates returned ok=false")
	}
	if len(states) != 15 {
		t.Fatalf("len(states) = %d, want 15", len(states))
	}
	for i, pressed := range states {
		want := i == 0 || i == 7 || i == 14
		if pressed != want {
			t.Errorf("state[%d] = %v, want %v", i, pressed, want)
		}
	}

	if _, ok := parseKeyStates(m, buf[:10]); ok {
		t.Error("expected ok=false for short report")
	}
	bad := append([]byte(nil), buf...)
	bad[0] = 0x09
	if _, ok := parseKeyStates(m, bad); ok {
		t.Error("expected ok=false for wrong report ID")
	}
}

func TestBuildImageReports(t *testing.T) {
	m := ModelMK2

	if _, err := buildImageReports(m, -1, []byte{1, 2}); !errors.Is(err, ErrInvalidKey) {
		t.Errorf("expected ErrInvalidKey for key -1, got %v", err)
	}
	if _, err := buildImageReports(m, 15, []byte{1, 2}); !errors.Is(err, ErrInvalidKey) {
		t.Errorf("expected ErrInvalidKey for key 15, got %v", err)
	}
	if _, err := buildImageReports(m, 0, nil); err == nil {
		t.Error("expected error for empty data")
	}

	// Exact single-chunk boundary (1016 bytes).
	exact := bytes.Repeat([]byte{0xAB}, 1016)
	pkts, err := buildImageReports(m, 3, exact)
	if err != nil {
		t.Fatalf("buildImageReports(1016) failed: %v", err)
	}
	if len(pkts) != 1 {
		t.Fatalf("got %d chunks, want 1", len(pkts))
	}
	if len(pkts[0]) != 1024 || pkts[0][0] != 0x02 || pkts[0][1] != 0x07 || pkts[0][2] != 3 || pkts[0][3] != 1 {
		t.Fatalf("unexpected header: %x", pkts[0][:8])
	}
	if got := binary.LittleEndian.Uint16(pkts[0][4:6]); got != 1016 {
		t.Errorf("chunk len = %d, want 1016", got)
	}
	if got := binary.LittleEndian.Uint16(pkts[0][6:8]); got != 0 {
		t.Errorf("chunk idx = %d, want 0", got)
	}

	// Multi-chunk (2500 bytes -> 1016 + 1016 + 468).
	payload := make([]byte, 2500)
	for i := range payload {
		payload[i] = byte(i % 251)
	}
	pkts, err = buildImageReports(m, 14, payload)
	if err != nil {
		t.Fatalf("buildImageReports(2500) failed: %v", err)
	}
	if len(pkts) != 3 {
		t.Fatalf("got %d chunks, want 3", len(pkts))
	}

	var reassembled []byte
	wantLens := []uint16{1016, 1016, 468}
	for idx, pkt := range pkts {
		if len(pkt) != 1024 {
			t.Fatalf("chunk %d len = %d, want 1024", idx, len(pkt))
		}
		wantDone := byte(0)
		if idx == 2 {
			wantDone = 1
		}
		if pkt[3] != wantDone {
			t.Errorf("chunk %d done = %d, want %d", idx, pkt[3], wantDone)
		}
		gotLen := binary.LittleEndian.Uint16(pkt[4:6])
		if gotLen != wantLens[idx] {
			t.Errorf("chunk %d size = %d, want %d", idx, gotLen, wantLens[idx])
		}
		if gotIdx := binary.LittleEndian.Uint16(pkt[6:8]); gotIdx != uint16(idx) {
			t.Errorf("chunk %d index = %d, want %d", idx, gotIdx, idx)
		}
		reassembled = append(reassembled, pkt[8:8+gotLen]...)
		for _, pad := range pkt[8+gotLen:] {
			if pad != 0 {
				t.Fatalf("chunk %d has non-zero padding", idx)
			}
		}
	}
	if !bytes.Equal(reassembled, payload) {
		t.Fatal("reassembled payload does not match original")
	}
}
