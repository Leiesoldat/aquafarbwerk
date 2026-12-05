package aqua

import (
	"bufio"
	"encoding/hex"
	"os"
	"strings"
	"testing"
)

// testdata/leakshield_effects.txt: "base <hex>" (the static red config before the run) then
// "<effect> <hex>" for each aquasuite write, in the order the effects were selected.
func loadLSEffects(t *testing.T) (map[string][]byte, []string) {
	t.Helper()
	f, err := os.Open("testdata/leakshield_effects.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	m, order := map[string][]byte{}, []string{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 4096), 4096)
	for sc.Scan() {
		k, h, _ := strings.Cut(strings.TrimSpace(sc.Text()), " ")
		b, err := hex.DecodeString(h)
		if err != nil || len(b) != lsLen {
			t.Fatalf("%s: bad fixture", k)
		}
		m[k] = b
		order = append(order, k)
	}
	return m, order
}

func lsFixCRC(b []byte) {
	c := CRC16USB(b[1:lsOffCRC])
	b[lsOffCRC], b[lsOffCRC+1] = byte(c>>8), byte(c)
}

// Applying an effect's captured block to the pre-run config must reproduce aquasuite's write
// byte-for-byte: the effect lives entirely in [577:644].
func TestLeakshieldEffectBlocksReproduceCaptures(t *testing.T) {
	fx, order := loadLSEffects(t)
	for _, name := range order[1:] {
		got := append([]byte(nil), fx["base"]...)
		if err := lsApplyEffect(got, name, false, 0, 0, 0); err != nil {
			t.Fatal(err)
		}
		lsFixCRC(got)
		if string(got) != string(fx[name]) {
			t.Errorf("%s: patched config != captured write", name)
		}
		if !lsCRCOK(fx[name]) {
			t.Errorf("%s: captured CRC invalid", name)
		}
	}
	if len(order)-1 != len(lsEffectBlocks) {
		t.Errorf("fixture has %d effects, table has %d", len(order)-1, len(lsEffectBlocks))
	}
}

// The capture used red as the base color, so for effects whose primary slot held red,
// applying red must also reproduce the capture exactly — and the color must only ever land
// in the primary slot.
func TestLeakshieldEffectPrimarySlot(t *testing.T) {
	fx, _ := loadLSEffects(t)
	for name, slot := range lsPrimarySlot {
		off := lsOffHue + 4*slot
		got := append([]byte(nil), fx["base"]...)
		if err := lsApplyEffect(got, name, true, 0, 0, 255); err != nil {
			t.Fatal(err)
		}
		if got[off] != 0x04 || got[off+1] != 0x00 || got[off+2] != 0xff || got[off+3] != 0xff {
			t.Errorf("%s: blue not in slot %d: % x", name, slot, got[off:off+4])
		}
		want := append([]byte(nil), fx["base"]...)
		_ = lsApplyEffect(want, name, false, 0, 0, 0)
		for i := range got {
			if (i < off || i >= off+4) && got[i] != want[i] {
				t.Errorf("%s: byte %d changed outside slot %d", name, i, slot)
			}
		}
		if string(fx[name][off:off+4]) == "\x00\x00\xff\xff" { // red in the capture
			red := append([]byte(nil), fx["base"]...)
			_ = lsApplyEffect(red, name, true, 255, 0, 0)
			lsFixCRC(red)
			if string(red) != string(fx[name]) {
				t.Errorf("%s: red base color doesn't reproduce the capture", name)
			}
		}
	}
}

// Shared effects use the D5 Next's selector values; every mode advertised has a block.
func TestLeakshieldEffectSelectors(t *testing.T) {
	for name, h := range lsEffectBlocks {
		b, _ := hex.DecodeString(h[:2])
		if v, ok := Effects[name]; ok && v != b[0] {
			t.Errorf("%s: selector %02x, D5 Next uses %02x", name, b[0], v)
		}
		if leakshieldEffectName(b[0]) != name {
			t.Errorf("%s: reverse lookup failed", name)
		}
	}
	for _, m := range LeakshieldLightingModes() {
		_, ds := lsDSModes[m.Name]
		if _, blend := BlendModeSource(m.Name); blend {
			ds = true // computed by the plugin, no effect block
		}
		if _, ok := lsEffectBlocks[m.Name]; !ok && !ds && m.Name != "off" && m.Name != "status" {
			t.Errorf("mode %s has no effect block", m.Name)
		}
	}
}

// The LEAKSHIELD's effect block has the D5 Next's layout (aquasuite capture 2026-12-04,
// Rotating rainbow): speed +19..20, color range +21..22, reverse 0x02 at +2, source +3..4
// (pressure 0x0000) with its range 0-1000 mbar at +7..10 / +13..16, speed by data source
// 0x40 at +1.
func TestLeakshieldRainbowParams(t *testing.T) {
	blk, _ := hex.DecodeString(lsEffectBlocks["rainbow"])
	src, ok := SourceByName(LeakshieldEffectSources, "")
	if !ok || src.Name != "pressure" {
		t.Fatalf("default source %+v, want pressure", src)
	}
	p := EffectParams{Values: map[string]int{"speed": 40, "color_range": 100}, Reverse: true,
		Control1By: &[2]int{0, 1000}}
	if pr := p.ProblemForOn("rainbow", LeakshieldEffectSources); pr != "" {
		t.Fatal(pr)
	}
	d5ApplyParams(blk, EffectDefs["rainbow"], p, src)
	if got := get16(blk, 19); got != 40 {
		t.Errorf("speed %d, want 40", got)
	}
	if got := get16(blk, 21); got != 100 {
		t.Errorf("color range %d, want 100", got)
	}
	if blk[2]&0x02 == 0 {
		t.Error("reverse bit not set")
	}
	if got := get16(blk, 3); got != 0x0000 {
		t.Errorf("source 0x%04x, want pressure 0x0000", got)
	}
	if blk[1]&0x40 == 0 || get16(blk, 7) != 0 || get16(blk, 9) != 1000 {
		t.Errorf("speed by data source: flags 0x%02x range %d-%d, want 0x40 0-1000", blk[1], get16(blk, 7), get16(blk, 9))
	}
	if pr := p.ProblemForOn("rainbow", D5NextSources); pr != "" {
		t.Errorf("D5 Next default source rejected: %s", pr)
	}
	if pr := (EffectParams{Source: "pressure"}).ProblemForOn("rainbow", D5NextSources); pr == "" {
		t.Error("pressure accepted as a D5 Next source")
	}
}

// Color gradient (aquasuite capture 2026-12-04): limits 500 / 600 / 1000 on a 0-1000 bar, four
// colors from slot 2, reverse direction 0x08 and reverse rotation 0x10 at +2, rotation +23..24.
func TestLeakshieldColorGradientParams(t *testing.T) {
	blk, _ := hex.DecodeString(lsEffectBlocks["colorgradient"])
	def := EffectDefs["colorgradient"]
	src, _ := SourceByName(LeakshieldEffectSources, "")
	p := EffectParams{ColorList: []string{"#ff0000", "#00ff00", "#0000ff", "#ffffff"},
		Limits: []int{500, 600, 1000}, LimitRange: &[2]int{0, 1000}, Values: map[string]int{"rotation": 34},
		Switches: map[string]bool{"reverse_rotation": true}, Reverse: true}
	if pr := p.ProblemForOn("colorgradient", LeakshieldEffectSources); pr != "" {
		t.Fatal(pr)
	}
	d5ApplyParams(blk, def, p, src)
	if got := get16(blk, 25); got != 3 {
		t.Errorf("limit count %d, want 3", got)
	}
	for i, want := range []uint16{500, 600, 1000} {
		if got := get16(blk, 27+2*i); got != want {
			t.Errorf("limit %d = %d, want %d", i+1, got, want)
		}
	}
	if get16(blk, 19) != 0 || get16(blk, 21) != 1000 {
		t.Errorf("bar %d-%d, want 0-1000", get16(blk, 19), get16(blk, 21))
	}
	if get16(blk, 23) != 34 {
		t.Errorf("rotation %d, want 34", get16(blk, 23))
	}
	if blk[2] != 0x07|0x08|0x10 {
		t.Errorf("+2 = 0x%02x, want 0x1f (defaults 0x07, reverse 0x08, reverse rotation 0x10)", blk[2])
	}
	for i, hue := range []uint16{0, 512, 1024} {
		if got := get16(blk, 43+4*(2+i)); got != hue {
			t.Errorf("color %d hue %d, want %d", i+1, got, hue)
		}
	}
	if blk[43+4*5+2] != 0 || blk[43+4*5+3] != 255 {
		t.Errorf("color 4 sat %d val %d, want white", blk[43+4*5+2], blk[43+4*5+3])
	}
}

// Pressure reads below zero (the LEAKSHIELD holds the loop below ambient), so its ranges and
// limits can be negative: written as signed 16 bits. Pump Speed's can't.
func TestLeakshieldNegativePressure(t *testing.T) {
	p := EffectParams{Source: "pressure", ColorList: []string{"#ff0000", "#00ff00"}, Limits: []int{-20},
		LimitRange: &[2]int{-50, 10}, Control1By: &[2]int{-50, 10}}
	if pr := p.ProblemForOn("colorgradient", LeakshieldEffectSources); pr != "" {
		t.Fatal(pr)
	}
	blk, _ := hex.DecodeString(lsEffectBlocks["colorgradient"])
	src, _ := SourceByName(LeakshieldEffectSources, "pressure")
	d5ApplyParams(blk, EffectDefs["colorgradient"], p, src)
	if got := int16(get16(blk, 27)); got != -20 {
		t.Errorf("limit %d, want -20", got)
	}
	if got := int16(get16(blk, 19)); got != -50 {
		t.Errorf("bar start %d, want -50", got)
	}
	if got := int16(get16(blk, 7)); got != -50 {
		t.Errorf("rotation by data source from %d, want -50", got)
	}
	p.Source = "pumpspeed"
	if pr := p.ProblemForOn("colorgradient", LeakshieldEffectSources); pr == "" {
		t.Error("negative limits accepted for Pump Speed")
	}
}
