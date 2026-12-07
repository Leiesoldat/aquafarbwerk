package aqua

import (
	"bufio"
	"encoding/hex"
	"os"
	"strings"
	"testing"
)

// testdata/d5next_effects.txt: "<effect> <hex>" for each aquasuite config write (report 0x03,
// 809 bytes), in the order the effects were selected (base color red).
func loadD5Effects(t *testing.T) ([]string, [][]byte) {
	return loadD5Fixture(t, "testdata/d5next_effects.txt")
}

func loadD5Fixture(t *testing.T, path string) ([]string, [][]byte) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var names []string
	var cfgs [][]byte
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 4096), 4096)
	for sc.Scan() {
		k, h, _ := strings.Cut(strings.TrimSpace(sc.Text()), " ")
		b, err := hex.DecodeString(h)
		if err != nil {
			t.Fatalf("%s: bad hex", k)
		}
		if len(b) != d5nLen {
			t.Fatalf("%s: %d bytes, want %d", k, len(b), d5nLen)
		}
		names, cfgs = append(names, k), append(cfgs, b)
	}
	return names, cfgs
}

func d5FixCRC(b []byte) {
	c := CRC16USB(b[1:offCRC])
	b[offCRC], b[offCRC+1] = byte(c>>8), byte(c)
}

func d5CRCOK(b []byte) bool {
	return CRC16USB(b[1:offCRC]) == uint16(b[offCRC])<<8|uint16(b[offCRC+1])
}

// Applying each effect's block to the previous write must reproduce aquasuite's next write
// byte-for-byte: the effect lives entirely in [663:730).
func TestD5EffectBlocksReproduceCaptures(t *testing.T) {
	names, cfgs := loadD5Effects(t)
	for i, name := range names {
		if !d5CRCOK(cfgs[i]) {
			t.Errorf("%s: captured CRC invalid", name)
		}
		prev := cfgs[0]
		if i > 0 {
			prev = cfgs[i-1]
		}
		got := append([]byte(nil), prev...)
		if err := d5ApplyEffect(got, name, false, 0, 0, 0); err != nil {
			t.Fatal(err)
		}
		d5FixCRC(got)
		if string(got) != string(cfgs[i]) {
			t.Errorf("%s: patched config != captured write", name)
		}
		if Effects[name] != cfgs[i][offEffect] || d5EffectName(cfgs[i][offEffect]) != name {
			t.Errorf("%s: selector lookup mismatch (0x%02x)", name, cfgs[i][offEffect])
		}
	}
	if len(names) != len(D5NextEffects()) {
		t.Errorf("fixture has %d effects, table has %d", len(names), len(D5NextEffects()))
	}
}

// With the capture's red base color, every effect whose primary slot held red (and every
// self-colored effect) must reproduce the capture exactly; a blue base color must only land
// in the primary slot, never in the master brightness.
func TestD5EffectColor(t *testing.T) {
	names, cfgs := loadD5Effects(t)
	for i, name := range names {
		prev := cfgs[0]
		if i > 0 {
			prev = cfgs[i-1]
		}
		slot, colored := d5Primary(name)
		off := offEffect + d5SlotBase + 4*slot
		if !colored || string(cfgs[i][off:off+3]) == "\x00\x00\xff" {
			red := append([]byte(nil), prev...)
			_ = d5ApplyEffect(red, name, true, 255, 0, 0)
			d5FixCRC(red)
			if string(red) != string(cfgs[i]) {
				t.Errorf("%s: red base color doesn't reproduce the capture", name)
			}
		}
		if !colored {
			continue
		}
		got := append([]byte(nil), prev...)
		_ = d5ApplyEffect(got, name, true, 0, 0, 255)
		want := append([]byte(nil), prev...)
		_ = d5ApplyEffect(want, name, false, 0, 0, 0)
		if got[off] != 0x04 || got[off+1] != 0x00 || got[off+2] != 0xff || got[off+3] != 0xff {
			t.Errorf("%s: blue not in slot %d: % x", name, slot, got[off:off+4])
		}
		for j := range got {
			if (j < off || j >= off+4) && got[j] != want[j] {
				t.Errorf("%s: byte %d changed outside slot %d", name, j, slot)
			}
		}
	}
}

// Every advertised CoolerControl mode has a block, none of them is host-driven, and modes that
// take a color have a primary slot.
func TestD5LightingModes(t *testing.T) {
	for _, m := range LightingModes() {
		if m.Name == "off" || m.Name == "status" {
			continue
		}
		if _, ok := d5EffectBlock(m.Name); !ok {
			t.Errorf("mode %s has no effect block", m.Name)
		}
		if d5HostDriven[m.Name] {
			t.Errorf("mode %s is host-driven", m.Name)
		}
		if _, ok := d5Primary(m.Name); ok != (m.MaxColors > 0) {
			t.Errorf("mode %s: MaxColors=%d but primary slot=%v", m.Name, m.MaxColors, ok)
		}
	}
}

// Strip capture (testdata/d5strip_effects.txt, same effect order): applying each effect to the
// strip block of the previous write must reproduce aquasuite's next write byte-for-byte, and
// strip writes must never touch the pump ring's block, brightness or on/off flag.
func TestD5StripReproducesCaptures(t *testing.T) {
	names, cfgs := loadD5Fixture(t, "testdata/d5strip_effects.txt")
	if len(names) != len(D5NextEffects()) {
		t.Fatalf("fixture has %d effects, table has %d", len(names), len(D5NextEffects()))
	}
	for i, name := range names {
		if !d5CRCOK(cfgs[i]) {
			t.Errorf("%s: captured CRC invalid", name)
		}
		prev := cfgs[0]
		if i > 0 {
			prev = cfgs[i-1]
		}
		for _, withColor := range []bool{false, true} {
			got := append([]byte(nil), prev...)
			if err := d5ApplyEffectOn(got, d5Strip, name, withColor, 255, 0, 0); err != nil {
				t.Fatal(err)
			}
			d5FixCRC(got)
			slot, colored := d5Primary(name)
			off := offStripEffect + d5SlotBase + 4*slot
			if !withColor || !colored || string(cfgs[i][off:off+4]) == "\x00\x00\xff\xff" {
				if string(got) != string(cfgs[i]) {
					t.Errorf("%s (withColor=%v): patched config != captured write", name, withColor)
				}
			}
			if string(got[offEffect:offEffect+d5BlockLen]) != string(prev[offEffect:offEffect+d5BlockLen]) ||
				got[offBright] != prev[offBright] || got[offOnOff] != prev[offOnOff] {
				t.Errorf("%s: strip write touched the pump ring", name)
			}
		}
		if d5EffectName(cfgs[i][offStripEffect]) != name {
			t.Errorf("%s: strip selector 0x%02x lookup failed", name, cfgs[i][offStripEffect])
		}
	}
}

// A strip color lands entirely (hue, sat and value) in the effect's primary slot, and pump
// writes never touch the strip block.
func TestD5StripColorAndIsolation(t *testing.T) {
	_, cfgs := loadD5Fixture(t, "testdata/d5strip_effects.txt")
	base := cfgs[len(cfgs)-1]
	for _, name := range D5NextEffects() {
		slot, colored := d5Primary(name)
		if colored {
			got := append([]byte(nil), base...)
			_ = d5ApplyEffectOn(got, d5Strip, name, true, 0, 0, 128) // dim blue
			want := append([]byte(nil), base...)
			_ = d5ApplyEffectOn(want, d5Strip, name, false, 0, 0, 0)
			off := offStripEffect + d5SlotBase + 4*slot
			if got[off] != 0x04 || got[off+1] != 0x00 || got[off+2] != 0xff || got[off+3] != 0x80 {
				t.Errorf("%s: dim blue not in strip slot %d: % x", name, slot, got[off:off+4])
			}
			for j := range got {
				if (j < off || j >= off+4) && got[j] != want[j] {
					t.Errorf("%s: byte %d changed outside strip slot %d", name, j, slot)
				}
			}
		}
		pump := append([]byte(nil), base...)
		_ = d5ApplyEffect(pump, name, true, 0, 0, 255)
		if string(pump[offStripEffect:offStripEffect+d5BlockLen]) != string(base[offStripEffect:offStripEffect+d5BlockLen]) {
			t.Errorf("%s: pump write touched the strip block", name)
		}
	}
	status := false // the RGBpx LED offers System Load too (2026-12-02)
	for _, m := range StripLightingModes() {
		status = status || m.Name == "status"
	}
	if !status {
		t.Error("strip doesn't offer System Load")
	}
}

