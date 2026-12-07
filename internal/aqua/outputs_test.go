package aqua

import "testing"

// Every D5 Next and LEAKSHIELD effect has a picker description (except the four aquasuite
// shows without one), and the D5 Next outputs list the host-driven effects as unavailable.
func TestModeDescriptions(t *testing.T) {
	noDesc := map[string]bool{"static": true, "rain": true, "snowfall": true, "stardust": true}
	for _, o := range Outputs() {
		if o.Key != "d5pump" && o.Key != "d5rgbpx" && o.Key != "leakshield" {
			continue
		}
		for _, m := range append(append([]OutputMode(nil), o.Modes...), o.Unavailable...) {
			if m.Desc == "" && !noDesc[m.Name] {
				t.Errorf("%s: mode %q has no description", o.Key, m.Name)
			}
		}
		if o.Key == "leakshield" {
			continue
		}
		if len(o.Unavailable) != len(d5HostDriven) {
			t.Errorf("%s: %d unavailable modes, want %d", o.Key, len(o.Unavailable), len(d5HostDriven))
		}
		for _, m := range o.Unavailable {
			if !d5HostDriven[m.Name] {
				t.Errorf("%s: %q listed as unavailable but isn't host-driven", o.Key, m.Name)
			}
		}
	}
}

// Effect settings are offered on the D5 Next outputs and, since 2026-12-04, the LEAKSHIELD
// (same effect block layout).
func TestModeParams(t *testing.T) {
	for _, o := range Outputs() {
		for _, m := range o.Modes {
			d5 := o.Key == "d5pump" || o.Key == "d5rgbpx" || o.Key == "leakshield"
			want := (m.Name == "rainbow" || m.Name == "swipingrainbow" || m.Name == "static" || m.Name == "breathing" ||
				m.Name == "colorshift" || m.Name == "colorchange" || m.Name == "blinking" || m.Name == "colorsequence" || m.Name == "sequence" || m.Name == "scanner" || m.Name == "laser" || m.Name == "wave" || m.Name == "flame" || m.Name == "rain" || m.Name == "snowfall" || m.Name == "stardust" || m.Name == "colorswitch" || m.Name == "bargraph") && d5 ||
				m.Name == "colorgradient" && o.Key == "leakshield"
			if m.Params != want || (m.Effect != nil) != want {
				t.Errorf("%s %s: params %v", o.Key, m.Name, m.Params)
			}
			wantAtt := d5 && (m.Name == "rainbow" || m.Name == "static" || m.Name == "breathing" || m.Name == "colorshift" ||
				m.Name == "colorchange" || m.Name == "blinking" || m.Name == "colorsequence" || m.Name == "sequence" || m.Name == "scanner" || m.Name == "laser" || m.Name == "wave" || m.Name == "flame" || m.Name == "rain" || m.Name == "snowfall" || m.Name == "stardust" || m.Name == "colorswitch" || m.Name == "bargraph" || m.Kind == "sensor") ||
				m.Name == "colorgradient" && o.Key == "leakshield"
			if m.Attenuation != wantAtt {
				t.Errorf("%s %s: attenuation %v", o.Key, m.Name, m.Attenuation)
			}
		}
	}
}
