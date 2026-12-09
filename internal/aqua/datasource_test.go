package aqua

import (
	"bufio"
	"encoding/hex"
	"os"
	"strings"
	"testing"
)

// testdata/datasource_writes.txt: "<capture>-<n> <hex>" config writes from the 2026-11-28
// aquasuite captures: D5 Next pump Single color (pump-*), D5 Next RGBpx Single color
// (strip-*), LEAKSHIELD Color switch / Bar graph / Color gradient (lsswitch-*, lsbar-*,
// lsgrad-*).
func loadDS(t *testing.T) map[string][]byte {
	t.Helper()
	f, err := os.Open("testdata/datasource_writes.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	m := map[string][]byte{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 4096), 4096)
	for sc.Scan() {
		k, h, _ := strings.Cut(strings.TrimSpace(sc.Text()), " ")
		b, err := hex.DecodeString(h)
		if err != nil {
			t.Fatalf("%s: bad hex", k)
		}
		m[k] = b
	}
	return m
}

func dsCRC(b []byte) bool {
	n := len(b)
	return CRC16USB(b[1:n-2]) == uint16(b[n-2])<<8|uint16(b[n-1])
}

// Picking a sensor mode on the RGBpx LED reproduces aquasuite's writes: water temperature
// as the source with its default 20-70 range, plus the brightness or saturation switch.
func TestD5SensorModesReproduceCaptures(t *testing.T) {
	fx := loadDS(t)
	for k, b := range fx {
		if !dsCRC(b) {
			t.Errorf("%s: captured CRC invalid", k)
		}
	}
	for _, c := range []struct{ mode, want string }{
		{"water-bright", "strip-3"},
		{"water-sat", "strip-5"},
	} {
		got := append([]byte(nil), fx["strip-1"]...)
		if err := d5ApplyEffectOn(got, d5Strip, c.mode, false, 0, 0, 0); err != nil {
			t.Fatal(err)
		}
		d5FixCRC(got)
		if string(got) != string(fx[c.want]) {
			t.Errorf("RGBpx %s doesn't reproduce %s", c.mode, c.want)
		}
	}
	// Pump: source already water temperature (pump-1); turning brightness on keeps the range.
	// The color at the time was white (CoolerControl always sends the picked color).
	got := append([]byte(nil), fx["pump-1"]...)
	if err := d5ApplyEffectOn(got, d5Pump, "water-bright", true, 255, 255, 255); err != nil {
		t.Fatal(err)
	}
	d5FixCRC(got)
	if string(got) != string(fx["pump-2"]) {
		t.Error("pump water-bright doesn't reproduce pump-2")
	}
}

// LEAKSHIELD: choosing pump speed or pressure sets the source and its default range, as
// aquasuite does (Color switch, Bar graph, Color gradient).
func TestLeakshieldSensorModesReproduceCaptures(t *testing.T) {
	fx := loadDS(t)
	blk := func(b []byte) []byte { return b[lsOffEffect:lsOffBlockEnd] }
	// Whole-mode path: the captured default effect block plus the source.
	for _, c := range []struct{ from, mode, want string }{
		{"lsswitch-1", "pumpspeed-switch", "lsswitch-2"},
		{"lsbar-1", "pumpspeed-bar", "lsbar-2"},
	} {
		got := append([]byte(nil), fx[c.from]...)
		if err := lsApplyEffect(got, c.mode, false, 0, 0, 0); err != nil {
			t.Fatal(err)
		}
		lsFixCRC(got)
		if string(got) != string(fx[c.want]) {
			t.Errorf("%s from %s doesn't reproduce %s", c.mode, c.from, c.want)
		}
	}
	// Source change on a customized block (limits edited): only source + range change.
	for _, c := range []struct{ from, mode, want string }{
		{"lsgrad-8", "pumpspeed-gradient", "lsgrad-9"},
		{"lsswitch-15", "pressure-switch", "lsswitch-16"},
	} {
		b := append([]byte(nil), blk(fx[c.from])...)
		dsApply(b, blk(fx[c.from]), lsDSModes[c.mode])
		if string(b) != string(blk(fx[c.want])) {
			t.Errorf("%s on %s doesn't reproduce %s", c.mode, c.from, c.want)
		}
	}
}

// Re-selecting a mode keeps a custom range for the same source; a new source gets its default.
func TestDataSourceRangeKept(t *testing.T) {
	fx := loadDS(t)
	blk := append([]byte(nil), fx["pump-2"][offEffect:offEffect+d5BlockLen]...)
	if err := dsRangeOn(blk, 25, 45); err != nil {
		t.Fatal(err)
	}
	prev := append([]byte(nil), blk...)
	dsApply(blk, prev, d5PumpDSModes["water-sat"])
	if get16(blk, dsOffFrom) != 25 || get16(blk, dsOffTo) != 45 || get16(blk, dsOffFrom2) != 25 || get16(blk, dsOffTo2) != 45 {
		t.Errorf("custom range lost: %d-%d", get16(blk, dsOffFrom), get16(blk, dsOffTo))
	}
	if blk[dsOffFlags] != dsSaturation {
		t.Errorf("flags 0x%02x, want saturation", blk[dsOffFlags])
	}
	ls := append([]byte(nil), fx["lsswitch-2"][lsOffEffect:lsOffBlockEnd]...) // pump speed 0-2500
	prev = append([]byte(nil), ls...)
	dsApply(ls, prev, lsDSModes["pressure-bright"])
	if get16(ls, dsOffFrom) != 0 || get16(ls, dsOffTo) != 1000 {
		t.Errorf("new source kept the old range: %d-%d", get16(ls, dsOffFrom), get16(ls, dsOffTo))
	}
	none := append([]byte(nil), fx["strip-1"][offStripEffect:offStripEffect+d5BlockLen]...)
	if err := dsRangeOn(none, 10, 20); err == nil {
		t.Error("range accepted on an output without a sensor")
	}
	if err := dsRangeOn(blk, 50, 40); err == nil {
		t.Error("backwards range accepted")
	}
}

// Every sensor mode in the CoolerControl lists resolves, and only Single color ones take a
// color.
func TestSensorModeLists(t *testing.T) {
	check := func(name string, list []LightingMode, modes map[string]dsMode) {
		n := 0
		for _, m := range list {
			dm, ok := modes[m.Name]
			if !ok {
				continue
			}
			n++
			switch {
			case dm.kind.gradient:
				if m.MinColors != 2 || m.MaxColors != dsGradMaxColors {
					t.Errorf("%s %s: colors %d-%d, want 2-%d", name, m.Name, m.MinColors, m.MaxColors, dsGradMaxColors)
				}
			case (m.MaxColors > 0) != dm.kind.color:
				t.Errorf("%s %s: colors %d, color=%v", name, m.Name, m.MaxColors, dm.kind.color)
			}
		}
		if n != len(modes) {
			t.Errorf("%s: %d of %d sensor modes listed", name, n, len(modes))
		}
	}
	// The D5 Next's sensor modes are no longer listed (its effects follow a data source
	// themselves); they stay for the CLI.
	check("pump", append(LightingModes(), D5PumpSensorModes()...), d5PumpDSModes)
	check("rgbpx", D5RGBpxSensorModes(), d5RGBpxDSModes)
	check("leakshield", LeakshieldSensorModes(), lsDSModes)
	for _, m := range LeakshieldLightingModes() {
		if LeakshieldRetiredMode(m.Name) {
			t.Errorf("LEAKSHIELD still lists %s", m.Name)
		}
	}
	for _, ms := range [][]LightingMode{PumpLightingModes(), StripLightingModes()} {
		for _, m := range ms {
			if D5RetiredMode(m.Name) {
				t.Errorf("D5 Next still lists %s", m.Name)
			}
		}
	}
	if _, ok := d5PumpDSModes["water-bar"]; ok {
		t.Error("pump offers Bar graph, which aquasuite doesn't")
	}
}

// Gradient colors land in the slots aquasuite uses (slot 2 = +51 onwards, one per range:
// limits + 1), cold end first, and nothing outside them changes.
func TestGradientColors(t *testing.T) {
	fx := loadDS(t)
	base := fx["lsgrad-11"][lsOffEffect:lsOffBlockEnd] // 3 limits, user's color step next
	if base[dsOffGradLimits] != 3 {
		t.Fatalf("fixture limits = %d, want 3", base[dsOffGradLimits])
	}
	// The capture's color change (lsgrad-11 -> 12) edited the second gradient color, +55.
	next := fx["lsgrad-12"][lsOffEffect:lsOffBlockEnd]
	var diff []int
	for i := range base {
		if base[i] != next[i] {
			diff = append(diff, i)
		}
	}
	if len(diff) == 0 || diff[0] != dsSlotBase+4*(dsGradFirstSlot+1) {
		t.Fatalf("capture's color change at %v, want +%d", diff, dsSlotBase+4*(dsGradFirstSlot+1))
	}
	red, green, blue, white := [3]byte{255, 0, 0}, [3]byte{0, 255, 0}, [3]byte{0, 0, 255}, [3]byte{255, 255, 255}
	slot := func(b []byte, j int) []byte { o := dsSlotBase + 4*(dsGradFirstSlot+j); return b[o : o+4] }
	want := func(c [3]byte) []byte { b := make([]byte, 4); lsApplyColorAt(b, 0, c[0], c[1], c[2]); return b }

	b := append([]byte(nil), base...)
	dsGradientColors(b, [][3]byte{red, green, blue, white})
	for j, c := range [][3]byte{red, green, blue, white} {
		if string(slot(b, j)) != string(want(c)) {
			t.Errorf("4 colors: slot %d = % x", j, slot(b, j))
		}
	}
	for i := 0; i < dsSlotBase+4*dsGradFirstSlot; i++ {
		if b[i] != base[i] {
			t.Errorf("byte +%d changed outside the gradient slots", i)
		}
	}
	b = append([]byte(nil), base...)
	dsGradientColors(b, [][3]byte{blue, red})
	for j, c := range [][3]byte{blue, blue, red, red} {
		if string(slot(b, j)) != string(want(c)) {
			t.Errorf("2 colors: slot %d = % x, want %v", j, slot(b, j), c)
		}
	}
	b = append([]byte(nil), base...)
	dsGradientColors(b, [][3]byte{blue, green, red})
	for j, c := range [][3]byte{blue, green, green, red} {
		if string(slot(b, j)) != string(want(c)) {
			t.Errorf("3 colors: slot %d = % x, want %v", j, slot(b, j), c)
		}
	}
}

// The D5 Next's sources (capture of 2026-11-30 choosing each in turn): every hardware source's
// ID is in D5NextSources, and the range aquasuite set when it was chosen is its default. IDs
// 0x0002-0x0009 are the software sensors.
func TestD5DataSources(t *testing.T) {
	f, err := os.Open("testdata/d5_datasources.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var blocks [][]byte
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "#") || line == "" {
			continue
		}
		_, h, _ := strings.Cut(line, " ")
		b, err := hex.DecodeString(h)
		if err != nil || len(b) != d5BlockLen {
			t.Fatalf("bad fixture line %q", line)
		}
		blocks = append(blocks, b)
	}
	seen := map[string]bool{}
	for i, b := range blocks {
		st := dsRead(b, D5NextSources)
		id := get16(b, dsOffSource)
		if id >= 0x0002 && id <= 0x0009 {
			continue // software sensors 1-8: aquasuite keeps the previous °C range (see d5SoftSources)
		}
		var src *DataSource
		for k := range D5NextSources {
			if D5NextSources[k].ID == id {
				src = &D5NextSources[k]
			}
		}
		if src == nil {
			t.Errorf("write %d: source 0x%04x isn't in D5NextSources", i, id)
			continue
		}
		seen[src.Name] = true
		if st.Source != src.Name || st.From != src.From || st.To != src.To {
			t.Errorf("write %d: %s %d-%d, want %s %d-%d", i, st.Source, st.From, st.To, src.Name, src.From, src.To)
		}
		if DataSourceOfMode(src.Name+"-bright", D5NextSources) != src.Name {
			t.Errorf("%s: mode doesn't map back to its source", src.Name)
		}
	}
	if want := len(D5NextSources) - D5SoftSensors; len(seen) != want {
		t.Errorf("capture covers %d of %d sources: %v", len(seen), want, seen)
	}
}
