// Command aquapx controls the RGB lighting of Aquacomputer devices on Linux.
// Currently: the D5 Next pump (fixed color + onboard effects), the High Flow Next and the
// LEAKSHIELD (color), via read-modify-write of their HID config reports. See ~/src/aquapx-re/PROTOCOL.md for the reverse-engineered protocol.
package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"aquapx/internal/aqua"
)

var names = map[string][3]byte{
	"red": {255, 0, 0}, "green": {0, 255, 0}, "blue": {0, 0, 255},
	"white": {255, 255, 255}, "cyan": {0, 255, 255}, "magenta": {255, 0, 255},
	"yellow": {255, 255, 0}, "orange": {255, 90, 0}, "purple": {160, 0, 255},
	"pink": {255, 40, 120}, "off": {0, 0, 0},
}

func parseColor(s string) ([3]byte, error) {
	if c, ok := names[strings.ToLower(s)]; ok {
		return c, nil
	}
	s = strings.TrimPrefix(strings.ToLower(s), "#")
	if len(s) == 6 {
		if n, err := strconv.ParseUint(s, 16, 32); err == nil {
			return [3]byte{byte(n >> 16), byte(n >> 8), byte(n)}, nil
		}
	}
	return [3]byte{}, fmt.Errorf("bad color %q (use RRGGBB hex or a name)", s)
}

// recordRange reports a failure to record a range in the plugin's settings file. The range is
// already on the device, but the plugin applies the file's ranges when it starts, so an
// unrecorded change would be undone then.
func recordRange(err error) {
	if err != nil {
		fmt.Fprintf(os.Stderr, "warning: couldn't record the range in the plugin settings (%v);\n"+
			"the plugin will restore the previous range when it next starts. Run with sudo, or set it\n"+
			"on the aquapx plugin page in CoolerControl.\n", err)
	}
}

// effectColor returns args[i] as an effect's base color (white if absent); a color that
// doesn't parse is an error.
func effectColor(args []string, i int) [3]byte {
	if len(args) <= i {
		return [3]byte{255, 255, 255}
	}
	c, err := parseColor(args[i])
	if err != nil {
		fatal(err)
	}
	return c
}

