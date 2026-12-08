package aqua

// Selectable software sensors: what the plugin feeds into the D5 Next's eight and the
// Farbwerk's four software sensors (aquasuite fills them from the PC on Windows). Each sensor
// is assigned a source in Settings.SoftSensors: the CPU or GPU temperature (as the Blend modes
// read them; the GPU through nvidia-smi, which isn't in hwmon), or any temperature the kernel
// lists in hwmon. Sources are named by an ID that stays the same across reboots:
//
//	"cputemp", "gputemp"
//	"hwmon:<chip>@<device>:<tempN>"  e.g. "hwmon:nvme@nvme0:temp1", "hwmon:k10temp@0000:00:18.3:temp1"
//
// where <device> is the hwmon device's parent (the hwmonN numbers can change between boots).

import (
	"log"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Software sensor devices (Settings.SoftSensors keys) and how many sensors each has.
const (
	SoftD5Next   = "d5next"
	SoftFarbwerk = "farbwerk"
)

// SoftSensorCount is the number of software sensors of each device.
var SoftSensorCount = map[string]int{SoftD5Next: D5SoftSensors, SoftFarbwerk: 4}

// SoftSensorDefaults are the sources a device's software sensors get when the settings don't
// say: the Farbwerk's 1 and 2 carry the CPU and GPU temperature, as before they were
// selectable (its "Software Sensor 1/2" modes were "CPU / GPU Temperature").
var SoftSensorDefaults = map[string][]string{
	SoftD5Next:   make([]string, D5SoftSensors),
	SoftFarbwerk: {"cputemp", "gputemp", "", ""},
}

// SoftSource is a reading a software sensor can be fed from.
type SoftSource struct {
	ID    string   `json:"id"`
	Label string   `json:"label"`
	Value *float64 `json:"value"` // °C, nil when it has no reading
}

// SoftSourceName is a source's ID and name, without its reading.
type SoftSourceName struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// SoftSourceNames lists SoftSensorSources without their readings.
func SoftSourceNames() []SoftSourceName {
	out := []SoftSourceName{{"cputemp", "CPU temperature"}, {"gputemp", "GPU temperature"}}
	for _, h := range hwmonTemps(false) {
		out = append(out, SoftSourceName{h.id, h.label})
	}
	return out
}

// softHwmon is one hwmon temperature.
type softHwmon struct {
	id, label, input string
}

var (
	softHwmonMu  sync.Mutex
	softHwmonAt  time.Time
	softHwmonAll []softHwmon
	softHwmonTTL = 30 * time.Second
)

// hwmonTemps lists every hwmon temperature input (cached for softHwmonTTL), skipping the
// software sensors the kernel shows back ("Virtual sensor N" of the D5 Next and the like):
// feeding a software sensor from one would loop.
func hwmonTemps(fresh bool) []softHwmon {
	softHwmonMu.Lock()
	defer softHwmonMu.Unlock()
	if !fresh && softHwmonAll != nil && time.Since(softHwmonAt) < softHwmonTTL {
		return softHwmonAll
	}
	type chipDir struct{ dir, chip, dev string }
	var chips []chipDir
	count := map[string]int{}
	dirs, _ := filepath.Glob(filepath.Join(hwmonRoot, "hwmon*"))
	for _, d := range dirs {
		n, err := os.ReadFile(filepath.Join(d, "name"))
		if err != nil {
			continue
		}
		chip := strings.TrimSpace(string(n))
		dev := ""
		if p, err := filepath.EvalSymlinks(filepath.Join(d, "device")); err == nil {
			dev = filepath.Base(p)
		}
		chips = append(chips, chipDir{d, chip, dev})
		count[chip]++
	}
	var out []softHwmon
	for _, c := range chips {
		inputs, _ := filepath.Glob(filepath.Join(c.dir, "temp*_input"))
		for _, in := range inputs {
			temp := strings.TrimSuffix(filepath.Base(in), "_input")
			label := temp
			if b, err := os.ReadFile(filepath.Join(c.dir, temp+"_label")); err == nil {
				label = strings.TrimSpace(string(b))
			}
			if strings.HasPrefix(strings.ToLower(label), "virtual sensor") {
				continue
			}
			name := c.chip + " " + label
			if count[c.chip] > 1 && c.dev != "" {
				name = c.chip + " (" + c.dev + ") " + label
			}
			out = append(out, softHwmon{"hwmon:" + c.chip + "@" + c.dev + ":" + temp, name, in})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].label < out[j].label })
	softHwmonAll, softHwmonAt = out, time.Now()
	return out
}

func readMilli(path string) float64 {
	b, err := os.ReadFile(path)
	if err != nil {
		return math.NaN()
	}
	v, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		return math.NaN()
	}
	return float64(v) / 1000
}

