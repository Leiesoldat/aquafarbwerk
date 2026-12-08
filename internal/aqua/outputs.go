package aqua

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// OutputLighting is one output's mode and colors as set on aquapx's own settings page
// (Settings.Lighting). Colors are "#rrggbb".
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
	// Values are the effect's sliders by EffectSetting key ("speed", "color_range", ...).
	Values map[string]int `json:"values,omitempty"`
	// Colors are its colors by EffectColor key ("point", "strip"), "#rrggbb".
	Colors map[string]string `json:"colors,omitempty"`
	// ColorList is its list of colors (EffectDef.ColorList), "#rrggbb".
	ColorList []string `json:"color_list,omitempty"`
	// Limits are Color switch's limits (EffectDef.Limits), in the data source's units: one
	// fewer than ColorList, ascending. Only with a ColorList.
	Limits []int `json:"limits,omitempty"`
	// LimitRange is the bar the limits lie on, [low, high] in the data source's units (aquasuite's
	// editable ends, default 0 and 100). nil: unchanged.
	LimitRange *[2]int `json:"limit_range,omitempty"`
	// Switches are its on/off settings by EffectSwitch key ("fade", ...).
	Switches map[string]bool `json:"switches,omitempty"`
	Reverse  bool            `json:"reverse,omitempty"` // reverse direction
	// Control1By / Control2By: the effect's first / second "control ... by data source"
	// (EffectDef.Controls: Rotating rainbow's speed and brightness, Single color's brightness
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

// ProblemFor describes what is wrong with p for mode on the D5 Next ("" if nothing).
func (p EffectParams) ProblemFor(mode string) string {
	return p.ProblemForOn(mode, D5NextSources)
}