// Effects never touch the pump's master brightness (it belongs to the brightness slider), even
// for a dark color or the black CoolerControl sends self-colored effects.
func TestD5EffectsLeaveBrightness(t *testing.T) {
	_, cfgs := loadD5Effects(t)
	for _, name := range D5NextEffects() {
		for _, ch := range []d5Channel{d5Pump, d5Strip} {
			got := append([]byte(nil), cfgs[0]...)
			got[offBright] = 0x42
			_ = d5ApplyEffectOn(got, ch, name, true, 0, 0, 0)
			if got[offBright] != 0x42 {
				t.Errorf("%s/%s: master brightness changed to 0x%02x", ch.name, name, got[offBright])
			}
		}
	}
	for pct, want := range map[int]byte{0: 0, 50: 0x80, 100: 0xff, -5: 0, 150: 0xff} {
		if got := BrightnessPercentToByte(pct); got != want {
			t.Errorf("BrightnessPercentToByte(%d) = 0x%02x, want 0x%02x", pct, got, want)
		}
	}
	for pct := 0; pct <= 100; pct++ {
		if BrightnessByteToPercent(BrightnessPercentToByte(pct)) != pct {
			t.Errorf("brightness %d%% doesn't round-trip", pct)
		}
	}
}

// Rotating rainbow's settings (capture of 2026-11-30, pump ring): each of aquasuite's writes
// is reproduced from the one before by d5ApplyParams. The steps: speed-by-source range from
// 20 to 0 and 70 to 100, speed-by-source off, speed 0/20/40/60/81/80/100/51/50, brightness-
// by-source on (20-70), its range to 0-70 and 0-100, off, color range
// 80/59/60/40/20/0/100, reverse on and off.
func TestD5RainbowParams(t *testing.T) {
	f, err := os.Open("testdata/d5_rainbow_params.txt")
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
	rp := func(a, b int) *[2]int { return &[2]int{a, b} }
	steps := []EffectParams{{Control1By: rp(0, 70)}, {Control1By: rp(0, 100)}, {}}
	for _, v := range []int{0, 20, 40, 60, 81, 80, 100, 51, 50} {
		steps = append(steps, EffectParams{Values: map[string]int{"speed": v}})
	}
	steps = append(steps, EffectParams{Control2By: rp(20, 70)}, EffectParams{Control2By: rp(0, 70)},
		EffectParams{Control2By: rp(0, 100)}, EffectParams{})
	for _, v := range []int{80, 59, 60, 40, 20, 0, 100} {
		steps = append(steps, EffectParams{Values: map[string]int{"color_range": v}})
	}
	steps = append(steps, EffectParams{Reverse: true}, EffectParams{})
	if len(blocks) != len(steps)+1 {
		t.Fatalf("%d blocks for %d steps", len(blocks), len(steps))
	}
	for i, p := range steps {
		got := append([]byte(nil), blocks[i]...)
		d5ApplyParams(got, EffectDefs["rainbow"], p, D5NextSources[0])
		if string(got) != string(blocks[i+1]) {
			t.Errorf("step %d (%+v):\n got %x\nwant %x", i+1, p, got, blocks[i+1])
		}
	}
	if d5EffectName(blocks[0][0]) != "rainbow" || !EffectHasParams("rainbow") {
		t.Error("fixture isn't Rotating rainbow")
	}
}

// Attenuation (capture of 2026-11-30, pump ring): rising values 1/16/21/40/60/80/100/51/50/1,
// then falling values 21/20/39/40/60/80/100/50/1; each write reproduced from the one before.
func TestD5Attenuation(t *testing.T) {
	f, err := os.Open("testdata/d5_attenuation.txt")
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
	ip := func(v int) *int { return &v }
	var steps []EffectParams
	for _, v := range []int{1, 16, 21, 40, 60, 80, 100, 51, 50, 1} {
		steps = append(steps, EffectParams{Rising: ip(v)})
	}
	for _, v := range []int{21, 20, 39, 40, 60, 80, 100, 50, 1} {
		steps = append(steps, EffectParams{Falling: ip(v)})
	}
	if len(blocks) != len(steps)+1 {
		t.Fatalf("%d blocks for %d steps", len(blocks), len(steps))
	}
	for i, p := range steps {
		got := append([]byte(nil), blocks[i]...)
		d5ApplyAttenuation(got, p)
		if string(got) != string(blocks[i+1]) {
			t.Errorf("step %d (%+v):\n got %x\nwant %x", i+1, p, got, blocks[i+1])
		}
	}
	// Every captured effect block starts with aquasuite's defaults, 10 and 15 (not the sound
	// and AMBIENTpx effects: Sound bars has 1/1 there, likely its own settings).
	for _, name := range D5NextEffects() {
		if d5HostDriven[name] {
			continue
		}
		h, _ := d5EffectBlock(name)
		b, _ := hex.DecodeString(h)
		if b[fxOffRising] != 10 || b[fxOffFalling] != 15 {
			t.Errorf("%s: attenuation %d/%d", name, b[fxOffRising], b[fxOffFalling])
		}
	}
	if (EffectParams{Rising: ip(0)}).ProblemFor("rainbow") == "" || (EffectParams{Falling: ip(101)}).ProblemFor("rainbow") == "" {
		t.Error("out-of-range attenuation accepted")
	}
}

// Rotating rainbow's "by data source" controls can follow any D5 Next source: its ID goes to
// +3..4 (the capture of 2026-11-30 choosing each source changed only that and the ranges).
func TestD5RainbowSource(t *testing.T) {
	blk, _ := hex.DecodeString(lsEffectBlocks["rainbow"])
	r := [2]int{0, 2500}
	p := EffectParams{Control1By: &r, Source: "pumpspeed"}
	if pr := p.ProblemFor("rainbow"); pr != "" {
		t.Fatal(pr)
	}
	src, _ := D5SourceByName(p.Source)
	d5ApplyParams(blk, EffectDefs["rainbow"], p, src)
	if get16(blk, dsOffSource) != 0x000c || blk[dsOffFlags] != fxCtl1 || get16(blk, dsOffTo) != 2500 {
		t.Errorf("block % x", blk[:17])
	}
	if (EffectParams{Source: "aquaero"}).ProblemFor("rainbow") == "" {
		t.Error("unknown source accepted")
	}
	if s, ok := D5SourceByName(""); !ok || s.Name != "water" {
		t.Error(`"" isn't Water Temp`)
	}
}

// loadBlocks reads a fixture of "<n> <hex>" effect blocks (lines starting with # skipped).
func loadBlocks(t *testing.T, name string) [][]byte {
	t.Helper()
	f, err := os.Open("testdata/" + name)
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
	return blocks
}

// Swiping rainbow's settings (capture of 2026-11-30, pump ring): point color, strip color,
// each of the five sliders stepped, reverse on and off; each write reproduced from the one
// before.
func TestD5SwipingParams(t *testing.T) {
	blocks := loadBlocks(t, "d5_swiping_params.txt")
	def := EffectDefs["swipingrainbow"]
	steps := []EffectParams{
		{Colors: map[string]string{"point": "#ff0081"}},
		{Colors: map[string]string{"strip": "#ff6b16"}},
	}
	for _, s := range []struct {
		key  string
		vals []int
	}{
		{"point_speed", []int{1, 20, 41, 40, 60, 80, 100, 50, 21, 20}},
		{"point_smoothness", []int{1, 21, 20, 40, 60, 80, 100, 50, 20}},
		{"point_size", []int{1, 20, 40, 59, 60, 80, 100, 50, 20}},
		{"color_change_speed", []int{1, 20, 40, 60, 80, 100, 50, 20}},
		{"color_range", []int{1, 21, 20, 41, 40, 60, 80, 100, 50, 20}},
	} {
		for _, v := range s.vals {
			steps = append(steps, EffectParams{Values: map[string]int{s.key: v}})
		}
	}
	steps = append(steps, EffectParams{Reverse: true}, EffectParams{})
	if len(blocks) != len(steps)+1 {
		t.Fatalf("%d blocks for %d steps", len(blocks), len(steps))
	}
	for i, p := range steps {
		if pr := p.ProblemFor("swipingrainbow"); pr != "" {
			t.Fatalf("step %d: %s", i+1, pr)
		}
		got := append([]byte(nil), blocks[i]...)
		d5ApplyParams(got, def, p, D5NextSources[0])
		if string(got) != string(blocks[i+1]) {
			t.Errorf("step %d (%+v):\n got %x\nwant %x", i+1, p, got, blocks[i+1])
		}
	}
	// The defaults are aquasuite's (the captured block before any change).
	for _, st := range def.Settings {
		if v := int(get16(blocks[0], st.Off)); v != st.Default {
			t.Errorf("%s: default %d, block has %d", st.Key, st.Default, v)
		}
	}
	if (EffectParams{Values: map[string]int{"speed": 10}}).ProblemFor("swipingrainbow") == "" ||
		(EffectParams{Values: map[string]int{"point_size": 0}}).ProblemFor("swipingrainbow") == "" {
		t.Error("an unknown setting or an out-of-range value was accepted")
	}
}