func main() {
	args := os.Args[1:]
	if len(args) == 1 && args[0] == "ui-modes" {
		// The outputs and their modes as JSON, for the settings page (install.sh writes it to
		// the plugin's ui/modes.json).
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(aqua.Outputs()); err != nil {
			fatal(err)
		}
		return
	}
	if len(args) == 2 && args[0] == "ui-page" {
		// The settings page with the outputs and their modes filled in (install.sh installs
		// this as the plugin's ui/index.html): a plugin page is sandboxed, so it gets the
		// list in the page rather than fetching it.
		tmpl, err := os.ReadFile(args[1])
		if err != nil {
			fatal(err)
		}
		b, err := json.Marshal(aqua.Outputs())
		if err != nil {
			fatal(err)
		}
		const marker = "/*AQUAPX_OUTPUTS*/null"
		if !strings.Contains(string(tmpl), marker) {
			fatal(fmt.Errorf("%s has no %s marker", args[1], marker))
		}
		// JSON inside a <script>: escape "<" so the data can't end the script element.
		js := strings.ReplaceAll(string(b), "<", `<`)
		fmt.Print(strings.Replace(string(tmpl), marker, js, 1))
		return
	}
	if len(args) < 2 || (args[0] != "d5" && args[0] != "hfn" && args[0] != "ls" && args[0] != "fw" && args[0] != "blend") {
		usage()
	}
	if args[0] == "blend" {
		runBlend(args[1:])
		return
	}
	if args[0] == "fw" {
		runFarbwerk(args[1:])
		return
	}
	if args[0] == "hfn" {
		runHFN(args[1:])
		return
	}
	if args[0] == "ls" {
		runLeakshield(args[1:])
		return
	}
	cmd := args[1]
	if cmd == "softsensor" {
		runD5SoftSensors(args[2:]) // the pump's vendor interface, not its HID one
		return
	}

	d, err := aqua.OpenD5Next()
	if err != nil {
		fatal(err)
	}
	defer d.Close()

	switch cmd {
	case "color":
		if len(args) < 3 {
			fatal(fmt.Errorf("usage: aquapx d5 color <RRGGBB|name>"))
		}
		c, err := parseColor(args[2])
		if err != nil {
			fatal(err)
		}
		if err := d.SetColor(c[0], c[1], c[2]); err != nil {
			fatal(err)
		}
		fmt.Printf("D5 Next -> solid #%02x%02x%02x\n", c[0], c[1], c[2])

	case "effect":
		if len(args) < 3 {
			fatal(fmt.Errorf("usage: aquapx d5 effect <name> [RRGGBB|name]"))
		}
		col := effectColor(args, 3)
		if err := d.SetEffect(args[2], col[0], col[1], col[2]); err != nil {
			fatal(err)
		}
		fmt.Printf("D5 Next -> effect %s\n", args[2])

	case "off":
		if err := d.Off(); err != nil {
			fatal(err)
		}
		fmt.Println("D5 Next -> off")

	case "dump":
		s, _, err := d.Read()
		if err != nil {
			fatal(err)
		}
		fmt.Printf("D5 Next: on=%v effect=0x%02x (%s) hue=0x%04x sat=%d brightness=%d\n",
			s.On, s.Effect, s.EffectName, s.Hue, s.Saturation, s.Brightness)

	case "rgbpx", "strip":
		runStrip(d, args[2:])

	case "brightness":
		if len(args) < 3 {
			pct, err := d.Brightness()
			if err != nil {
				fatal(err)
			}
			fmt.Printf("D5 Next brightness: %d%%\n", pct)
			return
		}
		pct, err := strconv.Atoi(strings.TrimSuffix(args[2], "%"))
		if err != nil || pct < 0 || pct > 100 {
			fatal(fmt.Errorf("usage: aquapx d5 brightness [0-100]"))
		}
		if err := d.SetBrightness(pct); err != nil {
			fatal(err)
		}
		fmt.Printf("D5 Next -> brightness %d%%\n", pct)

	case "sensor":
		for _, o := range []struct {
			name  string
			rgbpx bool
		}{{"pump", false}, {"rgbpx", true}} {
			st, err := d.SensorState(o.rgbpx)
			if err != nil {
				fatal(err)
			}
			printSensor("D5 Next "+o.name, st)
		}
	case "range":
		if len(args) < 5 || (args[2] != "pump" && args[2] != "rgbpx") {
			fatal(fmt.Errorf("usage: aquapx d5 range pump|rgbpx <from> <to>  (in the sensor's units, e.g. °C)"))
		}
		from, to := parseRange(args[3], args[4])
		if err := d.SetSensorRange(args[2] == "rgbpx", from, to); err != nil {
			fatal(err)
		}
		fmt.Printf("D5 Next %s sensor range -> %g-%g\n", args[2], math.Round(from), math.Round(to))
		out := "d5pump"
		if args[2] == "rgbpx" {
			out = "d5rgbpx"
		}
		recordRange(aqua.RecordSensorRange(aqua.SettingsPath(), out, math.Round(from), math.Round(to)))
	case "effects":
		var es []string
		for n := range aqua.Effects {
			es = append(es, n)
		}
		sort.Strings(es)
		fmt.Println("effects:", strings.Join(es, ", "))
		fmt.Println("sensor modes (pump):", modeNames(aqua.D5PumpSensorModes()))
		fmt.Println("sensor modes (rgbpx):", modeNames(aqua.D5RGBpxSensorModes()))

	default:
		usage()
	}
}

// runHFN handles the High Flow Next subcommands. Only hue is decoded for this device, so it
// recolors the running flow-indicator effect rather than switching effects.
func runHFN(args []string) {
	f, err := aqua.OpenHighFlowNext()
	if err != nil {
		fatal(err)
	}
	defer f.Close()
	switch args[0] {
	case "color":
		if len(args) < 2 {
			fatal(fmt.Errorf("usage: aquapx hfn color <RRGGBB|name>"))
		}
		c, err := parseColor(args[1])
		if err != nil {
			fatal(err)
		}
		if err := f.SetColor(c[0], c[1], c[2]); err != nil {
			fatal(err)
		}
		fmt.Printf("High Flow Next -> #%02x%02x%02x\n", c[0], c[1], c[2])
	case "dump":
		hs, err := f.Records()
		if err != nil {
			fatal(err)
		}
		fmt.Printf("High Flow Next: %d color records (hue,sat,val)=%v\n", len(hs), hs)
	default:
		usage()
	}
}