// SoftSensorSources lists the sources a software sensor can be fed from, with their current
// readings: CPU and GPU temperature first, then every hwmon temperature by name.
func SoftSensorSources() []SoftSource {
	val := func(v float64) *float64 {
		if math.IsNaN(v) {
			return nil
		}
		v = math.Round(v*10) / 10
		return &v
	}
	out := []SoftSource{
		{"cputemp", "CPU temperature", val(CPUTemp())},
		{"gputemp", "GPU temperature", val(GPUTemp())},
	}
	for _, h := range hwmonTemps(false) {
		out = append(out, SoftSource{h.id, h.label, val(readMilli(h.input))})
	}
	return out
}

// SoftSourceLabel is a source ID's name for the settings UIs ("" for none, the ID itself if
// that sensor isn't there now).
func SoftSourceLabel(id string) string {
	switch id {
	case "":
		return ""
	case "cputemp":
		return "CPU temperature"
	case "gputemp":
		return "GPU temperature"
	}
	for _, h := range hwmonTemps(false) {
		if h.id == id {
			return h.label
		}
	}
	return id
}

// SoftSourceValue reads source id (°C), or NaN: no source, or it has no reading now.
func SoftSourceValue(id string) float64 {
	switch id {
	case "":
		return math.NaN()
	case "cputemp":
		return CPUTemp()
	case "gputemp":
		return GPUTemp()
	}
	for _, fresh := range []bool{false, true} { // a sensor that just appeared: list again
		for _, h := range hwmonTemps(fresh) {
			if h.id == id {
				return readMilli(h.input)
			}
		}
	}
	return math.NaN()
}

// ValidSoftSource reports whether id has the form of a source ID (it may not be there now).
func ValidSoftSource(id string) bool {
	switch id {
	case "", "cputemp", "gputemp":
		return true
	}
	rest, ok := strings.CutPrefix(id, "hwmon:")
	if !ok {
		return false
	}
	i := strings.LastIndex(rest, ":temp")
	return i > 0 && strings.Contains(rest[:i], "@")
}

var (
	softCfgMu sync.Mutex
	softCfg   map[string][]string
)

// SetSoftSensorConfig takes the settings' software sensor sources (Settings.SoftSensors); the
// feeds use them from their next second on.
func SetSoftSensorConfig(m map[string][]string) {
	softCfgMu.Lock()
	defer softCfgMu.Unlock()
	softCfg = m
}

// SoftSensorConfig is the source of each of a device's software sensors: the settings', with
// the defaults where they say nothing.
func SoftSensorConfig(device string) []string {
	softCfgMu.Lock()
	defer softCfgMu.Unlock()
	out := append([]string(nil), SoftSensorDefaults[device]...)
	if ids, ok := softCfg[device]; ok {
		for i := range out {
			out[i] = ""
			if i < len(ids) {
				out[i] = ids[i]
			}
		}
	}
	return out
}

var (
	softFedMu sync.Mutex
	softFed   = map[string][]float64{}
)

func noteSoftFed(device string, temps []float64) {
	softFedMu.Lock()
	defer softFedMu.Unlock()
	softFed[device] = append([]float64(nil), temps...)
}

// SoftSensorsFed is what the plugin last fed a device's software sensors (NaN = unset), or
// nil if it hasn't fed them.
func SoftSensorsFed(device string) []float64 {
	softFedMu.Lock()
	defer softFedMu.Unlock()
	return append([]float64(nil), softFed[device]...)
}

// D5SoftSensorValues are the temperatures to feed the D5 Next's software sensors now, and
// whether any sensor has a source.
func D5SoftSensorValues() ([D5SoftSensors]float64, bool) {
	var temps [D5SoftSensors]float64
	used := false
	for i, id := range SoftSensorConfig(SoftD5Next) {
		temps[i] = SoftSourceValue(id)
		used = used || id != ""
	}
	return temps, used
}

// RunD5SoftSensors feeds the D5 Next's software sensors once a second, as aquasuite does,
// while any of them has a source (the D5 Next keeps a value about 15 seconds). When the last
// source is removed it sends them unset once, so they clear at once. Runs until stop closes.
func RunD5SoftSensors(stop <-chan struct{}) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	feeding, failing := false, false
	for {
		temps, used := D5SoftSensorValues()
		if used || feeding {
			if _, err := usbNode(d5nVID, d5nPID); err == nil {
				err := D5SetSoftwareSensors(temps)
				switch {
				case err != nil && !failing:
					log.Printf("d5next: software sensors: %v", err)
				case err == nil && failing:
					log.Printf("d5next: software sensors accepted again")
				case err == nil && used && !feeding:
					log.Printf("d5next: feeding software sensors")
				case err == nil && !used:
					log.Printf("d5next: software sensors cleared")
				}
				failing = err != nil
				if err == nil {
					feeding = used
					noteSoftFed(SoftD5Next, temps[:])
				}
			}
		}
		select {
		case <-stop:
			return
		case <-t.C:
		}
	}
}
