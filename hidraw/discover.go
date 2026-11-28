package hidraw

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const defaultSysfsHidrawDir = "/sys/class/hidraw"

// Discover enumerates all hidraw devices visible under /sys/class/hidraw.
func Discover() ([]DeviceInfo, error) {
	return DiscoverFromSysfs(defaultSysfsHidrawDir)
}

// DiscoverFromSysfs enumerates hidraw devices from a sysfs directory such as
// /sys/class/hidraw. Unreadable or malformed entries are skipped.
func DiscoverFromSysfs(sysfsDir string) ([]DeviceInfo, error) {
	entries, err := os.ReadDir(sysfsDir)
	if err != nil {
		return nil, fmt.Errorf("hidraw discover %s: %w", sysfsDir, err)
	}

	var devices []DeviceInfo
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, "hidraw") {
			continue
		}
		ueventPath := filepath.Join(sysfsDir, name, "device", "uevent")
		raw, err := os.ReadFile(ueventPath)
		if err != nil {
			continue
		}
		info, err := ParseUevent(raw)
		if err != nil {
			continue
		}
		info.Path = filepath.Join("/dev", name)
		devices = append(devices, info)
	}

	sort.Slice(devices, func(i, j int) bool {
		return devices[i].Path < devices[j].Path
	})
	return devices, nil
}

// ParseUevent parses the contents of a Linux sysfs hidraw device/uevent file.
func ParseUevent(data []byte) (DeviceInfo, error) {
	var (
		info     DeviceInfo
		hasHIDID bool
	)
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch k {
		case "HID_ID":
			bus, vid, pid, err := parseHIDID(v)
			if err != nil {
				return DeviceInfo{}, err
			}
			info.BusType = bus
			info.VendorID = vid
			info.ProductID = pid
			hasHIDID = true
		case "HID_NAME":
			info.Name = v
		case "HID_UNIQ":
			info.Serial = v
		case "HID_PHYS":
			info.Phys = v
		}
	}
	if !hasHIDID {
		return DeviceInfo{}, errors.New("hidraw uevent: missing HID_ID")
	}
	return info, nil
}

func parseHIDID(s string) (bus, vid, pid uint16, err error) {
	parts := strings.Split(s, ":")
	if len(parts) != 3 {
		return 0, 0, 0, fmt.Errorf("hidraw uevent: invalid HID_ID %q", s)
	}
	b, err := strconv.ParseUint(parts[0], 16, 16)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("hidraw uevent: invalid bus in %q: %w", s, err)
	}
	v, err := strconv.ParseUint(parts[1], 16, 16)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("hidraw uevent: invalid vendor in %q: %w", s, err)
	}
	p, err := strconv.ParseUint(parts[2], 16, 16)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("hidraw uevent: invalid product in %q: %w", s, err)
	}
	return uint16(b), uint16(v), uint16(p), nil
}
