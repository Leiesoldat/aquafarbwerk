package aqua

import (
	"bufio"
	"encoding/hex"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// testdata/farbwerk_writes.txt: "<capture>-<n> <hex>" for every aquasuite config write in the
// Farbwerk captures, in order. All changes were made on RGB output 4.
func loadFW(t *testing.T) (map[string][]byte, []string) {
	t.Helper()
	f, err := os.Open("testdata/farbwerk_writes.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	m, order := map[string][]byte{}, []string{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		k, h, _ := strings.Cut(strings.TrimSpace(sc.Text()), " ")
		b, err := hex.DecodeString(h)
		if err != nil || len(b) != fwLen {
			t.Fatalf("%s: bad fixture", k)
		}
		m[k] = b
		order = append(order, k)
	}
	return m, order
}

func fwCopy(b []byte) []byte { return append([]byte(nil), b...) }

func TestFarbwerkCapturedCRC(t *testing.T) {
	fx, order := loadFW(t)
	for _, k := range order {
		if !fwCRCOK(fx[k]) {
			t.Errorf("%s: CRC invalid", k)
		}
	}
	if CRC16USB(fwSaveReport[1:9]) != uint16(fwSaveReport[9])<<8|uint16(fwSaveReport[10]) {
		t.Error("save report CRC invalid")
	}
}

// Stepping output 4's mode reproduces aquasuite's writes: sensors 2-4 + software sensors
// 1-3 (sensorlist), software sensors 1-4 (software).
func TestFarbwerkModeSteps(t *testing.T) {
	fx, _ := loadFW(t)
	o, _ := fwBlock(4)
	for _, run := range []struct {
		tag string
		n   int
	}{{"sensorlist", 7}, {"software", 4}} {
		for i := 2; i <= run.n; i++ {
			prev, want := fx[run.tag+"-"+itoa(i-1)], fx[run.tag+"-"+itoa(i)]
			got := fwCopy(prev)
			if err := fwSetMode(got, 4, want[o]); err != nil {
				t.Fatal(err)
			}
			fwFixCRC(got)
			if string(got) != string(want) {
				t.Errorf("%s-%d: mode step doesn't reproduce the capture", run.tag, i)
			}
		}
	}
	if fx["sensorlist-1"][o] != 0x01 || fx["software-4"][o] != 0x07 || fx["rotating-1"][o] != FwModeRotating {
		t.Error("mode values don't match the decoded table")
	}
}

// Mode changes keep the fading bit (bit 7), which aquasuite toggles on its own.
func TestFarbwerkFadingBit(t *testing.T) {
	fx, _ := loadFW(t)
	o, _ := fwBlock(4)
	on := fx["options-7"]
	if on[o] != 0x84 || fx["options-8"][o] != 0x04 {
		t.Fatalf("fixture fading bytes % x / % x", on[o], fx["options-8"][o])
	}
	got := fwCopy(on)
	_ = fwSetMode(got, 4, FwModeSoftware1+1)
	if got[o] != 0x85 {
		t.Errorf("fading bit lost: 0x%02x", got[o])
	}
}

// Color encoding matches aquasuite: red/green/blue hue writes, 80FF00 and full sat/val.
func TestFarbwerkColor(t *testing.T) {
	fx, _ := loadFW(t)
	o, _ := fwBlock(4)
	for _, c := range []struct {
		prev, want string
		rgb        [3]byte
	}{{"options-1", "options-2", [3]byte{0, 255, 0}}, {"options-2", "options-3", [3]byte{0, 0, 255}}} {
		got := fwCopy(fx[c.prev])
		fwPutColor(got, o+fwOffColor1, c.rgb[0], c.rgb[1], c.rgb[2])
		fwFixCRC(got)
		if string(got) != string(fx[c.want]) {
			t.Errorf("%s: color %v doesn't reproduce the capture", c.want, c.rgb)
		}
	}
	buf := make([]byte, 6)
	fwPutColor(buf, 0, 255, 0, 0)
	if hex.EncodeToString(buf) != hex.EncodeToString(fx["options-1"][o+fwOffColor1:o+fwOffColor1+6]) {
		t.Errorf("red = % x", buf)
	}
	fwPutColor(buf, 0, 0x80, 0xff, 0x00)
	if hex.EncodeToString(buf) != "03fe0fff0fff" {
		t.Errorf("80FF00 = % x, want 03fe 0fff 0fff", buf)
	}
}

// fwApply touches only the chosen output's mode and colors.
func TestFarbwerkApply(t *testing.T) {
	fx, _ := loadFW(t)
	base := fx["options2-7"]
	for n := 1; n <= fwOutputs; n++ {
		o, _ := fwBlock(n)
		for _, m := range FarbwerkLightingModes() {
			got := fwCopy(base)
			c1, c2 := &[3]byte{255, 0, 0}, &[3]byte{0, 0, 255}
			if err := fwApply(got, n, m.Name, c1, c2); err != nil {
				t.Fatalf("%s: %v", m.Name, err)
			}
			for i := range got {
				inMode := i == o+fwOffMode
				inColors := i >= o+fwOffColor1 && i < o+fwOffColor2+6
				inRange := i >= o+fwOffFromTemp && i < o+fwOffToTemp+2
				if !inMode && !inColors && !inRange && got[i] != base[i] {
					t.Errorf("output %d %s: byte %d changed", n, m.Name, i)
				}
			}
			if got[o]&fwFadeBit != base[o]&fwFadeBit {
				t.Errorf("output %d %s: fading bit changed", n, m.Name)
			}
			switch m.Name {
			case "static", "off":
				// Color preset with color 1 (black for off); color 2 and the range untouched.
				want := fwCopy(base)
				_ = fwSetMode(want, n, FwModePreset)
				c := c1
				if m.Name == "off" {
					c = &[3]byte{}
				}
				fwPutColor(want, o+fwOffColor1, c[0], c[1], c[2])
				if string(got) != string(want) {
					t.Errorf("output %d %s: not Color preset with color 1", n, m.Name)
				}
			case "rotating":
				if got[o]&^fwFadeBit != FwModeRotating {
					t.Errorf("output %d rotating: mode 0x%02x", n, got[o])
				}
				if string(got[o+fwOffColor1:o+fwOffColor2+6]) != string(base[o+fwOffColor1:o+fwOffColor2+6]) {
					t.Errorf("output %d rotating: colors changed", n)
				}
			}
		}
	}
	if err := fwApply(fwCopy(base), 5, "static", &[3]byte{1, 2, 3}, nil); err == nil {
		t.Error("output 5 accepted")
	}
}

// The software sensor report matches aquasuite's packets (values in °C x 100, 7fff unset).
func TestFarbwerkSensorPacket(t *testing.T) {
	nan := math.NaN()
	for _, c := range []struct {
		temps [4]float64
		want  string
	}{
		{[4]float64{0.53, nan, nan, nan}, "040600000000357fff7fff7fffb9a0"},
		{[4]float64{1.69, 24, 26, 43}, "040606060600a909600a2810cc1c71"},
		{[4]float64{1.19, 23, 26, 44}, "0406060606007708fc0a2811300d9f"},
	} {
		if got := hex.EncodeToString(fwSensorPacket(c.temps)); got != c.want {
			t.Errorf("%v: got %s want %s", c.temps, got, c.want)
		}
	}
}

func TestHwmonTemp(t *testing.T) {
	root := t.TempDir()
	old := hwmonRoot
	hwmonRoot = root
	defer func() { hwmonRoot = old }()
	write := func(p, s string) {
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(root, "hwmon0", "name"), "nvme\n")
	write(filepath.Join(root, "hwmon0", "temp1_input"), "40000\n")
	write(filepath.Join(root, "hwmon1", "name"), "k10temp\n")
	write(filepath.Join(root, "hwmon1", "temp1_input"), "55125\n")
	write(filepath.Join(root, "hwmon1", "temp1_label"), "Tctl\n")
	write(filepath.Join(root, "hwmon1", "temp3_input"), "50000\n")
	write(filepath.Join(root, "hwmon1", "temp3_label"), "Tccd1\n")
	if got := CPUTemp(); got != 55.125 {
		t.Errorf("CPUTemp = %v", got)
	}
	if !math.IsNaN(hwmonTemp("amdgpu", "edge")) {
		t.Error("missing driver should be NaN")
	}
}

func itoa(i int) string { return string(rune('0' + i)) }

// "All off" zeroes only the color brightness of every output and "All on" restores it,
// through the saved snapshot file.
func TestFarbwerkAllOffOn(t *testing.T) {
	fx, _ := loadFW(t)
	base := fx["options2-7"]
	cfg := fwCopy(base)
	saved, lit := fwAllOff(cfg)
	if !lit {
		t.Fatal("capture has lit outputs")
	}
	for n := 1; n <= fwOutputs; n++ {
		a, b := fwLevelOffs(n)
		if get16(cfg, a) != 0 || get16(cfg, b) != 0 {
			t.Errorf("output %d still lit", n)
		}
	}
	for i := range cfg {
		isLevel := false
		for n := 1; n <= fwOutputs; n++ {
			a, b := fwLevelOffs(n)
			if i == a || i == a+1 || i == b || i == b+1 {
				isLevel = true
			}
		}
		if !isLevel && cfg[i] != base[i] {
			t.Errorf("All off changed byte %d", i)
		}
	}
	path := filepath.Join(t.TempDir(), "levels.json")
	if err := saveFarbwerkLevels(path, saved); err != nil {
		t.Fatal(err)
	}
	// A second "All off" finds nothing lit and must not replace the snapshot with zeros.
	if _, lit := fwAllOff(fwCopy(cfg)); lit {
		t.Error("already-off config reported lit")
	}
	snap, err := loadFarbwerkLevels(path)
	if err != nil {
		t.Fatal(err)
	}
	fwAllOn(cfg, &snap)
	if string(cfg) != string(base) {
		t.Error("All on didn't restore the original config")
	}
	// Outputs set since "All off" are left alone, and so are outputs that were already off
	// when "All off" ran (the Off mode is black): All on mustn't light them as white.
	cfg2 := fwCopy(base)
	a2, b2 := fwLevelOffs(2)
	put16(cfg2, a2, 0)
	put16(cfg2, b2, 0)
	snap2, _ := fwAllOff(cfg2)
	a4, _ := fwLevelOffs(4)
	put16(cfg2, a4, 0x0123)
	fwAllOn(cfg2, &snap2)
	if get16(cfg2, a2) != 0 || get16(cfg2, b2) != 0 {
		t.Error("output 2, off before All off, was turned on")
	}
	if get16(cfg2, a4) != 0x0123 {
		t.Error("output 4, set after All off, was overwritten")
	}
	a1, b1 := fwLevelOffs(1)
	if get16(cfg2, a1) != get16(base, a1) || get16(cfg2, b1) != get16(base, b1) {
		t.Error("output 1 not restored")
	}
	// Without a snapshot, All on changes nothing.
	cfg3 := fwCopy(base)
	fwAllOff(cfg3)
	want := fwCopy(cfg3)
	fwAllOn(cfg3, nil)
	if string(cfg3) != string(want) {
		t.Error("All on without a snapshot changed the config")
	}
}

// AllOn removes the snapshot it used, so a later start's "All on" can't light outputs set to
// Off since.
func TestFarbwerkAllOnConsumesSnapshot(t *testing.T) {
	fastFWTiming(t)
	f, _ := newFakeFW(t)
	state := filepath.Join(t.TempDir(), "levels.json")
	if err := f.AllOff(state); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(state); err != nil {
		t.Fatalf("All off saved no snapshot: %v", err)
	}
	if err := f.AllOn(state); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(state); !os.IsNotExist(err) {
		t.Error("All on kept the snapshot")
	}
}

// Without a device read, the config comes from the saved copy, else the template; a damaged
// copy falls back to the template.
func TestFarbwerkStoredConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "farbwerk-config.hex")
	var src string
	tpl, err := fwStoredConfig(path, &src)
	if err != nil || src != "template" {
		t.Fatalf("no saved copy: src=%q err=%v", src, err)
	}
	o4, _ := fwBlock(4)
	if tpl[o4+fwOffStrip] != 0 {
		t.Errorf("template output 4 strip type = %d, want 0 (Green/Red/Blue)", tpl[o4+fwOffStrip])
	}
	_ = fwApply(tpl, 4, "static", &[3]byte{0, 0, 255}, nil)
	fwFixCRC(tpl)
	if err := saveFile(path, []byte(hex.EncodeToString(tpl)+"\n")); err != nil {
		t.Fatal(err)
	}
	got, err := fwStoredConfig(path, &src)
	if err != nil || src != "saved" || string(got) != string(tpl) {
		t.Errorf("saved copy not returned: src=%q err=%v", src, err)
	}
	_ = os.WriteFile(path, []byte("00ff"), 0o644)
	if _, err := fwStoredConfig(path, &src); err != nil || src != "template" {
		t.Errorf("damaged copy: src=%q err=%v", src, err)
	}
}

