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

// EffectParams are an effect's settings in aquasuite besides its mode (decoded per effect on
// the D5 Next pump ring, see EffectDefs; the RGBpx LED block has the same layout).
type EffectParams struct {
	// Values are the effect's sliders by EffectSetting key ("speed", "colour_range", ...).
	Values map[string]int `json:"values,omitempty"`
	// Colours are its colours by EffectColour key ("point", "strip"), "#rrggbb".
	Colours map[string]string `json:"colours,omitempty"`
	// ColourList is its list of colours (EffectDef.ColourList), "#rrggbb".
	ColourList []string `json:"colour_list,omitempty"`
	// Limits are Colour switch's limits (EffectDef.Limits), in the data source's units: one
	// fewer than ColourList, ascending. Only with a ColourList.
	Limits []int `json:"limits,omitempty"`
	// LimitRange is the bar the limits lie on, [low, high] in the data source's units (aquasuite's
	// editable ends, default 0 and 100). nil: unchanged.
	LimitRange *[2]int `json:"limit_range,omitempty"`
	// Switches are its on/off settings by EffectSwitch key ("fade", ...).
	Switches map[string]bool `json:"switches,omitempty"`
	Reverse  bool            `json:"reverse,omitempty"` // reverse direction
	// Control1By / Control2By: the effect's first / second "control ... by data source"
	// (EffectDef.Controls: Rotating rainbow's speed and brightness, Single colour's brightness
	// and saturation) follows Source from 0 % at [0] to 100 % at [1], in its units. nil: off.
	Control1By *[2]int `json:"control1_by,omitempty"`
	Control2By *[2]int `json:"control2_by,omitempty"`
	// Source is the D5NextSources name the controls follow ("" = water).
	Source string `json:"source,omitempty"`
	// Rising / Falling: aquasuite's Attenuation ("filtering of fluctuating values") for rising
	// and falling source values, 1-100 (defaults 10 and 15). For modes that follow a data source.
	Rising  *int `json:"rising,omitempty"`
	Falling *int `json:"falling,omitempty"`
}

// EffectHasParams reports whether mode's EffectParams can be set (it has an EffectDefs entry).
func EffectHasParams(mode string) bool {
	_, ok := EffectDefs[mode]
	return ok
}

// EffectHasAttenuation reports whether mode follows a data source, so its Attenuation
// (EffectParams.Rising / Falling) applies: effects with a data source, and the sensor modes
// ("<source>-<kind>").
func EffectHasAttenuation(mode string) bool {
	if d, ok := EffectDefs[mode]; ok {
		return d.DataSource || d.Attenuation
	}
	return strings.Contains(mode, "-") && !strings.HasPrefix(mode, "blend-")
}

// ProblemFor describes what is wrong with p for mode ("" if nothing).
func (p EffectParams) ProblemFor(mode string) string {
	if _, ok := D5SourceByName(p.Source); !ok {
		return fmt.Sprintf("source %q", p.Source)
	}
	def := EffectDefs[mode]
	if p.Control2By != nil && def.DataSource && def.Controls[1] == "" {
		return fmt.Sprintf("%q has only one data-source control", mode)
	}
	if p.Reverse && !def.Reverse {
		return fmt.Sprintf("%q's reverse direction isn't decoded", mode)
	}
	for k, v := range p.Values {
		s, ok := def.setting(k)
		if !ok {
			return fmt.Sprintf("%q has no setting %q", mode, k)
		}
		if v < s.Min || v > s.Max {
			return fmt.Sprintf("%s %d (%d-%d)", k, v, s.Min, s.Max)
		}
	}
	for k := range p.Switches {
		if _, ok := def.switchBit(k); !ok {
			return fmt.Sprintf("%q has no switch %q", mode, k)
		}
	}
	if len(p.Limits) > 0 || (def.Limits != nil && len(p.ColourList) > 0) {
		switch {
		case def.Limits == nil:
			return fmt.Sprintf("%q has no limits", mode)
		case len(p.Limits) != len(p.ColourList)-1:
			return fmt.Sprintf("%d limits for %d colours (one fewer than the colours)", len(p.Limits), len(p.ColourList))
		}
		for i, v := range p.Limits {
			if v < 0 || v > 65535 || (i > 0 && v < p.Limits[i-1]) {
				return fmt.Sprintf("limits %v (ascending, 0-65535)", p.Limits)
			}
		}
	}
	if r := p.LimitRange; r != nil {
		if def.Limits == nil {
			return fmt.Sprintf("%q has no limits", mode)
		}
		if r[0] < 0 || r[1] > 65535 || r[1] <= r[0] {
			return fmt.Sprintf("limit range %v", *r)
		}
		for _, v := range p.Limits {
			if v < r[0] || v > r[1] {
				return fmt.Sprintf("limit %d outside %d-%d", v, r[0], r[1])
			}
		}
	}
	if len(p.ColourList) > 0 {
		if def.ColourList == nil {
			return fmt.Sprintf("%q has no colour list", mode)
		}
		if len(p.ColourList) > def.ColourList.Max || len(p.ColourList) < def.ColourList.Min {
			return fmt.Sprintf("%d colours (%d-%d)", len(p.ColourList), def.ColourList.Min, def.ColourList.Max)
		}
		for _, c := range p.ColourList {
			if _, err := ParseHexColour(c); err != nil {
				return fmt.Sprintf("colour list: %v", err)
			}
		}
	}
	for k, c := range p.Colours {
		if _, ok := def.colour(k); !ok {
			return fmt.Sprintf("%q has no colour %q", mode, k)
		}
		if _, err := ParseHexColour(c); err != nil {
			return fmt.Sprintf("colour %s: %v", k, err)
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
	}{{"control1_by", p.Control1By}, {"control2_by", p.Control2By}} {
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
	// Params: the mode's EffectParams can be set (OutputLighting.Effect); Effect lists them.
	Params bool       `json:"params,omitempty"`
	Effect *EffectDef `json:"effect,omitempty"`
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
				if def, ok := EffectDefs[outs[k].Modes[i].Name]; ok {
					def := def
					outs[k].Modes[i].Params, outs[k].Modes[i].Effect = true, &def
				}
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
			if p := l.Effect.ProblemFor(l.Mode); p != "" {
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
