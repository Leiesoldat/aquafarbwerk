package aqua

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync"
)

// Settings is the plugin's config.json in the plugin directory: the file CoolerControl's plugin
// page saves (savePluginConfig in cc-plugin-lib.js) and the CLI updates. Ranges are
// [from, to] pairs:
//
//   - Blend: plugin-computed Blend ranges per output ("leakshield", "d5pump", "d5rgbpx"), in
//     the unit of the output's Blend source (°C, rpm or mbar).
//   - Sensor: on-device sensor-mode ranges per output (same keys), whole units of the
//     device's sensor (D5 Next: water °C; LEAKSHIELD: rpm or mbar).
//   - Farbwerk: temperature range per output "1".."4", °C.
//
// Blend ranges are read live by the Blend loops. Sensor and Farbwerk ranges live on the
// devices: the plugin writes a changed range to its device (see the service package) and fills
// in the devices' current ranges where the file has none, so the page always shows them.
type Settings struct {
	Blend    map[string][2]float64 `json:"blend,omitempty"`
	Sensor   map[string][2]float64 `json:"sensor,omitempty"`
	Farbwerk map[string][2]float64 `json:"farbwerk,omitempty"`
	// SensorSource: the data source (a D5NextSources / LeakshieldSources name) each Sensor
	// range belongs to. When an output switches source, its range is the device's (aquasuite's
	// default for the new source) rather than the old source's, which is in other units.
	SensorSource map[string]string `json:"sensor_source,omitempty"`
	// FarbwerkOptions: per Farbwerk output ("1".."4"), its strip type and fading effect. Like
	// the ranges, the plugin fills in the device's current values and writes changes.
	FarbwerkOptions map[string]FarbwerkOutputOptions `json:"farbwerk_options,omitempty"`
	// Lighting holds the outputs whose mode and colors are set on aquapx's settings page
	// (see OutputLighting and Outputs). The plugin applies them and ignores CoolerControl's
	// lighting setting for those outputs; outputs not listed follow CoolerControl as usual.
	Lighting map[string]OutputLighting `json:"lighting,omitempty"`
	// D5Brightness is the D5 Next's master brightness (0-100 %; it dims the pump ring and the
	// RGBpx LEDs) when set in the settings window. While set, the plugin ignores CoolerControl's
	// "D5 Next Brightness" channel.
	D5Brightness *int `json:"d5_brightness,omitempty"`
	// D5StripsOff is aquasuite's Strips switch, off: the D5 Next's LEDs off (the pump ring dark,
	// the RGBpx header on its fallback color), the effects and colors kept. Set in the
	// settings window, under the RGBpx LED tab with the brightness.
	D5StripsOff bool `json:"d5_strips_off,omitempty"`
	// LSStrips and LSBrightness are the LEAKSHIELD's Strips switch (true = on) and brightness
	// (0-100 %), set in the settings window under the LEAKSHIELD tab; left unset (nil), the
	// plugin doesn't touch them and the window shows the LEAKSHIELD's own values.
	LSStrips     *bool `json:"ls_strips,omitempty"`
	LSBrightness *int  `json:"ls_brightness,omitempty"`
	// SoftSensors is the source of each software sensor the plugin feeds, per device
	// ("d5next": 8, "farbwerk": 4): SoftSensorSources IDs, "" = unset. A device not listed
	// uses SoftSensorDefaults.
	SoftSensors map[string][]string `json:"soft_sensors,omitempty"`
	// SoftSourcesAvailable lists the sources a software sensor can be fed from, for the
	// plugin page (it can't ask the plugin); written by the plugin when the list changes.
	SoftSourcesAvailable []SoftSourceName `json:"soft_sources_available,omitempty"`
	// OpenWindow is set (to the time, in ms since 1970) by the plugin page's "Open settings
	// window" button: the plugin then opens the Qt settings window in the desktop session and
	// clears it. Only a fixed program is started; this field can't choose what runs.
	OpenWindow int64 `json:"open_window,omitempty"`
	// USBReset is set by the plugin page's "Reset USB" buttons: the plugin resets that device
	// (a USBDevices key), records the outcome in USBResetResult and clears the request.
	USBReset *USBResetRequest `json:"usb_reset,omitempty"`
	// USBResetResult is the outcome of the last USB reset the page asked for.
	USBResetResult *USBResetResult `json:"usb_reset_result,omitempty"`
	// WindowResult is how the last "Open settings window" request went, for the plugin page.
	WindowResult *WindowResult `json:"window_result,omitempty"`
	// LogRequest is set (to the time, in ms since 1970) by the plugin page's "Plugin log"
	// section: the plugin answers in LogResult with its recent log lines and clears it.
	LogRequest int64 `json:"log_request,omitempty"`
	// LogResult is the plugin's answer to the last LogRequest.
	LogResult *LogResult `json:"log_result,omitempty"`
}