// Leaving Rotating Color Change (gradient "to" = 0) for a temperature mode gets a usable
// range, as aquasuite writes one; a valid range is kept.
func TestFarbwerkRangeAfterRotating(t *testing.T) {
	fx, _ := loadFW(t)
	o, _ := fwBlock(4)
	rot := fx["rotating-1"]
	if get16(rot, o+fwOffToTemp) != 0 {
		t.Fatalf("fixture: rotating gradient-to = %#x, want 0", get16(rot, o+fwOffToTemp))
	}
	got := fwCopy(rot)
	if err := fwApply(got, 4, "cputemp", &[3]byte{0, 0, 255}, &[3]byte{255, 0, 0}); err != nil {
		t.Fatal(err)
	}
	if f, to := get16(got, o+fwOffFromTemp), get16(got, o+fwOffToTemp); f != 3000 || to != 8000 {
		t.Errorf("cputemp after rotating: range %d-%d, want 3000-8000", f, to)
	}
	got = fwCopy(rot)
	_ = fwApply(got, 4, "sensor1", &[3]byte{0, 0, 255}, nil)
	if f, to := get16(got, o+fwOffFromTemp), get16(got, o+fwOffToTemp); f != 2000 || to != 5000 {
		t.Errorf("sensor1 after rotating: range %d-%d, want 2000-5000", f, to)
	}
	valid := fx["software-1"] // aquasuite's own 0-50 °C range
	got = fwCopy(valid)
	_ = fwApply(got, 4, "gputemp", &[3]byte{0, 255, 0}, nil)
	if string(got[o+fwOffFromTemp:o+fwOffToTemp+2]) != string(valid[o+fwOffFromTemp:o+fwOffToTemp+2]) {
		t.Error("a valid range was overwritten")
	}
}

