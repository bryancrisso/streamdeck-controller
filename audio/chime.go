package audio

import (
	"bytes"
	"context"
	"encoding/binary"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"
)

// Player plays looping alarm audio via an external Linux player (aplay/paplay/mpv)
// using either a configured audio file or a built-in pure-Go synthesized WAV chime.
type Player struct {
	mu      sync.Mutex
	cancel  context.CancelFunc
	done    chan struct{}
	wavPath string
}

// NewPlayer creates an alarm audio Player.
func NewPlayer() *Player {
	return &Player{}
}

// StartLoop plays audioFile (or a generated chime WAV if audioFile is empty) in a
// loop until Stop() is called or ctx is canceled. Calling StartLoop while already
// playing restarts playback cleanly.
func (p *Player) StartLoop(ctx context.Context, audioFile string) error {
	p.Stop()

	filePath := audioFile
	if filePath == "" {
		wavPath, err := p.ensureChimeWAV()
		if err != nil {
			return err
		}
		filePath = wavPath
	}

	bin, args := findAudioPlayer(filePath)
	if bin == "" {
		// No audio backend installed; silently no-op so headless boards without audio still run.
		return nil
	}

	playCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})

	p.mu.Lock()
	p.cancel = cancel
	p.done = done
	p.mu.Unlock()

	go func() {
		defer close(done)
		for {
			if playCtx.Err() != nil {
				return
			}
			cmd := exec.CommandContext(playCtx, bin, args...)
			_ = cmd.Run()
			select {
			case <-playCtx.Done():
				return
			case <-time.After(350 * time.Millisecond):
			}
		}
	}()

	return nil
}

// Stop halts any active alarm playback and waits briefly for the player process to exit.
func (p *Player) Stop() {
	p.mu.Lock()
	cancel := p.cancel
	done := p.done
	p.cancel = nil
	p.done = nil
	p.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if done != nil {
		select {
		case <-done:
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func (p *Player) ensureChimeWAV() (string, error) {
	p.mu.Lock()
	existing := p.wavPath
	p.mu.Unlock()

	if existing != "" {
		if _, err := os.Stat(existing); err == nil {
			return existing, nil
		}
	}

	path := filepath.Join(os.TempDir(), "pideck-chime.wav")
	if err := os.WriteFile(path, GenerateChimeWAV(), 0o644); err != nil {
		return "", err
	}
	p.mu.Lock()
	p.wavPath = path
	p.mu.Unlock()
	return path, nil
}

func findAudioPlayer(filePath string) (string, []string) {
	ext := filepath.Ext(filePath)
	if ext == ".wav" {
		if bin, err := exec.LookPath("aplay"); err == nil {
			return bin, []string{"-q", filePath}
		}
		if bin, err := exec.LookPath("paplay"); err == nil {
			return bin, []string{filePath}
		}
	}
	if bin, err := exec.LookPath("mpv"); err == nil {
		return bin, []string{"--no-video", "--really-quiet", filePath}
	}
	if bin, err := exec.LookPath("paplay"); err == nil {
		return bin, []string{filePath}
	}
	if bin, err := exec.LookPath("aplay"); err == nil {
		return bin, []string{"-q", filePath}
	}
	return "", nil
}

// GenerateChimeWAV synthesizes a clean 16-bit PCM mono 22050Hz three-note chime WAV.
func GenerateChimeWAV() []byte {
	const (
		sampleRate = 22050
		numChans   = 1
		bitsPerSmp = 16
	)
	notes := []struct {
		freq float64
		dur  float64
	}{
		{523.25, 0.22}, // C5
		{659.25, 0.22}, // E5
		{783.99, 0.42}, // G5
	}

	var samples []int16
	for _, n := range notes {
		count := int(float64(sampleRate) * n.dur)
		for i := 0; i < count; i++ {
			t := float64(i) / float64(sampleRate)
			env := 1.0
			if t < 0.015 {
				env = t / 0.015
			} else {
				env = math.Exp(-3.5 * (t - 0.015))
			}
			v := 0.45 * env * math.Sin(2*math.Pi*n.freq*t)
			samples = append(samples, int16(v*32767))
		}
	}

	dataSize := uint32(len(samples) * 2)
	var buf bytes.Buffer
	buf.WriteString("RIFF")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(36+dataSize))
	buf.WriteString("WAVE")
	buf.WriteString("fmt ")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(16))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1)) // PCM
	_ = binary.Write(&buf, binary.LittleEndian, uint16(numChans))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(sampleRate))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(sampleRate*numChans*bitsPerSmp/8))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(numChans*bitsPerSmp/8))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(bitsPerSmp))
	buf.WriteString("data")
	_ = binary.Write(&buf, binary.LittleEndian, dataSize)
	for _, s := range samples {
		_ = binary.Write(&buf, binary.LittleEndian, s)
	}
	return buf.Bytes()
}
