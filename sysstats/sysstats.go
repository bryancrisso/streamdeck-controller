package sysstats

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// CPUSample holds cumulative CPU jiffies from /proc/stat.
type CPUSample struct {
	Idle  uint64
	Total uint64
}

// ReadCPUSample reads the aggregate CPU counters from /proc/stat.
func ReadCPUSample() (CPUSample, error) {
	data, err := os.ReadFile("/proc/stat")
	if err != nil {
		return CPUSample{}, err
	}
	return ParseProcStat(data)
}

// ParseProcStat parses the aggregate "cpu" row from /proc/stat contents.
func ParseProcStat(data []byte) (CPUSample, error) {
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 5 || fields[0] != "cpu" {
			continue
		}
		var vals []uint64
		var total uint64
		for _, f := range fields[1:] {
			v, err := strconv.ParseUint(f, 10, 64)
			if err != nil {
				return CPUSample{}, fmt.Errorf("sysstats: parse cpu field %q: %w", f, err)
			}
			vals = append(vals, v)
			total += v
		}
		idle := vals[3]
		if len(vals) > 4 {
			idle += vals[4] // include iowait
		}
		return CPUSample{Idle: idle, Total: total}, nil
	}
	return CPUSample{}, errors.New("sysstats: missing aggregate cpu line in /proc/stat")
}

// CPUPercent computes overall CPU utilization percentage in [0, 100] between two samples.
func CPUPercent(prev, cur CPUSample) float64 {
	if cur.Total <= prev.Total {
		return 0
	}
	dTotal := cur.Total - prev.Total
	var dIdle uint64
	if cur.Idle > prev.Idle {
		dIdle = cur.Idle - prev.Idle
	}
	if dIdle >= dTotal {
		return 0
	}
	pct := 100.0 * float64(dTotal-dIdle) / float64(dTotal)
	if pct < 0 {
		return 0
	}
	if pct > 100 {
		return 100
	}
	return pct
}

// ReadMemoryPercent reads /proc/meminfo and returns RAM usage percentage in [0, 100].
func ReadMemoryPercent() (float64, error) {
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, err
	}
	return ParseProcMemInfo(data)
}

// ParseProcMemInfo parses /proc/meminfo contents and returns RAM usage percentage.
func ParseProcMemInfo(data []byte) (float64, error) {
	var (
		total, avail, free, buffers, cached uint64
		hasTotal, hasAvail                  bool
	)
	for _, line := range strings.Split(string(data), "\n") {
		k, rest, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) == 0 {
			continue
		}
		v, err := strconv.ParseUint(fields[0], 10, 64)
		if err != nil {
			continue
		}
		switch k {
		case "MemTotal":
			total = v
			hasTotal = true
		case "MemAvailable":
			avail = v
			hasAvail = true
		case "MemFree":
			free = v
		case "Buffers":
			buffers = v
		case "Cached":
			cached = v
		}
	}
	if !hasTotal || total == 0 {
		return 0, errors.New("sysstats: missing MemTotal in /proc/meminfo")
	}

	var availEff uint64
	if hasAvail {
		availEff = avail
	} else {
		availEff = free + buffers + cached
	}
	if availEff >= total {
		return 0, nil
	}
	return 100.0 * float64(total-availEff) / float64(total), nil
}

// ReadCPUTempC reads the best matching CPU thermal zone temperature in degrees Celsius.
func ReadCPUTempC() (float64, error) {
	return ReadCPUTempFromDir("/sys/class/thermal")
}

// ReadCPUTempFromDir reads thermal_zone* entries under thermalDir and selects
// the highest-priority CPU temperature sensor in degrees Celsius.
func ReadCPUTempFromDir(thermalDir string) (float64, error) {
	entries, err := os.ReadDir(thermalDir)
	if err != nil {
		return 0, err
	}

	bestPrio := 999
	bestTemp := 0.0
	found := false

	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), "thermal_zone") {
			continue
		}
		zoneDir := filepath.Join(thermalDir, entry.Name())
		tempBytes, err := os.ReadFile(filepath.Join(zoneDir, "temp"))
		if err != nil {
			continue
		}
		milli, err := strconv.ParseInt(strings.TrimSpace(string(tempBytes)), 10, 64)
		if err != nil {
			continue
		}
		tempC := float64(milli) / 1000.0

		typeBytes, _ := os.ReadFile(filepath.Join(zoneDir, "type"))
		zoneType := strings.ToLower(strings.TrimSpace(string(typeBytes)))

		prio := thermalPriority(zoneType, tempC)
		if prio < 0 {
			continue
		}
		if !found || prio < bestPrio {
			bestPrio = prio
			bestTemp = tempC
			found = true
		}
	}

	if !found {
		return 0, fmt.Errorf("sysstats: no valid thermal zone found in %s", thermalDir)
	}
	return bestTemp, nil
}

func thermalPriority(zoneType string, tempC float64) int {
	switch zoneType {
	case "cpu-thermal":
		return 1
	case "x86_pkg_temp":
		return 2
	case "coretemp":
		return 3
	case "k10temp":
		return 4
	case "soc-thermal":
		return 5
	case "tcpu":
		return 6
	}
	if strings.Contains(zoneType, "cpu") {
		return 7
	}
	if tempC > 10.0 && tempC < 120.0 {
		return 50
	}
	return -1
}