// Temperature modes require two colors, so CoolerControl shows both pickers.
func TestFarbwerkTempModesTwoColors(t *testing.T) {
	for _, m := range FarbwerkLightingModes() {
		if _, temp := fwTempModes[m.Name]; temp && (m.MinColors != 2 || m.MaxColors != 2) {
			t.Errorf("%s: colors %d-%d, want 2-2", m.Name, m.MinColors, m.MaxColors)
		}
	}
}

// fakeFW is a Farbwerk stand-in: it refuses the first `refuse` config writes with a broken
// pipe and records writes and saves.
type fakeFW struct {
	mu      sync.Mutex
	cfg     []byte
	refuse  int
	writes  [][]byte
	saves   []time.Time
	written []time.Time
}

func (d *fakeFW) GetFeatureReport(p []byte) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return copy(p, d.cfg), nil
}

func (d *fakeFW) SendFeatureReport(p []byte) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.refuse > 0 {
		d.refuse--
		return 0, syscall.EPIPE
	}
	d.cfg = append([]byte(nil), p...)
	d.writes = append(d.writes, d.cfg)
	d.written = append(d.written, time.Now())
	return len(p), nil
}

func (d *fakeFW) Write(p []byte) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if p[0] == 0x02 {
		d.saves = append(d.saves, time.Now())
	}
	return len(p), nil
}