// Single color with both data-source controls on at once (aquasuite shows two independent
// switches: brightness 0x40 with the range at +7..10, saturation 0x80 with +13..16).
func TestD5StaticControls(t *testing.T) {
	blk, _ := hex.DecodeString(lsEffectBlocks["static"])
	p := EffectParams{Control1By: &[2]int{20, 40}, Control2By: &[2]int{25, 60}, Source: "flow"}
	if pr := p.ProblemFor("static"); pr != "" {
		t.Fatal(pr)
	}
	src, _ := D5SourceByName(p.Source)
	d5ApplyParams(blk, EffectDefs["static"], p, src)
	if blk[dsOffFlags] != dsBrightness|dsSaturation || get16(blk, dsOffSource) != 0x0001 ||
		get16(blk, dsOffFrom) != 20 || get16(blk, dsOffTo) != 40 || get16(blk, dsOffFrom2) != 25 || get16(blk, dsOffTo2) != 60 {
		t.Errorf("block % x", blk[:17])
	}
	if EffectDefs["static"].Controls != [2]string{"brightness", "saturation"} {
		t.Error("Single color's controls")
	}
}

// Every decoded effect's defaults are what aquasuite's captured block for it holds.
func TestEffectDefDefaults(t *testing.T) {
	for name, def := range EffectDefs {
		h, ok := d5EffectBlock(name)
		if !ok {
			h, ok = lsEffectBlocks[name] // LEAKSHIELD-only effects (Color gradient)
		}
		if !ok {
			t.Errorf("%s: no captured block", name)
			continue
		}
		b, _ := hex.DecodeString(h)
		for _, st := range def.Settings {
			if v := int(get16(b, st.Off)); v != st.Default {
				t.Errorf("%s %s: default %d, block has %d", name, st.Key, st.Default, v)
			}
		}
	}
}

// Every effect's settings apply to the RGBpx header as they do to the pump ring: in aquasuite's
// capture of all effects on the header (d5strip_effects.txt), each effect's block is the pump
// ring's default block (except Sound bars' source, +4), so every decoded offset, default,
// switch, color count and limit holds there too.
func TestEffectDefsOnStrip(t *testing.T) {
	names, cfgs := loadD5Fixture(t, "testdata/d5strip_effects.txt")
	strip := map[string][]byte{}
	for i, name := range names {
		strip[name] = cfgs[i][offStripEffect : offStripEffect+d5BlockLen]
	}
	for name, def := range EffectDefs {
		if name == "colorgradient" {
			continue // LEAKSHIELD only
		}
		b, ok := strip[name]
		if !ok {
			t.Errorf("%s: not in the RGBpx capture", name)
			continue
		}
		h, _ := d5EffectBlock(name)
		pump, _ := hex.DecodeString(h)
		for i := range pump {
			if b[i] != pump[i] && !(name == "soundbars" && i == 4) {
				t.Errorf("%s: RGBpx block differs from the pump ring's at +%d (%02x, %02x)", name, i, b[i], pump[i])
			}
		}
		for _, st := range def.Settings {
			if v := int(get16(b, st.Off)); v != st.Default {
				t.Errorf("%s %s on RGBpx: default %d, block has %d", name, st.Key, st.Default, v)
			}
		}
		for _, sw := range def.Switches {
			off := fxOffDir
			if o, ok := def.SwitchOff[sw.Key]; ok {
				off = o
			}
			if (b[off]&sw.Bit != 0) != sw.Default {
				t.Errorf("%s %s on RGBpx: default %v", name, sw.Key, sw.Default)
			}
		}
		if l := def.ColorList; l != nil && int(get16(b, l.CountOff))+l.CountLess != len(l.Default) {
			t.Errorf("%s on RGBpx: %d colors by default, block has %d", name, len(l.Default), int(get16(b, l.CountOff))+l.CountLess)
		}
		if l := def.Limits; l != nil {
			for i, v := range l.Default {
				if int(get16(b, l.Off+2*i)) != v {
					t.Errorf("%s on RGBpx: limit %d default %d", name, i, v)
				}
			}
		}
	}
}

// Reverse direction is only accepted for effects whose bit is known.
func TestEffectReverseKnown(t *testing.T) {
	if !EffectDefs["rainbow"].Reverse || !EffectDefs["swipingrainbow"].Reverse || EffectDefs["breathing"].Reverse {
		t.Error("Reverse flags")
	}
	if (EffectParams{Reverse: true}).ProblemFor("breathing") == "" {
		t.Error("reverse accepted for Breathing, which has none")
	}
	if pr := (EffectParams{Reverse: true}).ProblemFor("swipingrainbow"); pr != "" {
		t.Error(pr)
	}
}

// Color shift's reverse direction (capture of 2026-11-30: on, then off) is +2 0x02.
func TestD5ColorShiftReverse(t *testing.T) {
	blocks := loadBlocks(t, "d5_colorshift_reverse.txt")
	if len(blocks) != 2 || d5EffectName(blocks[0][0]) != "colorshift" {
		t.Fatalf("fixture: %d blocks", len(blocks))
	}
	def := EffectDefs["colorshift"]
	for i, rev := range []bool{true, false} {
		got := append([]byte(nil), blocks[1-i]...)
		d5ApplyParams(got, def, EffectParams{Reverse: rev}, D5NextSources[0])
		if string(got) != string(blocks[i]) {
			t.Errorf("reverse %v:\n got %x\nwant %x", rev, got, blocks[i])
		}
	}
}

// Color change's settings (capture of 2026-11-30, pump ring): speed and the Fade, Random color
// and Slide colors switches, each write reproduced from the one before. The last write only
// chooses a data source without switching a control on (aquasuite then stores the source and
// its default range anyway; aquapx does that once a control is on), so it isn't compared.
func TestD5ColorChangeParams(t *testing.T) {
	blocks := loadBlocks(t, "d5_colorchange_params.txt")
	def := EffectDefs["colorchange"]
	sp := func(v int) EffectParams { return EffectParams{Values: map[string]int{"speed": v}} }
	sw := func(k string, on bool) EffectParams { return EffectParams{Switches: map[string]bool{k: on}} }
	steps := []EffectParams{sp(28), sp(53), sp(74), sp(100), sp(39),
		sw("fade", false), sw("fade", true), sw("random", true), sw("random", false),
		sw("slide", true), sw("slide", false), sp(43)}
	if len(blocks) != len(steps)+2 {
		t.Fatalf("%d blocks for %d steps", len(blocks), len(steps))
	}
	for i, p := range steps {
		if pr := p.ProblemFor("colorchange"); pr != "" {
			t.Fatalf("step %d: %s", i+1, pr)
		}
		got := append([]byte(nil), blocks[i]...)
		d5ApplyParams(got, def, p, D5NextSources[0])
		if string(got) != string(blocks[i+1]) {
			t.Errorf("step %d (%+v):\n got %x\nwant %x", i+1, p, got, blocks[i+1])
		}
	}
	// A color list fills the first slots and sets the count.
	blk := append([]byte(nil), blocks[0]...)
	d5ApplyParams(blk, def, EffectParams{ColorList: []string{"#0000ff", "#00ff00", "#ff0000"}}, D5NextSources[0])
	if get16(blk, 21) != 3 || blk[d5SlotBase+3] != 0xff || get16(blk, d5SlotBase) != 1024 || get16(blk, d5SlotBase+8) != 0 {
		t.Errorf("color list block % x", blk[19:59])
	}
	if (EffectParams{ColorList: make([]string, 7)}).ProblemFor("colorchange") == "" ||
		(EffectParams{Switches: map[string]bool{"reverse": true}}).ProblemFor("colorchange") == "" {
		t.Error("7 colors or an unknown switch accepted")
	}
	// aquasuite's defaults: 2 colors (red, yellow), Fade on.
	b, _ := hex.DecodeString(lsEffectBlocks["colorchange"])
	if int(get16(b, def.ColorList.CountOff)) != len(def.ColorList.Default) {
		t.Error("default color count")
	}
	for _, s := range def.Switches {
		if (b[fxOffDir]&s.Bit != 0) != s.Default {
			t.Errorf("%s default", s.Key)
		}
	}
}

