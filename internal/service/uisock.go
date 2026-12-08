package service

import (
	"bufio"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net"
	"os"
	"sort"
	"strconv"
	"strings"

	"aquapx/internal/aqua"
)

// The settings socket lets aquapx's own settings windows (outside CoolerControl) read and save
// the same settings as the plugin page. The windows run as the desktop user, and config.json
// belongs to root, so they ask the plugin over this socket instead of writing the file.
//
// Protocol: one JSON object per line each way.
//
//	→ {"op":"get"}
//	← {"ok":true,"settings":{...},"readings":{"cputemp":{"value":45.2,"unit":"°C","label":"CPU Temp","from":30,"to":80},...},"blend":{"d5pump":"cputemp",...}}
//	→ {"op":"set","settings":{"blend":{...},"sensor":{...},"farbwerk":{...}}}
//	← {"ok":true} or {"ok":false,"error":"..."}
//
// "settings" is config.json (see aqua.Settings). "readings" has each Blend sensor's current
// value (null when unavailable) and default range; "blend" names the Blend source each output
// is following right now, if any. A saved range is applied by RunSettings like one saved by
// the plugin page.

// UISocketPath is where the settings socket listens.
const UISocketPath = "/run/aquapx-ui.sock"

type uiRequest struct {
	Op       string         `json:"op"`
	Settings *aqua.Settings `json:"settings,omitempty"`
	Device   string         `json:"device,omitempty"` // "usb_reset": an aqua.USBDevices key
}

// uiDevice is a device the settings window's "Reset USB" menu lists.
type uiDevice struct {
	aqua.USBDevice
	Connected bool `json:"connected"`
}

func uiDevices() []uiDevice {
	out := make([]uiDevice, len(aqua.USBDevices))
	for i, d := range aqua.USBDevices {
		out[i] = uiDevice{d, aqua.USBConnected(d)}
	}
	return out
}

type uiReading struct {
	Value *float64 `json:"value"`
	Unit  string   `json:"unit"`
	Label string   `json:"label"`
	From  float64  `json:"from"`
	To    float64  `json:"to"`
}

type uiResponse struct {
	OK       bool                 `json:"ok"`
	Error    string               `json:"error,omitempty"`
	Settings *aqua.Settings       `json:"settings,omitempty"`
	Readings map[string]uiReading `json:"readings,omitempty"`
	Blend    map[string]string    `json:"blend,omitempty"`
	Outputs  []aqua.OutputInfo    `json:"outputs,omitempty"`
	// D5BrightnessNow is the D5 Next's master brightness as the plugin knows it (absent if
	// unknown), for the settings window's brightness slider.
	D5BrightnessNow *int `json:"d5_brightness_now,omitempty"`
	// LSStripsNow / LSBrightnessNow are the LEAKSHIELD's Strips switch and brightness as set
	// on it (absent if it isn't connected), shown while the window doesn't set them.
	LSStripsNow     *bool `json:"ls_strips_now,omitempty"`
	LSBrightnessNow *int  `json:"ls_brightness_now,omitempty"`
	// SoftSources are the sources a software sensor can be fed from, with their readings;
	// SoftFed is what the plugin last fed each device's software sensors (null = unset);
	// FarbwerkLoadOn: a Farbwerk output is in System Load, so its software sensor 3 carries
	// the load instead of its source.
	SoftSources    []aqua.SoftSource     `json:"soft_sources,omitempty"`
	SoftFed        map[string][]*float64 `json:"soft_fed,omitempty"`
	FarbwerkLoadOn bool                  `json:"farbwerk_load_on,omitempty"`
	// Devices are the devices that can be reset, and whether each is connected.
	Devices []uiDevice `json:"devices,omitempty"`
	// CoolerControl is CoolerControl's last lighting per output (aqua.Outputs keys), which an
	// output follows when the window doesn't set it.
	CoolerControl map[string]aqua.OutputLighting `json:"coolercontrol,omitempty"`
}

// ServeUI listens on path until the listener fails. owner is the uid allowed to connect: the
// socket is made theirs with mode 0600 (and root can always connect). owner < 0 leaves it
// root-only.
func (s *Server) ServeUI(path, settingsPath string, owner int) error {
	_ = os.Remove(path)
	ln, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return err
	}
	if owner >= 0 {
		if err := os.Chown(path, owner, -1); err != nil {
			return err
		}
	}
	for {
		c, err := ln.Accept()
		if err != nil {
			return err
		}
		go s.serveUIConn(c, settingsPath)
	}
}

