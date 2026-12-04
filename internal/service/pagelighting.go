package service

import (
	"context"
	"fmt"
	"log"
	"strconv"
	"strings"

	dsv1 "aquapx/gen/coolercontrol/device_service/v1"
	"aquapx/internal/aqua"
)

// outputRoute maps an aqua.Outputs key to the device and channel CoolerControl uses for it.
func outputRoute(key string) (device, channel string, ok bool) {
	switch key {
	case "d5pump":
		return deviceID, pumpChannel, true
	case "d5rgbpx":
		return deviceID, stripChannel, true
	case "hfn":
		return hfnID, "lighting", true
	case "leakshield":
		return lsID, "lighting", true
	}
	if n, err := strconv.Atoi(strings.TrimPrefix(key, "fw")); err == nil && strings.HasPrefix(key, "fw") && n >= 1 && n <= 4 {
		return fwID, "RGB Output " + strconv.Itoa(n), true
	}
	return "", "", false
}

// outputKey is outputRoute backwards ("" for channels that aren't lighting outputs, like the
// Farbwerk's All). Channel IDs compare case-insensitively (CoolerControl title-cases them).
func outputKey(device, channel string) string {
	for _, o := range aqua.Outputs() {
		if d, c, ok := outputRoute(o.Key); ok && d == device && strings.EqualFold(c, channel) {
			return o.Key
		}
	}
	return ""
}

func (s *Server) setPageOwned(owned map[string]bool) {
	s.pageMu.Lock()
	s.pageOwned = owned
	s.pageMu.Unlock()
}

// noteCCLighting records CoolerControl's lighting request for output key.
func (s *Server) noteCCLighting(key string, req *dsv1.LightingRequest) {
	s.pageMu.Lock()
	defer s.pageMu.Unlock()
	if s.ccLighting == nil {
		s.ccLighting = map[string]*dsv1.LightingRequest{}
	}
	s.ccLighting[key] = req
}

// ccLightingSettings is CoolerControl's last lighting per output, as settings-file lighting
// (mode and colors), for the settings window.
func (s *Server) ccLightingSettings() map[string]aqua.OutputLighting {
	s.pageMu.Lock()
	defer s.pageMu.Unlock()
	out := map[string]aqua.OutputLighting{}
	for key, req := range s.ccLighting {
		l := aqua.OutputLighting{Mode: req.GetSetting().GetMode()}
		for _, c := range req.GetSetting().GetColors() {
			l.Colors = append(l.Colors, fmt.Sprintf("#%02x%02x%02x", c.GetR(), c.GetG(), c.GetB()))
		}
		out[key] = l
	}
	return out
}

// releaseToCC puts output key back on CoolerControl's last lighting when the settings page
// stops setting it (CoolerControl only sends a setting when it changes, so without this the
// output would keep the page's last mode). Nothing happens if CoolerControl hasn't sent one.
func (s *Server) releaseToCC(key string) {
	s.pageMu.Lock()
	req := s.ccLighting[key]
	s.pageMu.Unlock()
	if req == nil {
		log.Printf("settings: lighting %s back to CoolerControl (it hasn't sent a setting yet; unchanged)", key)
		return
	}
	if _, err := s.lighting(context.Background(), req); err != nil {
		log.Printf("settings: lighting %s back to CoolerControl's %s: %v", key, req.GetSetting().GetMode(), err)
		return
	}
	log.Printf("settings: lighting %s back to CoolerControl's %s", key, req.GetSetting().GetMode())
}

// LoadPageOwned reads which outputs the settings window sets from the settings file, so
// CoolerControl's lighting requests right after a start (it re-applies every setting) are
// ignored for them. Without it, those requests won until RunSettings started and the window's
// setting came back seconds later. RunSettings applies the window's lighting itself.
func (s *Server) LoadPageOwned(path string) {
	st, err := aqua.LoadSettings(path)
	if err != nil || aqua.ValidateLighting(st.Lighting) != nil {
		return
	}
	owned := map[string]bool{}
	for key := range st.Lighting {
		owned[key] = true
	}
	s.setPageOwned(owned)
	if len(owned) > 0 {
		log.Printf("settings: %d output(s) set in the settings window; CoolerControl's lighting for them is ignored", len(owned))
	}
}

