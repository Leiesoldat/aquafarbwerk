package aqua

// USB resets: the same as `usbreset <vid:pid>`, for when a device stops answering ("broken
// pipe" on every request, seen on the Farbwerk and once on the D5 Next). The kernel's
// USBDEVFS_RESET re-enumerates the device in place; the HID handles aquapx has open keep
// working afterwards (checked on this system with the command-line usbreset).

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// USBDevice is an Aquacomputer device aquapx drives, as the reset buttons list it.
type USBDevice struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	VID   uint16 `json:"-"`
	PID   uint16 `json:"-"`
}

// USBDevices are the devices that can be reset, in the settings window's order.
var USBDevices = []USBDevice{
	{"d5next", "D5 Next", d5nVID, d5nPID},
	{"leakshield", "LEAKSHIELD", lsVID, lsPID},
	{"farbwerk", "Farbwerk", fwVID, fwPID},
	{"highflownext", "High Flow Next", hfnVID, hfnPID},
}

// Where the USB devices are (tests point these elsewhere).
var (
	usbSysRoot = "/sys/bus/usb/devices"
	usbDevRoot = "/dev/bus/usb"
)

const usbdevfsReset = 0x5514 // _IO('U', 20), linux/usbdevice_fs.h

// USBDeviceByKey finds one of USBDevices.
func USBDeviceByKey(key string) (USBDevice, bool) {
	for _, d := range USBDevices {
		if d.Key == key {
			return d, true
		}
	}
	return USBDevice{}, false
}

// usbNode returns the device node (/dev/bus/usb/BBB/DDD) of the first connected device with
// this vendor and product ID.
func usbNode(vid, pid uint16) (string, error) {
	dirs, _ := filepath.Glob(filepath.Join(usbSysRoot, "*"))
	for _, d := range dirs {
		v, err1 := readHex16(filepath.Join(d, "idVendor"))
		p, err2 := readHex16(filepath.Join(d, "idProduct"))
		if err1 != nil || err2 != nil || v != vid || p != pid {
			continue // interfaces ("1-2:1.0") have no IDs
		}
		bus, err1 := readInt(filepath.Join(d, "busnum"))
		dev, err2 := readInt(filepath.Join(d, "devnum"))
		if err1 != nil || err2 != nil {
			continue
		}
		return filepath.Join(usbDevRoot, fmt.Sprintf("%03d", bus), fmt.Sprintf("%03d", dev)), nil
	}
	return "", fmt.Errorf("%04x:%04x isn't connected", vid, pid)
}

// USBConnected reports whether the device is on the USB bus.
func USBConnected(d USBDevice) bool {
	_, err := usbNode(d.VID, d.PID)
	return err == nil
}

// USBReset resets the device with this key (see USBDevices). It needs root, or write access
// to the device node.
func USBReset(key string) error {
	d, ok := USBDeviceByKey(key)
	if !ok {
		return fmt.Errorf("unknown device %q", key)
	}
	node, err := usbNode(d.VID, d.PID)
	if err != nil {
		return fmt.Errorf("%s: %w", d.Label, err)
	}
	f, err := os.OpenFile(node, os.O_WRONLY, 0)
	if err != nil {
		return fmt.Errorf("%s: %w", d.Label, err)
	}
	defer f.Close()
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), usbdevfsReset, 0); errno != 0 {
		return fmt.Errorf("%s: USB reset: %w", d.Label, errno)
	}
	return nil
}

func readHex16(path string) (uint16, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	v, err := strconv.ParseUint(strings.TrimSpace(string(b)), 16, 16)
	return uint16(v), err
}

func readInt(path string) (int, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(string(b)))
}