// UIOwner reads the uid allowed to use the settings socket from the "ui-owner" file in the
// plugin directory (install.sh writes the installing user's uid there); -1 if there's none.
func UIOwner(pluginDir string) int {
	b, err := os.ReadFile(pluginDir + "/ui-owner")
	if err != nil {
		return -1
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || n < 0 {
		return -1
	}
	return n
}

func (s *Server) serveUIConn(c net.Conn, settingsPath string) {
	defer c.Close()
	r := bufio.NewReader(c)
	enc := json.NewEncoder(c)
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 1<<20 {
			_ = enc.Encode(uiResponse{Error: "request too large"})
			return
		}
		if err != nil {
			return
		}
		var req uiRequest
		if err := json.Unmarshal(line, &req); err != nil {
			_ = enc.Encode(uiResponse{Error: "bad request: " + err.Error()})
			continue
		}
		_ = enc.Encode(s.handleUI(req, settingsPath))
	}
}

func (s *Server) handleUI(req uiRequest, settingsPath string) uiResponse {
	switch req.Op {
	case "get":
		st, err := aqua.LoadSettings(settingsPath)
		if err != nil {
			return uiResponse{Error: err.Error()}
		}
		resp := uiResponse{OK: true, Settings: &st, Readings: uiReadings(), Blend: s.activeBlends(), Outputs: aqua.Outputs(),
			Devices: uiDevices(), CoolerControl: s.ccLightingSettings(), SoftSources: aqua.SoftSensorSources(),
			SoftFed: uiSoftFed(), FarbwerkLoadOn: aqua.FarbwerkStatusActive()}
		if b := s.cachedBrightness(); b >= 0 {
			resp.D5BrightnessNow = &b
		}
		if ls := s.getLS(); ls != nil {
			if on, pct, err := ls.Leds(); err == nil {
				resp.LSStripsNow, resp.LSBrightnessNow = &on, &pct
			}
		}
		return resp
	case "usb_reset":
		if err := s.resetUSB(req.Device); err != nil {
			return uiResponse{Error: err.Error()}
		}
		return uiResponse{OK: true}
	case "set":
		if req.Settings == nil {
			return uiResponse{Error: "set needs settings"}
		}
		if err := ValidateSettings(*req.Settings); err != nil {
			return uiResponse{Error: err.Error()}
		}
		err := aqua.UpdateSettings(settingsPath, func(st *aqua.Settings) error {
			// Only the plugin page's buttons request a window or a page USB reset (the window
			// resets through "usb_reset"), so those and the last reset's result stay as they are.
			open, reset, result := st.OpenWindow, st.USBReset, st.USBResetResult
			logReq, logRes, winRes := st.LogRequest, st.LogResult, st.WindowResult
			avail := st.SoftSourcesAvailable
			*st = *req.Settings
			st.OpenWindow, st.USBReset, st.USBResetResult = open, reset, result
			st.LogRequest, st.LogResult, st.WindowResult = logReq, logRes, winRes
			st.SoftSourcesAvailable = avail // the plugin's, not the window's
			return nil
		})
		if err != nil {
			return uiResponse{Error: err.Error()}
		}
		log.Printf("settings: saved from a settings window")
		return uiResponse{OK: true}
	default:
		return uiResponse{Error: fmt.Sprintf("unknown op %q", req.Op)}
	}
}