// runLeakshield handles the LEAKSHIELD subcommands. Color (hue/sat/brightness) is decoded from
// aquasuite captures; "probe" is a read-only GET_FEATURE that saves the raw report so the live
// layout can be confirmed before the first write.
func runLeakshield(args []string) {
	l, err := aqua.OpenLeakshield()
	if err != nil {
		fatal(err)
	}
	defer l.Close()
	fmt.Fprintf(os.Stderr, "opened LEAKSHIELD %s (HID interface %d)\n", l.Path, l.Interface)
	switch args[0] {
	case "color":
		if len(args) < 2 {
			fatal(fmt.Errorf("usage: aquapx ls color <RRGGBB|name>"))
		}
		c, err := parseColor(args[1])
		if err != nil {
			fatal(err)
		}
		if err := l.SetColor(c[0], c[1], c[2]); err != nil {
			fatal(err)
		}
		fmt.Printf("LEAKSHIELD -> #%02x%02x%02x\n", c[0], c[1], c[2])

	case "off":
		if err := l.Off(); err != nil {
			fatal(err)
		}
		fmt.Println("LEAKSHIELD -> off (brightness 0)")

	case "sensor":
		st, err := l.SensorState()
		if err != nil {
			fatal(err)
		}
		printSensor("LEAKSHIELD", st)

	case "range":
		if len(args) < 3 {
			fatal(fmt.Errorf("usage: aquapx ls range <from> <to>  (in the sensor's units: rpm for pump speed)"))
		}
		from, to := parseRange(args[1], args[2])
		if err := l.SetSensorRange(from, to); err != nil {
			fatal(err)
		}
		fmt.Printf("LEAKSHIELD sensor range -> %g-%g\n", math.Round(from), math.Round(to))
		recordRange(aqua.RecordSensorRange(aqua.SettingsPath(), "leakshield", math.Round(from), math.Round(to)))

	case "effect":
		if len(args) < 2 {
			fatal(fmt.Errorf("usage: aquapx ls effect <name> [RRGGBB|name]  (see 'aquapx ls effects')"))
		}
		c := effectColor(args, 2)
		if err := l.SetEffect(args[1], c[0], c[1], c[2]); err != nil {
			fatal(err)
		}
		fmt.Printf("LEAKSHIELD -> effect %s (base #%02x%02x%02x)\n", args[1], c[0], c[1], c[2])

	case "effects":
		for _, m := range aqua.LeakshieldLightingModes() {
			// off has its own command; System Load and Blend run only inside the plugin.
			if _, blend := aqua.BlendModeSource(m.Name); m.Name == "off" || m.Name == "status" || blend {
				continue
			}
			note := "self-colored"
			switch {
			case m.MaxColors > 1:
				note = "takes 2-4 colors: set them in CoolerControl"
			case m.MinColors > 0:
				note = "takes a base color"
			}
			fmt.Printf("  %-15s %-18s %s\n", m.Name, m.Label, note)
		}

	case "dump":
		s, _, err := l.Read()
		if err != nil {
			fatal(err)
		}
		eff := s.Effect
		if eff == "" {
			eff = "unknown"
		}
		fmt.Printf("LEAKSHIELD: effect=%s (0x%02x) hue=0x%04x (%.1f deg) sat=%d brightness=%d\n",
			eff, s.EffectByte, s.Hue, s.HueDeg, s.Saturation, s.Brightness)

	case "probe":
		// aquapx ls probe [report-id-hex] [out-file]   (read-only)
		rid := byte(0x03)
		if len(args) >= 2 {
			n, err := strconv.ParseUint(strings.TrimPrefix(strings.ToLower(args[1]), "0x"), 16, 8)
			if err != nil {
				fatal(fmt.Errorf("bad report id %q", args[1]))
			}
			rid = byte(n)
		}
		out := fmt.Sprintf("leakshield_report%02x.bin", rid)
		if len(args) >= 3 {
			out = args[2]
		}
		fmt.Fprintf(os.Stderr, "reading feature report 0x%02x (read-only)...\n", rid)
		p, err := l.Probe(rid)
		if err != nil {
			fatal(err)
		}
		if err := os.WriteFile(out, p.Data, 0o644); err != nil {
			fatal(fmt.Errorf("got %d bytes but could not save %s: %w", p.N, out, err))
		}
		if abs, err := filepath.Abs(out); err == nil {
			out = abs
		}
		fmt.Printf("report 0x%02x: %d bytes (expected 750 for 0x03: %v)\n", rid, p.N, p.LenOK)
		fmt.Printf("CRC-16/USB over [1:%d]: calc=%04x stored=%04x -> %s\n",
			max(p.N-2, 0), p.CRCCalc, p.CRCStore, map[bool]string{true: "OK", false: "MISMATCH"}[p.CRCOK])
		if rid == 0x03 && p.LenOK && p.CRCOK {
			d := p.Data
			hue := uint16(d[620])<<8 | uint16(d[621])
			fmt.Printf("color @620: hue=0x%04x (%.1f deg) sat=%d brightness=%d\n",
				hue, float64(hue)/1536*360, d[622], d[623])
			fmt.Println("layout CONFIRMED: matches the captured writes; 'ls color' is safe to use")
		}
		fmt.Printf("raw report saved -> %s\n\n", out)
		hexdump(p.Data)

	default:
		usage()
	}
}