func (d *fakeFW) Close() error { return nil }

func fastFWTiming(t *testing.T) {
	t.Helper()
	bd, sg, wr := fwBatchDelay, fwSaveGap, fwWriteRetry
	fwBatchDelay, fwSaveGap, fwWriteRetry = 20*time.Millisecond, 80*time.Millisecond, 10*time.Millisecond
	t.Cleanup(func() { fwBatchDelay, fwSaveGap, fwWriteRetry = bd, sg, wr })
}

func newFakeFW(t *testing.T) (*Farbwerk, *fakeFW) {
	fx, _ := loadFW(t)
	d := &fakeFW{cfg: fwCopy(fx["options2-7"])}
	return &Farbwerk{dev: d, ConfigPath: filepath.Join(t.TempDir(), "cfg.hex")}, d
}

// CoolerControl re-applying every channel at once (All + 4 outputs) becomes one config write
// and one save containing all five changes.
func TestFarbwerkBatchesBurst(t *testing.T) {
	fastFWTiming(t)
	f, d := newFakeFW(t)
	state := filepath.Join(t.TempDir(), "levels.json")
	var wg sync.WaitGroup
	errs := make([]error, 5)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			errs[n-1] = f.Apply(n, "rotating", nil, nil)
		}(i + 1)
	}
	wg.Add(1)
	go func() { defer wg.Done(); errs[4] = f.AllOn(state) }()
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("request %d: %v", i, err)
		}
	}
	if len(d.writes) != 1 || len(d.saves) != 1 {
		t.Fatalf("burst became %d writes / %d saves, want 1 / 1", len(d.writes), len(d.saves))
	}
	for n := 1; n <= fwOutputs; n++ {
		o, _ := fwBlock(n)
		if d.writes[0][o]&^fwFadeBit != FwModeRotating {
			t.Errorf("output %d missing from the merged write", n)
		}
	}
	if !fwCRCOK(d.writes[0]) {
		t.Error("merged write has a bad CRC")
	}
}

