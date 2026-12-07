package aqua

// D5 Next onboard effects, decoded 2026-11-27 from aquasuite USB captures that stepped through
// all 23 effects in the D5 Next's list, on the pump ring (testdata/d5next_effects.txt) and on
// the RGB output strip (testdata/d5strip_effects.txt).
//
// The D5 Next's per-effect block is bytes [663:730) of report 0x03 and has exactly the same
// 67-byte layout as the LEAKSHIELD's [577:644): selector, sub-parameter, speed/timing params,
// then 4-byte HSV color slots [hue16 BE][sat][val] from block offset 43 (= 706, the pump's
// hue field). The 15 effects both devices offer are byte-identical in the captures, so the
// D5 Next reuses lsEffectBlocks for those and adds its own below. Like the LEAKSHIELD,
// selecting an effect copies aquasuite's whole block, then puts the chosen color into the
// effect's primary slot; writing only the selector byte (what aquapx did before) leaves the
// previous effect's sub-parameter and palette behind.

import (
	"encoding/hex"
	"fmt"
	"math"
	"sort"
)

const (
	d5BlockLen     = 67  // per-effect block length (pump [663:730), strip [243:310))
	d5SlotBase     = 43  // first color slot, relative to the block start (pump: = offHue)
	offStripEffect = 243 // RGB output (strip) effect block start
)

// d5OnlyEffectBlocks are the D5 Next effects the LEAKSHIELD doesn't have, as captured.
var d5OnlyEffectBlocks = map[string]string{
	"rain":        "0f0000ffff0a0f0000006401640000006400ff002800040019001e0000000000000000000000000000000000000001007800ff00000000000000000000000000000000",
	"snowfall":    "100010ffff0a0f0000006401640000006400ff00320003000a000f0000000000000000000000000000000000000001007800ff00000000000000000000000000000000",
	"stardust":    "110000ffff0a0f0000006401640000006400ff00190003003c000f0000000000000000000000000000000000000001007800ff00000000000000000000000000000000",
	"soundbars":   "150006001401010000006400ff0000006400ff000000640000000100190032004b0005000000000000000000000005000000ff0000ffff00ffffff0200ffff0500ffff",
	"soundflash":  "140000ffff0a0f0000006400ff0000006400ff0000000000000000000000000000000000000000000000000080ff140400ffff0000ffff0200ffff0500ffff00000000",
	"soundslider": "160000ffff0a0f0000006400ff0000006400ff00000000000000000005000500050005000a0000000000000000ff320400ffff0000ffff0200ffff0500ffff0000ffff",
	"soundshift":  "170006ffff0a0f0000006400ff0000006400ff000a00020002000a003200000000000000000000000000000100ff320400ffff0000ffff000000000000000000000000",
	"ambientpx":   "180000ffff0a0f0000006400ff0000006400ff0000000000000000000000000000000000000000000000000100ff1e0000000000000000000000000000000000000000",
}

// d5SharedEffects are the LEAKSHIELD effects the D5 Next also has (everything except
// Color Gradient, which is LEAKSHIELD-only).
var d5SharedEffects = []string{
	"rainbow", "swipingrainbow", "static", "breathing", "colorshift", "colorchange",
	"blinking", "colorsequence", "sequence", "scanner", "laser", "wave", "flame",
	"colorswitch", "bargraph",
}

// d5HostDriven are effects aquasuite animates from data it streams from the PC (audio levels,
// screen content). The pump accepts the selector, but without that stream they don't animate,
// so they're CLI-only and not offered to CoolerControl.
var d5HostDriven = map[string]bool{
	"soundbars": true, "soundflash": true, "soundslider": true, "soundshift": true, "ambientpx": true,
}

// d5PrimarySlot: the color slot (0-based) that takes the base color. Rain, Snowfall and
// Stardust have a dim background in slot 0 and the drop/flake color in slot 1. Effects not
// listed are self-colored (rainbow, flame, palettes, sound/ambient).
var d5PrimarySlot = map[string]int{
	"rain": 1, "snowfall": 1, "stardust": 1,
}

// d5EffectBlock returns the captured block for a D5 Next effect.
func d5EffectBlock(name string) (string, bool) {
	if h, ok := d5OnlyEffectBlocks[name]; ok {
		return h, true
	}
	for _, n := range d5SharedEffects {
		if n == name {
			return lsEffectBlocks[name], true
		}
	}
	return "", false
}

// d5Primary returns the primary color slot for an effect (ok=false if self-colored).
func d5Primary(name string) (int, bool) {
	if s, ok := d5PrimarySlot[name]; ok {
		return s, true
	}
	if _, shared := lsEffectBlocks[name]; shared {
		s, ok := lsPrimarySlot[name]
		return s, ok
	}
	return 0, false
}