// hexdump prints b like Wireshark's hex pane (16 bytes per row, offset prefix).
func hexdump(b []byte) {
	for i := 0; i < len(b); i += 16 {
		end := min(i+16, len(b))
		fmt.Printf("%04x  % x\n", i, b[i:end])
	}
}

// loadSoftSensorConfig takes the software sensors' sources from the plugin's settings file.
func loadSoftSensorConfig() {
	if st, err := aqua.LoadSettings(aqua.SettingsPath()); err == nil {
		aqua.SetSoftSensorConfig(st.SoftSensors)
	}
}

// runD5SoftSensors handles "aquapx d5 softsensor <n> <°C> [<n> <°C> ...] [--repeat <s>]" and
// "aquapx d5 softsensor clear": sends the D5 Next's software sensors (the ones not named are
// unset), then shows what the kernel driver reads back (hwmon "Virtual sensor 1..8").
func runD5SoftSensors(args []string) {
	usage := fmt.Errorf("usage: aquapx d5 softsensor <1-8> <°C> [<1-8> <°C> ...] [--repeat <seconds>] | clear")
	var temps [aqua.D5SoftSensors]float64
	for i := range temps {
		temps[i] = math.NaN()
	}
	repeat := 0
	if len(args) == 1 && args[0] == "clear" {
		args = nil
	} else {
		if n := len(args); n >= 2 && args[n-2] == "--repeat" {
			r, err := strconv.Atoi(args[n-1])
			if err != nil || r < 0 || r > 3600 {
				fatal(usage)
			}
			repeat, args = r, args[:n-2]
		}
		if len(args) == 0 || len(args)%2 != 0 {
			fatal(usage)
		}
	}
	for i := 0; i < len(args); i += 2 {
		n, err1 := strconv.Atoi(args[i])
		t, err2 := strconv.ParseFloat(args[i+1], 64)
		if err1 != nil || err2 != nil || n < 1 || n > aqua.D5SoftSensors || math.IsNaN(t) {
			fatal(usage)
		}
		temps[n-1] = t
	}
	send := func() {
		if err := aqua.D5SetSoftwareSensors(temps); err != nil {
			fatal(err)
		}
	}
	send()
	for i := 0; i < repeat; i++ {
		time.Sleep(time.Second)
		send()
	}
	time.Sleep(1500 * time.Millisecond) // the driver's readings refresh about once a second
	for i, t := range temps {
		set := "unset"
		if !math.IsNaN(t) {
			set = fmt.Sprintf("%.2f °C", t)
		}
		fmt.Printf("software sensor %d: sent %s, driver reads %s\n", i+1, set, d5VirtualSensor(i+1))
	}
}

// d5VirtualSensor reads the kernel driver's "Virtual sensor n" (hwmon temp<n+1>_input).
func d5VirtualSensor(n int) string {
	dirs, _ := filepath.Glob("/sys/class/hwmon/hwmon*")
	for _, d := range dirs {
		name, err := os.ReadFile(filepath.Join(d, "name"))
		if err != nil || strings.TrimSpace(string(name)) != "d5next" {
			continue
		}
		b, err := os.ReadFile(filepath.Join(d, fmt.Sprintf("temp%d_input", n+1)))
		if err != nil {
			return "no value"
		}
		v, err := strconv.Atoi(strings.TrimSpace(string(b)))
		if err != nil {
			return "no value"
		}
		return fmt.Sprintf("%.2f °C", float64(v)/1000)
	}
	return "nothing (no d5next hwmon device)"
}