// Color sequence's settings (capture of 2026-11-30, pump ring), each write reproduced from the
// one before: a color removed (6 to 5), Speed, Smoothness (which goes to 0) and Color change
// speed, then Reverse direction and Random color on and off.
func TestD5ColorSequenceParams(t *testing.T) {
	blocks := loadBlocks(t, "d5_colorsequence_params.txt")
	def := EffectDefs["colorsequence"]
	const r, y = "#ff0000", "#ffff00"
	v := func(k string, n int) EffectParams { return EffectParams{Values: map[string]int{k: n}} }
	steps := []EffectParams{{ColorList: []string{r, y, r, r, r}}}
	for _, n := range []int{1, 23, 77, 100, 44} {
		steps = append(steps, v("speed", n))
	}
	for _, n := range []int{0, 39, 83, 100, 50} {
		steps = append(steps, v("smoothness", n))
	}
	for _, n := range []int{1, 33, 85, 100, 42} {
		steps = append(steps, v("color_change_speed", n))
	}
	steps = append(steps, EffectParams{Reverse: true}, EffectParams{},
		EffectParams{Switches: map[string]bool{"random": true}}, EffectParams{Switches: map[string]bool{"random": false}})
	if len(blocks) != len(steps)+1 {
		t.Fatalf("%d blocks", len(blocks))
	}
	for i, p := range steps {
		if pr := p.ProblemFor("colorsequence"); pr != "" {
			t.Fatalf("write %d: %s", i+1, pr)
		}
		got := append([]byte(nil), blocks[i]...)
		d5ApplyParams(got, def, p, D5NextSources[0])
		if string(got) != string(blocks[i+1]) {
			t.Errorf("write %d (%+v):\n got %x\nwant %x", i+1, p, got, blocks[i+1])
		}
	}
	// aquasuite's defaults: 2 colors (red, yellow), switches off.
	b, _ := hex.DecodeString(lsEffectBlocks["colorsequence"])
	if int(get16(b, def.ColorList.CountOff)) != len(def.ColorList.Default) || b[fxOffDir] != 0 {
		t.Error("default colors or switches")
	}
	if (EffectParams{Values: map[string]int{"speed": 0}}).ProblemFor("colorsequence") == "" ||
		(EffectParams{Values: map[string]int{"smoothness": 0}}).ProblemFor("colorsequence") != "" {
		t.Error("speed 0 accepted or smoothness 0 refused")
	}
}

// Sequence's settings (capture of 2026-11-30, pump ring), each write reproduced from the one
// before: the second color changed, a red color added and removed, Fade, Random color and
// Reverse direction on and off, then Speed, Smoothness, Delay after and Delay before sequence.
func TestD5SequenceParams(t *testing.T) {
	blocks := loadBlocks(t, "d5_sequence_params.txt")
	def := EffectDefs["sequence"]
	const r, v2 = "#ff0000", "#8c12ff"
	v := func(k string, n int) EffectParams { return EffectParams{Values: map[string]int{k: n}} }
	sw := func(k string, on bool) EffectParams { return EffectParams{Switches: map[string]bool{k: on}} }
	steps := []EffectParams{{ColorList: []string{r, v2}}, {ColorList: []string{r, v2, r}}, {ColorList: []string{r, v2}},
		sw("fade", true), sw("fade", false), sw("random", true), sw("random", false), {Reverse: true}, {}}
	for _, s := range []struct {
		k  string
		ns []int
	}{{"speed", []int{1, 80, 100, 32, 24, 20}}, {"smoothness", []int{0, 68, 100, 30}},
		{"delay_after", []int{1, 61, 100, 10}}, {"delay_before", []int{1, 66, 100, 4, 5}}} {
		for _, n := range s.ns {
			steps = append(steps, v(s.k, n))
		}
	}
	if len(blocks) != len(steps)+1 {
		t.Fatalf("%d blocks for %d steps", len(blocks), len(steps))
	}
	for i, p := range steps {
		if pr := p.ProblemFor("sequence"); pr != "" {
			t.Fatalf("write %d: %s", i+1, pr)
		}
		got := append([]byte(nil), blocks[i]...)
		d5ApplyParams(got, def, p, D5NextSources[0])
		if string(got) != string(blocks[i+1]) {
			t.Errorf("write %d (%+v):\n got %x\nwant %x", i+1, p, got, blocks[i+1])
		}
	}
	// aquasuite's defaults: background #0f0f0f, red and blue, switches off.
	b, _ := hex.DecodeString(lsEffectBlocks["sequence"])
	if int(get16(b, def.ColorList.CountOff)) != len(def.ColorList.Default) || b[fxOffDir] != 0 {
		t.Error("default colors or switches")
	}
	if (EffectParams{ColorList: make([]string, 6)}).ProblemFor("sequence") == "" {
		t.Error("6 colors accepted (5 fit after the background)")
	}
}

// Scanner's and Laser's settings (captures of 2026-11-30, pump ring), each write reproduced from
// the one before: (after write 1, the data source removed, which aquapx doesn't do) color
// changes, Speed and Smoothness (both go to 0), Width, then each switch on and off.
func TestD5ScannerParams(t *testing.T) {
	testScannerLike(t, "scanner", []EffectParams{
		{Colors: map[string]string{"background": "#6b6b6b"}},
		{Colors: map[string]string{"color2": "#1aff8b"}},
	}, [][]int{{0, 52, 100, 25}, {0, 52, 100, 40}, {1, 59, 100, 20}})
}

func TestD5LaserParams(t *testing.T) {
	testScannerLike(t, "laser", []EffectParams{
		{Colors: map[string]string{"background": "#686868"}},
		{Colors: map[string]string{"color2": "#f71bff"}},
		{Colors: map[string]string{"color1": "#fff11b"}},
	}, [][]int{{0, 66, 100, 25}, {0, 63, 100, 40}, {1, 65, 100, 20}})
}

func testScannerLike(t *testing.T, name string, steps []EffectParams, sliders [][]int) {
	t.Helper()
	blocks := loadBlocks(t, "d5_"+name+"_params.txt")
	def := EffectDefs[name]
	v := func(k string, n int) EffectParams { return EffectParams{Values: map[string]int{k: n}} }
	sw := func(k string, on bool) EffectParams { return EffectParams{Switches: map[string]bool{k: on}} }
	for i, k := range []string{"speed", "smoothness", "width"} {
		for _, n := range sliders[i] {
			steps = append(steps, v(k, n))
		}
	}
	steps = append(steps, sw("color_change", true), sw("color_change", false), sw("random", true), sw("random", false),
		EffectParams{Reverse: true}, EffectParams{}, sw("color_mode2", true), sw("color_mode2", false),
		sw("circular", true), sw("circular", false))
	if len(blocks) != len(steps)+2 {
		t.Fatalf("%s: %d blocks for %d steps", name, len(blocks), len(steps))
	}
	for i, p := range steps {
		if pr := p.ProblemFor(name); pr != "" {
			t.Fatalf("%s write %d: %s", name, i+2, pr)
		}
		got := append([]byte(nil), blocks[i+1]...)
		d5ApplyParams(got, def, p, D5NextSources[0])
		if string(got) != string(blocks[i+2]) {
			t.Errorf("%s write %d (%+v):\n got %x\nwant %x", name, i+2, p, got, blocks[i+2])
		}
	}
	// aquasuite's defaults: switches off; the colors match the defaults' slots.
	b, _ := hex.DecodeString(lsEffectBlocks[name])
	if b[fxOffDir] != 0 {
		t.Errorf("%s default switches", name)
	}
	for _, c := range def.Colors {
		blk := append([]byte(nil), b...)
		rgb, _ := ParseHexColor(c.Default)
		d5PutSlot(blk, c.Slot, rgb[0], rgb[1], rgb[2])
		if string(blk) != string(b) {
			t.Errorf("%s %s default %s", name, c.Key, c.Default)
		}
	}
}