// D5NextEffects returns the names of all D5 Next onboard effects, sorted.
func D5NextEffects() []string {
	names := append([]string(nil), d5SharedEffects...)
	for n := range d5OnlyEffectBlocks {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// d5EffectName returns the effect name for selector byte v ("" if unknown).
func d5EffectName(v byte) string {
	for _, n := range D5NextEffects() {
		if h, _ := d5EffectBlock(n); h != "" {
			if b, err := hex.DecodeString(h[:2]); err == nil && b[0] == v {
				return n
			}
		}
	}
	return ""
}

// d5Channel is one of the D5 Next's two LED effect channels in report 0x03. Both use the same
// 67-byte effect block and effect table; they differ only in where the block sits.
type d5Channel struct {
	name       string
	blockStart int
	onOffFlag  bool                    // clear the pump's on/off flag (offOnOff) when set
	overrides  map[string]map[int]byte // per-channel block bytes that differ from the table
	dsModes    map[string]dsMode       // sensor-controlled modes this output offers
}

var (
	// d5Pump is the pump's own LED ring. Overall brightness is the master brightness byte
	// (offBright), set separately by SetBrightness; it dims the RGBpx LEDs too.
	d5Pump = d5Channel{name: "pump", blockStart: offEffect, onOffFlag: true, dsModes: d5PumpDSModes}
	// d5Strip is the RGBpx LED output header (aquasuite: "RGBpx LED"), decoded 2026-11-27 from a
	// capture of aquasuite stepping through all 23 effects on it: block [243:310), everything
	// else in the report unchanged. Every block matches the pump's except Sound Bars' byte 4
	// (0x0e here, 0x14 on the pump): the low byte of its source, "Volume L+R" (+3..4).
	d5Strip = d5Channel{name: "strip", blockStart: offStripEffect, dsModes: d5RGBpxDSModes, overrides: map[string]map[int]byte{
		"soundbars": {4: 0x0e},
	}}
)

// Effect settings in the effect block (decoded 2026-11-30 from aquasuite captures of Rotating
// and Swiping rainbow on the pump ring). +1 holds two "control by data source" switches,
// each with its own range: 0x40 uses +7..10 (Rotating rainbow: speed; Single color:
// brightness; Bar graph: rotation) and 0x80 uses +13..16 (Rotating rainbow: brightness;
// Single color: saturation). The source is +3..4. The sliders are u16 BE from +19 on, in
// the order aquasuite shows them; colors are the HSV slots from +43 (d5SlotBase).
const (
	fxOffRising    = 5 // attenuation of rising source values, 1-100
	fxOffFalling   = 6 // attenuation of falling source values, 1-100
	fxOffDir       = 2 // flags: an effect's ReverseBit = reverse direction
	fxCtl1, fxCtl2 = 0x40, 0x80
)

// EffectSetting is one of an effect's sliders.
type EffectSetting struct {
	Key     string `json:"key"`
	Label   string `json:"label"`
	Off     int    `json:"-"` // u16 BE at this block offset
	Min     int    `json:"min"`
	Max     int    `json:"max"`
	Default int    `json:"default"` // aquasuite's
}

// EffectColor is one of an effect's colors (an HSV slot of the block).
type EffectColor struct {
	Key     string `json:"key"`
	Label   string `json:"label"`
	Slot    int    `json:"-"`
	Default string `json:"default"` // aquasuite's, "#rrggbb"
}

// EffectSwitch is one of an effect's on/off settings: a bit of +2, like reverse direction.
type EffectSwitch struct {
	Key     string `json:"key"`
	Label   string `json:"label"`
	Bit     byte   `json:"-"`
	Default bool   `json:"default"`
}

// EffectColorList is an effect's list of colors (aquasuite's "Colors" with a + button): n
// color slots from Slot, with n at CountOff (u16 BE). Slots past them keep what they had.
type EffectColorList struct {
	Label    string `json:"label"`
	Min      int    `json:"min"` // fewest colors (1, or 2 for Color switch)
	Max      int    `json:"max"` // the block has room for 6 slots, Slot..5
	Slot     int    `json:"-"`
	CountOff int    `json:"-"`
	// CountLess: the count stored is the number of colors less this (Color switch stores its
	// number of limits, one less than its colors).
	CountLess int      `json:"-"`
	Default   []string `json:"default"`
}

// EffectLimits are Color switch's limits: the data-source values between consecutive colors
// of its color list (one fewer than the colors), u16 BE from Off, ascending, within the bar
// that runs from the value at LowOff to the one at HighOff (both editable in aquasuite, in the
// data source's units).
type EffectLimits struct {
	Label        string `json:"label"`
	Off          int    `json:"-"`
	LowOff       int    `json:"-"`
	HighOff      int    `json:"-"`
	Default      []int  `json:"default"`
	DefaultRange [2]int `json:"default_range"`
}

// EffectDef is what's decoded of an effect's settings, in aquasuite's order.
type EffectDef struct {
	ColorList  *EffectColorList `json:"color_list,omitempty"`
	Limits     *EffectLimits    `json:"limits,omitempty"` // between the color list's colors
	Colors     []EffectColor    `json:"colors,omitempty"`
	Settings   []EffectSetting  `json:"settings,omitempty"`
	Switches   []EffectSwitch   `json:"switches,omitempty"`
	ReverseBit byte             `json:"-"`       // its reverse direction flag at +2 (0: not known yet)
	Reverse    bool             `json:"reverse"` // it has a known ReverseBit (set in init)
	// ReverseBefore: the switch Reverse direction is listed before in aquasuite ("" = after
	// all of them), so the settings UIs match its order.
	ReverseBefore string `json:"reverse_before,omitempty"`
	DataSource    bool   `json:"datasource"` // its two controls (Controls) can follow a data source
	// SourceDriven: the data source is the effect itself (Color switch, Bar graph), so it is
	// written whether or not a control is on; choosing another one resets the controls' ranges
	// to its default, as aquasuite does.
	SourceDriven bool `json:"source_driven,omitempty"`
	// Needs: colors or sliders (by key) that aquasuite shows only while a switch (by key) is
	// on, as Bar graph's peak color and hold time under Show peak value. The UIs hide them
	// otherwise; they're still written.
	Needs map[string]string `json:"needs,omitempty"`
	// SwitchOff: switches (by key) whose bit isn't at +2 but at this block offset (Bar graph's
	// Blink for ranges 2-4, in +1 beside the data-source control bits).
	SwitchOff map[string]int `json:"-"`
	// RangeSwitches: a switch per range of the color list (Bar graph's Blink), in range order;
	// the UIs show each on its range's row rather than in the switch list.
	RangeSwitches []string `json:"range_switches,omitempty"`
	// Attenuation: Rising / Falling apply although the effect has no data-source choice here
	// (Sound bars follows the PC's audio level).
	Attenuation bool `json:"-"`
	// Controls are what the two "control ... by data source" switches control, as aquasuite
	// words them ("speed", "brightness", "saturation", "intensity"); the first uses +1 0x40 and
	// the range at +7..10, the second 0x80 and +13..16. An empty second one means the effect
	// has only the first switch (Flame). A slider with the same key is what the switch takes
	// over, so the UIs hide it while the switch is on.
	Controls [2]string `json:"controls,omitempty"`
}

func init() {
	for name, d := range EffectDefs {
		d.Reverse = d.ReverseBit != 0
		if d.ColorList != nil && d.ColorList.Min == 0 {
			d.ColorList.Min = 1
		}
		EffectDefs[name] = d
	}
}

func (d EffectDef) setting(key string) (EffectSetting, bool) {
	for _, s := range d.Settings {
		if s.Key == key {
			return s, true
		}
	}
	return EffectSetting{}, false
}

func (d EffectDef) switchBit(key string) (EffectSwitch, bool) {
	for _, s := range d.Switches {
		if s.Key == key {
			return s, true
		}
	}
	return EffectSwitch{}, false
}

func (d EffectDef) color(key string) (EffectColor, bool) {
	for _, c := range d.Colors {
		if c.Key == key {
			return c, true
		}
	}
	return EffectColor{}, false
}

// EffectDefs are the D5 Next effects whose settings are decoded, from aquasuite captures
// (testdata/d5_rainbow_params.txt, d5_swiping_params.txt).
var EffectDefs = map[string]EffectDef{
	"rainbow": {
		Settings: []EffectSetting{
			{"speed", "Speed", 19, 0, 100, 50},
			{"color_range", "Color range", 21, 0, 100, 100},
		},
		ReverseBit: 0x02,
		DataSource: true,
		Controls:   [2]string{"speed", "brightness"},
	},
	// Single color: its color is the mode's; the settings are its data-source controls.
	"static": {
		DataSource: true,
		Controls:   [2]string{"brightness", "saturation"},
	},
	// Breathing: from screenshots of its settings, whose slider positions match the captured
	// block's slots (60, 80, 5, 20); its sliders start at 1 and its data-source switches are
	// speed and intensity. Its color is the mode's.
	"breathing": {
		Settings: []EffectSetting{
			{"speed", "Speed", 19, 1, 100, 60},
			{"intensity", "Intensity", 21, 1, 100, 80},
			{"delay_max", "Delay max. brightness", 23, 1, 100, 5},
			{"delay_min", "Delay min. brightness", 25, 1, 100, 20},
		},
		DataSource: true,
		Controls:   [2]string{"speed", "intensity"},
	},
	// Color shift: from a screenshot, whose slider positions match the captured block's slots
	// (30, 50, 25); speed and color range go from 0, total area from 1. Reverse direction is
	// +2 0x02, as Rotating rainbow's (captured). Its color is the mode's.
	"colorshift": {
		Settings: []EffectSetting{
			{"speed", "Speed", 19, 0, 100, 30},
			{"color_range", "Color range", 21, 0, 100, 50},
			{"total_area", "Total area", 23, 1, 100, 25},
		},
		DataSource: true,
		Controls:   [2]string{"speed", "brightness"},
		ReverseBit: 0x02,
	},
	// Color change (captured 2026-11-30): speed, the Fade / Random color / Slide colors
	// switches (+2 0x04 / 0x08 / 0x10), and a list of colors whose count is at +21.
	"colorchange": {
		ColorList: &EffectColorList{Label: "Colors", Max: 6, CountOff: 21, Default: []string{"#ff0000", "#ffff00"}},
		Settings: []EffectSetting{
			{"speed", "Speed", 19, 1, 100, 40},
		},
		Switches: []EffectSwitch{
			{"fade", "Fade", 0x04, true},
			{"random", "Random color", 0x08, false},
			{"slide", "Slide colors", 0x10, false},
		},
		DataSource: true,
		Controls:   [2]string{"speed", "brightness"},
	},
	// Blinking (captured 2026-11-30): a background color (slot 0), a color list from slot 1
	// with its count at +21, speed, and the Fade in / Fade out / Random color / Slide colors
	// switches (+2 0x02 / 0x04 / 0x08 / 0x10; Fade in and out on by default).
	"blinking": {
		Colors: []EffectColor{
			{"background", "Background", 0, "#0f0f0f"},
		},
		ColorList: &EffectColorList{Label: "Colors", Max: 5, Slot: 1, CountOff: 21, Default: []string{"#ff0000"}},
		Settings: []EffectSetting{
			{"speed", "Speed", 19, 1, 100, 40},
		},
		Switches: []EffectSwitch{
			{"fade_in", "Fade in", 0x02, true},
			{"fade_out", "Fade out", 0x04, true},
			{"random", "Random color", 0x08, false},
			{"slide", "Slide colors", 0x10, false},
		},
		DataSource: true,
		Controls:   [2]string{"speed", "brightness"},
	},
	// Color sequence (captured 2026-11-30): a color list from slot 0 with its count at +25,
	// Speed (+19, 1–100), Smoothness (+21, 0–100), Color change speed (+27, 1–100), reverse
	// (+2 0x02) and Random color (+2 0x08). The u16 at +23 (1) is left alone.
	"colorsequence": {
		ColorList: &EffectColorList{Label: "Colors", Max: 6, CountOff: 25, Default: []string{"#ff0000", "#ffff00"}},
		Settings: []EffectSetting{
			{"speed", "Speed", 19, 1, 100, 30},
			{"smoothness", "Smoothness", 21, 0, 100, 40},
			{"color_change_speed", "Color change speed", 27, 1, 100, 80},
		},
		Switches: []EffectSwitch{
			{"random", "Random color", 0x08, false},
		},
		ReverseBit: 0x02,
		DataSource: true,
		Controls:   [2]string{"speed", "brightness"},
	},
	// Sequence (captured 2026-11-30): a background color (slot 0), a color list from slot 1
	// with its count at +23, Speed (+19, 1–100), Smoothness (+21, 0–100), Delay after (+25) and
	// before (+27) sequence (1–100), and Fade / Random color / reverse (+2 0x04 / 0x08 / 0x02).
	"sequence": {
		Colors: []EffectColor{
			{"background", "Background", 0, "#0f0f0f"},
		},
		ColorList: &EffectColorList{Label: "Colors", Max: 5, Slot: 1, CountOff: 23, Default: []string{"#ff0000", "#0000ff"}},
		Settings: []EffectSetting{
			{"speed", "Speed", 19, 1, 100, 25},
			{"smoothness", "Smoothness", 21, 0, 100, 30},
			{"delay_after", "Delay after sequence", 25, 1, 100, 10},
			{"delay_before", "Delay before sequence", 27, 1, 100, 5},
		},
		Switches: []EffectSwitch{
			{"fade", "Fade", 0x04, false},
			{"random", "Random color", 0x08, false},
		},
		ReverseBit: 0x02,
		DataSource: true,
		Controls:   [2]string{"speed", "brightness"},
	},
	// Scanner (captured 2026-11-30): a background (slot 0) and two colors (slots 1, 2; no list),
	// Speed (+19, 0–100), Smoothness (+21, 0–100), Width (+23, 1–100), and the switches Color
	// change / Random color / reverse / Color mode 2 / Circular (+2 0x40 / 0x08 / 0x02 / 0x20 /
	// 0x80).
	"scanner": scannerLike("#ff0000", "#00ff00"),
	// Laser (captured 2026-11-30): Scanner's settings at the same offsets, default colors green
	// and blue.
	"laser": scannerLike("#00ff00", "#0000ff"),
	// Wave (captured 2026-11-30): a background (slot 0), a color list from slot 1 with its
	// count at +25, Speed (+19, 0–100), Smoothness (+21, 0–100), Width (+23, 1–100), and
	// reverse / Random color / Circular (+2 0x02 / 0x08 / 0x80).
	"wave": {
		Colors: []EffectColor{
			{"background", "Background", 0, "#0f0f0f"},
		},
		ColorList: &EffectColorList{Label: "Colors", Max: 5, Slot: 1, CountOff: 25, Default: []string{"#ff0000"}},
		Settings: []EffectSetting{
			{"speed", "Speed", 19, 0, 100, 25},
			{"smoothness", "Smoothness", 21, 0, 100, 40},
			{"width", "Width", 23, 1, 100, 20},
		},
		Switches: []EffectSwitch{
			{"random", "Random color", 0x08, false},
			{"circular", "Circular", 0x80, false},
		},
		ReverseBit: 0x02,
		DataSource: true,
		Controls:   [2]string{"speed", "brightness"},
	},
	// Flame (captured 2026-11-30): a background and two colors (slots 0-2, no list) and
	// Intensity (+19, 1–100). aquasuite offers one data-source switch, intensity: the first
	// control (+1 0x40, range +7..10; captured).
	"flame": {
		Colors: []EffectColor{
			{"background", "Background", 0, "#171305"},
			{"color1", "Color 1", 1, "#967500"},
			{"color2", "Color 2", 2, "#ff7800"},
		},
		Settings: []EffectSetting{
			{"intensity", "Intensity", 19, 1, 100, 50},
		},
		DataSource: true,
		Controls:   [2]string{"intensity", ""},
	},
	// Rain (captured 2026-11-30): a background (slot 0) and the drop color (slot 1), Drop speed
	// (+19, 1–100), Drop items (+21, 1–4), Drop size (+23, 1–100), Drop smoothness (+25,
	// 1–100), and reverse / Random color / Snow (+2 0x02 / 0x08 / 0x10).
	"rain": rainLike(40, 4, 25, 30, false),
	// Snowfall (captured 2026-11-30): Rain's settings at the same offsets; defaults differ
	// (speed 50, 3 items, size 10, smoothness 15) and Snow is on.
	"snowfall": rainLike(50, 3, 10, 15, true),
	// Stardust (captured 2026-11-30): Rain's settings again; defaults speed 25, 3 items, size 60,
	// smoothness 15.
	"stardust": rainLike(25, 3, 60, 15, false),
	// Color switch (captured 2026-11-30): picks a color by where the data source's value lies
	// between limits. Its color list (slot 0 on) has one more color than limits; +19 holds the
	// number of limits (1-5), the limits are at +23.. (u16, ascending), between the bar's ends
	// at +21 and +33 (default 0 and 100; all in the source's units). Blink / Fade are +2 0x40 / 0x01;
	// its one data-source switch, brightness, is the first control (+1 0x40, range +7..10).
	"colorswitch": {
		ColorList: &EffectColorList{Label: "Colors", Min: 2, Max: 6, CountOff: 19, CountLess: 1,
			Default: []string{"#ff0000", "#fffe00"}},
		Limits: &EffectLimits{Label: "Limits", Off: 23, LowOff: 21, HighOff: 33, Default: []int{25},
			DefaultRange: [2]int{0, 100}},
		Switches: []EffectSwitch{
			{"blink", "Blink", 0x40, false},
			{"fade", "Fade", 0x01, false},
		},
		DataSource:   true,
		SourceDriven: true,
		Controls:     [2]string{"brightness", ""},
	},
	// Bar graph (captured 2026-11-30): the source's value fills the strip as a bar, colored by
	// range like Color switch. Background (slot 0) and peak color (slot 1); the range colors
	// from slot 2 (2-4) with the number of limits at +25 and the limits at +27.., on a bar from
	// +19 to +21; Rotation (+23, 0-100), with "control rotation by data source" its one control
	// (+1 0x40). +2: 0x04 Show bar, 0x02 Show ranges (both on by default), 0x01 Fade ranges, 0x20
	// Show peak value (which shows the peak color and Peak hold time, +33, 0-100), 0x10 Reverse
	// rotation, 0x08 reverse direction, 0x80 the first range's Blink; ranges 2-4's Blink are
	// +1 0x01 / 0x02 / 0x04.
	"bargraph": {
		Colors: []EffectColor{
			{"background", "Background", 0, "#050505"},
			{"peak", "Peak color", 1, "#ffffff"},
		},
		ColorList: &EffectColorList{Label: "Colors", Min: 2, Max: 4, Slot: 2, CountOff: 25, CountLess: 1,
			Default: []string{"#ff0000", "#fffe00"}},
		Limits: &EffectLimits{Label: "Limits", Off: 27, LowOff: 19, HighOff: 21, Default: []int{50},
			DefaultRange: [2]int{0, 100}},
		Settings: []EffectSetting{
			{"rotation", "Rotation", 23, 0, 100, 0},
			{"peak_hold", "Peak hold time", 33, 0, 100, 0},
		},
		Needs: map[string]string{"peak": "show_peak", "peak_hold": "show_peak"},
		Switches: []EffectSwitch{
			{"show_bar", "Show bar", 0x04, true},
			{"show_ranges", "Show ranges", 0x02, true},
			{"fade_ranges", "Fade ranges", 0x01, false},
			{"show_peak", "Show peak value", 0x20, false},
			{"reverse_rotation", "Reverse rotation", 0x10, false},
			{"blink1", "Blink (range 1)", 0x80, false},
			{"blink2", "Blink (range 2)", 0x01, false},
			{"blink3", "Blink (range 3)", 0x02, false},
			{"blink4", "Blink (range 4)", 0x04, false},
		},
		SwitchOff:     map[string]int{"blink2": dsOffFlags, "blink3": dsOffFlags, "blink4": dsOffFlags},
		RangeSwitches: []string{"blink1", "blink2", "blink3", "blink4"},
		ReverseBit:    0x08,
		DataSource:    true,
		SourceDriven:  true,
		Controls:      [2]string{"rotation", ""},
	},
	// Color gradient (LEAKSHIELD only; captured 2026-12-04): Bar graph's layout for a gradient.
	// Colors at slots 2-5, the first at the bar's start and one at each limit; the count of
	// limits at +25..26 (colors less one), the limits at +27.. in the data source's units, the
	// bar's ends at +19..22 (0-1000 by default, also without a data source). Rotation +23..24,
	// reverse rotation 0x10 and reverse direction 0x08 at +2 (0x07 is set by default and kept);
	// the data source is optional and can control the rotation (0x40 at +1, range +7..10).
	"colorgradient": {
		ColorList: &EffectColorList{Label: "Colors", Min: 2, Max: 4, Slot: 2, CountOff: 25, CountLess: 1,
			Default: []string{"#ff0000", "#00ff00", "#0000ff", "#ffffff"}},
		Limits: &EffectLimits{Label: "Limits", Off: 27, LowOff: 19, HighOff: 21, Default: []int{250, 500, 750},
			DefaultRange: [2]int{0, 1000}},
		Settings: []EffectSetting{
			{"rotation", "Rotation", 23, 0, 100, 0},
		},
		Switches: []EffectSwitch{
			{"reverse_rotation", "Reverse rotation", 0x10, false},
		},
		ReverseBit: 0x08,
		DataSource: true,
		Controls:   [2]string{"rotation", ""},
	},
	// Sound bars (captured 2026-11-30): Bar graph's layout without rotation or per-range Blink,
	// following the PC's audio level (+3..4 = 0x0014, "Volume L+R" on the pump; 0x000e on the
	// RGBpx header). Peak hold time defaults to 5. Host-driven: aquasuite streams the level,
	// so it's not offered to CoolerControl until aquapx can do that; the settings are decoded.
	"soundbars": {
		Colors: []EffectColor{
			{"background", "Background", 0, "#050505"},
			{"peak", "Peak color", 1, "#ffffff"},
		},
		ColorList: &EffectColorList{Label: "Colors", Min: 2, Max: 4, Slot: 2, CountOff: 25, CountLess: 1,
			Default: []string{"#ff0000", "#fffe00"}},
		Limits: &EffectLimits{Label: "Limits", Off: 27, LowOff: 19, HighOff: 21, Default: []int{25},
			DefaultRange: [2]int{0, 100}},
		Settings: []EffectSetting{
			{"peak_hold", "Peak hold time", 33, 0, 100, 5},
		},
		Needs: map[string]string{"peak": "show_peak", "peak_hold": "show_peak"},
		Switches: []EffectSwitch{
			{"show_bar", "Show bar", 0x04, true},
			{"show_ranges", "Show ranges", 0x02, true},
			{"fade_ranges", "Fade ranges", 0x01, false},
			{"show_peak", "Show peak value", 0x20, false},
		},
		ReverseBit:  0x08,
		Attenuation: true,
	},
	"swipingrainbow": {
		Colors: []EffectColor{
			{"point", "Point color", 0, "#ffffff"},
			{"strip", "Strip color", 1, "#ffff00"},
		},
		Settings: []EffectSetting{
			{"point_speed", "Point speed", 19, 1, 100, 35},
			{"point_smoothness", "Point smoothness", 21, 1, 100, 10},
			{"point_size", "Point size", 23, 1, 100, 5},
			{"color_change_speed", "Color change speed", 25, 1, 100, 90},
			{"color_range", "Color range", 27, 1, 100, 25},
		},
		ReverseBit: 0x01,
	},
}

// d5ApplyAttenuation writes the Attenuation settings (decoded 2026-11-30 from an aquasuite
// capture stepping both sliders: +5 rising, +6 falling; every effect block has them, 10 and
// 15 by default).
func d5ApplyAttenuation(blk []byte, p EffectParams) {
	if p.Rising != nil {
		blk[fxOffRising] = byte(*p.Rising)
	}
	if p.Falling != nil {
		blk[fxOffFalling] = byte(*p.Falling)
	}
}

// d5PutSlot writes an RGB color into color slot n of an effect block, as the HSV record
// aquasuite uses ([hue16 BE 0..1535][sat][val]).
func d5PutSlot(blk []byte, n int, r, g, b byte) {
	h, s, v := rgbToHSV(r, g, b)
	hue := uint16(math.Round(h/360*hueFull)) % hueFull
	off := d5SlotBase + 4*n
	blk[off], blk[off+1] = byte(hue>>8), byte(hue)
	blk[off+2] = byte(math.Round(s * 255))
	blk[off+3] = byte(math.Round(v * 255))
}

// d5ApplyParams writes the settings of effect def into an effect block; src is the data
// source the "by data source" controls follow.
func d5ApplyParams(blk []byte, def EffectDef, p EffectParams, src DataSource) {
	d5ApplyAttenuation(blk, p)
	for _, s := range def.Settings {
		if v, ok := p.Values[s.Key]; ok {
			put16(blk, s.Off, uint16(v))
		}
	}
	for _, c := range def.Colors {
		if h, ok := p.Colors[c.Key]; ok {
			if rgb, err := ParseHexColor(h); err == nil {
				d5PutSlot(blk, c.Slot, rgb[0], rgb[1], rgb[2])
			}
		}
	}
	if l := def.ColorList; l != nil && len(p.ColorList) > 0 {
		for i, h := range p.ColorList {
			if rgb, err := ParseHexColor(h); err == nil {
				d5PutSlot(blk, l.Slot+i, rgb[0], rgb[1], rgb[2])
			}
		}
		put16(blk, l.CountOff, uint16(len(p.ColorList)-l.CountLess))
	}
	if l := def.Limits; l != nil {
		for i, v := range p.Limits {
			put16(blk, l.Off+2*i, uint16(v))
		}
		if r := p.LimitRange; r != nil {
			put16(blk, l.LowOff, uint16(r[0]))
			put16(blk, l.HighOff, uint16(r[1]))
		}
	}
	for _, sw := range def.Switches {
		if on, ok := p.Switches[sw.Key]; ok {
			off := fxOffDir
			if o, ok := def.SwitchOff[sw.Key]; ok {
				off = o
			}
			if on {
				blk[off] |= sw.Bit
			} else {
				blk[off] &^= sw.Bit
			}
		}
	}
	if p.Reverse {
		blk[fxOffDir] |= def.ReverseBit
	} else {
		blk[fxOffDir] &^= def.ReverseBit
	}
	if !def.DataSource {
		return
	}
	if def.SourceDriven && get16(blk, dsOffSource) != src.ID {
		put16(blk, dsOffSource, src.ID)
		dsSetRange(blk, src.From, src.To)
	}
	var flags byte
	if r := p.Control1By; r != nil {
		flags |= fxCtl1
		put16(blk, dsOffFrom, uint16(r[0]))
		put16(blk, dsOffTo, uint16(r[1]))
	}
	if r := p.Control2By; r != nil {
		flags |= fxCtl2
		put16(blk, dsOffFrom2, uint16(r[0]))
		put16(blk, dsOffTo2, uint16(r[1]))
	}
	if flags != 0 {
		put16(blk, dsOffSource, src.ID)
	}
	// Only the two control bits: Bar graph keeps its ranges' Blink switches in the rest of +1.
	blk[dsOffFlags] = blk[dsOffFlags]&^(fxCtl1|fxCtl2) | flags
}

// SetEffectParams writes the settings of mode (just applied) on the pump ring (strip=false) or
// the RGBpx LED output: all of them for modes EffectHasParams lists, only Attenuation for
// the sensor modes (which keep their own data-source switches and range).
func (d *D5Next) SetEffectParams(strip bool, mode string, p EffectParams) error {
	if pr := p.ProblemFor(mode); pr != "" {
		return fmt.Errorf("bad effect settings: %s", pr)
	}
	ch := d5Pump
	if strip {
		ch = d5Strip
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	cfg, err := d.readConfig()
	if err != nil {
		return err
	}
	blk := cfg[ch.blockStart : ch.blockStart+d5BlockLen]
	effect := mode
	if m, ok := ch.dsModes[mode]; ok {
		effect = m.kind.effect
	}
	if name := d5EffectName(blk[0]); name != effect {
		return fmt.Errorf("the %s shows %q, not %q", ch.name, name, mode)
	}
	switch {
	case EffectHasParams(mode):
		src, _ := SourceByName(D5NextSources, p.Source) // checked by ProblemFor
		d5ApplyParams(blk, EffectDefs[mode], p, src)
	case EffectHasAttenuation(mode):
		d5ApplyAttenuation(blk, p)
	default:
		return fmt.Errorf("%q has no settings aquapx can set", mode)
	}
	return d.writeConfig(cfg)
}

// d5ApplyEffect writes an effect into the pump ring's block (see d5ApplyEffectOn).
func d5ApplyEffect(cfg []byte, name string, withColor bool, r, g, b byte) error {
	return d5ApplyEffectOn(cfg, d5Pump, name, withColor, r, g, b)
}

// d5ApplyEffectOn writes effect name's captured block into channel ch of a D5 Next config
// buffer. With withColor, effects that take a base color get r,g,b as a full HSV record
// (hue, saturation and value) in their primary slot; self-colored effects keep aquasuite's
// palette. Overall brightness is never touched here (see SetBrightness), so a color change
// can't override the brightness slider, and the black CoolerControl sends self-colored
// effects can't blank the LEDs.
func d5ApplyEffectOn(cfg []byte, ch d5Channel, name string, withColor bool, r, g, b byte) error {
	if m, ok := ch.dsModes[name]; ok {
		blk := cfg[ch.blockStart : ch.blockStart+d5BlockLen]
		prev := append([]byte(nil), blk...)
		if err := d5ApplyEffectOn(cfg, ch, m.kind.effect, withColor && m.kind.color, r, g, b); err != nil {
			return err
		}
		dsApply(blk, prev, m)
		return nil
	}
	h, ok := d5EffectBlock(name)
	if !ok {
		return fmt.Errorf("unknown D5 Next effect %q (have %v)", name, D5NextEffects())
	}
	blk, err := hex.DecodeString(h)
	if err != nil || len(blk) != d5BlockLen {
		return fmt.Errorf("bad effect block for %q", name)
	}
	for i, v := range ch.overrides[name] {
		blk[i] = v
	}
	copy(cfg[ch.blockStart:ch.blockStart+d5BlockLen], blk)
	if ch.onOffFlag {
		cfg[offOnOff] = 0x00
	}
	slot, colored := d5Primary(name)
	if !withColor || !colored {
		return nil
	}
	hh, s, v := rgbToHSV(r, g, b)
	hue := uint16(math.Round(hh/360*hueFull)) % hueFull
	off := ch.blockStart + d5SlotBase + 4*slot
	cfg[off] = byte(hue >> 8)
	cfg[off+1] = byte(hue)
	cfg[off+2] = byte(math.Round(s * 255))
	cfg[off+3] = byte(math.Round(v * 255))
	return nil
}

// BrightnessPercentToByte maps 0..100% to the device's 0..255 brightness scale.
func BrightnessPercentToByte(pct int) byte {
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	return byte(math.Round(float64(pct) * 255 / 100))
}

// BrightnessByteToPercent maps the device's 0..255 brightness to 0..100%.
func BrightnessByteToPercent(v byte) int { return int(math.Round(float64(v) * 100 / 255)) }

// d5KnownMode reports whether name is an effect or a sensor mode of channel ch.
func d5KnownMode(ch d5Channel, name string) bool {
	if _, ok := d5EffectBlock(name); ok {
		return true
	}
	_, ok := ch.dsModes[name]
	return ok
}

// D5HostDrivenModes are the effects aquasuite drives from the PC (d5HostDriven), in its order,
// for mode pickers to show as unavailable.
func D5HostDrivenModes() []LightingMode {
	return []LightingMode{
		{"soundbars", "Sound Bars", 0, 0},
		{"soundflash", "Sound Flash", 0, 0},
		{"soundslider", "Sound Slider", 0, 0},
		{"soundshift", "Sound Shift", 0, 0},
		{"ambientpx", "AMBIENTpx", 0, 0},
	}
}

// D5PumpSensorModes / D5RGBpxSensorModes are the sensor-controlled CoolerControl modes.
func D5PumpSensorModes() []LightingMode { return dsLightingModes(D5NextSources, dsBright, dsSat) }
func D5RGBpxSensorModes() []LightingMode {
	return dsLightingModes(D5NextSources, dsBright, dsSat, dsBar)
}

// scannerLike is Scanner and Laser: same settings, different default colors.
func scannerLike(c1, c2 string) EffectDef {
	return EffectDef{
		Colors: []EffectColor{
			{"background", "Background", 0, "#0f0f0f"},
			{"color1", "Color 1", 1, c1},
			{"color2", "Color 2", 2, c2},
		},
		Settings: []EffectSetting{
			{"speed", "Speed", 19, 0, 100, 25},
			{"smoothness", "Smoothness", 21, 0, 100, 40},
			{"width", "Width", 23, 1, 100, 20},
		},
		Switches: []EffectSwitch{
			{"color_change", "Color change", 0x40, false},
			{"random", "Random color", 0x08, false},
			{"color_mode2", "Color mode 2", 0x20, false},
			{"circular", "Circular", 0x80, false},
		},
		ReverseBit:    0x02,
		ReverseBefore: "color_mode2", // aquasuite: Color change, Random color, Reverse direction, Color mode 2, Circular
		DataSource:    true,
		Controls:      [2]string{"speed", "brightness"},
	}
}

// rainLike is Rain, Snowfall and Stardust: same settings, different defaults.
func rainLike(speed, items, size, smooth int, snow bool) EffectDef {
	return EffectDef{
		Colors: []EffectColor{
			{"background", "Background", 0, "#010101"},
			{"color", "Color", 1, "#ffffff"},
		},
		Settings: []EffectSetting{
			{"drop_speed", "Drop speed", 19, 1, 100, speed},
			{"drop_items", "Drop items", 21, 1, 4, items},
			{"drop_size", "Drop size", 23, 1, 100, size},
			{"drop_smoothness", "Drop smoothness", 25, 1, 100, smooth},
		},
		Switches: []EffectSwitch{
			{"random", "Random color", 0x08, false},
			{"snow", "Snow", 0x10, snow},
		},
		ReverseBit:    0x02,
		ReverseBefore: "random", // aquasuite: Reverse direction, Random color, Snow
		DataSource:    true,
		Controls:      [2]string{"speed", "brightness"},
	}
}