// WindowResult is how the plugin page's "Open settings window" request made at At went: the
// program started, other copies of the window found (only one should be kept), or an error.
type WindowResult struct {
	At      int64    `json:"at"`
	Program string   `json:"program,omitempty"`
	Others  []string `json:"others,omitempty"`
	Error   string   `json:"error,omitempty"`
}

// LogResult is the plugin's recent log, for the LogRequest made at At.
type LogResult struct {
	At    int64    `json:"at"`
	Lines []string `json:"lines"`
}

// USBResetRequest asks for a USB reset of Device at At (ms since 1970).
type USBResetRequest struct {
	Device string `json:"device"`
	At     int64  `json:"at"`
}

// USBResetResult is how a USB reset went (Error "" when it worked).
type USBResetResult struct {
	Device string `json:"device"`
	At     int64  `json:"at"`
	Error  string `json:"error,omitempty"`
}

// FarbwerkOutputOptions are a Farbwerk output's options besides mode, colors and range.
// Refresh, Filter and Optimized are nil when unknown: a file written before they existed, or
// a device value aquapx can't map. A nil field is left as the device has it.
type FarbwerkOutputOptions struct {
	Strip  string `json:"strip"`  // a FarbwerkStripTypes name: "grb" or "brg"
	Fading bool   `json:"fading"` // aquasuite's "Fading effect"
	// Refresh is aquasuite's "Refresh speed" setting: a FarbwerkRefreshSpeeds key.
	Refresh *int `json:"refresh,omitempty"`
	// Filter is aquasuite's "Controller source low-pass filter", 0-255 as aquasuite shows it.
	Filter *int `json:"filter,omitempty"`
	// Optimized is aquasuite's "Optimized colors for Aqua Computer LED strip".
	Optimized *bool `json:"optimized,omitempty"`
	// FadeSpeed is the fading effect's "Effect speed", 1-20 as aquasuite shows it.
	FadeSpeed *int `json:"fade_speed,omitempty"`
	// FadeCurve is the fading effect's brightness curve: the six points between its fixed 0 %
	// ends, each 0-4095 (0-100 %).
	FadeCurve *[6]int `json:"fade_curve,omitempty"`
}

// Equal reports whether o and p hold the same options.
func (o FarbwerkOutputOptions) Equal(p FarbwerkOutputOptions) bool {
	return o.Strip == p.Strip && o.Fading == p.Fading &&
		eqPtr(o.Refresh, p.Refresh) && eqPtr(o.Filter, p.Filter) && eqPtr(o.Optimized, p.Optimized) &&
		eqPtr(o.FadeSpeed, p.FadeSpeed) && eqPtr(o.FadeCurve, p.FadeCurve)
}

// FillFrom returns o with its unknown (nil) fields taken from p, and whether any was taken.
func (o FarbwerkOutputOptions) FillFrom(p FarbwerkOutputOptions) (FarbwerkOutputOptions, bool) {
	filled := false
	if o.Refresh == nil && p.Refresh != nil {
		v := *p.Refresh
		o.Refresh, filled = &v, true
	}
	if o.Filter == nil && p.Filter != nil {
		v := *p.Filter
		o.Filter, filled = &v, true
	}
	if o.Optimized == nil && p.Optimized != nil {
		v := *p.Optimized
		o.Optimized, filled = &v, true
	}
	if o.FadeSpeed == nil && p.FadeSpeed != nil {
		v := *p.FadeSpeed
		o.FadeSpeed, filled = &v, true
	}
	if o.FadeCurve == nil && p.FadeCurve != nil {
		v := *p.FadeCurve
		o.FadeCurve, filled = &v, true
	}
	return o, filled
}

// Problem describes what is wrong with o ("" if nothing).
func (o FarbwerkOutputOptions) Problem() string {
	if _, ok := FarbwerkStripTypes[o.Strip]; !ok {
		return fmt.Sprintf("strip %q", o.Strip)
	}
	if o.Refresh != nil {
		if _, ok := FarbwerkRefreshSpeeds[*o.Refresh]; !ok {
			return fmt.Sprintf("refresh %d", *o.Refresh)
		}
	}
	if o.Filter != nil && (*o.Filter < 0 || *o.Filter > 255) {
		return fmt.Sprintf("filter %d", *o.Filter)
	}
	if o.FadeSpeed != nil && (*o.FadeSpeed < 1 || *o.FadeSpeed > 20) {
		return fmt.Sprintf("fade_speed %d", *o.FadeSpeed)
	}
	if o.FadeCurve != nil {
		for _, v := range o.FadeCurve {
			if v < 0 || v > 4095 {
				return fmt.Sprintf("fade_curve point %d", v)
			}
		}
	}
	return ""
}