// A refused write is retried; a later write waits fwSaveGap after the previous save.
func TestFarbwerkWriteRetryAndPacing(t *testing.T) {
	fastFWTiming(t)
	f, d := newFakeFW(t)
	d.refuse = 2
	if err := f.Apply(4, "rotating", nil, nil); err != nil {
		t.Fatalf("write not retried: %v", err)
	}
	if err := f.Apply(4, "static", &[3]byte{255, 0, 0}, nil); err != nil {
		t.Fatal(err)
	}
	if len(d.writes) != 2 || len(d.saves) != 2 {
		t.Fatalf("%d writes / %d saves, want 2 / 2", len(d.writes), len(d.saves))
	}
	if gap := d.written[1].Sub(d.saves[0]); gap < fwSaveGap-5*time.Millisecond {
		t.Errorf("second write %v after the save, want >= %v", gap, fwSaveGap)
	}
	d.refuse = fwWriteTries
	if err := f.Apply(4, "rotating", nil, nil); err == nil {
		t.Error("write refused every time but no error returned")
	}
}

// Refresh speed, low-pass filter and optimized colors (captures of 2026-11-30, output 4):
// SetOptions reproduces each of aquasuite's writes from the one before, and Read maps the
// bytes back to aquasuite's settings.
func TestFarbwerkOptionsCaptured(t *testing.T) {
	fx, _ := loadFW(t)
	ip := func(v int) *int { return &v }
	bp := func(v bool) *bool { return &v }
	steps := []struct {
		capture   string
		refresh   *int
		filter    *int
		optimized *bool
	}{
		{"refresh-2", ip(15), nil, nil},
		{"refresh-3", ip(20), nil, nil},
		{"lowpass-2", nil, ip(10), nil},
		{"lowpass-3", nil, ip(16), nil},
		{"optimized-2", nil, nil, bp(true)},
		{"optimized-3", nil, nil, bp(false)},
		{"optimized-4", nil, nil, bp(true)},
	}
	for _, s := range steps {
		tag, i, _ := strings.Cut(s.capture, "-")
		prev := fx[tag+"-"+itoa(int(i[0]-'0')-1)]
		got := fwCopy(prev)
		opts := fwOutputOf(t, prev, 4).Options()
		opts.Refresh, opts.Filter, opts.Optimized = s.refresh, s.filter, s.optimized
		if err := fwSetOptions(got, 4, opts); err != nil {
			t.Fatal(err)
		}
		fwFixCRC(got)
		if string(got) != string(fx[s.capture]) {
			t.Errorf("%s: SetOptions doesn't reproduce the capture", s.capture)
		}
	}
	for _, c := range []struct {
		capture string
		refresh int
		filter  byte
		optim   bool
	}{
		{"refresh-1", 10, 16, true}, {"refresh-2", 15, 16, true}, {"refresh-3", 20, 16, true},
		{"lowpass-1", 20, 5, true}, {"lowpass-2", 20, 10, true},
		{"optimized-1", 20, 16, false}, {"optimized-2", 20, 16, true},
	} {
		o := fwOutputOf(t, fx[c.capture], 4)
		on, known := o.Optimized()
		if o.Refresh() != c.refresh || o.Filter != c.filter || !known || on != c.optim {
			t.Errorf("%s: refresh %d filter %d optimized %v/%v, want %d %d %v",
				c.capture, o.Refresh(), o.Filter, on, known, c.refresh, c.filter, c.optim)
		}
	}
}

