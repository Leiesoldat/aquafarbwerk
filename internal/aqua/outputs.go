package aqua

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// OutputLighting is one output's mode and colours as set on aquapx's own settings page
// (Settings.Lighting). Colours are "#rrggbb".
type OutputLighting struct {
	Mode   string   `json:"mode"`
	Colors []string `json:"colors,omitempty"`
	// Off turns the output off (its "off" mode) while keeping Mode and Colors for when it's
	// turned back on: the settings window's "Strips" switch.
	Off bool `json:"off,omitempty"`
}

// OutputInfo describes one lighting output for the settings page and window: its key in
// Settings.Lighting, a label, and the modes it offers (the same as in CoolerControl).
type OutputInfo struct {
	Key   string       `json:"key"`
	Label string       `json:"label"`
	Modes []OutputMode `json:"modes"`
}

// OutputMode is a LightingMode plus what kind of range it uses and which reading it follows,
// so a settings UI can show the right range and live value next to it:
//   - "blend": a Blend mode; range in Settings.Blend[output], source a BlendSources name
//   - "sensor": an on-device sensor mode; range in Settings.Sensor[output], source "water",
//     "pumpspeed" or "pressure"
//   - "temp": a Farbwerk temperature mode; range in Settings.Farbwerk["N"], source "cputemp",
//     "gputemp" or "fwsensor1".."fwsensor4"
//
// Kind and Source are empty for modes without a range.
type OutputMode struct {
	LightingMode
	Kind   string `json:"kind,omitempty"`
	Source string `json:"source,omitempty"`
}

// Outputs lists every lighting output aquapx drives.
func Outputs() []OutputInfo {
	outs := []OutputInfo{
		{"d5pump", "D5 Next pump ring", outputModes(PumpLightingModes(), D5NextSources)},
		{"d5rgbpx", "D5 Next RGBpx LED", outputModes(StripLightingModes(), D5NextSources)},
		{"hfn", "High Flow Next", outputModes([]LightingMode{{"static", "Colour", 1, 1}, {"status", "System Status (match fans)", 0, 0}}, nil)},
		{"leakshield", "LEAKSHIELD", outputModes(LeakshieldLightingModes(), LeakshieldSources)},
	}
	for n := 1; n <= 4; n++ {
		outs = append(outs, OutputInfo{"fw" + strconv.Itoa(n), "Farbwerk RGB Output " + strconv.Itoa(n), outputModes(FarbwerkLightingModes(), nil)})
	}
	return outs
}

// outputModes adds each mode's kind and source; srcs are the output's on-device sources.
func outputModes(ms []LightingMode, srcs []DataSource) []OutputMode {
	out := make([]OutputMode, 0, len(ms))
	for _, m := range ms {
		om := OutputMode{LightingMode: m}
		if src, ok := BlendModeSource(m.Name); ok {
			om.Kind, om.Source = "blend", src.Name
		}
		for _, s := range srcs {
			if strings.HasPrefix(m.Name, s.Name+"-") {
				om.Kind, om.Source = "sensor", s.Name
			}
		}
		switch {
		case m.Name == "cputemp" || m.Name == "gputemp":
			om.Kind, om.Source = "temp", m.Name
		case strings.HasPrefix(m.Name, "sensor") && len(m.Name) == 7:
			om.Kind, om.Source = "temp", "fwsensor"+m.Name[6:]
		}
		out = append(out, om)
	}
	return out
}

// ParseHexColour parses "#rrggbb" (or "rrggbb").
func ParseHexColour(s string) ([3]byte, error) {
	h := strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(h) != 6 {
		return [3]byte{}, fmt.Errorf("bad colour %q (want #rrggbb)", s)
	}
	v, err := strconv.ParseUint(h, 16, 32)
	if err != nil {
		return [3]byte{}, fmt.Errorf("bad colour %q (want #rrggbb)", s)
	}
	return [3]byte{byte(v >> 16), byte(v >> 8), byte(v)}, nil
}

// ValidateLighting checks page-set lighting against Outputs: known outputs, a mode the
// output offers, and a colour count that mode accepts.
func ValidateLighting(m map[string]OutputLighting) error {
	byKey := map[string]OutputInfo{}
	for _, o := range Outputs() {
		byKey[o.Key] = o
	}
	var bad []string
	for key, l := range m {
		o, ok := byKey[key]
		if !ok {
			bad = append(bad, key+": unknown output")
			continue
		}
		var mode *OutputMode
		for i := range o.Modes {
			if o.Modes[i].Name == l.Mode {
				mode = &o.Modes[i]
			}
		}
		if mode == nil {
			bad = append(bad, fmt.Sprintf("%s: unknown mode %q", key, l.Mode))
			continue
		}
		if n := uint32(len(l.Colors)); n < mode.MinColors || n > mode.MaxColors {
			bad = append(bad, fmt.Sprintf("%s: %s takes %d-%d colours, not %d", key, l.Mode, mode.MinColors, mode.MaxColors, n))
			continue
		}
		for _, c := range l.Colors {
			if _, err := ParseHexColour(c); err != nil {
				bad = append(bad, key+": "+err.Error())
			}
		}
	}
	if len(bad) > 0 {
		sort.Strings(bad)
		return fmt.Errorf("bad lighting: %s", strings.Join(bad, "; "))
	}
	return nil
}