// Wave's settings (capture of 2026-11-30, pump ring), each write reproduced from the one before:
// the first color changed, red colors added up to 5 and removed down to 1 (dropped slots keep
// their colors), Speed, Smoothness and Width, then Reverse direction, Random color and Circular.
func TestD5WaveParams(t *testing.T) {
	blocks := loadBlocks(t, "d5_wave_params.txt")
	def := EffectDefs["wave"]
	const c1, r = "#ff1fd1", "#ff0000"
	cl := func(n int) EffectParams {
		l := []string{c1}
		for len(l) < n {
			l = append(l, r)
		}
		return EffectParams{ColorList: l}
	}
	steps := []EffectParams{cl(1), cl(2), cl(3), cl(4), cl(5), cl(4), cl(3), cl(2), cl(1)}
	v := func(k string, n int) EffectParams { return EffectParams{Values: map[string]int{k: n}} }
	sw := func(k string, on bool) EffectParams { return EffectParams{Switches: map[string]bool{k: on}} }
	for i, k := range []string{"speed", "smoothness", "width"} {
		for _, n := range [][]int{{0, 70, 100, 25}, {0, 59, 100, 40}, {1, 51, 100, 20}}[i] {
			steps = append(steps, v(k, n))
		}
	}
	steps = append(steps, EffectParams{Reverse: true}, EffectParams{}, sw("random", true), sw("random", false),
		sw("circular", true), sw("circular", false))
	if len(blocks) != len(steps)+1 {
		t.Fatalf("%d blocks for %d steps", len(blocks), len(steps))
	}
	for i, p := range steps {
		if pr := p.ProblemFor("wave"); pr != "" {
			t.Fatalf("write %d: %s", i+1, pr)
		}
		got := append([]byte(nil), blocks[i]...)
		d5ApplyParams(got, def, p, D5NextSources[0])
		if string(got) != string(blocks[i+1]) {
			t.Errorf("write %d (%+v):\n got %x\nwant %x", i+1, p, got, blocks[i+1])
		}
	}
	// aquasuite's defaults: background #0f0f0f, one red color, switches off.
	b, _ := hex.DecodeString(lsEffectBlocks["wave"])
	if int(get16(b, def.ColorList.CountOff)) != len(def.ColorList.Default) || b[fxOffDir] != 0 {
		t.Error("default colors or switches")
	}
	if (EffectParams{ColorList: make([]string, 6)}).ProblemFor("wave") == "" {
		t.Error("6 colors accepted (5 fit after the background)")
	}
}

// Flame's settings (capture of 2026-11-30, pump ring), each write reproduced from the one before:
// color 1 and color 2, then Intensity. aquasuite picks colors in HSV, and the two it wrote
// have no exact RGB equivalent, so their slots may differ by one step per byte.
func TestD5FlameParams(t *testing.T) {
	blocks := loadBlocks(t, "d5_flame_params.txt")
	def := EffectDefs["flame"]
	v := func(n int) EffectParams { return EffectParams{Values: map[string]int{"intensity": n}} }
	steps := []EffectParams{
		{Colors: map[string]string{"color1": "#be771a"}},
		{Colors: map[string]string{"color2": "#ff232c"}},
		v(1), v(74), v(100), v(50),
	}
	if len(blocks) != len(steps)+1 {
		t.Fatalf("%d blocks for %d steps", len(blocks), len(steps))
	}
	near := func(a, b []byte) bool {
		for i := range a {
			d := int(a[i]) - int(b[i])
			if d < -1 || d > 1 {
				return false
			}
		}
		return true
	}
	for i, p := range steps {
		if pr := p.ProblemFor("flame"); pr != "" {
			t.Fatalf("write %d: %s", i+1, pr)
		}
		got := append([]byte(nil), blocks[i]...)
		d5ApplyParams(got, def, p, D5NextSources[0])
		ok := string(got) == string(blocks[i+1])
		if !ok && len(p.Colors) > 0 {
			ok = near(got, blocks[i+1])
		}
		if !ok {
			t.Errorf("write %d (%+v):\n got %x\nwant %x", i+1, p, got, blocks[i+1])
		}
	}
	// Flame has only the first data-source switch.
	if (EffectParams{Control2By: &[2]int{20, 70}}).ProblemFor("flame") == "" {
		t.Error("a second data-source control accepted")
	}
	if pr := (EffectParams{Control1By: &[2]int{20, 70}}).ProblemFor("flame"); pr != "" {
		t.Error(pr)
	}
	// aquasuite's default colors 1 and 2 are exact; its background (hue 200, saturation 200,
	// value 25) has no RGB color within a step, so the default is the nearest one.
	b, _ := hex.DecodeString(lsEffectBlocks["flame"])
	for _, c := range def.Colors[1:] {
		blk := append([]byte(nil), b...)
		rgb, _ := ParseHexColor(c.Default)
		d5PutSlot(blk, c.Slot, rgb[0], rgb[1], rgb[2])
		if string(blk) != string(b) {
			t.Errorf("%s default %s", c.Key, c.Default)
		}
	}
}

// Flame's one data-source switch, "Control intensity by data source", is the first control
// (+1 0x40, range at +7..10): capture of 2026-11-30 with it on, the range moved 20-70 to 15-70
// to 15-50. Switching it on over the same block with the bit clear gives the first write.
func TestD5FlameIntensityBySource(t *testing.T) {
	blocks := loadBlocks(t, "d5_flame_intensity.txt")
	def := EffectDefs["flame"]
	if len(blocks) != 3 || blocks[0][1] != 0x40 {
		t.Fatalf("fixture: %d blocks", len(blocks))
	}
	off := append([]byte(nil), blocks[0]...)
	off[1] = 0
	for i, r := range [][2]int{{20, 70}, {15, 70}, {15, 50}} {
		from := off
		if i > 0 {
			from = blocks[i-1]
		}
		got := append([]byte(nil), from...)
		d5ApplyParams(got, def, EffectParams{Control1By: &r}, D5NextSources[0])
		if string(got) != string(blocks[i]) {
			t.Errorf("range %v:\n got %x\nwant %x", r, got, blocks[i])
		}
	}
}

// Rain's settings (capture of 2026-11-30, pump ring), each write reproduced from the one before:
// speed and brightness by data source each on, their ranges moved and off; (write 9, the source
// removed, which aquapx doesn't do); the four Drop sliders; the three switches; the background
// and drop colors.
func TestD5RainParams(t *testing.T) {
	blocks := loadBlocks(t, "d5_rain_params.txt")
	def := EffectDefs["rain"]
	v := func(k string, n int) EffectParams { return EffectParams{Values: map[string]int{k: n}} }
	sw := func(k string, on bool) EffectParams { return EffectParams{Switches: map[string]bool{k: on}} }
	steps := map[int]EffectParams{
		1: {Control1By: &[2]int{20, 70}}, 2: {Control1By: &[2]int{10, 70}}, 3: {Control1By: &[2]int{10, 60}}, 4: {},
		5: {Control2By: &[2]int{20, 70}}, 6: {Control2By: &[2]int{10, 70}}, 7: {Control2By: &[2]int{10, 50}}, 8: {},
	}
	i := 10
	for _, s := range []struct {
		k  string
		ns []int
	}{{"drop_speed", []int{1, 69, 100, 40}}, {"drop_items", []int{1, 2, 3, 4}},
		{"drop_size", []int{1, 71, 100, 25}}, {"drop_smoothness", []int{1, 56, 100, 1, 30}}} {
		for _, n := range s.ns {
			steps[i] = v(s.k, n)
			i++
		}
	}
	for _, p := range []EffectParams{{Reverse: true}, {}, sw("random", true), sw("random", false), sw("snow", true), sw("snow", false),
		{Colors: map[string]string{"background": "#515151"}}, {Colors: map[string]string{"color": "#b5b5b5"}}} {
		steps[i] = p
		i++
	}
	if len(blocks) != i {
		t.Fatalf("%d blocks, %d writes expected", len(blocks), i)
	}
	for i := 1; i < len(blocks); i++ {
		p, ok := steps[i]
		if !ok {
			continue // write 9: the data source removed
		}
		if pr := p.ProblemFor("rain"); pr != "" {
			t.Fatalf("write %d: %s", i, pr)
		}
		got := append([]byte(nil), blocks[i-1]...)
		d5ApplyParams(got, def, p, D5NextSources[0])
		if string(got) != string(blocks[i]) {
			t.Errorf("write %d (%+v):\n got %x\nwant %x", i, p, got, blocks[i])
		}
	}
	if (EffectParams{Values: map[string]int{"drop_items": 5}}).ProblemFor("rain") == "" {
		t.Error("5 drop items accepted (1-4)")
	}
}