// ValidateSettings applies the plugin page's rules: From below To, nothing negative, whole
// numbers for on-device sensor ranges, Farbwerk at most 300 °C, known outputs only. A
// Farbwerk range of 0-0 (unset, e.g. Rotating mode) is allowed.
func ValidateSettings(st aqua.Settings) error {
	var bad []string
	check := func(section string, m map[string][2]float64, keys []string, ok func(r [2]float64) bool) {
		known := map[string]bool{}
		for _, k := range keys {
			known[k] = true
		}
		for k, r := range m {
			if !known[k] || !ok(r) {
				bad = append(bad, fmt.Sprintf("%s/%s %g-%g", section, k, r[0], r[1]))
			}
		}
	}
	check("blend", st.Blend, aqua.SensorOutputs, aqua.ValidRange)
	check("sensor", st.Sensor, aqua.SensorOutputs, func(r [2]float64) bool {
		return aqua.ValidRange(r) && r[0] == math.Trunc(r[0]) && r[1] == math.Trunc(r[1])
	})
	check("farbwerk", st.Farbwerk, []string{"1", "2", "3", "4"}, func(r [2]float64) bool {
		return r == [2]float64{} || (aqua.ValidRange(r) && r[1] <= 300)
	})
	if len(bad) > 0 {
		sort.Strings(bad)
		return fmt.Errorf("bad ranges: %s", strings.Join(bad, ", "))
	}
	for dev, ids := range st.SoftSensors {
		n, ok := aqua.SoftSensorCount[dev]
		if !ok || len(ids) > n {
			bad = append(bad, "soft_sensors/"+dev)
			continue
		}
		for i, id := range ids {
			if !aqua.ValidSoftSource(id) {
				bad = append(bad, fmt.Sprintf("soft_sensors/%s/%d %q", dev, i+1, id))
			}
		}
	}
	if b := st.D5Brightness; b != nil && (*b < 0 || *b > 100) {
		bad = append(bad, fmt.Sprintf("d5_brightness %d", *b))
	}
	for k, o := range st.FarbwerkOptions {
		if k < "1" || k > "4" || len(k) != 1 {
			bad = append(bad, fmt.Sprintf("farbwerk_options/%s", k))
		} else if p := o.Problem(); p != "" {
			bad = append(bad, fmt.Sprintf("farbwerk_options/%s %s", k, p))
		}
	}
	if len(bad) > 0 {
		sort.Strings(bad)
		return fmt.Errorf("bad settings: %s", strings.Join(bad, ", "))
	}
	return aqua.ValidateLighting(st.Lighting)
}

func uiSoftFed() map[string][]*float64 {
	out := map[string][]*float64{}
	for dev := range aqua.SoftSensorCount {
		fed := aqua.SoftSensorsFed(dev)
		if fed == nil {
			continue
		}
		vs := make([]*float64, len(fed))
		for i, v := range fed {
			if !math.IsNaN(v) {
				v = math.Round(v*10) / 10
				vs[i] = &v
			}
		}
		out[dev] = vs
	}
	return out
}

func uiReadings() map[string]uiReading {
	out := map[string]uiReading{}
	for _, src := range aqua.BlendSources {
		r := uiReading{Unit: src.Unit, Label: src.Label, From: src.From, To: src.To}
		if v := src.Read(); !math.IsNaN(v) {
			v = math.Round(v*10) / 10
			r.Value = &v
		}
		out[src.Name] = r
	}
	// The D5 Next's other sensors, for its sensor modes (the rest are Blend sources above).
	for _, src := range aqua.D5NextSources {
		if src.Read == nil {
			continue
		}
		r := uiReading{Unit: src.Unit, Label: src.Label, From: float64(src.From), To: float64(src.To)}
		if v := src.Read(); !math.IsNaN(v) {
			v = math.Round(v*10) / 10
			r.Value = &v
		}
		out[src.Name] = r
	}
	// The Farbwerk's software sensors as fed, for its "Software Sensor N" modes.
	fed := aqua.SoftSensorsFed(aqua.SoftFarbwerk)
	srcs := aqua.SoftSensorConfig(aqua.SoftFarbwerk)
	for n := 1; n <= 4; n++ {
		label := "Software sensor " + strconv.Itoa(n)
		if n == 3 && aqua.FarbwerkStatusActive() {
			label += " (System Load)"
		} else if l := aqua.SoftSourceLabel(srcs[n-1]); l != "" {
			label += " (" + l + ")"
		}
		r := uiReading{Unit: "°C", Label: label, From: 30, To: 80}
		if n <= len(fed) && !math.IsNaN(fed[n-1]) {
			v := math.Round(fed[n-1]*10) / 10
			r.Value = &v
		}
		out["fwsoft"+strconv.Itoa(n)] = r
	}
	// The Farbwerk's own temperature sensors, for its "Temperature Sensor N" modes.
	for n := 1; n <= 4; n++ {
		r := uiReading{Unit: "°C", Label: "Farbwerk sensor " + strconv.Itoa(n)}
		if v := aqua.FarbwerkSensorTemp(n); !math.IsNaN(v) {
			v = math.Round(v*10) / 10
			r.Value = &v
		}
		out["fwsensor"+strconv.Itoa(n)] = r
	}
	return out
}

func (s *Server) activeBlends() map[string]string {
	s.loopMu.Lock()
	defer s.loopMu.Unlock()
	out := map[string]string{}
	for o, l := range s.blends {
		out[o] = l.src
	}
	return out
}
