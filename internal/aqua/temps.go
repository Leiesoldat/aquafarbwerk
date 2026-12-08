package aqua

import (
	"context"
	"log"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// hwmonRoot is where the kernel exposes hardware monitoring sensors (a var for tests).
var hwmonRoot = "/sys/class/hwmon"

// cpuHwmon lists CPU temperature drivers and the label of their package/die reading, in order
// of preference ("" = temp1_input).
var cpuHwmon = []struct{ name, label string }{
	{"k10temp", "Tctl"},
	{"zenpower", "Tdie"},
	{"coretemp", "Package id 0"},
}

// hwmonTemp returns the temperature (°C) of the first hwmon device named name whose label
// matches label (or temp1_input when label is ""), or NaN.
func hwmonTemp(name, label string) float64 {
	dirs, _ := filepath.Glob(filepath.Join(hwmonRoot, "hwmon*"))
	for _, d := range dirs {
		n, err := os.ReadFile(filepath.Join(d, "name"))
		if err != nil || strings.TrimSpace(string(n)) != name {
			continue
		}
		input := filepath.Join(d, "temp1_input")
		if label != "" {
			labels, _ := filepath.Glob(filepath.Join(d, "temp*_label"))
			input = ""
			for _, l := range labels {
				b, err := os.ReadFile(l)
				if err == nil && strings.TrimSpace(string(b)) == label {
					input = strings.TrimSuffix(l, "_label") + "_input"
					break
				}
			}
			if input == "" {
				input = filepath.Join(d, "temp1_input")
			}
		}
		b, err := os.ReadFile(input)
		if err != nil {
			continue
		}
		milli, err := strconv.Atoi(strings.TrimSpace(string(b)))
		if err != nil {
			continue
		}
		return float64(milli) / 1000
	}
	return math.NaN()
}

// CPUTemp returns the CPU package temperature (°C), or NaN if no known sensor is found.
func CPUTemp() float64 {
	for _, c := range cpuHwmon {
		if t := hwmonTemp(c.name, c.label); !math.IsNaN(t) {
			return t
		}
	}
	return math.NaN()
}

// GPUTemp returns GPU 0's temperature (°C) from nvidia-smi, else the first amdgpu's edge
// sensor, or NaN. Readings are cached for gpuTempTTL: nvidia-smi is a process spawn, and the
// Farbwerk feed and every Blend: GPU Temp output ask for it.
func GPUTemp() float64 {
	gpuTempMu.Lock()
	defer gpuTempMu.Unlock()
	if time.Since(gpuTempAt) < gpuTempTTL {
		return gpuTempVal
	}
	gpuTempVal, gpuTempAt = readGPUTemp(), time.Now()
	return gpuTempVal
}

var (
	gpuTempMu  sync.Mutex
	gpuTempAt  time.Time
	gpuTempVal float64
	gpuTempTTL = 2 * time.Second
)

// nvidiaSMITimeout bounds an nvidia-smi call: it can hang while the driver is wedged, and its
// callers (the Farbwerk feed, Blend and status loops) must keep running.
const nvidiaSMITimeout = 2 * time.Second

// nvidiaSMI runs nvidia-smi for GPU 0 with one --query-gpu option, as bare CSV.
func nvidiaSMI(query string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), nvidiaSMITimeout)
	defer cancel()
	return exec.CommandContext(ctx, "nvidia-smi", "-i", "0", query,
		"--format=csv,noheader,nounits").Output()
}

func readGPUTemp() float64 {
	out, err := nvidiaSMI("--query-gpu=temperature.gpu")
	if err == nil {
		if t, err := strconv.ParseFloat(strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0]), 64); err == nil {
			return t
		}
	}
	return hwmonTemp("amdgpu", "edge")
}

// FarbwerkSensors returns the software sensor values aquapx feeds the Farbwerk: each from its
// source in the settings (SoftSensorConfig; by default 1 = CPU, 2 = GPU), except that sensor
// 3 carries System Load (0 idle / 100 busy) while a Farbwerk output is in it (see
// SetFarbwerkStatus). NaN = unset.
func FarbwerkSensors() [4]float64 {
	var temps [4]float64
	for i, id := range SoftSensorConfig(SoftFarbwerk) {
		temps[i] = SoftSourceValue(id)
	}
	if load := farbwerkLoad(); !math.IsNaN(load) {
		temps[2] = load
	}
	return temps
}

// FarbwerkStatusActive reports whether a Farbwerk output is in System Load, so software
// sensor 3 carries the load instead of its source.
func FarbwerkStatusActive() bool {
	fwStatusMu.Lock()
	defer fwStatusMu.Unlock()
	return fwStatusOn
}

var (
	fwStatusMu   sync.Mutex
	fwStatusOn   bool
	fwStatusEMA  float64
	fwStatusBusy bool
)

// SetFarbwerkStatus says whether a Farbwerk output is in System Load, so software sensor 3
// carries the GPU load (otherwise it carries its own source, and the GPU isn't polled for it).
func SetFarbwerkStatus(on bool) {
	fwStatusMu.Lock()
	defer fwStatusMu.Unlock()
	if on && !fwStatusOn {
		fwStatusEMA, fwStatusBusy = 0, false
	}
	fwStatusOn = on
}

// farbwerkLoad is software sensor 3's value: 100 while the GPU's smoothed load is at or above
// StatusGPUThreshold, else 0 (the same rule as RunStatusUntil), or unset (NaN) while no
// output is in System Load. Called once a second by the sensor feed.
func farbwerkLoad() float64 {
	fwStatusMu.Lock()
	defer fwStatusMu.Unlock()
	if !fwStatusOn {
		return math.NaN()
	}
	fwStatusEMA = smoothUtil(fwStatusEMA, gpuUtil())
	if busy := fwStatusEMA >= StatusGPUThreshold; busy != fwStatusBusy {
		fwStatusBusy = busy
		log.Printf("farbwerk: System Load %s (gpu %.0f%%)", map[bool]string{true: "busy", false: "idle"}[busy], fwStatusEMA)
	}
	if fwStatusBusy {
		return 100
	}
	return 0
}

// RunFarbwerkSensors feeds the Farbwerk's software sensors (FarbwerkSensors) once a second
// until stop is closed (unset ones too: the Farbwerk takes all four in one report), like aquasuite does (GPUTemp is cached, so nvidia-smi runs at most
// every couple of seconds).
func RunFarbwerkSensors(f *Farbwerk, stop <-chan struct{}) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	failing := false
	for {
		temps := FarbwerkSensors()
		err := f.SetSoftwareSensors(temps)
		if err == nil {
			noteSoftFed(SoftFarbwerk, temps[:])
		}
		if err != nil {
			if !failing {
				log.Printf("farbwerk: software sensors: %v (the Farbwerk may need a USB reset)", err)
			}
			failing = true
		} else {
			if failing {
				log.Printf("farbwerk: software sensors accepted again")
			}
			failing = false
		}
		select {
		case <-stop:
			return
		case <-t.C:
		}
	}
}
