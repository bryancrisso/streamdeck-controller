package audio

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestGenerateChimeWAV(t *testing.T) {
	wav := GenerateChimeWAV()
	if len(wav) < 44 {
		t.Fatalf("WAV too short: %d bytes", len(wav))
	}
	if !bytes.Equal(wav[0:4], []byte("RIFF")) || !bytes.Equal(wav[8:12], []byte("WAVE")) {
		t.Fatalf("invalid WAV header: %q / %q", wav[0:4], wav[8:12])
	}
	dataSize := binary.LittleEndian.Uint32(wav[40:44])
	if int(dataSize)+44 != len(wav) {
		t.Fatalf("dataSize=%d mismatch with len=%d", dataSize, len(wav))
	}
}