// Snowfall's settings (capture of 2026-11-30, pump ring): Rain's layout with Snow on. The
// flake color aquasuite wrote (hue 1001, saturation 107) has no exact RGB color, so that slot
// may differ by one step.
func TestD5SnowfallParams(t *testing.T) {
	blocks := loadBlocks(t, "d5_snowfall_params.txt")
	def := EffectDefs["snowfall"]
	v := func(k string, n int) EffectParams { return EffectParams{Values: map[string]int{k: n}} }
	steps := map[int]EffectParams{
		1: {Control1By: &[2]int{20, 70}}, 2: {Control1By: &[2]int{10, 70}}, 3: {Control1By: &[2]int{10, 50}}, 4: {},
		5: {Control2By: &[2]int{20, 70}}, 6: {Control2By: &[2]int{10, 70}}, 7: {Control2By: &[2]int{10, 50}}, 8: {},
		10: {Colors: map[string]string{"background": "#121212"}}, 11: {Colors: map[string]string{"color": "#949eff"}},
	}
	i := 12
	for _, s := range []struct {
		k  string
		ns []int
	}{{"drop_speed", []int{1, 80, 100, 50}}, {"drop_items", []int{1, 2, 4, 3}},
		{"drop_size", []int{1, 79, 100, 10}}, {"drop_smoothness", []int{1, 70, 100, 15}}} {
		for _, n := range s.ns {
			steps[i] = v(s.k, n)
			i++
		}
	}
	snow := func(m map[string]bool) EffectParams { return EffectParams{Switches: m} }
	for _, p := range []EffectParams{{Reverse: true}, {}, snow(map[string]bool{"random": true}), snow(map[string]bool{"random": false}),
		snow(map[string]bool{"snow": false}), snow(map[string]bool{"snow": true})} {
		steps[i] = p
		i++
	}
	if len(blocks) != i {
		t.Fatalf("%d blocks, %d writes expected", len(blocks), i)
	}
	for i := 1; i < len(blocks); i++ {
		p, ok := steps[i]
		if !ok {
			continue // write 9: the data source removed
		}
		if pr := p.ProblemFor("snowfall"); pr != "" {
			t.Fatalf("write %d: %s", i, pr)
		}
		got := append([]byte(nil), blocks[i-1]...)
		d5ApplyParams(got, def, p, D5NextSources[0])
		ok = string(got) == string(blocks[i])
		if !ok && i == 11 {
			ok = true
			for k := range got {
				if d := int(got[k]) - int(blocks[i][k]); d < -1 || d > 1 {
					ok = false
				}
			}
		}
		if !ok {
			t.Errorf("write %d (%+v):\n got %x\nwant %x", i, p, got, blocks[i])
		}
	}
	b, _ := d5EffectBlock("snowfall")
	if blk, _ := hex.DecodeString(b); blk[fxOffDir] != 0x10 {
		t.Error("Snow should be on by default")
	}
}

// Stardust's settings (capture of 2026-11-30, pump ring): Rain's layout. aquasuite's picker
// showed the pink as #EF93FF but wrote hue 1240, saturation 107 (its picker keeps its own HSV and
// shows a rounded hex); aquapx writes #EF93FF as hue 1242, saturation 108, so that slot may differ
// by two hue steps and one saturation step.
func TestD5StardustParams(t *testing.T) {
	blocks := loadBlocks(t, "d5_stardust_params.txt")
	def := EffectDefs["stardust"]
	v := func(k string, n int) EffectParams { return EffectParams{Values: map[string]int{k: n}} }
	sw := func(k string, on bool) EffectParams { return EffectParams{Switches: map[string]bool{k: on}} }
	steps := map[int]EffectParams{
		2: {Colors: map[string]string{"background": "#121212"}}, 3: {Colors: map[string]string{"color": "#ef93ff"}},
	}
	i := 4
	for _, s := range []struct {
		k  string
		ns []int
	}{{"drop_speed", []int{1, 62, 100, 24, 25}}, {"drop_items", []int{1, 2, 4, 3}},
		{"drop_size", []int{1, 85, 100, 60}}, {"drop_smoothness", []int{1, 71, 100, 15}}} {
		for _, n := range s.ns {
			steps[i] = v(s.k, n)
			i++
		}
	}
	for _, p := range []EffectParams{{Reverse: true}, {}, sw("random", true), sw("random", false), sw("snow", true), sw("snow", false)} {
		steps[i] = p
		i++
	}
	if len(blocks) != i {
		t.Fatalf("%d blocks, %d writes expected", len(blocks), i)
	}
	for i := 1; i < len(blocks); i++ {
		p, ok := steps[i]
		if !ok {
			continue // write 1: the data source removed
		}
		if pr := p.ProblemFor("stardust"); pr != "" {
			t.Fatalf("write %d: %s", i, pr)
		}
		got := append([]byte(nil), blocks[i-1]...)
		d5ApplyParams(got, def, p, D5NextSources[0])
		ok = string(got) == string(blocks[i])
		if !ok && i == 3 {
			ok = true
			for k := range got {
				if d := int(got[k]) - int(blocks[i][k]); d < -2 || d > 2 {
					ok = false
				}
			}
		}
		if !ok {
			t.Errorf("write %d (%+v):\n got %x\nwant %x", i, p, got, blocks[i])
		}
	}
}

// Color switch's settings (capture of 2026-11-30, pump ring), each write reproduced from the
// one before by sending the whole color list and limits, as the window and page do.
func TestD5ColorSwitchParams(t *testing.T) {
	blocks := loadBlocks(t, "d5_colorswitch_params.txt")
	def := EffectDefs["colorswitch"]
	n := func(v int) *int { return &v }
	const r, y = "#ff0000", "#fffe00"
	ls := func(cols []string, lim ...int) EffectParams { return EffectParams{ColorList: cols, Limits: lim} }
	steps := []EffectParams{
		{Rising: n(1)}, {Rising: n(100)}, {Rising: n(10)}, {Falling: n(1)}, {Falling: n(100)}, {Falling: n(15)},
		ls([]string{r, r, y}, 12, 25),
		ls([]string{r, r, r, y}, 6, 12, 25),
		ls([]string{r, r, r, r, y}, 3, 6, 12, 25),
		ls([]string{r, r, r, r, r, y}, 2, 3, 6, 12, 25),
	}
	six := []string{r, r, r, r, r, y}
	for _, lim := range [][]int{{2, 3, 6, 12, 83}, {2, 3, 6, 12, 88}, {2, 3, 6, 50, 88}, {2, 3, 30, 50, 88}, {2, 16, 30, 50, 88}} {
		steps = append(steps, ls(six, lim...))
	}
	lim := []int{2, 16, 30, 50, 88}
	cols := append([]string(nil), six...)
	for _, c := range []struct {
		i   int
		hex string
	}{{1, "#31fbff"}, {0, "#1872ff"}, {2, "#18ff4b"}, {3, "#e8ff19"}, {4, "#ff7c0f"}, {5, "#ff0000"}} {
		cols = append([]string(nil), cols...)
		cols[c.i] = c.hex
		steps = append(steps, ls(cols, lim...))
	}
	sw := func(k string, on bool) EffectParams { return EffectParams{Switches: map[string]bool{k: on}} }
	steps = append(steps, sw("blink", true), sw("blink", false), sw("fade", true), sw("fade", false),
		EffectParams{Control1By: &[2]int{20, 70}}, EffectParams{Control1By: &[2]int{10, 70}}, EffectParams{Control1By: &[2]int{10, 50}},
		EffectParams{ColorList: cols[:5], Limits: lim[:4], Control1By: &[2]int{10, 50}})
	if len(blocks) != len(steps)+1 {
		t.Fatalf("%d blocks for %d steps", len(blocks), len(steps))
	}
	for i, p := range steps {
		if pr := p.ProblemFor("colorswitch"); pr != "" {
			t.Fatalf("write %d: %s", i+1, pr)
		}
		got := append([]byte(nil), blocks[i]...)
		d5ApplyParams(got, def, p, D5NextSources[0])
		if string(got) != string(blocks[i+1]) {
			t.Errorf("write %d (%+v):\n got %x\nwant %x", i+1, p, got, blocks[i+1])
		}
	}
	// aquasuite's defaults: one limit (25) between red and yellow, on a 0-100 bar.
	b, _ := hex.DecodeString(lsEffectBlocks["colorswitch"])
	if get16(b, 19) != 1 || get16(b, def.Limits.Off) != 25 ||
		int(get16(b, def.Limits.LowOff)) != def.Limits.DefaultRange[0] || int(get16(b, def.Limits.HighOff)) != def.Limits.DefaultRange[1] {
		t.Error("default limits")
	}
	// The bar's ends (editable in aquasuite) are +21 and +33.
	got := append([]byte(nil), b...)
	d5ApplyParams(got, def, EffectParams{LimitRange: &[2]int{5, 80}}, D5NextSources[0])
	if get16(got, 21) != 5 || get16(got, 33) != 80 {
		t.Errorf("limit range: %x", got)
	}
	if (EffectParams{ColorList: []string{r, y}, Limits: []int{90}, LimitRange: &[2]int{0, 80}}).ProblemFor("colorswitch") == "" {
		t.Error("a limit outside the bar accepted")
	}
	for _, bad := range []EffectParams{
		{ColorList: []string{r}},                              // at least two colors
		{ColorList: []string{r, y}},                           // no limits
		{ColorList: []string{r, y, r}, Limits: []int{30, 20}}, // not ascending
		{Limits: []int{5}},                                    // limits without colors
	} {
		if bad.ProblemFor("colorswitch") == "" {
			t.Errorf("%+v accepted", bad)
		}
	}
	if (EffectParams{ColorList: []string{r, y}, Limits: []int{5}}).ProblemFor("colorchange") == "" {
		t.Error("limits accepted for an effect without them")
	}
}

