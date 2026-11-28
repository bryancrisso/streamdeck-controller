package hidraw

import (
	"os"
	"path/filepath"
	"testing"
)

func TestIoctlConstants(t *testing.T) {
	if got, want := hidiocSFeature(32), uintptr(0xC0204806); got != want {
		t.Fatalf("hidiocSFeature(32) = 0x%X, want 0x%X", got, want)
	}
	if got, want := hidiocGFeature(32), uintptr(0xC0204807); got != want {
		t.Fatalf("hidiocGFeature(32) = 0x%X, want 0x%X", got, want)
	}
}

func TestParseUevent(t *testing.T) {
	raw := []byte(`DRIVER=hid-generic
HID_ID=0003:00000FD9:00000080
HID_NAME=Elgato Stream Deck MK.2
HID_PHYS=usb-0000:00:14.0-4.1/input0
HID_UNIQ=A00SA4122J75WL
MODALIAS=hid:b0003g0001v00000FD9p00000080
`)
	info, err := ParseUevent(raw)
	if err != nil {
		t.Fatalf("ParseUevent failed: %v", err)
	}
	if info.BusType != 0x0003 {
		t.Errorf("BusType = 0x%04X, want 0x0003", info.BusType)
	}
	if info.VendorID != 0x0FD9 {
		t.Errorf("VendorID = 0x%04X, want 0x0FD9", info.VendorID)
	}
	if info.ProductID != 0x0080 {
		t.Errorf("ProductID = 0x%04X, want 0x0080", info.ProductID)
	}
	if info.Name != "Elgato Stream Deck MK.2" {
		t.Errorf("Name = %q, want %q", info.Name, "Elgato Stream Deck MK.2")
	}
	if info.Serial != "A00SA4122J75WL" {
		t.Errorf("Serial = %q, want %q", info.Serial, "A00SA4122J75WL")
	}
	if info.Phys != "usb-0000:00:14.0-4.1/input0" {
		t.Errorf("Phys = %q, want %q", info.Phys, "usb-0000:00:14.0-4.1/input0")
	}
}

func TestParseUeventErrors(t *testing.T) {
	cases := []string{
		"HID_NAME=NoID\n",
		"HID_ID=badformat\n",
		"HID_ID=ZZZZ:00000FD9:00000080\n",
		"HID_ID=0003:00010000:00000080\n",
	}
	for _, tc := range cases {
		if _, err := ParseUevent([]byte(tc)); err == nil {
			t.Errorf("ParseUevent(%q) succeeded, expected error", tc)
		}
	}
}

func TestDiscoverFromSysfs(t *testing.T) {
	root := t.TempDir()

	writeDevice := func(name, uevent string) {
		t.Helper()
		dir := filepath.Join(root, name, "device")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "uevent"), []byte(uevent), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	writeDevice("hidraw7", "HID_ID=0003:00000FD9:00000080\nHID_NAME=Elgato Stream Deck MK.2\nHID_UNIQ=A00SA4122J75WL\n")
	writeDevice("hidraw2", "HID_ID=0003:0000046D:0000C539\nHID_NAME=Logitech USB Receiver\n")
	writeDevice("hidraw9", "HID_NAME=MissingHIDID\n")
	if err := os.MkdirAll(filepath.Join(root, "unrelated"), 0o755); err != nil {
		t.Fatal(err)
	}

	devs, err := DiscoverFromSysfs(root)
	if err != nil {
		t.Fatalf("DiscoverFromSysfs failed: %v", err)
	}
	if len(devs) != 2 {
		t.Fatalf("len(devs) = %d, want 2", len(devs))
	}
	if devs[0].Path != "/dev/hidraw2" || devs[0].VendorID != 0x046D {
		t.Errorf("devs[0] = %+v, unexpected", devs[0])
	}
	if devs[1].Path != "/dev/hidraw7" || devs[1].VendorID != 0x0FD9 || devs[1].ProductID != 0x0080 || devs[1].Serial != "A00SA4122J75WL" {
		t.Errorf("devs[1] = %+v, unexpected", devs[1])
	}
}
