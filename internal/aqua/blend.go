package aqua

// Blend modes: the plugin reads a sensor about once a second and sets the output to a colour
// mixed from 2-4 colours spread evenly across a range, e.g. blue at 1500 rpm, green at 2667,
// orange at 3833 and red at 5000, so 2900 rpm shows a green-orange mix leaning green. The
// on-device effects can't do this (Colour Switch steps between colours at its limits), so the
// colour is computed here and written as a Single Colour without saving it to the device's
// EEPROM, like the System Status mode. It runs only while the plugin does.

import (
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// BlendSource is a value a blend mode can follow.
type BlendSource struct {
	Name, Label, Unit string
	From, To          float64 // default range
	Read              func() float64
}

// BlendSources lists every source, for every blend-capable output. Water temperature and pump
// speed come from the D5 Next's kernel driver (the LEAKSHIELD's driver doesn't expose pump
// speed); pressure from the LEAKSHIELD's.
var BlendSources = []BlendSource{
	{"cputemp", "CPU Temp", "°C", 30, 80, CPUTemp},
	{"gputemp", "GPU Temp", "°C", 30, 80, GPUTemp},
	{"water", "Water Temp", "°C", 20, 40, func() float64 { return hwmonLabelled("d5next", "temp", "coolant", 1000) }},
	{"pumpspeed", "Pump Speed", "rpm", 1500, 5000, func() float64 { return hwmonLabelled("d5next", "fan", "pump", 1) }},
	// The LEAKSHIELD driver reports pressure in thousandths of a mbar (raw 9500 = 9.5 mbar,
	// checked against the user's loop).
	{"pressure", "Pressure", "mbar", 0, 20, func() float64 { return hwmonLabelled("leakshield", "", "pressure", 1000) }},
}

// BlendSourceByName finds a source.
func BlendSourceByName(name string) (BlendSource, bool) {
	for _, s := range BlendSources {
		if s.Name == name {
			return s, true
		}
	}
	return BlendSource{}, false
}

// hwmonPercent reads a chip's PWM file (0-255, e.g. "pwm1") as a percentage.
func hwmonPercent(chip, file string) float64 {
	dirs, _ := filepath.Glob(filepath.Join(hwmonRoot, "hwmon*"))
	for _, d := range dirs {
		n, err := os.ReadFile(filepath.Join(d, "name"))
		if err != nil || !strings.Contains(strings.ToLower(string(n)), chip) {
			continue
		}
		v, err := os.ReadFile(filepath.Join(d, file))
		if err != nil {
			continue
		}
		if x, err := strconv.ParseFloat(strings.TrimSpace(string(v)), 64); err == nil {
			return math.Round(x/255*1000) / 10
		}
	}
	return math.NaN()
}

// hwmonLabelled reads the first <kind>*_input of the hwmon chip whose name contains chip and
// whose label contains label (both case-insensitive), divided by div. kind "" matches any.
// NaN if not found.
func hwmonLabelled(chip, kind, label string, div float64) float64 {
	dirs, _ := filepath.Glob(filepath.Join(hwmonRoot, "hwmon*"))
	for _, d := range dirs {
		n, err := os.ReadFile(filepath.Join(d, "name"))
		if err != nil || !strings.Contains(strings.ToLower(string(n)), chip) {
			continue
		}
		labels, _ := filepath.Glob(filepath.Join(d, kind+"*_label"))
		for _, l := range labels {
			b, err := os.ReadFile(l)
			if err != nil || !strings.Contains(strings.ToLower(string(b)), label) {
				continue
			}
			v, err := os.ReadFile(strings.TrimSuffix(l, "_label") + "_input")
			if err != nil {
				continue
			}
			x, err := strconv.ParseFloat(strings.TrimSpace(string(v)), 64)
			if err != nil {
				continue
			}
			return x / div
		}
	}
	return math.NaN()
}

// BlendColour mixes cs (low end first) for value v in [from, to]: the colours sit evenly
// across the range and v gets a linear mix of its two neighbours. Outside the range it clamps.
func BlendColour(cs [][3]byte, from, to, v float64) [3]byte {
	if len(cs) == 0 {
		return [3]byte{}
	}
	if len(cs) == 1 || to <= from {
		return cs[0]
	}
	p := (v - from) / (to - from)
	p = math.Max(0, math.Min(1, p))
	x := p * float64(len(cs)-1)
	i := int(x)
	if i >= len(cs)-1 {
		return cs[len(cs)-1]
	}
	t := x - float64(i)
	var out [3]byte
	for k := 0; k < 3; k++ {
		out[k] = byte(math.Round(float64(cs[i][k])*(1-t) + float64(cs[i+1][k])*t))
	}
	return out
}

// Blend ranges per output ("leakshield", "d5pump", "d5rgbpx") are kept in the plugin's
// settings file (see Settings), shared by CoolerControl's plugin page, the plugin and the CLI:
// CoolerControl's lighting settings send only the mode and colours.

// BlendStatePath is the settings file holding the Blend ranges.
func BlendStatePath() string { return SettingsPath() }

// LoadBlendRanges returns the user ranges per output ("leakshield", "d5pump", "d5rgbpx").
func LoadBlendRanges(path string) map[string][2]float64 {
	s, err := LoadSettings(path)
	if err != nil || s.Blend == nil {
		return map[string][2]float64{}
	}
	return s.Blend
}

// SetBlendRange stores output's range (in its source's units).
func SetBlendRange(path, output string, from, to float64) error {
	if from < 0 || to <= from {
		return fmt.Errorf("bad range %g-%g (need 0 <= from < to)", from, to)
	}
	if _, ok := blendOutputs[output]; !ok {
		return fmt.Errorf("unknown output %q (have leakshield, d5pump, d5rgbpx)", output)
	}
	return UpdateSettings(path, func(s *Settings) error {
		s.Blend = setRange(s.Blend, output, from, to)
		return nil
	})
}

var blendOutputs = map[string]bool{"leakshield": true, "d5pump": true, "d5rgbpx": true}

// BlendLightingModes are the blend modes offered on each blend-capable output: one per
// source, 2-4 colours (low end first).
func BlendLightingModes() []LightingMode {
	var ms []LightingMode
	for _, s := range BlendSources {
		ms = append(ms, LightingMode{"blend-" + s.Name, "Blend: " + s.Label, 2, 4})
	}
	return ms
}

// BlendModeSource returns the source of a "blend-<source>" mode name.
func BlendModeSource(mode string) (BlendSource, bool) {
	if !strings.HasPrefix(mode, "blend-") {
		return BlendSource{}, false
	}
	return BlendSourceByName(strings.TrimPrefix(mode, "blend-"))
}

// blendChanged reports whether two colours differ enough to be worth a write.
func blendChanged(a, b [3]byte) bool {
	for k := 0; k < 3; k++ {
		if d := int(a[k]) - int(b[k]); d > 2 || d < -2 {
			return true
		}
	}
	return false
}

// RunBlend drives set from src until stop closes: every interval it reads the source,
// smooths it, mixes cs across the output's range (re-read from rangesPath each time, so
// `aquapx blend range` takes effect live) and writes the colour when it visibly changes.
func RunBlend(stop <-chan struct{}, output string, src BlendSource, cs [][3]byte, rangesPath string,
	interval time.Duration, set func(r, g, b byte) error) {
	var last [3]byte
	first, failing, warned := true, false, false
	ema := math.NaN()
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		if v := src.Read(); !math.IsNaN(v) {
			if math.IsNaN(ema) {
				ema = v
			} else {
				ema = 0.6*ema + 0.4*v
			}
			from, to := src.From, src.To
			if r, ok := LoadBlendRanges(rangesPath)[output]; ok && r[1] > r[0] {
				from, to = r[0], r[1]
			}
			c := BlendColour(cs, from, to, ema)
			if first || blendChanged(c, last) {
				if err := set(c[0], c[1], c[2]); err != nil {
					if !failing {
						log.Printf("blend %s: %v", output, err)
					}
					failing = true
				} else {
					last, first, failing = c, false, false
				}
			}
		} else if !warned {
			log.Printf("blend %s: no reading for %s (sensor not found)", output, src.Name)
			warned = true
		}
		select {
		case <-stop:
			return
		case <-t.C:
		}
	}
}
