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
}

// OutputInfo describes one lighting output for the settings page: its key in
// Settings.Lighting, a label, and the modes it offers (the same as in CoolerControl).
type OutputInfo struct {
	Key   string         `json:"key"`
	Label string         `json:"label"`
	Modes []LightingMode `json:"modes"`
}

// Outputs lists every lighting output aquapx drives.
func Outputs() []OutputInfo {
	outs := []OutputInfo{
		{"d5pump", "D5 Next pump ring", PumpLightingModes()},
		{"d5rgbpx", "D5 Next RGBpx LED", StripLightingModes()},
		{"hfn", "High Flow Next", []LightingMode{{"static", "Colour", 1, 1}, {"status", "System Status (match fans)", 0, 0}}},
		{"leakshield", "LEAKSHIELD", LeakshieldLightingModes()},
	}
	for n := 1; n <= 4; n++ {
		outs = append(outs, OutputInfo{"fw" + strconv.Itoa(n), "Farbwerk RGB Output " + strconv.Itoa(n), FarbwerkLightingModes()})
	}
	return outs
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
		var mode *LightingMode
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