// runStrip handles "aquapx d5 rgbpx ..." (alias "strip"): the D5 Next's RGBpx LED output,
// independent of the pump ring.
func runStrip(d *aqua.D5Next, args []string) {
	if len(args) < 1 {
		usage()
	}
	switch args[0] {
	case "color":
		if len(args) < 2 {
			fatal(fmt.Errorf("usage: aquapx d5 rgbpx color <RRGGBB|name>"))
		}
		c, err := parseColor(args[1])
		if err != nil {
			fatal(err)
		}
		if err := d.StripSetColor(c[0], c[1], c[2]); err != nil {
			fatal(err)
		}
		fmt.Printf("D5 Next RGBpx LED -> solid #%02x%02x%02x\n", c[0], c[1], c[2])
	case "effect":
		if len(args) < 2 {
			fatal(fmt.Errorf("usage: aquapx d5 rgbpx effect <name> [RRGGBB|name]"))
		}
		col := effectColor(args, 2)
		if err := d.StripSetEffect(args[1], col[0], col[1], col[2]); err != nil {
			fatal(err)
		}
		fmt.Printf("D5 Next RGBpx LED -> effect %s\n", args[1])
	case "off":
		if err := d.StripOff(); err != nil {
			fatal(err)
		}
		fmt.Println("D5 Next RGBpx LED -> off")
	case "dump":
		s, err := d.StripRead()
		if err != nil {
			fatal(err)
		}
		fmt.Printf("D5 Next RGBpx LED: effect=0x%02x (%s) hue=0x%04x sat=%d value=%d\n",
			s.Effect, s.EffectName, s.Hue, s.Saturation, s.Value)
	default:
		usage()
	}
}