// Unknown device values read as nil options and are left alone by SetOptions.
func TestFarbwerkOptionsUnknownKept(t *testing.T) {
	fx, _ := loadFW(t)
	cfg := fwCopy(fx["refresh-1"])
	o, _ := fwBlock(4)
	cfg[o+fwOffRefresh], cfg[o+fwOffRefresh2] = 77, 1
	cfg[o+fwOffOptim], cfg[o+fwOffOptim+1] = 0x12, 0x34
	opts := fwOutputOf(t, cfg, 4).Options()
	if opts.Refresh != nil || opts.Optimized != nil || opts.Filter == nil {
		t.Fatalf("options %+v", opts)
	}
	got := fwCopy(cfg)
	if err := fwSetOptions(got, 4, opts); err != nil {
		t.Fatal(err)
	}
	if string(got) != string(cfg) {
		t.Error("SetOptions changed unknown values")
	}
	bad := 21
	opts.Refresh = &bad
	if opts.Problem() == "" {
		t.Error("refresh 21 accepted")
	}
}

// aquasuite's mode list order gives the mode values after the software sensors.
func TestFarbwerkModeNames(t *testing.T) {
	for m, want := range map[byte]string{0x08: "color preset", 0x09: "external controller source",
		0x0a: "rotating color change", 0x0b: "rotating color change within sector",
		0x0c: "sound controlled", 0x0d: "AMBIENTpx", 0x0e: "unknown 0x0e"} {
		if got := FarbwerkModeName(m); got != want {
			t.Errorf("0x%02x: %q, want %q", m, got, want)
		}
	}
}

// fwOutputOf decodes output n of a config buffer the way Read does.
func fwOutputOf(t *testing.T, cfg []byte, n int) FarbwerkOutput {
	t.Helper()
	f := &Farbwerk{pending: fwCopy(cfg)}
	outs, err := f.Read()
	if err != nil {
		t.Fatal(err)
	}
	return outs[n-1]
}

// Refresh speed steps 1-20 and the fading curve and speed (captures of 2026-11-30, output 4):
// SetOptions reproduces each write from the one before, and Read maps every step back.
func TestFarbwerkStepsAndFading(t *testing.T) {
	fx, _ := loadFW(t)
	for k := 1; k <= 20; k++ {
		o := fwOutputOf(t, fx["steps-"+strconv.Itoa(k)], 4)
		if o.Refresh() != k {
			t.Errorf("steps-%d: refresh reads as %d", k, o.Refresh())
		}
	}
	step := func(prev, want string, change func(*FarbwerkOutputOptions)) {
		t.Helper()
		opts := fwOutputOf(t, fx[prev], 4).Options()
		change(&opts)
		got := fwCopy(fx[prev])
		if err := fwSetOptions(got, 4, opts); err != nil {
			t.Fatal(err)
		}
		fwFixCRC(got)
		if string(got) != string(fx[want]) {
			t.Errorf("%s: SetOptions doesn't reproduce the capture", want)
		}
	}
	for k := 2; k <= 20; k++ {
		r := k
		step("steps-"+strconv.Itoa(k-1), "steps-"+strconv.Itoa(k), func(o *FarbwerkOutputOptions) { o.Refresh = &r })
	}
	// fading-1..7: the six curve points edited one by one; fading-8..27: effect speed 1-20.
	for k := 2; k <= 7; k++ {
		want := fwOutputOf(t, fx["fading-"+strconv.Itoa(k)], 4).FadeCurve
		step("fading-"+strconv.Itoa(k-1), "fading-"+strconv.Itoa(k), func(o *FarbwerkOutputOptions) { o.FadeCurve = &want })
	}
	if c := fwOutputOf(t, fx["fading-1"], 4).FadeCurve; c != [6]int{520, 1028, 1388, 1329, 954, 520} {
		t.Errorf("fading-1 curve %v", c)
	}
	if o := fwOutputOf(t, fx["fading-7"], 4); o.FadeSpeed() != 0 || o.Options().FadeSpeed != nil {
		t.Errorf("aquasuite's default speed (50) read as step %d", o.FadeSpeed())
	}
	for k := 1; k <= 20; k++ {
		s := k
		step("fading-"+strconv.Itoa(k+6), "fading-"+strconv.Itoa(k+7), func(o *FarbwerkOutputOptions) { o.FadeSpeed = &s })
		if got := fwOutputOf(t, fx["fading-"+strconv.Itoa(k+7)], 4).FadeSpeed(); got != k {
			t.Errorf("fading-%d: speed reads as %d, want %d", k+7, got, k)
		}
	}
}

