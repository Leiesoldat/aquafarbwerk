package service

import (
	"context"
	"fmt"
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

func (s *Server) isPageOwned(key string) bool {
	s.pageMu.Lock()
	defer s.pageMu.Unlock()
	return s.pageOwned[key]
}

// applyPageLighting applies one output's page-set lighting through the same path as a
// CoolerControl lighting request (so Blend and System Status loops start and stop as usual).
func (s *Server) applyPageLighting(key string, l aqua.OutputLighting) error {
	device, channel, _ := outputRoute(key)
	st := &dsv1.LightingSetting{Mode: l.Mode}
	for _, c := range l.Colors {
		rgb, err := aqua.ParseHexColour(c)
		if err != nil {
			return err
		}
		st.Colors = append(st.Colors, &dsv1.RGB{R: uint32(rgb[0]), G: uint32(rgb[1]), B: uint32(rgb[2])})
	}
	if _, err := s.lighting(context.Background(), &dsv1.LightingRequest{DeviceId: device, ChannelId: channel, Setting: st}); err != nil {
		return err
	}
	// The effect's own settings (speed, colour range, ...) go in a second write: CoolerControl's
	// lighting request has no room for them, and selecting the effect resets them.
	if l.Effect != nil && aqua.EffectHasAttenuation(l.Mode) && (key == "d5pump" || key == "d5rgbpx") {
		d := s.getDev()
		if d == nil {
			return fmt.Errorf("D5 Next not connected")
		}
		return d.SetEffectParams(key == "d5rgbpx", l.Mode, *l.Effect)
	}
	return nil
}