// runFarbwerk handles "aquapx fw ...": the original Farbwerk's four RGB outputs.
func runFarbwerk(args []string) {
	if args[0] == "sensors" { // read-only, no device needed
		loadSoftSensorConfig()
		t := aqua.FarbwerkSensors()
		fmt.Println("software sensors aquapx feeds the Farbwerk (sources from the settings):")
		for i, id := range aqua.SoftSensorConfig(aqua.SoftFarbwerk) {
			src, val := aqua.SoftSourceLabel(id), "unset"
			if src == "" {
				src = "no source"
			}
			if !math.IsNaN(t[i]) {
				val = fmt.Sprintf("%.1f °C", t[i])
			}
			fmt.Printf("  %d  %-40s %s\n", i+1, src, val)
		}
		return
	}
	f, err := aqua.OpenFarbwerk()
	if err != nil {
		fatal(err)
	}
	defer f.Close()
	switch args[0] {
	case "dump":
		outs, err := f.Read()
		if err != nil {
			fatal(err)
		}
		fmt.Printf("config source: %s\n", map[string]string{
			"device":   "read from the Farbwerk",
			"saved":    "aquapx's saved copy of the last write (the Farbwerk can't be read)",
			"template": "built-in template (the Farbwerk can't be read and nothing was written yet)",
		}[f.Source])
		for i, o := range outs {
			fmt.Printf("output %d: %s fading=%v gradient %.1f-%.1f°C color1=%04x/%04x/%04x color2=%04x/%04x/%04x strip=%s %s\n",
				i+1, aqua.FarbwerkModeName(o.Mode), o.Fading, o.FromC, o.ToC,
				o.Color1[0], o.Color1[1], o.Color1[2], o.Color2[0], o.Color2[1], o.Color2[2], aqua.FarbwerkStripName(o.StripType),
				fwOptionsText(o))
		}
	case "set":
		if len(args) < 3 {
			fatal(fmt.Errorf("usage: aquapx fw set <1-4> <mode> [color1] [color2]  (modes: %s)", fwModeNames()))
		}
		n, err := strconv.Atoi(args[1])
		if err != nil {
			fatal(fmt.Errorf("bad output %q", args[1]))
		}
		var c1, c2 *[3]byte
		if len(args) >= 4 {
			c, err := parseColor(args[3])
			if err != nil {
				fatal(err)
			}
			c1 = &c
		}
		if len(args) >= 5 {
			c, err := parseColor(args[4])
			if err != nil {
				fatal(err)
			}
			c2 = &c
		}
		if err := f.Apply(n, args[2], c1, c2); err != nil {
			fatal(err)
		}
		fmt.Printf("Farbwerk output %d -> %s\n", n, args[2])
		if strings.HasSuffix(args[2], "temp") || args[2] == "static" || args[2] == "off" {
			fmt.Println("note: this mode follows a software sensor; run the plugin (or 'aquapx fw feed') to keep it fed")
		}
	case "all":
		if len(args) < 2 || (args[1] != "on" && args[1] != "off") {
			fatal(fmt.Errorf("usage: aquapx fw all on|off"))
		}
		path := aqua.FarbwerkStatePath()
		if args[1] == "off" {
			err = f.AllOff(path)
		} else {
			err = f.AllOn(path)
		}
		if err != nil {
			fatal(err)
		}
		fmt.Printf("Farbwerk: all outputs %s\n", args[1])
	case "strip":
		if len(args) < 2 {
			fatal(fmt.Errorf("usage: aquapx fw strip <1-4> [grb|brg]"))
		}
		n, err := strconv.Atoi(args[1])
		if err != nil {
			fatal(fmt.Errorf("bad output %q", args[1]))
		}
		if len(args) < 3 {
			outs, err := f.Read()
			if err != nil {
				fatal(err)
			}
			if n < 1 || n > len(outs) {
				fatal(fmt.Errorf("output %d out of range 1-%d", n, len(outs)))
			}
			fmt.Printf("output %d strip type: %s\n", n, aqua.FarbwerkStripName(outs[n-1].StripType))
			return
		}
		t, ok := aqua.FarbwerkStripTypes[strings.ToLower(args[2])]
		if !ok {
			fatal(fmt.Errorf("unknown strip type %q (grb = 12V Green/Red/Blue, brg = 12V Blue/Red/Green)", args[2]))
		}
		if err := f.SetStripType(n, t); err != nil {
			fatal(err)
		}
		fmt.Printf("Farbwerk output %d strip type -> %s\n", n, aqua.FarbwerkStripName(t))
	case "options":
		optUsage := fmt.Errorf("usage: aquapx fw options <1-4> [refresh=1-20] [filter=0-255] [optimized=on|off] " +
			"[fadespeed=1-20] [curve=p1,p2,p3,p4,p5,p6 (%%, 0-100)]")
		if len(args) < 2 {
			fatal(optUsage)
		}
		n, err := strconv.Atoi(args[1])
		if err != nil {
			fatal(fmt.Errorf("bad output %q", args[1]))
		}
		outs, err := f.Read()
		if err != nil {
			fatal(err)
		}
		if n < 1 || n > len(outs) {
			fatal(fmt.Errorf("output %d out of range 1-%d", n, len(outs)))
		}
		if len(args) < 3 {
			fmt.Printf("output %d: %s\n", n, fwOptionsText(outs[n-1]))
			return
		}
		opts := outs[n-1].Options()
		if opts.Strip == "" {
			opts.Strip = "grb" // unknown strip type byte: SetOptions needs one, so keep aquasuite's default
			fmt.Println("note: unknown strip type; it will be set to 12V Green/Red/Blue (change it with 'aquapx fw strip')")
		}
		for _, a := range args[2:] {
			k, v, ok := strings.Cut(strings.ToLower(a), "=")
			if !ok {
				fatal(optUsage)
			}
			switch k {
			case "refresh":
				x, err := strconv.Atoi(v)
				if err != nil {
					fatal(optUsage)
				}
				opts.Refresh = &x
			case "filter":
				x, err := strconv.Atoi(v)
				if err != nil {
					fatal(optUsage)
				}
				opts.Filter = &x
			case "optimized":
				if v != "on" && v != "off" {
					fatal(optUsage)
				}
				on := v == "on"
				opts.Optimized = &on
			case "fadespeed":
				x, err := strconv.Atoi(v)
				if err != nil {
					fatal(optUsage)
				}
				opts.FadeSpeed = &x
			case "curve":
				parts := strings.Split(v, ",")
				if len(parts) != 6 {
					fatal(optUsage)
				}
				var c [6]int
				for i, p := range parts {
					pct, err := strconv.ParseFloat(strings.TrimSuffix(p, "%"), 64)
					if err != nil || pct < 0 || pct > 100 {
						fatal(optUsage)
					}
					c[i] = int(math.Round(pct / 100 * 4095))
				}
				opts.FadeCurve = &c
			default:
				fatal(optUsage)
			}
		}
		if err := f.SetOptions(n, opts); err != nil {
			fatal(err)
		}
		outs, err = f.Read()
		if err != nil {
			fatal(err)
		}
		fmt.Printf("Farbwerk output %d -> %s\n", n, fwOptionsText(outs[n-1]))
	case "range":
		if len(args) < 4 {
			fatal(fmt.Errorf("usage: aquapx fw range <1-4> <from °C> <to °C>"))
		}
		n, err := strconv.Atoi(args[1])
		if err != nil {
			fatal(fmt.Errorf("bad output %q", args[1]))
		}
		from, err1 := strconv.ParseFloat(args[2], 64)
		to, err2 := strconv.ParseFloat(args[3], 64)
		if err1 != nil || err2 != nil {
			fatal(fmt.Errorf("usage: aquapx fw range <1-4> <from °C> <to °C>"))
		}
		if err := f.SetRange(n, from, to); err != nil {
			fatal(err)
		}
		fmt.Printf("Farbwerk output %d gradient -> %.1f-%.1f °C (color 1 at %.1f, color 2 at %.1f)\n", n, from, to, from, to)
		recordRange(aqua.RecordFarbwerkRange(aqua.SettingsPath(), n, from, to))
	case "feed":
		loadSoftSensorConfig()
		fmt.Println("feeding Farbwerk software sensors once a second (Ctrl-C to stop)")
		aqua.RunFarbwerkSensors(f, make(chan struct{}))
	default:
		usage()
	}
}