// Color preset (0x08), rotating color change (0x0a) and within sector (0x0b) (capture of
// 2026-11-30, output 4): only the mode byte changes, and the fading bit stays.
func TestFarbwerkPresetAndSector(t *testing.T) {
	fx, _ := loadFW(t)
	o, _ := fwBlock(4)
	for _, s := range []struct {
		prev, want, mode string
	}{{"modes-1", "modes-2", "rotating"}, {"modes-2", "modes-3", "sector"}, {"modes-3", "modes-1", "preset"}} {
		got := fwCopy(fx[s.prev])
		if err := fwApply(got, 4, s.mode, nil, nil); err != nil {
			t.Fatal(err)
		}
		fwFixCRC(got)
		if string(got) != string(fx[s.want]) {
			t.Errorf("%s from %s doesn't reproduce %s", s.mode, s.prev, s.want)
		}
	}
	if fx["modes-1"][o] != fwFadeBit|FwModePreset || fx["modes-3"][o] != fwFadeBit|FwModeSector {
		t.Error("mode values don't match the decoded table")
	}
	// With colors: preset writes color 1 only; sector writes both.
	got := fwCopy(fx["modes-1"])
	c2 := got[o+fwOffColor2 : o+fwOffColor2+6]
	before := string(c2)
	_ = fwApply(got, 4, "preset", &[3]byte{255, 0, 0}, &[3]byte{0, 0, 255})
	if string(got[o+fwOffColor2:o+fwOffColor2+6]) != before || get16(got, o+fwOffColor1+4) != fwScale {
		t.Error("preset: color 2 changed or color 1 not written")
	}
	_ = fwApply(got, 4, "sector", &[3]byte{255, 0, 0}, &[3]byte{0, 0, 255})
	if get16(got, o+fwOffColor2) != uint16(math.Round(240.0/360*fwScale)) {
		t.Errorf("sector: color 2 hue %d", get16(got, o+fwOffColor2))
	}
}

// System Load on a Farbwerk output is software sensor 3 with white at 0 and orange at 100.
func TestFarbwerkStatusMode(t *testing.T) {
	cfg := make([]byte, fwLen)
	if err := fwApply(cfg, 2, "status", nil, nil); err != nil {
		t.Fatal(err)
	}
	o, _ := fwBlock(2)
	if m := cfg[o] & 0x7f; m != FwModeSoftware1+2 {
		t.Errorf("mode 0x%02x, want software sensor 3", m)
	}
	if from, to := get16(cfg, o+fwOffFromTemp), get16(cfg, o+fwOffToTemp); from != 0 || to != 10000 {
		t.Errorf("range %d-%d, want 0-10000", from, to)
	}
	SetFarbwerkStatus(false)
	if v := farbwerkLoad(); v == v {
		t.Errorf("sensor 3 = %v while no output is in System Load, want unset", v)
	}
}

// Rotating color change after System Load: color 1 (white) gets full saturation, or the
// rotation would stay white (reported 2026-12-03).
func TestFarbwerkRotatingAfterStatus(t *testing.T) {
	cfg := make([]byte, fwLen)
	if err := fwApply(cfg, 1, "status", nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := fwApply(cfg, 1, "rotating", nil, nil); err != nil {
		t.Fatal(err)
	}
	o, _ := fwBlock(1)
	if sat := get16(cfg, o+fwOffColor1+2); sat != fwScale {
		t.Errorf("color 1 saturation %d, want %d", sat, fwScale)
	}
	if val := get16(cfg, o+fwOffColor1+4); val != fwScale {
		t.Errorf("color 1 brightness %d, want %d (kept)", val, fwScale)
	}
	// A saturated color 1 is left as it is.
	fwPutColor(cfg, o+fwOffColor1, 0, 0, 128)
	before := append([]byte(nil), cfg...)
	_ = fwApply(cfg, 1, "rotating", nil, nil)
	if string(before[o+fwOffColor1:o+fwOffColor1+6]) != string(cfg[o+fwOffColor1:o+fwOffColor1+6]) {
		t.Error("rotating changed a saturated color 1")
	}
}