func (s *Server) isPageOwned(key string) bool {
	s.pageMu.Lock()
	defer s.pageMu.Unlock()
	return s.pageOwned[key]
}

// applyPageLighting applies one output's page-set lighting through the same path as a
// CoolerControl lighting request (so Blend and System Load loops start and stop as usual).
func (s *Server) applyPageLighting(key string, l aqua.OutputLighting) error {
	device, channel, _ := outputRoute(key)
	st := &dsv1.LightingSetting{Mode: l.Mode}
	for _, c := range l.Colors {
		rgb, err := aqua.ParseHexColor(c)
		if err != nil {
			return err
		}
		st.Colors = append(st.Colors, &dsv1.RGB{R: uint32(rgb[0]), G: uint32(rgb[1]), B: uint32(rgb[2])})
	}
	if _, err := s.lighting(context.Background(), &dsv1.LightingRequest{DeviceId: device, ChannelId: channel, Setting: st}); err != nil {
		return err
	}
	// The effect's own settings (speed, color range, ...) go in a second write: CoolerControl's
	// lighting request has no room for them, and selecting the effect resets them.
	if l.Effect != nil && aqua.EffectHasAttenuation(l.Mode) && key == "leakshield" {
		ls := s.getLS()
		if ls == nil {
			return fmt.Errorf("LEAKSHIELD not connected")
		}
		return ls.SetEffectParams(l.Mode, *l.Effect)
	}
	if l.Effect != nil && aqua.EffectHasAttenuation(l.Mode) && (key == "d5pump" || key == "d5rgbpx") {
		d := s.getDev()
		if d == nil {
			return fmt.Errorf("D5 Next not connected")
		}
		return d.SetEffectParams(key == "d5rgbpx", l.Mode, *l.Effect)
	}
	return nil
}

// outputLabel is an output's name for the log ("D5 Next pump ring"), or its key.
func outputLabel(key string) string {
	for _, o := range aqua.Outputs() {
		if o.Key == key {
			return o.Label
		}
	}
	return key
}

// modeLabel is a mode's name for the log ("System Load"), or its ID.
func modeLabel(key, mode string) string {
	for _, o := range aqua.Outputs() {
		if o.Key != key {
			continue
		}
		for _, m := range append(o.Modes, o.Unavailable...) {
			if m.Name == mode {
				return m.Label
			}
		}
	}
	return mode
}

// channelLabel names a CoolerControl lighting channel for the log: the output's name, or
// "<device> <channel>" for channels that aren't an output (e.g. the Farbwerk's "All").
func channelLabel(device, channel string) string {
	if key := outputKey(device, channel); key != "" {
		return outputLabel(key)
	}
	names := map[string]string{fwID: "Farbwerk", deviceID: "D5 Next", lsID: "LEAKSHIELD", hfnID: "High Flow Next"}
	if n, ok := names[device]; ok {
		return n + " " + channel
	}
	return device + " " + channel
}

// channelModeLabel is the mode's name on that channel, or its ID.
func channelModeLabel(device, channel, mode string) string {
	if key := outputKey(device, channel); key != "" {
		return modeLabel(key, mode)
	}
	return mode
}

// colorsNote lists a lighting request's colors for the log (" #ff0000 #0000ff"), or "".
func colorsNote(cs []*dsv1.RGB) string {
	var b strings.Builder
	for _, c := range cs {
		fmt.Fprintf(&b, " #%02x%02x%02x", c.GetR(), c.GetG(), c.GetB())
	}
	return b.String()
}
