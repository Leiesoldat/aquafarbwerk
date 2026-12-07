package aqua

// D5 Next software sensors (re/PROTOCOL.md, "D5 Next software sensors"): aquasuite sends their
// eight temperatures about once a second as a 27-byte bulk OUT transfer on endpoint 0x02 of the
// pump's vendor interface (IF0), not through the HID interface aquapx uses for everything else.
// So this goes through usbfs (/dev/bus/usb/BBB/DDD): claim interface 0, one bulk transfer,
// release. The kernel's aquacomputer_d5next driver shows the values back, read-only, as
// hwmon temp2..temp9 ("Virtual sensor 1..8"); unset sensors have no reading there.

import (
	"errors"
	"fmt"
	"math"
	"os"
	"runtime"
	"syscall"
	"unsafe"
)

const (
	D5SoftSensors = 8 // software sensors 1..8

	d5SensorReport = 0x04
	d5SensorLen    = 27     // 04, 8 x u16 BE, 8 flags, CRC-16/USB BE
	d5SensorUnset  = 0x7fff // "- - -" in aquasuite
	d5SensorSet    = 0x03   // flag of a sensor that has a value

	d5VendorIface = 0    // IF0, vendor-specific
	d5BulkOut     = 0x02 // its bulk OUT endpoint

	// linux/usbdevice_fs.h
	usbdevfsBulk             = 0xc0185502 // _IOWR('U', 2, struct usbdevfs_bulktransfer), 64-bit
	usbdevfsClaimInterface   = 0x8004550f // _IOR('U', 15, unsigned int)
	usbdevfsReleaseInterface = 0x80045510 // _IOR('U', 16, unsigned int)
)

// usbdevfsBulkTransfer is struct usbdevfs_bulktransfer on 64-bit Linux.
type usbdevfsBulkTransfer struct {
	ep      uint32
	len     uint32
	timeout uint32 // ms
	_       uint32
	data    uintptr
}

// d5SensorPacket builds the software sensor report: temps in °C, NaN = not set. Values are
// clamped to 0..327.66 °C (the capture only had positive values; how the D5 Next reads
// negative ones is unknown).
func d5SensorPacket(temps [D5SoftSensors]float64) []byte {
	p := make([]byte, d5SensorLen)
	p[0] = d5SensorReport
	for i, t := range temps {
		v := uint16(d5SensorUnset)
		if !math.IsNaN(t) {
			p[17+i] = d5SensorSet
			c := math.Round(t * 100)
			if c < 0 {
				c = 0
			}
			if c > d5SensorUnset-1 {
				c = d5SensorUnset - 1
			}
			v = uint16(c)
		}
		p[1+2*i], p[2+2*i] = byte(v>>8), byte(v)
	}
	c := CRC16USB(p[1:25])
	p[25], p[26] = byte(c>>8), byte(c)
	return p
}

// D5SetSoftwareSensors sends the D5 Next's eight software sensor temperatures (°C; NaN = not
// set). Like aquasuite, send it about once a second while they're in use. Needs root, or
// write access to the pump's USB device node.
func D5SetSoftwareSensors(temps [D5SoftSensors]float64) error {
	node, err := usbNode(d5nVID, d5nPID)
	if err != nil {
		return fmt.Errorf("D5 Next: %w", err)
	}
	f, err := os.OpenFile(node, os.O_RDWR, 0)
	if err != nil {
		return fmt.Errorf("D5 Next software sensors: %w", err)
	}
	defer f.Close()
	fd := f.Fd()
	iface := uint32(d5VendorIface)
	if err := usbIoctl(fd, usbdevfsClaimInterface, unsafe.Pointer(&iface)); err != nil {
		return fmt.Errorf("D5 Next software sensors: claim interface %d: %w", d5VendorIface, err)
	}
	defer usbIoctl(fd, usbdevfsReleaseInterface, unsafe.Pointer(&iface)) //nolint:errcheck

	p := d5SensorPacket(temps)
	bt := usbdevfsBulkTransfer{ep: d5BulkOut, len: uint32(len(p)), timeout: 1000,
		data: uintptr(unsafe.Pointer(&p[0]))}
	err = usbIoctl(fd, usbdevfsBulk, unsafe.Pointer(&bt))
	runtime.KeepAlive(p)
	if err != nil {
		return fmt.Errorf("D5 Next software sensors: bulk write: %w", err)
	}
	return nil
}

func usbIoctl(fd uintptr, req uintptr, arg unsafe.Pointer) error {
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, req, uintptr(arg))
	if errno != 0 {
		if errno == syscall.EBUSY {
			return errors.New("interface busy (another program or driver has it)")
		}
		return errno
	}
	return nil
}
