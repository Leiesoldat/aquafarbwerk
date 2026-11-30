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
	// Effect holds the effect's own settings, for modes EffectHasParams lists on the D5 Next
	// outputs; nil leaves aquasuite's defaults.
	Effect *EffectParams `json:"effect,omitempty"`
}

// EffectParams are an effect's settings in aquasuite besides its colours (decoded for Rotating
// rainbow on the D5 Next pump ring; the RGBpx LED block has the same layout).
type EffectParams struct {
	Speed       *int `json:"speed,omitempty"`        // 0-100
	ColourRange *int `json:"colour_range,omitempty"` // 0-100
	Reverse     bool `json:"reverse,omitempty"`      // reverse direction
	// SpeedBy / BrightnessBy: the speed / brightness follow Source from 0 % at [0] to 100 %
	// at [1], in its units. nil: off.
	SpeedBy      *[2]int `json:"speed_by,omitempty"`
	BrightnessBy *[2]int `json:"brightness_by,omitempty"`
	// Source is the D5NextSources name SpeedBy and BrightnessBy follow ("" = water).
	Source string `json:"source,omitempty"`
	// Rising / Falling: aquasuite's Attenuation ("filtering of fluctuating values") for rising
	// and falling source values, 1-100 (defaults 10 and 15). For modes that follow a data source.
	Rising  *int `json:"rising,omitempty"`
	Falling *int `json:"falling,omitempty"`
}

// effectParamModes are the effects whose EffectParams are decoded.
var effectParamModes = map[string]bool{"rainbow": true}

// EffectHasParams reports whether mode's EffectParams can be set (all of them).
func EffectHasParams(mode string) bool { return effectParamModes[mode] }

// EffectHasAttenuation reports whether mode follows a data source, so its Attenuation
// (EffectParams.Rising / Falling) applies: the effects with settings, and the sensor modes
// ("<source>-<kind>").
func EffectHasAttenuation(mode string) bool {
	return effectParamModes[mode] || strings.Contains(mode, "-") && !strings.HasPrefix(mode, "blend-")
}

// Problem describes what is wrong with p ("" if nothing).
func (p EffectParams) Problem() string {
	if _, ok := D5SourceByName(p.Source); !ok {
		return fmt.Sprintf("source %q", p.Source)
	}
	for _, v := range []struct {
		name string
		v    *int
	}{{"speed", p.Speed}, {"colour_range", p.ColourRange}} {
		if v.v != nil && (*v.v < 0 || *v.v > 100) {
			return fmt.Sprintf("%s %d (0-100)", v.name, *v.v)
		}
	}
	for _, v := range []struct {
		name string
		v    *int
	}{{"rising", p.Rising}, {"falling", p.Falling}} {
		if v.v != nil && (*v.v < 1 || *v.v > 100) {
			return fmt.Sprintf("%s %d (1-100)", v.name, *v.v)
		}
	}
	for _, r := range []struct {
		name string
		r    *[2]int
	}{{"speed_by", p.SpeedBy}, {"brightness_by", p.BrightnessBy}} {
		if r.r != nil && (r.r[0] < 0 || r.r[1] > 65535 || r.r[1] <= r.r[0]) {
			return fmt.Sprintf("%s range %v", r.name, *r.r)
		}
	}
	return ""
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
	// Sources are the data sources the effect settings' "by data source" controls can follow
	// (EffectParams.Source), with aquasuite's default range for each.
	Sources []SourceInfo `json:"sources,omitempty"`
}

// SourceInfo describes a data source for a settings UI.
type SourceInfo struct {
	Name  string `json:"name"`
	Label string `json:"label"`
	Unit  string `json:"unit"`
	From  int    `json:"from"`
	To    int    `json:"to"`
}

func sourceInfos(srcs []DataSource) []SourceInfo {
	out := make([]SourceInfo, len(srcs))
	for i, s := range srcs {
		out[i] = SourceInfo{s.Name, s.Label, s.Unit, int(s.From), int(s.To)}
	}
	return out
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
	// Params: the mode's EffectParams can be set (OutputLighting.Effect).
	Params bool `json:"params,omitempty"`
	// Attenuation: the mode follows a data source, so EffectParams' Rising / Falling apply.
	Attenuation bool `json:"attenuation,omitempty"`
}

// Outputs lists every lighting output aquapx drives.
func Outputs() []OutputInfo {
	outs := []OutputInfo{
		{Key: "d5pump", Label: "D5 Next pump ring", Modes: outputModes(PumpLightingModes(), D5NextSources),
			Unavailable: outputModes(D5HostDrivenModes(), nil), Sources: sourceInfos(D5NextSources)},
		{Key: "d5rgbpx", Label: "D5 Next RGBpx LED", Modes: outputModes(StripLightingModes(), D5NextSources),
			Unavailable: outputModes(D5HostDrivenModes(), nil), Sources: sourceInfos(D5NextSources)},
		{Key: "hfn", Label: "High Flow Next", Modes: outputModes([]LightingMode{{"static", "Colour", 1, 1}, {"status", "System Status (match fans)", 0, 0}}, nil)},
		{Key: "leakshield", Label: "LEAKSHIELD", Modes: outputModes(LeakshieldLightingModes(), LeakshieldSources)},
	}
	for n := 1; n <= 4; n++ {
		outs = append(outs, OutputInfo{Key: "fw" + strconv.Itoa(n), Label: "Farbwerk RGB Output " + strconv.Itoa(n),
			Modes: outputModes(FarbwerkLightingModes(), nil)})
	}
	// Effect settings are decoded for the D5 Next's effect blocks.
	for k := range outs {
		if outs[k].Key == "d5pump" || outs[k].Key == "d5rgbpx" {
			for i := range outs[k].Modes {
				outs[k].Modes[i].Params = EffectHasParams(outs[k].Modes[i].Name)
				outs[k].Modes[i].Attenuation = EffectHasAttenuation(outs[k].Modes[i].Name)
			}
		}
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
		if l.Effect != nil {
			if p := l.Effect.Problem(); p != "" {
				bad = append(bad, key+": effect "+p)
			}
		}
	}
	if len(bad) > 0 {
		sort.Strings(bad)
		return fmt.Errorf("bad lighting: %s", strings.Join(bad, "; "))
	}
	return nil
}
