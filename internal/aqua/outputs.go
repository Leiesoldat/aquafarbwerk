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
	// Unavailable are aquasuite modes the output has that aquapx can't offer (they need data
	// aquasuite streams from the PC); mode pickers show them greyed out, so the list matches
	// aquasuite's.
	Unavailable []OutputMode `json:"unavailable,omitempty"`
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
	// Desc is a one-line description for mode pickers (aquasuite's, for its effects).
	Desc string `json:"desc,omitempty"`
}

// Outputs lists every lighting output aquapx drives.
func Outputs() []OutputInfo {
	outs := []OutputInfo{
		{Key: "d5pump", Label: "D5 Next pump ring", Modes: outputModes(PumpLightingModes(), D5NextSources),
			Unavailable: outputModes(D5HostDrivenModes(), nil)},
		{Key: "d5rgbpx", Label: "D5 Next RGBpx LED", Modes: outputModes(StripLightingModes(), D5NextSources),
			Unavailable: outputModes(D5HostDrivenModes(), nil)},
		{Key: "hfn", Label: "High Flow Next", Modes: outputModes([]LightingMode{{"static", "Colour", 1, 1}, {"status", "System Status (match fans)", 0, 0}}, nil)},
		{Key: "leakshield", Label: "LEAKSHIELD", Modes: outputModes(LeakshieldLightingModes(), LeakshieldSources)},
	}
	for n := 1; n <= 4; n++ {
		outs = append(outs, OutputInfo{Key: "fw" + strconv.Itoa(n), Label: "Farbwerk RGB Output " + strconv.Itoa(n),
			Modes: outputModes(FarbwerkLightingModes(), nil)})
	}
	return outs
}

// outputModes adds each mode's kind and source; srcs are the output's on-device sources.
func outputModes(ms []LightingMode, srcs []DataSource) []OutputMode {
	out := make([]OutputMode, 0, len(ms))
	for _, m := range ms {
		om := OutputMode{LightingMode: m, Desc: modeDescriptions[m.Name]}
		if src, ok := BlendModeSource(m.Name); ok {
			om.Kind, om.Source = "blend", src.Name
			om.Desc = "Colours computed by the plugin from " + src.Label
		}
		for _, s := range srcs {
			if strings.HasPrefix(m.Name, s.Name+"-") {
				om.Kind, om.Source = "sensor", s.Name
				om.Desc = "Follows " + s.Label + " on the device"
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

// modeDescriptions are mode pickers' one-line descriptions: aquasuite's for the D5 Next and
// LEAKSHIELD effects (aquasuite has none for Single colour, Rain, Snowfall and Stardust), and
// aquapx's own for the rest.
var modeDescriptions = map[string]string{
	"status":         "White when idle, orange under GPU load, like the fans",
	"off":            "LEDs off",
	"rainbow":        "Circulating colour change",
	"swipingrainbow": "Continuous colour change",
	"breathing":      "Cyclically changing brightness",
	"colorshift":     "Colour shift with alternating direction",
	"colorchange":    "Steady colour change",
	"blinking":       "Steady blinking with background colour",
	"colorsequence":  "Colours fade in sequentially",
	"sequence":       "Colours slide in sequentially",
	"scanner":        "Effect with alternating direction",
	"laser":          "Scrolling block effect",
	"wave":           "Scrolling effect with alternating colours",
	"flame":          "Flame effect",
	"colorswitch":    "Sensor controlled colour change",
	"bargraph":       "Sensor controlled bar graph",
	"colorgradient":  "Colour gradient",
	"soundbars":      "Level controlled bar graph",
	"soundflash":     "Sound controlled colour change",
	"soundslider":    "Sound controlled effects",
	"soundshift":     "Colours are shifted depending on the music",
	"ambientpx":      "Map display content to LEDs",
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
