package aqua

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Status colours, matched to coolerlink's iCUE fan status effect so the whole loop reads as
// one system: calm white at idle, orange under GPU load.
var (
	StatusIdle = [3]byte{255, 255, 255}
	// Busy = the rain's ORANGE: the case status rains red/orange during GPU work
	// (2026-08-16 redesign, was blue), so the pump and flow meter glow orange with
	// it. {255,90,0} matches the screen ring's "working" accent.
	StatusBusy = [3]byte{255, 90, 0}
)

// StatusGPUThreshold is the (EMA-smoothed) GPU utilisation (%) above which the loop counts as
// "busy". Matches the onset of coolerlink's load-proportional status rain.
const StatusGPUThreshold = 20

// gpuUtil returns the GPU's utilisation (%), or -1 if unavailable: an AMD GPU's
// gpu_busy_percent (the card with the most VRAM, so a discrete card wins over an integrated
// one that the desktop keeps busy), else NVIDIA GPU 0 from nvidia-smi (if it answers within
// nvidiaSMITimeout). It's the same signal coolerlink's status rain keys off.
func gpuUtil() int {
	if u := amdGPUBusy(); u >= 0 {
		return u
	}
	out, err := nvidiaSMI("--query-gpu=utilization.gpu")
	if err != nil {
		return -1
	}
	n, err := strconv.Atoi(strings.TrimSpace(strings.SplitN(strings.TrimSpace(string(out)), "\n", 2)[0]))
	if err != nil {
		return -1
	}
	return n
}

// drmRoot is where the kernel lists GPUs (a var for tests).
var drmRoot = "/sys/class/drm"

// amdGPUBusy returns gpu_busy_percent of the amdgpu card with the most VRAM, or -1 if there's
// no amdgpu card that reports it.
func amdGPUBusy() int {
	cards, _ := filepath.Glob(filepath.Join(drmRoot, "card[0-9]*", "device", "gpu_busy_percent"))
	best, bestVRAM := -1, int64(-1)
	for _, f := range cards {
		dev := filepath.Dir(f)
		if drv, err := os.Readlink(filepath.Join(dev, "driver")); err != nil || filepath.Base(drv) != "amdgpu" {
			continue
		}
		busy, err := readPercent(f)
		if err != nil {
			continue
		}
		vram, err := readInt(filepath.Join(dev, "mem_info_vram_total"))
		if err != nil {
			vram = 0
		}
		if vram > bestVRAM {
			best, bestVRAM = busy, vram
		}
	}
	return best
}

// readPercent reads a 0..100 value; anything else is an error.
func readPercent(path string) (int, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		return 0, err
	}
	if n < 0 || n > 100 {
		return 0, fmt.Errorf("%s: %d is not a percentage", path, n)
	}
	return n, nil
}

func readInt(path string) (int64, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	return strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
}

// smoothUtil folds one gpuUtil sample into an EMA (~3-4 samples of memory), mirroring
// coolerlink's smoothing so both ends of the theme flip state together — and so a
// threshold-straddling load can't flap the pumps (each flip is a device write).
func smoothUtil(ema float64, u int) float64 {
	if u < 0 {
		return ema
	}
	return 0.7*ema + 0.3*float64(u)
}

// StatusSetter sets one device (or output) to a solid colour without saving it to the device,
// e.g. Leakshield.SetColorLive.
type StatusSetter func(r, g, b byte) error

// RunStatusUntil drives the given outputs from GPU load until stop is closed: white when idle,
// orange when the GPU's smoothed load (see gpuUtil) is at or above StatusGPUThreshold. It writes ONLY on an
// idle<->busy transition (a handful of writes an hour), and the setters skip the save report,
// so status updates cause no EEPROM wear.
func RunStatusUntil(stop <-chan struct{}, interval time.Duration, outs ...StatusSetter) {
	busy, first := false, true
	ema := 0.0
	for {
		u := gpuUtil()
		ema = smoothUtil(ema, u)
		nowBusy := ema >= StatusGPUThreshold
		if first || nowBusy != busy {
			c, state := StatusIdle, "idle"
			if nowBusy {
				c, state = StatusBusy, "busy"
			}
			for _, set := range outs {
				if stopped(stop) {
					return
				}
				if err := set(c[0], c[1], c[2]); err != nil {
					log.Printf("status: set colour failed: %v", err)
				}
			}
			log.Printf("status: %s (gpu %d%%) -> #%02x%02x%02x", state, u, c[0], c[1], c[2])
			busy, first = nowBusy, false
		}
		select {
		case <-stop:
			return
		case <-time.After(interval):
		}
	}
}

// stopped reports whether stop has been closed, without blocking.
func stopped(stop <-chan struct{}) bool {
	select {
	case <-stop:
		return true
	default:
		return false
	}
}
