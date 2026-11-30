package aqua

import (
	"os"
	"path/filepath"
	"testing"
)

// The device node is found from sysfs by USB ID; interfaces and other devices are skipped.
func TestUSBNode(t *testing.T) {
	root := t.TempDir()
	oldSys, oldDev := usbSysRoot, usbDevRoot
	usbSysRoot, usbDevRoot = root, "/dev/bus/usb"
	defer func() { usbSysRoot, usbDevRoot = oldSys, oldDev }()
	mk := func(name string, files map[string]string) {
		d := filepath.Join(root, name)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		for f, v := range files {
			if err := os.WriteFile(filepath.Join(d, f), []byte(v+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	mk("1-1", map[string]string{"idVendor": "046d", "idProduct": "c52b", "busnum": "1", "devnum": "2"})
	mk("1-2:1.0", map[string]string{"bInterfaceNumber": "00"})
	mk("3-4", map[string]string{"idVendor": "0c70", "idProduct": "f00e", "busnum": "3", "devnum": "17"})
	n, err := usbNode(0x0c70, 0xf00e)
	if err != nil || n != "/dev/bus/usb/003/017" {
		t.Fatalf("node %q, %v", n, err)
	}
	d5, _ := USBDeviceByKey("d5next")
	fw, _ := USBDeviceByKey("farbwerk")
	if !USBConnected(d5) || USBConnected(fw) {
		t.Error("connected states wrong")
	}
	if err := USBReset("farbwerk"); err == nil {
		t.Error("reset of a missing device succeeded")
	}
	if err := USBReset("nope"); err == nil {
		t.Error("reset of an unknown device succeeded")
	}
}
