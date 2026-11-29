package aqua

import (
	"os"
	"path/filepath"
	"testing"
)

// fakeCard creates /sys/class/drm/cardN/device with the given driver, load and VRAM.
func fakeCard(t *testing.T, root, card, driver, busy, vram string) {
	t.Helper()
	dev := filepath.Join(root, card, "device")
	drv := filepath.Join(root, "drivers", driver)
	for _, d := range []string{dev, drv} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(drv, filepath.Join(dev, "driver")); err != nil {
		t.Fatal(err)
	}
	write := func(name, v string) {
		if v != "" {
			if err := os.WriteFile(filepath.Join(dev, name), []byte(v+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	write("gpu_busy_percent", busy)
	write("mem_info_vram_total", vram)
}

func withDRM(t *testing.T) string {
	root := t.TempDir()
	old := drmRoot
	drmRoot = root
	t.Cleanup(func() { drmRoot = old })
	return root
}

// The discrete card (most VRAM) is used, not an integrated one the desktop keeps busy.
func TestAMDGPUBusyPrefersDiscrete(t *testing.T) {
	root := withDRM(t)
	fakeCard(t, root, "card0", "amdgpu", "90", "536870912")   // iGPU, 512 MiB
	fakeCard(t, root, "card1", "amdgpu", "35", "17163091968") // dGPU, 16 GiB
	fakeCard(t, root, "card2", "i915", "99", "")              // not amdgpu
	if got := amdGPUBusy(); got != 35 {
		t.Fatalf("busy = %d, want 35 (the discrete card)", got)
	}
}

// A value that isn't a percentage is ignored, not converted.
func TestAMDGPUBusyRejectsBadValue(t *testing.T) {
	root := withDRM(t)
	fakeCard(t, root, "card0", "amdgpu", "9999999999999", "17163091968")
	if got := amdGPUBusy(); got != -1 {
		t.Fatalf("busy = %d for an out-of-range value, want -1", got)
	}
}

func TestAMDGPUBusyNone(t *testing.T) {
	root := withDRM(t)
	fakeCard(t, root, "card0", "nouveau", "50", "")
	if got := amdGPUBusy(); got != -1 {
		t.Fatalf("busy = %d without an amdgpu card, want -1", got)
	}
}
