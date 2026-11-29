package aqua

import (
	"log"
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

// gpuUtil returns NVIDIA GPU 0's utilisation (%) from nvidia-smi, or -1 if unavailable (no
// NVIDIA GPU, or nvidia-smi not answering within nvidiaSMITimeout). It's the same signal
// coolerlink's status rain keys off.
func gpuUtil() int {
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
// orange when GPU 0's smoothed load is at or above StatusGPUThreshold. It writes ONLY on an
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