// Color switch's bar ends (capture of 2026-11-30, data source Pump RPM, two limits): the bar
// started at 50 (+21) and its end was moved from 100 to 5000 (+33); aquasuite then moved the
// first limit (25, below the bar) onto the start, as the window and page do.
func TestD5ColorSwitchBarEnds(t *testing.T) {
	blocks := loadBlocks(t, "d5_colorswitch_range.txt")
	def := EffectDefs["colorswitch"]
	if len(blocks) != 2 || get16(blocks[0], 21) != 50 || get16(blocks[0], 3) != 0x000c {
		t.Fatalf("fixture: %d blocks", len(blocks))
	}
	pump, _ := D5SourceByName("pumpspeed")
	p := EffectParams{ColorList: []string{"#ff0000", "#f52cff", "#ffbe00"}, Limits: []int{50, 62},
		LimitRange: &[2]int{50, 5000}, Source: "pumpspeed"}
	if pr := p.ProblemFor("colorswitch"); pr != "" {
		t.Fatal(pr)
	}
	got := append([]byte(nil), blocks[0]...)
	d5ApplyParams(got, def, p, pump)
	if string(got) != string(blocks[1]) {
		t.Errorf("\n got %x\nwant %x", got, blocks[1])
	}
}

// Bar graph's settings (capture of 2026-11-30, pump ring), each write reproduced from the one
// before.
func TestD5BarGraphParams(t *testing.T) {
	blocks := loadBlocks(t, "d5_bargraph_params.txt")
	def := EffectDefs["bargraph"]
	n := func(v int) *int { return &v }
	const r, y, c3, c4, c5 = "#ff0000", "#fffe00", "#ff9c14", "#fe00ff", "#3528ff"
	rng := &[2]int{10, 5000}
	ls := func(cols []string, lim ...int) EffectParams {
		return EffectParams{ColorList: cols, Limits: lim, LimitRange: rng}
	}
	sw := func(k string, on bool) EffectParams { return EffectParams{Switches: map[string]bool{k: on}} }
	steps := map[int]EffectParams{
		1: {Rising: n(100)}, 2: {Rising: n(10)}, 3: {Falling: n(1)}, 4: {Falling: n(100)}, 5: {Falling: n(13)}, 6: {Falling: n(15)},
		7:  {ColorList: []string{r, y}, Limits: []int{50}, LimitRange: &[2]int{10, 100}},
		8:  ls([]string{r, y}, 50),
		9:  ls([]string{r, y, y}, 50, 2525),
		10: ls([]string{r, y, y, y}, 50, 2525, 3762),
		11: ls([]string{r, c3, y, y}, 50, 2525, 3762),
		12: ls([]string{r, c3, c4, y}, 50, 2525, 3762),
		13: ls([]string{r, c3, c4, c5}, 50, 2525, 3762),
		14: {Colors: map[string]string{"background": "#2e2e2e"}},
		15: ls([]string{r, c4, c5}, 50, 3762),
		16: {Reverse: true}, 17: {},
		18: sw("fade_ranges", true), 19: sw("fade_ranges", false),
		20: sw("show_bar", false), 21: sw("show_bar", true),
		22: sw("show_ranges", false), 23: sw("show_ranges", true),
		24: sw("show_peak", true),
		25: {Colors: map[string]string{"peak": "#d2d2d2"}},
		28: sw("blink1", true), 29: sw("blink1", false),
		26: {Values: map[string]int{"peak_hold": 100}}, 27: {Values: map[string]int{"peak_hold": 0}},
		30: {Control1By: &[2]int{20, 70}}, 31: {Control1By: &[2]int{10, 70}}, 32: {Control1By: &[2]int{10, 50}}, 33: {},
		34: sw("reverse_rotation", true), 35: sw("reverse_rotation", false),
		36: {Values: map[string]int{"rotation": 100}}, 37: {Values: map[string]int{"rotation": 0}},
		38: {Source: "pumpspeed"},
	}
	if len(blocks) != 39 {
		t.Fatalf("%d blocks", len(blocks))
	}
	for i := 1; i < len(blocks); i++ {
		p, ok := steps[i]
		if !ok {
			t.Fatalf("write %d not covered", i)
		}
		if pr := p.ProblemFor("bargraph"); pr != "" {
			t.Fatalf("write %d: %s", i, pr)
		}
		src, _ := D5SourceByName(p.Source)
		got := append([]byte(nil), blocks[i-1]...)
		d5ApplyParams(got, def, p, src)
		if string(got) != string(blocks[i]) {
			t.Errorf("write %d (%+v):\n got %x\nwant %x", i, p, got, blocks[i])
		}
	}
	// aquasuite's defaults: one limit (50) between red and yellow on 0-100, Show bar and ranges on.
	b, _ := hex.DecodeString(lsEffectBlocks["bargraph"])
	if get16(b, 25) != 1 || get16(b, 27) != 50 || get16(b, 19) != 0 || get16(b, 21) != 100 {
		t.Error("default limits")
	}
	for _, s := range def.Switches {
		off := fxOffDir
		if o, ok := def.SwitchOff[s.Key]; ok {
			off = o
		}
		if (b[off]&s.Bit != 0) != s.Default {
			t.Errorf("%s default", s.Key)
		}
	}
	if (EffectParams{ColorList: []string{r, y, r, y, r}, Limits: []int{1, 2, 3, 4}}).ProblemFor("bargraph") == "" {
		t.Error("5 colors accepted (4 fit)")
	}
}

