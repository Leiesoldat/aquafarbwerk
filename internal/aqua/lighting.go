package aqua

// LightingMode describes a lighting mode for CoolerControl's UI: how many base colours it
// takes (0 for self-coloured effects like rainbow, 1 for a fixed/base colour).
type LightingMode struct {
	Name      string `json:"name"`
	Label     string `json:"label"`
	MinColors uint32 `json:"min"`
	MaxColors uint32 `json:"max"`
}

// LightingModes is the D5 Next's CoolerControl mode catalogue, in aquasuite's order. Effects
// that take a base colour show a colour picker; self-coloured ones (rainbows, flame, the
// sensor-driven Colour Switch / Bar Graph) use aquasuite's captured palette. The sound effects
// and AMBIENTpx need audio/screen data streamed from the PC, so they're CLI-only (see
// d5HostDriven).
func LightingModes() []LightingMode {
	return []LightingMode{
		{"status", "System Status (match fans)", 0, 0}, // GPU-load driven: white idle / theme-orange busy
		{"off", "Off", 0, 0},
		{"rainbow", "Rotating Rainbow", 0, 0},
		{"swipingrainbow", "Swiping Rainbow", 0, 0},
		{"static", "Single Colour", 1, 1},
		{"breathing", "Breathing", 1, 1},
		{"colorshift", "Colour Shift", 1, 1},
		{"colorchange", "Colour Change", 1, 1},
		{"blinking", "Blinking", 1, 1},
		{"colorsequence", "Colour Sequence", 1, 1},
		{"sequence", "Sequence", 1, 1},
		{"scanner", "Scanner", 1, 1},
		{"laser", "Laser", 1, 1},
		{"wave", "Wave", 1, 1},
		{"flame", "Flame", 0, 0},
		{"rain", "Rain", 1, 1},
		{"snowfall", "Snowfall", 1, 1},
		{"stardust", "Stardust", 1, 1},
		{"colorswitch", "Colour Switch", 0, 0},
		{"bargraph", "Bar Graph", 0, 0},
	}
}

// PumpLightingModes is the pump ring's CoolerControl list: aquasuite's effects. An effect
// follows a sensor through its own data-source settings (the settings window), as in
// aquasuite, so the separate sensor modes (datasource.go) and Blend modes aren't offered on
// the D5 Next any more (decided 2026-12-01; the CLI still has them).
func PumpLightingModes() []LightingMode {
	return LightingModes()
}

// D5RetiredMode reports whether mode is a sensor or Blend mode the D5 Next's outputs no
// longer offer (settings saved with one are dropped, so the output follows CoolerControl).
func D5RetiredMode(mode string) bool {
	if _, ok := BlendModeSource(mode); ok {
		return true
	}
	return DataSourceOfMode(mode, D5NextSources) != ""
}

// ApplyLighting applies a CoolerControl lighting selection (mode + base colour) to the pump.
func (d *D5Next) ApplyLighting(mode string, r, g, b byte) error {
	switch mode {
	case "off":
		return d.Off()
	case "static":
		return d.SetColor(r, g, b)
	default:
		return d.SetEffect(mode, r, g, b)
	}
}

// StripLightingModes is the CoolerControl mode catalogue for the D5 Next's RGB output strip:
// the pump's list without System Status, which only drives the devices' main LEDs.
func StripLightingModes() []LightingMode {
	var ms []LightingMode
	for _, m := range LightingModes() {
		if m.Name != "status" {
			ms = append(ms, m)
		}
	}
	return ms
}

// StripApplyLighting applies a CoolerControl lighting selection to the RGB output strip.
func (d *D5Next) StripApplyLighting(mode string, r, g, b byte) error {
	switch mode {
	case "off":
		return d.StripOff()
	default:
		return d.StripSetEffect(mode, r, g, b)
	}
}

// modeNamesOf returns the modes' names, for error messages.
func modeNamesOf(ms []LightingMode) []string {
	out := make([]string, len(ms))
	for i, m := range ms {
		out[i] = m.Name
	}
	return out
}