// ProblemForOn is ProblemFor for an output whose effects can follow srcs.
func (p EffectParams) ProblemForOn(mode string, srcs []DataSource) string {
	src, ok := SourceByName(srcs, p.Source)
	lo, hi := SourceBounds(src.Name)
	if !ok {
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
	if len(p.Limits) > 0 || (def.Limits != nil && len(p.ColorList) > 0) {
		switch {
		case def.Limits == nil:
			return fmt.Sprintf("%q has no limits", mode)
		case len(p.Limits) != len(p.ColorList)-1:
			return fmt.Sprintf("%d limits for %d colors (one fewer than the colors)", len(p.Limits), len(p.ColorList))
		}
		for i, v := range p.Limits {
			if v < lo || v > hi || (i > 0 && v < p.Limits[i-1]) {
				return fmt.Sprintf("limits %v (ascending, %d-%d)", p.Limits, lo, hi)
			}
		}
	}
	if r := p.LimitRange; r != nil {
		if def.Limits == nil {
			return fmt.Sprintf("%q has no limits", mode)
		}
		if r[0] < lo || r[1] > hi || r[1] <= r[0] {
			return fmt.Sprintf("limit range %v", *r)
		}
		for _, v := range p.Limits {
			if v < r[0] || v > r[1] {
				return fmt.Sprintf("limit %d outside %d-%d", v, r[0], r[1])
			}
		}
	}
	if len(p.ColorList) > 0 {
		if def.ColorList == nil {
			return fmt.Sprintf("%q has no color list", mode)
		}
		if len(p.ColorList) > def.ColorList.Max || len(p.ColorList) < def.ColorList.Min {
			return fmt.Sprintf("%d colors (%d-%d)", len(p.ColorList), def.ColorList.Min, def.ColorList.Max)
		}
		for _, c := range p.ColorList {
			if _, err := ParseHexColor(c); err != nil {
				return fmt.Sprintf("color list: %v", err)
			}
		}
	}
	for k, c := range p.Colors {
		if _, ok := def.color(k); !ok {
			return fmt.Sprintf("%q has no color %q", mode, k)
		}
		if _, err := ParseHexColor(c); err != nil {
			return fmt.Sprintf("color %s: %v", k, err)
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
		if r.r != nil && (r.r[0] < lo || r.r[1] > hi || r.r[1] <= r.r[0]) {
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
	// aquasuite streams from the PC); mode pickers show them grayed out, so the list matches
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
	// Min / Max bound its ranges and limits: the device keeps them as 16 bits, signed for a
	// source that can go negative (Pressure: the LEAKSHIELD holds the loop below ambient).
	Min int `json:"min"`
	Max int `json:"max"`
}

func sourceInfos(srcs []DataSource) []SourceInfo {
	out := make([]SourceInfo, len(srcs))
	for i, s := range srcs {
		lo, hi := SourceBounds(s.Name)
		out[i] = SourceInfo{s.Name, s.Label, s.Unit, int(s.From), int(s.To), lo, hi}
	}
	return out
}

// SourceBounds is the range of values a source's ranges and limits can take on the device:
// signed 16 bits for Pressure (it reads below zero; written as two's complement), else
// unsigned.
func SourceBounds(name string) (lo, hi int) {
	if name == "pressure" {
		return -32768, 32767
	}
	return 0, 65535
}

// OutputMode is a LightingMode plus what kind of range it uses and which reading it follows,
// so a settings UI can show the right range and live value next to it:
//   - "blend": a Blend mode; range in Settings.Blend[output], source a BlendSources name
//   - "sensor": an on-device sensor mode; range in Settings.Sensor[output], source "water",
//     "pumpspeed" or "pressure"
//   - "temp": a Farbwerk temperature mode; range in Settings.Farbwerk["N"], source "fwsoft1"..
//     "fwsoft4" (software sensors) or "fwsensor1".."fwsensor4" (the Farbwerk's own)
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
		{Key: "hfn", Label: "High Flow Next", Modes: outputModes([]LightingMode{{"static", "Color", 1, 1}, {"status", "System Load", 0, 0}}, nil)},
		{Key: "leakshield", Label: "LEAKSHIELD", Modes: outputModes(LeakshieldLightingModes(), LeakshieldSources),
			Sources: sourceInfos(LeakshieldEffectSources)},
	}
	for n := 1; n <= 4; n++ {
		outs = append(outs, OutputInfo{Key: "fw" + strconv.Itoa(n), Label: "Farbwerk RGB Output " + strconv.Itoa(n),
			Modes: outputModes(FarbwerkLightingModes(), nil)})
	}
	// Effect settings are decoded for the D5 Next's effect blocks; the LEAKSHIELD's block has the
	// same layout (2026-12-04 capture), so the same definitions apply.
	for k := range outs {
		if outs[k].Key == "d5pump" || outs[k].Key == "d5rgbpx" || outs[k].Key == "leakshield" {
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
			om.Desc = "Colors computed by the plugin from " + src.Label
		}
		for _, s := range srcs {
			if strings.HasPrefix(m.Name, s.Name+"-") {
				om.Kind, om.Source = "sensor", s.Name
				om.Desc = "Follows " + s.Label + " on the device"
			}
		}
		switch {
		case fwSoftModes[m.Name] > 0:
			om.Kind, om.Source = "temp", "fwsoft"+strconv.Itoa(fwSoftModes[m.Name])
		case strings.HasPrefix(m.Name, "sensor") && len(m.Name) == 7:
			om.Kind, om.Source = "temp", "fwsensor"+m.Name[6:]
		}
		out = append(out, om)
	}
	return out
}

// modeDescriptions are mode pickers' one-line descriptions: aquasuite's for the D5 Next and
// LEAKSHIELD effects (aquasuite has none for Single color, Rain, Snowfall and Stardust), and
// aquapx's own for the rest.
var modeDescriptions = map[string]string{
	"status":         "Added by aquapx, not in aquasuite: white when idle, orange under GPU load (for troubleshooting)",
	"off":            "LEDs off",
	"rainbow":        "Circulating color change",
	"swipingrainbow": "Continuous color change",
	"breathing":      "Cyclically changing brightness",
	"colorshift":     "Color shift with alternating direction",
	"colorchange":    "Steady color change",
	"blinking":       "Steady blinking with background color",
	"colorsequence":  "Colors fade in sequentially",
	"sequence":       "Colors slide in sequentially",
	"scanner":        "Effect with alternating direction",
	"laser":          "Scrolling block effect",
	"wave":           "Scrolling effect with alternating colors",
	"flame":          "Flame effect",
	"colorswitch":    "Sensor controlled color change",
	"bargraph":       "Sensor controlled bar graph",
	"colorgradient":  "Color gradient",
	"soundbars":      "Level controlled bar graph",
	"soundflash":     "Sound controlled color change",
	"soundslider":    "Sound controlled effects",
	"soundshift":     "Colors are shifted depending on the music",
	"ambientpx":      "Map display content to LEDs",
}

// ParseHexColor parses "#rrggbb" (or "rrggbb").
func ParseHexColor(s string) ([3]byte, error) {
	h := strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(h) != 6 {
		return [3]byte{}, fmt.Errorf("bad color %q (want #rrggbb)", s)
	}
	v, err := strconv.ParseUint(h, 16, 32)
	if err != nil {
		return [3]byte{}, fmt.Errorf("bad color %q (want #rrggbb)", s)
	}
	return [3]byte{byte(v >> 16), byte(v >> 8), byte(v)}, nil
}

// ValidateLighting checks page-set lighting against Outputs: known outputs, a mode the
// output offers, and a color count that mode accepts.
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
			bad = append(bad, fmt.Sprintf("%s: %s takes %d-%d colors, not %d", key, l.Mode, mode.MinColors, mode.MaxColors, n))
			continue
		}
		for _, c := range l.Colors {
			if _, err := ParseHexColor(c); err != nil {
				bad = append(bad, key+": "+err.Error())
			}
		}
		if l.Effect != nil {
			if p := l.Effect.ProblemForOn(l.Mode, EffectSourcesFor(key)); p != "" {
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

// EffectSourcesFor returns the data sources output key's effects can follow.
func EffectSourcesFor(key string) []DataSource {
	if key == "leakshield" {
		return LeakshieldEffectSources
	}
	return D5NextSources
}