func eqPtr[T comparable](a, b *T) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// SensorOutputs are the Settings.Sensor keys.
var SensorOutputs = []string{"d5pump", "d5rgbpx", "leakshield"}

var settingsMu sync.Mutex

// SettingsPath is the plugin's config.json.
func SettingsPath() string {
	return filepath.Join(filepath.Dir(FarbwerkStatePath()), "config.json")
}

// LoadSettings reads path. A missing file is empty settings; Blend ranges missing from it are
// taken from the older blend.json next to it, if any.
func LoadSettings(path string) (Settings, error) {
	settingsMu.Lock()
	defer settingsMu.Unlock()
	return loadSettings(path)
}

func loadSettings(path string) (Settings, error) {
	var s Settings
	b, err := os.ReadFile(path)
	switch {
	case err == nil:
		if err := json.Unmarshal(americanKeys(b), &s); err != nil {
			return Settings{}, fmt.Errorf("%s: %w", path, err)
		}
	case !os.IsNotExist(err):
		return Settings{}, err
	}
	// Sensor and Blend modes saved for the D5 Next before they were dropped (2026-12-01): the
	// output goes back to CoolerControl instead of the whole lighting failing validation.
	for _, key := range []string{"d5pump", "d5rgbpx"} {
		if l, ok := s.Lighting[key]; ok && D5RetiredMode(l.Mode) {
			delete(s.Lighting, key)
		}
	}
	// Likewise the LEAKSHIELD's (dropped 2026-12-04).
	if l, ok := s.Lighting["leakshield"]; ok && LeakshieldRetiredMode(l.Mode) {
		delete(s.Lighting, "leakshield")
	}
	if s.Blend == nil {
		legacy := map[string][2]float64{}
		if b, err := os.ReadFile(filepath.Join(filepath.Dir(path), "blend.json")); err == nil {
			_ = json.Unmarshal(b, &legacy)
		}
		if len(legacy) > 0 {
			s.Blend = legacy
		}
	}
	return s, nil
}

// UpdateSettings applies change to the current settings at path and saves them, under one
// lock, so the plugin and the CLI don't lose each other's changes.
func UpdateSettings(path string, change func(*Settings) error) error {
	settingsMu.Lock()
	defer settingsMu.Unlock()
	s, err := loadSettings(path)
	if err != nil {
		return err
	}
	if err := change(&s); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(s, "", "  ")
	if err := saveFile(path, b); err != nil {
		if os.IsPermission(err) {
			return fmt.Errorf("%w (the settings file is in the plugin directory: run with sudo, e.g. sudo ~/.local/bin/aquapx ...)", err)
		}
		return err
	}
	return nil
}

// ValidRange reports whether a [from, to] pair from the settings is usable.
func ValidRange(r [2]float64) bool { return r[0] >= 0 && r[1] > r[0] }

// setRange sets m[key] (creating m) and returns it.
func setRange(m map[string][2]float64, key string, from, to float64) map[string][2]float64 {
	if m == nil {
		m = map[string][2]float64{}
	}
	m[key] = [2]float64{from, to}
	return m
}

// RecordSensorRange stores an on-device sensor range set outside the page (the CLI), so the
// page shows it. Best effort: callers may ignore the error (e.g. no write access).
func RecordSensorRange(path, output string, from, to float64) error {
	return UpdateSettings(path, func(s *Settings) error {
		s.Sensor = setRange(s.Sensor, output, from, to)
		return nil
	})
}

// RecordFarbwerkRange is RecordSensorRange for a Farbwerk output (1-4).
func RecordFarbwerkRange(path string, n int, from, to float64) error {
	return UpdateSettings(path, func(s *Settings) error {
		s.Farbwerk = setRange(s.Farbwerk, strconv.Itoa(n), from, to)
		return nil
	})
}

// americanKeys renames the British-spelled keys of settings saved before 2026-12-02 to the
// American ones used since: "colours", "colour_list", effect setting and switch names such as
// "colour_change_speed" (every key starting "colour"), and "optimised". Values are numbers,
// hex colors and mode names, which never start with them. The settings page does the same.
func americanKeys(b []byte) []byte {
	b = bytes.ReplaceAll(b, []byte(`"colour`), []byte(`"color`))
	return bytes.ReplaceAll(b, []byte(`"optimised"`), []byte(`"optimized"`))
}