func fwModeNames() string {
	var ns []string
	for _, m := range aqua.FarbwerkLightingModes() {
		ns = append(ns, m.Name)
	}
	return strings.Join(ns, ", ")
}

// runBlend handles "aquapx blend ...": the plugin-computed color blends (no device access).
func runBlend(args []string) {
	path := aqua.BlendStatePath()
	switch args[0] {
	case "sources":
		ranges := aqua.LoadBlendRanges(path)
		for _, s := range aqua.BlendSources {
			v := s.Read()
			r := "not found"
			if !math.IsNaN(v) {
				r = fmt.Sprintf("%.1f %s", v, s.Unit)
			}
			fmt.Printf("%-10s %-12s now %-14s default range %g-%g\n", s.Name, s.Label, r, s.From, s.To)
		}
		for out, rg := range ranges {
			fmt.Printf("range set for %s: %g-%g\n", out, rg[0], rg[1])
		}
	case "range":
		if len(args) < 4 {
			fatal(fmt.Errorf("usage: aquapx blend range leakshield|d5pump|d5rgbpx <from> <to>  (in the source's units)"))
		}
		from, to := parseRange(args[2], args[3])
		if err := aqua.SetBlendRange(path, args[1], from, to); err != nil {
			fatal(err)
		}
		fmt.Printf("blend range for %s -> %g-%g (the running plugin picks it up within a second)\n", args[1], from, to)
	default:
		usage()
	}
}

func printSensor(what string, st aqua.DataSourceState) {
	if st.Source == "none" {
		fmt.Printf("%s: no sensor\n", what)
		return
	}
	var ctl []string
	if st.Brightness {
		ctl = append(ctl, "brightness")
	}
	if st.Saturation {
		ctl = append(ctl, "saturation")
	}
	c := "effect"
	if len(ctl) > 0 {
		c = strings.Join(ctl, "+")
	}
	fmt.Printf("%s: sensor %s controls %s, range %d-%d %s\n", what, st.Source, c, st.From, st.To, st.Unit)
}

func modeNames(ms []aqua.LightingMode) string {
	var ns []string
	for _, m := range ms {
		ns = append(ns, m.Name)
	}
	return strings.Join(ns, ", ")
}

func parseRange(a, b string) (float64, float64) {
	from, err1 := strconv.ParseFloat(a, 64)
	to, err2 := strconv.ParseFloat(b, 64)
	if err1 != nil || err2 != nil {
		fatal(fmt.Errorf("bad range %q %q", a, b))
	}
	return from, to
}

