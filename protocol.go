package streamdeck

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
)

const (
	reportIDInput   byte = 0x01
	reportIDOutput  byte = 0x02
	reportIDFeature byte = 0x03

	reportIDFirmware byte = 0x05
	reportIDSerial   byte = 0x06

	cmdReset        byte = 0x02
	cmdSetImage     byte = 0x07
	cmdBrightness   byte = 0x08
	cmdSleepTimeout byte = 0x0D
)

func buildResetReport(m Model) []byte {
	buf := make([]byte, m.FeatureReportLen)
	buf[0] = reportIDFeature
	buf[1] = cmdReset
	return buf
}

func buildBrightnessReport(m Model, percent uint8) []byte {
	if percent > 100 {
		percent = 100
	}
	buf := make([]byte, m.FeatureReportLen)
	buf[0] = reportIDFeature
	buf[1] = cmdBrightness
	buf[2] = percent
	return buf
}

func buildSleepTimeoutReport(m Model, seconds uint32) []byte {
	buf := make([]byte, m.FeatureReportLen)
	buf[0] = reportIDFeature
	buf[1] = cmdSleepTimeout
	binary.LittleEndian.PutUint32(buf[2:6], seconds)
	return buf
}

func parseFirmwareReport(buf []byte) (string, error) {
	if len(buf) < 7 || buf[0] != reportIDFirmware {
		return "", fmt.Errorf("invalid firmware feature report (len=%d)", len(buf))
	}
	return trimASCIIField(buf[6:]), nil
}

func parseSerialReport(buf []byte) (string, error) {
	if len(buf) < 3 || buf[0] != reportIDSerial {
		return "", fmt.Errorf("invalid serial feature report (len=%d)", len(buf))
	}
	payload := buf[2:]
	if n := int(buf[1]); n > 0 && 2+n <= len(buf) {
		payload = buf[2 : 2+n]
	}
	return trimASCIIField(payload), nil
}

func trimASCIIField(b []byte) string {
	if idx := bytes.IndexByte(b, 0x00); idx >= 0 {
		b = b[:idx]
	}
	return strings.TrimSpace(string(b))
}

func parseKeyStates(m Model, buf []byte) ([]bool, bool) {
	if len(buf) < m.KeyStateOffset+m.Keys {
		return nil, false
	}
	if buf[0] != reportIDInput || buf[1] != 0x00 {
		return nil, false
	}
	states := make([]bool, m.Keys)
	for i := 0; i < m.Keys; i++ {
		states[i] = buf[m.KeyStateOffset+i] != 0
	}
	return states, true
}

func buildImageReports(m Model, key int, jpegData []byte) ([][]byte, error) {
	if key < 0 || key >= m.Keys {
		return nil, fmt.Errorf("%w: %d (valid 0..%d)", ErrInvalidKey, key, m.Keys-1)
	}
	if len(jpegData) == 0 {
		return nil, errors.New("streamdeck: empty key image data")
	}

	maxPayload := m.OutputReportLen - m.ImageHeaderLen
	if maxPayload <= 0 {
		return nil, fmt.Errorf("streamdeck: invalid report geometry (output=%d, header=%d)", m.OutputReportLen, m.ImageHeaderLen)
	}

	numChunks := (len(jpegData) + maxPayload - 1) / maxPayload
	reports := make([][]byte, 0, numChunks)

	for chunkIdx := 0; chunkIdx < numChunks; chunkIdx++ {
		start := chunkIdx * maxPayload
		end := start + maxPayload
		if end > len(jpegData) {
			end = len(jpegData)
		}
		chunk := jpegData[start:end]

		pkt := make([]byte, m.OutputReportLen)
		pkt[0] = reportIDOutput
		pkt[1] = cmdSetImage
		pkt[2] = byte(key)
		if chunkIdx == numChunks-1 {
			pkt[3] = 0x01
		}
		binary.LittleEndian.PutUint16(pkt[4:6], uint16(len(chunk)))
		binary.LittleEndian.PutUint16(pkt[6:8], uint16(chunkIdx))
		copy(pkt[m.ImageHeaderLen:], chunk)

		reports = append(reports, pkt)
	}
	return reports, nil
}
