package sysstats

import (
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestParseProcStatAndPercent(t *testing.T) {
	raw1 := []byte("cpu  1000 100 500 8000 200 50 50 0 0 0\ncpu0 500 50 250 4000 100 25 25 0 0 0\n")
	raw2 := []byte("cpu  1200 100 600 8600 200 50 50 0 0 0\n")

	s1, err := ParseProcStat(raw1)
	if err != nil {
		t.Fatalf("ParseProcStat(raw1): %v", err)
	}
	s2, err := ParseProcStat(raw2)
	if err != nil {
		t.Fatalf("ParseProcStat(raw2): %v", err)
	}

	// dTotal = 200+100+600 = 900; dIdle = 600 -> busy = 300/900 = 33.333%
	pct := CPUPercent(s1, s2)
	if math.Abs(pct-33.3333) > 0.1 {
		t.Fatalf("CPUPercent = %.3f, want ~33.333", pct)
	}
	if got := CPUPercent(s2, s2); got != 0 {
		t.Fatalf("CPUPercent zero delta = %.2f, want 0", got)
	}
	if got := CPUPercent(CPUSample{Idle: 100, Total: 200}, CPUSample{Idle: 100, Total: 300}); got != 100 {
		t.Fatalf("CPUPercent 100%% busy = %.2f, want 100", got)
	}
}

func TestParseProcMemInfo(t *testing.T) {
	withAvail := []byte("MemTotal:       16000000 kB\nMemFree:         2000000 kB\nMemAvailable:    8000000 kB\n")
	pct, err := ParseProcMemInfo(withAvail)
	if err != nil {
		t.Fatalf("ParseProcMemInfo: %v", err)
	}
	if math.Abs(pct-50.0) > 0.01 {
		t.Fatalf("MemPercent = %.2f, want 50.0", pct)
	}

	fallback := []byte("MemTotal:       10000 kB\nMemFree:         1000 kB\nBuffers:         500 kB\nCached:          1500 kB\n")
	pct2, err := ParseProcMemInfo(fallback)
	if err != nil {
		t.Fatalf("ParseProcMemInfo fallback: %v", err)
	}
	if math.Abs(pct2-70.0) > 0.01 {
		t.Fatalf("MemPercent fallback = %.2f, want 70.0", pct2)
	}
}

func TestReadCPUTempFromDir(t *testing.T) {
	writeZone := func(root, name, ztype, temp string) {
		t.Helper()
		dir := filepath.Join(root, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "type"), []byte(ztype+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "temp"), []byte(temp+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	dir1 := t.TempDir()
	writeZone(dir1, "thermal_zone0", "acpitz", "10000")
	writeZone(dir1, "thermal_zone8", "TCPU", "41050")
	writeZone(dir1, "thermal_zone10", "x86_pkg_temp", "43000")

	temp, err := ReadCPUTempFromDir(dir1)
	if err != nil {
		t.Fatalf("ReadCPUTempFromDir(x86): %v", err)
	}
	if math.Abs(temp-43.0) > 0.01 {
		t.Fatalf("x86 temp = %.2f, want 43.00", temp)
	}

	dir2 := t.TempDir()
	writeZone(dir2, "thermal_zone0", "cpu-thermal", "52345")
	writeZone(dir2, "thermal_zone1", "x86_pkg_temp", "40000")
	tempPi, err := ReadCPUTempFromDir(dir2)
	if err != nil {
		t.Fatalf("ReadCPUTempFromDir(pi): %v", err)
	}
	if math.Abs(tempPi-52.345) > 0.01 {
		t.Fatalf("pi temp = %.3f, want 52.345", tempPi)
	}
}