// Bar graph's switches, one at a time (capture of 2026-11-30): Reverse direction off, the first
// range's Blink on/off, Reverse rotation on/off, Show peak value on, its color, Peak hold time
// 64 / 100 / 0, Show peak value off.
func TestD5BarGraphSwitches(t *testing.T) {
	blocks := loadBlocks(t, "d5_bargraph_switches.txt")
	def := EffectDefs["bargraph"]
	sw := func(k string, on bool) EffectParams { return EffectParams{Switches: map[string]bool{k: on}} }
	hold := func(v int) EffectParams { return EffectParams{Values: map[string]int{"peak_hold": v}} }
	steps := []EffectParams{{}, sw("blink1", true), sw("blink1", false), sw("reverse_rotation", true), sw("reverse_rotation", false),
		sw("show_peak", true), {Colors: map[string]string{"peak": "#dfdfdf"}}, hold(64), hold(100), hold(0), sw("show_peak", false)}
	if len(blocks) != len(steps)+1 || blocks[0][fxOffDir]&def.ReverseBit == 0 {
		t.Fatalf("fixture: %d blocks", len(blocks))
	}
	for i, p := range steps {
		if pr := p.ProblemFor("bargraph"); pr != "" {
			t.Fatalf("write %d: %s", i+1, pr)
		}
		got := append([]byte(nil), blocks[i]...)
		d5ApplyParams(got, def, p, D5NextSources[0])
		if string(got) != string(blocks[i+1]) {
			t.Errorf("write %d (%+v):\n got %x\nwant %x", i+1, p, got, blocks[i+1])
		}
	}
}

// Bar graph's Blink per range (capture of 2026-11-30): a third limit added (four ranges), then
// Blink on for ranges 1-4 in turn: +2 0x80, then +1 0x01 / 0x02 / 0x04. A data-source control
// switched on and off afterwards must leave them alone.
func TestD5BarGraphBlink(t *testing.T) {
	blocks := loadBlocks(t, "d5_bargraph_blink.txt")
	def := EffectDefs["bargraph"]
	const r, y = "#ff0000", "#fffe00"
	sw := func(k string) EffectParams { return EffectParams{Switches: map[string]bool{k: true}} }
	steps := []EffectParams{
		{ColorList: []string{r, y, y, y}, Limits: []int{50, 62, 75}, LimitRange: &[2]int{0, 100}},
		sw("blink1"), sw("blink2"), sw("blink3"), sw("blink4"),
	}
	if len(blocks) != len(steps)+1 {
		t.Fatalf("%d blocks", len(blocks))
	}
	for i, p := range steps {
		if pr := p.ProblemFor("bargraph"); pr != "" {
			t.Fatalf("write %d: %s", i+1, pr)
		}
		got := append([]byte(nil), blocks[i]...)
		d5ApplyParams(got, def, p, D5NextSources[0])
		if string(got) != string(blocks[i+1]) {
			t.Errorf("write %d (%+v):\n got %x\nwant %x", i+1, p, got, blocks[i+1])
		}
	}
	last := blocks[len(blocks)-1]
	got := append([]byte(nil), last...)
	d5ApplyParams(got, def, EffectParams{Control1By: &[2]int{20, 70}}, D5NextSources[0])
	d5ApplyParams(got, def, EffectParams{}, D5NextSources[0])
	if got[dsOffFlags] != last[dsOffFlags] {
		t.Errorf("control on/off changed the Blink bits: %02x, want %02x", got[dsOffFlags], last[dsOffFlags])
	}
}

// Sound bars' settings (capture of 2026-11-30, pump ring), each write reproduced from the one
// before. Two of the range colors aquasuite picked have no exact RGB color (one saturation
// step off).
func TestD5SoundBarsParams(t *testing.T) {
	blocks := loadBlocks(t, "d5_soundbars_params.txt")
	def := EffectDefs["soundbars"]
	n := func(v int) *int { return &v }
	const r, y = "#ff0000", "#fffe00"
	rng := &[2]int{0, 100}
	ls := func(cols []string, lim ...int) EffectParams {
		return EffectParams{ColorList: cols, Limits: lim, LimitRange: rng}
	}
	sw := func(k string, on bool) EffectParams { return EffectParams{Switches: map[string]bool{k: on}} }
	hold := func(v int) EffectParams { return EffectParams{Values: map[string]int{"peak_hold": v}} }
	c3, c4, c5 := "#ff611e", "#a6ff20", "#30ffc2"
	steps := []EffectParams{
		{Rising: n(71)}, {Rising: n(35)}, {Rising: n(1)},
		{Falling: n(100)}, {Falling: n(68)}, {Falling: n(31)}, {Falling: n(1)},
		ls([]string{r, y, y}, 25, 62),
		ls([]string{r, y, y, y}, 25, 62, 81),
		ls([]string{r, c3, y, y}, 25, 62, 81),
		ls([]string{r, c3, c4, y}, 25, 62, 81),
		ls([]string{r, c3, c4, c5}, 25, 62, 81),
		{Reverse: true}, {},
		sw("fade_ranges", true), sw("show_bar", false), sw("fade_ranges", false), sw("show_bar", true),
		sw("show_ranges", false), sw("show_ranges", true), sw("show_peak", true),
		{Colors: map[string]string{"peak": "#bdbdbd"}},
		hold(0), hold(100), hold(67), hold(36), hold(4), hold(6),
	}
	if len(blocks) != len(steps)+1 {
		t.Fatalf("%d blocks for %d steps", len(blocks), len(steps))
	}
	near := func(a, b []byte) bool {
		for i := range a {
			if d := int(a[i]) - int(b[i]); d < -1 || d > 1 {
				return false
			}
		}
		return true
	}
	for i, p := range steps {
		if pr := p.ProblemFor("soundbars"); pr != "" {
			t.Fatalf("write %d: %s", i+1, pr)
		}
		got := append([]byte(nil), blocks[i]...)
		d5ApplyParams(got, def, p, D5NextSources[0])
		if string(got) != string(blocks[i+1]) && !(len(p.ColorList) > 0 && near(got, blocks[i+1])) {
			t.Errorf("write %d (%+v):\n got %x\nwant %x", i+1, p, got, blocks[i+1])
		}
	}
}

// Blinking's settings (capture of 2026-11-30, pump ring), each write reproduced from the one
// before: the two data-source switches on and off, then (after the source was removed, write
// 5, which aquapx doesn't do) the background color, the color list grown to 4 and shrunk to 2
// (the list starts at slot 1; dropped slots keep their colors), speed, and the four switches.
func TestD5BlinkingParams(t *testing.T) {
	blocks := loadBlocks(t, "d5_blinking_params.txt")
	def := EffectDefs["blinking"]
	r := &[2]int{20, 70}
	cl := func(c ...string) EffectParams { return EffectParams{ColorList: c} }
	const c1, c2, c4, red = "#ff2ccf", "#8fff2c", "#2559ff", "#ff0000"
	steps := map[int]EffectParams{
		1: {Control1By: r}, 2: {}, 3: {Control2By: r}, 4: {},
		6: {Colors: map[string]string{"background": "#5d5d5d"}},
		7: cl(c1), 8: cl(c1, red), 9: cl(c1, c2), 10: cl(c1, c2, red), 11: cl(c1, c2, red, red),
		12: cl(c1, c2, red, c4), 13: cl(c1, c2, red), 14: cl(c1, c2),
	}
	for i, v := range []int{1, 38, 84, 100, 34, 14, 65, 64, 41} {
		steps[15+i] = EffectParams{Values: map[string]int{"speed": v}}
	}
	sw := map[string]bool{}
	for i, k := range []string{"fade_in", "fade_out", "random", "slide"} {
		sw[k] = true
		cp := map[string]bool{}
		for kk, vv := range sw {
			cp[kk] = vv
		}
		steps[24+i] = EffectParams{Switches: cp}
	}
	if len(blocks) != 28 {
		t.Fatalf("%d blocks", len(blocks))
	}
	for i := 1; i < len(blocks); i++ {
		p, ok := steps[i]
		if !ok {
			continue // write 5: the data source removed
		}
		if pr := p.ProblemFor("blinking"); pr != "" {
			t.Fatalf("write %d: %s", i, pr)
		}
		got := append([]byte(nil), blocks[i-1]...)
		d5ApplyParams(got, def, p, D5NextSources[0])
		if string(got) != string(blocks[i]) {
			t.Errorf("write %d (%+v):\n got %x\nwant %x", i, p, got, blocks[i])
		}
	}
	// aquasuite's defaults: one color (red, slot 1), background at slot 0, Fade in and out on.
	b, _ := hex.DecodeString(lsEffectBlocks["blinking"])
	if int(get16(b, def.ColorList.CountOff)) != len(def.ColorList.Default) {
		t.Error("default color count")
	}
	for _, s := range def.Switches {
		if (b[fxOffDir]&s.Bit != 0) != s.Default {
			t.Errorf("%s default", s.Key)
		}
	}
	if (EffectParams{ColorList: make([]string, 6)}).ProblemFor("blinking") == "" {
		t.Error("6 colors accepted (5 fit after the background)")
	}
}
