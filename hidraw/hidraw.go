package hidraw

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

// DeviceInfo describes a discovered Linux hidraw device.
type DeviceInfo struct {
	Path      string
	BusType   uint16
	VendorID  uint16
	ProductID uint16
	Name      string
	Serial    string
	Phys      string
}

// Transport abstracts low-level HID I/O so Deck can be tested without hardware.
type Transport interface {
	Read(p []byte) (int, error)
	Write(p []byte) (int, error)
	SetReadDeadline(t time.Time) error
	SendFeatureReport(data []byte) error
	GetFeatureReport(data []byte) (int, error)
	Close() error
}

const (
	iocNRBits   = 8
	iocTypeBits = 8
	iocSizeBits = 14

	iocNRShift   = 0
	iocTypeShift = iocNRShift + iocNRBits
	iocSizeShift = iocTypeShift + iocTypeBits
	iocDirShift  = iocSizeShift + iocSizeBits

	iocWrite = 1
	iocRead  = 2
	iocRW    = iocRead | iocWrite
)

func ioc(dir, typ, nr, size uintptr) uintptr {
	return (dir << iocDirShift) | (size << iocSizeShift) | (typ << iocTypeShift) | (nr << iocNRShift)
}

func hidiocSFeature(length int) uintptr {
	return ioc(iocRW, 'H', 0x06, uintptr(length))
}

func hidiocGFeature(length int) uintptr {
	return ioc(iocRW, 'H', 0x07, uintptr(length))
}

// Device communicates with a Linux /dev/hidraw node.
type Device struct {
	file *os.File
}

// Open opens a Linux hidraw device node in non-blocking mode so Go's runtime
// poller supports deadlines and clean cancellation.
func Open(path string) (*Device, error) {
	fd, err := syscall.Open(path, syscall.O_RDWR|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("hidraw open %s: %w", path, err)
	}
	f := os.NewFile(uintptr(fd), path)
	if f == nil {
		_ = syscall.Close(fd)
		return nil, fmt.Errorf("hidraw open %s: invalid file descriptor", path)
	}
	return &Device{file: f}, nil
}

// Read reads an input report from the HID device.
func (d *Device) Read(p []byte) (int, error) {
	return d.file.Read(p)
}

// Write sends an output report to the HID device.
func (d *Device) Write(p []byte) (int, error) {
	return d.file.Write(p)
}

// SetReadDeadline sets the read deadline on the underlying hidraw file.
func (d *Device) SetReadDeadline(t time.Time) error {
	return d.file.SetReadDeadline(t)
}

// Close closes the underlying hidraw file descriptor.
func (d *Device) Close() error {
	return d.file.Close()
}

// SendFeatureReport sends a HID feature report via HIDIOCSFEATURE.
// data[0] must contain the report ID.
func (d *Device) SendFeatureReport(data []byte) error {
	if len(data) == 0 {
		return errors.New("hidraw: empty feature report")
	}
	_, err := d.featureIoctl(hidiocSFeature(len(data)), data, "HIDIOCSFEATURE")
	return err
}

// GetFeatureReport fetches a HID feature report via HIDIOCGFEATURE.
// data[0] must be populated with the requested report ID.
func (d *Device) GetFeatureReport(data []byte) (int, error) {
	if len(data) == 0 {
		return 0, errors.New("hidraw: empty feature report buffer")
	}
	return d.featureIoctl(hidiocGFeature(len(data)), data, "HIDIOCGFEATURE")
}

func (d *Device) featureIoctl(req uintptr, data []byte, name string) (int, error) {
	conn, err := d.file.SyscallConn()
	if err != nil {
		return 0, fmt.Errorf("hidraw %s: %w", name, err)
	}
	var (
		n     uintptr
		errno syscall.Errno
	)
	if ctrlErr := conn.Control(func(fd uintptr) {
		n, _, errno = syscall.Syscall(syscall.SYS_IOCTL, fd, req, uintptr(unsafe.Pointer(&data[0])))
		runtime.KeepAlive(data)
	}); ctrlErr != nil {
		return 0, fmt.Errorf("hidraw %s: %w", name, ctrlErr)
	}
	if errno != 0 {
		return 0, fmt.Errorf("hidraw %s: %w", name, errno)
	}
	return int(n), nil
}