func usage() {
	fmt.Fprintln(os.Stderr, `aquapx — Aquacomputer RGB control

usage:
  aquapx d5  color <RRGGBB|name>       solid color (static effect)
  aquapx d5  effect <name> [color]    onboard effect (see 'effects')
  aquapx d5  off                       LEDs off
  aquapx d5  brightness [0-100]        show / set brightness (pump ring + RGBpx LEDs)
  aquapx d5  dump                      show current LED state
  aquapx d5  effects                   list effect names (shared by pump and RGBpx LED)
                                       and sensor modes (e.g. water-bright, water-bar)
  aquapx d5  sensor                    show the sensor + range of the pump and RGBpx LED
  aquapx d5  range pump|rgbpx <f> <t>  sensor range in the sensor's units (water temp: °C)
  aquapx d5  softsensor <n> <°C> [...] [--repeat <s>]
                                       feed software sensors 1-8 (others unset); --repeat
                                       resends once a second for <s> seconds
  aquapx d5  softsensor clear          unset all eight
  aquapx d5  rgbpx color <RRGGBB|name> RGBpx LED output: solid color
  aquapx d5  rgbpx effect <name> [col] RGBpx LED output: onboard effect
  aquapx d5  rgbpx off                 RGBpx LED output: color at brightness 0
  aquapx d5  rgbpx dump                RGBpx LED output: show effect/color
  aquapx hfn color <RRGGBB|name>       recolor the flow indicator
  aquapx hfn dump                      show the color records (hue, sat, val)
  aquapx ls  color <RRGGBB|name>       LEAKSHIELD color (hue/sat/brightness)
  aquapx ls  effect <name> [color]     LEAKSHIELD onboard effect (base color default red)
  aquapx ls  effects                   list LEAKSHIELD effects and sensor modes
  aquapx ls  sensor                    show the LEAKSHIELD's sensor + range
  aquapx ls  range <from> <to>         sensor range (pump speed: rpm; pressure: mbar)
  aquapx ls  off                       LEAKSHIELD brightness 0
  aquapx ls  dump                      show LEAKSHIELD color state
  aquapx blend sources                 sensor readings the Blend modes can follow
  aquapx blend range <out> <from> <to> Blend range for leakshield|d5pump|d5rgbpx
  aquapx fw  dump                      Farbwerk: show all four outputs
  aquapx fw  set <1-4> <mode> [c1] [c2] Farbwerk output mode (see 'set' usage for modes)
  aquapx fw  strip <1-4> [grb|brg]     show / set an output's strip type (color order)
  aquapx fw  options <1-4> [k=v ...]   show / set refresh=1-20, filter=0-255, optimized=on|off,
                                       fadespeed=1-20, curve=p1,...,p6 (fading curve, %)
  aquapx fw  range <1-4> <from> <to>   set an output's gradient range in °C
  aquapx fw  all on|off                all outputs off (brightness 0) / back on
  aquapx fw  sensors                   show what aquapx feeds the Farbwerk's software sensors
  aquapx fw  feed                      feed the Farbwerk's software sensors (foreground)
  aquapx ls  probe [rid] [file]        READ-ONLY: GET_FEATURE (default 0x03), save + hexdump`)
	os.Exit(2)
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "aquapx:", err)
	os.Exit(1)
}

// fwOptionsText shows a Farbwerk output's refresh speed, low-pass filter and optimized colors.
func fwOptionsText(o aqua.FarbwerkOutput) string {
	refresh := fmt.Sprintf("unknown (%d/%d)", o.RefreshRaw[0], o.RefreshRaw[1])
	if r := o.Refresh(); r != 0 {
		refresh = strconv.Itoa(r)
	}
	optimized := fmt.Sprintf("unknown (%04x)", o.OptimizedRaw)
	if on, ok := o.Optimized(); ok {
		optimized = map[bool]string{true: "on", false: "off"}[on]
	}
	fadeSpeed := fmt.Sprintf("unknown (%d)", o.FadeSpeedRaw)
	if s := o.FadeSpeed(); s != 0 {
		fadeSpeed = strconv.Itoa(s)
	}
	curve := make([]string, len(o.FadeCurve))
	for i, v := range o.FadeCurve {
		curve[i] = strconv.FormatFloat(float64(v)*100/4095, 'f', 1, 64)
	}
	return fmt.Sprintf("refresh=%s filter=%d optimized=%s fadespeed=%s curve=%s%%",
		refresh, o.Filter, optimized, fadeSpeed, strings.Join(curve, ","))
}
