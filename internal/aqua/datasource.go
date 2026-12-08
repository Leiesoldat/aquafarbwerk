package aqua

// Data-source ("sensor-controlled") lighting on the D5 Next pump ring, the D5 Next RGBpx LED
// output and the LEAKSHIELD, decoded 2026-11-28 from six aquasuite captures
// (testdata/datasource_writes.txt, re/PROTOCOL.md). All three effect blocks share one layout;
// offsets below are relative to the block start (pump 663, RGBpx 243, LEAKSHIELD 577):
//
//	+1      control flags: 0x40 = the first control follows the source (Single color:
//	        brightness; Bar graph: rotation; Rotating rainbow: speed), 0x80 = the second
//	        (Single color: saturation; Rotating rainbow: brightness)
//	+3..4   data source ID, u16 BE (0xffff = none)
//	+7..10  the first control's range from / to, u16 BE, in the source's own units (°C, rpm)
//	+13..16 the second control's range (a capture of Rotating rainbow, 2026-11-30, showed
//	        the two are separate; aquapx writes the same range to both)
//
// aquasuite sets the source's default range in both whenever a source is chosen. The D5 Next
// also offers its software sensors 1-8 (fed by the plugin, see softsensors.go); the LEAKSHIELD
// only its own sensors.

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

const (
	dsOffFlags  = 1
	dsOffSource = 3
	dsOffFrom   = 7
	dsOffTo     = 9
	dsOffFrom2  = 13
	dsOffTo2    = 15

	dsBrightness = 0x40
	dsSaturation = 0x80
	dsNoSource   = 0xffff
)

// DataSource is a sensor an effect can follow.
type DataSource struct {
	Name     string // CLI / mode name
	Label    string // CoolerControl label
	ID       uint16 // block +3..4
	From, To uint16 // aquasuite's default range, in Unit
	Unit     string
	// Read is the live reading, for the settings window and page (nil: one of BlendSources
	// has it under the same name).
	Read func() float64
}

// D5NextSources are the D5 Next's own sensors usable as a data source (pump ring and RGBpx),
// with the IDs and default ranges an aquasuite capture choosing each in turn showed
// (2026-11-30). IDs 0x0002-0x0009 are software sensors 1-8, which the plugin feeds from the
// sources chosen for them (Settings.SoftSensors; aquasuite fills them from the PC); their
// readings are the kernel driver's "Virtual sensor N". Fan reads the D5 Next's fan header.
var D5NextSources = append(append([]DataSource{
	{"water", "Water Temp", 0x0000, 20, 70, "°C", nil},
	{"flow", "Flow", 0x0001, 0, 300, "l/h", func() float64 { return hwmonLabeled("d5next", "fan", "flow", 10) }},
}, d5SoftSources()...), []DataSource{
	{"fanspeed", "Fan Speed", 0x000a, 0, 2500, "rpm", func() float64 { return hwmonLabeled("d5next", "fan", "fan", 1) }},
	{"fanduty", "Fan Power", 0x000b, 0, 100, "%", func() float64 { return hwmonPercent("d5next", "pwm2") }},
	{"pumpspeed", "Pump Speed", 0x000c, 0, 2500, "rpm", nil},
	{"pumpduty", "Pump Power", 0x000d, 0, 100, "%", func() float64 { return hwmonPercent("d5next", "pwm1") }},
}...)

// d5SoftSources are the D5 Next's software sensors 1-8 as data sources ("soft1".."soft8").
// aquasuite keeps a °C range when switching to one; 20-70 °C (Water Temp's) is the default.
func d5SoftSources() []DataSource {
	out := make([]DataSource, D5SoftSensors)
	for i := range out {
		n := strconv.Itoa(i + 1)
		out[i] = DataSource{"soft" + n, "Soft. Sensor " + n, uint16(0x0002 + i), 20, 70, "°C",
			func() float64 { return hwmonLabeled("d5next", "temp", "virtual sensor "+n, 1000) }}
	}
	return out
}

// D5SourceByName finds one of D5NextSources ("" is Water Temp, the first).
func D5SourceByName(name string) (DataSource, bool) {
	if name == "" {
		return D5NextSources[0], true
	}
	for _, s := range D5NextSources {
		if s.Name == name {
			return s, true
		}
	}
	return DataSource{}, false
}

// LeakshieldEffectSources are LeakshieldSources in aquasuite's order for an effect's data
// source: Pressure first (the default it picks), then Pump Speed.
var LeakshieldEffectSources = []DataSource{LeakshieldSources[1], LeakshieldSources[0]}

// SourceByName finds name in srcs ("" is the first).
func SourceByName(srcs []DataSource, name string) (DataSource, bool) {
	if name == "" && len(srcs) > 0 {
		return srcs[0], true
	}
	for _, s := range srcs {
		if s.Name == name {
			return s, true
		}
	}
	return DataSource{}, false
}

// DataSourceOfMode returns the source a sensor mode ("<source>-<kind>") of one of srcs
// follows ("" if mode isn't one).
func DataSourceOfMode(mode string, srcs []DataSource) string {
	for _, s := range srcs {
		if strings.HasPrefix(mode, s.Name+"-") {
			return s.Name
		}
	}
	return ""
}

// LeakshieldSources are the LEAKSHIELD's own sensors usable as a data source.
var LeakshieldSources = []DataSource{
	{"pumpspeed", "Pump Speed", 0x0004, 0, 2500, "rpm", nil},
	{"pressure", "Pressure", 0x0000, 0, 1000, "mbar", nil},
}

// dsKind is how a data-source mode uses its source.
type dsKind struct {
	suffix, label string
	effect        string // captured effect block it starts from
	flags         byte   // +1
	color         bool   // takes the CoolerControl color (Single color slot 0)
	gradient      bool   // takes 2-4 colors into the gradient slots (dsGradientColors)
}

var (
	dsBright = dsKind{"bright", "Brightness", "static", dsBrightness, true, false}
	dsSat    = dsKind{"sat", "Saturation", "static", dsSaturation, true, false}
	dsBar    = dsKind{"bar", "Bar Graph", "bargraph", 0, false, false}
	dsSwitch = dsKind{"switch", "Color Switch", "colorswitch", 0, false, false}
	dsGrad   = dsKind{"gradient", "Color Gradient", "colorgradient", 0, false, true}
)

// dsMode is one CoolerControl mode: a source and a way of using it.
type dsMode struct {
	src  DataSource
	kind dsKind
}

func dsModes(srcs []DataSource, kinds ...dsKind) map[string]dsMode {
	m := map[string]dsMode{}
	for _, s := range srcs {
		for _, k := range kinds {
			m[s.Name+"-"+k.suffix] = dsMode{s, k}
		}
	}
	return m
}

func dsLightingModes(srcs []DataSource, kinds ...dsKind) []LightingMode {
	var ms []LightingMode
	for _, s := range srcs {
		for _, k := range kinds {
			var lo, hi uint32
			switch {
			case k.color:
				lo, hi = 1, 1
			case k.gradient:
				lo, hi = 2, dsGradMaxColors
			}
			ms = append(ms, LightingMode{s.Name + "-" + k.suffix, s.Label + ": " + k.label, lo, hi})
		}
	}
	return ms
}

// Which data-source modes each output offers. The D5 Next pump only has Single color with a
// source in aquasuite; the RGBpx LED adds Bar graph; the LEAKSHIELD has all of them.
var (
	d5PumpDSModes  = dsModes(D5NextSources, dsBright, dsSat)
	d5RGBpxDSModes = dsModes(D5NextSources, dsBright, dsSat, dsBar)
	lsDSModes      = dsModes(LeakshieldSources, dsBright, dsSat, dsGrad, dsSwitch, dsBar)
)

func get16(b []byte, i int) uint16    { return uint16(b[i])<<8 | uint16(b[i+1]) }
func put16(b []byte, i int, v uint16) { b[i], b[i+1] = byte(v>>8), byte(v) }

// dsSetRange writes a range into both copies.
func dsSetRange(blk []byte, from, to uint16) {
	put16(blk, dsOffFrom, from)
	put16(blk, dsOffTo, to)
	put16(blk, dsOffFrom2, from)
	put16(blk, dsOffTo2, to)
}

// dsApply turns a freshly written effect block (blk, 67 bytes) into mode m. prev is the block
// as it was before: if it already followed the same source, its range is kept (so a range set
// with the CLI survives re-selecting the mode); otherwise the source's default range is used,
// as aquasuite does.
func dsApply(blk, prev []byte, m dsMode) {
	blk[dsOffFlags] = m.kind.flags
	put16(blk, dsOffSource, m.src.ID)
	if prev != nil && get16(prev, dsOffSource) == m.src.ID {
		if from, to := get16(prev, dsOffFrom), get16(prev, dsOffTo); to > from {
			dsSetRange(blk, from, to)
			return
		}
	}
	dsSetRange(blk, m.src.From, m.src.To)
}

// DataSourceState describes a block's data-source settings.
type DataSourceState struct {
	Source     string // source name, "none" or "unknown 0x...."
	Brightness bool
	Saturation bool
	From, To   uint16
	Unit       string
}

func dsRead(blk []byte, srcs []DataSource) DataSourceState {
	st := DataSourceState{
		Brightness: blk[dsOffFlags]&dsBrightness != 0,
		Saturation: blk[dsOffFlags]&dsSaturation != 0,
		From:       get16(blk, dsOffFrom),
		To:         get16(blk, dsOffTo),
	}
	id := get16(blk, dsOffSource)
	switch {
	case id == dsNoSource:
		st.Source = "none"
	default:
		st.Source = fmt.Sprintf("unknown 0x%04x", id)
		for _, s := range srcs {
			if s.ID == id {
				st.Source, st.Unit = s.Name, s.Unit
			}
		}
	}
	return st
}

// ErrNoSensor: the output's effect doesn't follow a data source, so it has no sensor range.
var ErrNoSensor = errors.New("this output doesn't follow a sensor; pick a sensor mode first")

// dsRangeOn sets the range of the block at blk if it follows a source.
func dsRangeOn(blk []byte, from, to float64) error {
	if get16(blk, dsOffSource) == dsNoSource {
		return ErrNoSensor
	}
	// The device stores whole units: round first, then check, so e.g. 20.2-20.8 is refused
	// rather than written as the empty range 20-20.
	from, to = math.Round(from), math.Round(to)
	if from < 0 || to > 65535 || to <= from {
		return fmt.Errorf("bad range %g-%g (whole units, need 0 <= from < to <= 65535)", from, to)
	}
	dsSetRange(blk, uint16(from), uint16(to))
	return nil
}

// Color gradient palette (LEAKSHIELD capture 2026-11-28): +26 holds the number of limits L
// (aquasuite default 3, thresholds on a 0-1000 scale of the range from +28), and the gradient
// has L+1 colors in the regular color slots from slot 2 (+51), [hue16][sat][val] each.
const (
	dsOffGradLimits = 26
	dsGradFirstSlot = 2
	dsGradMaxColors = 4 // slots 2-5 end at the block's last byte
	dsSlotBase      = 43
)

// dsGradientColors writes cs (cold end first) into the gradient's L+1 color slots of blk,
// spreading fewer colors evenly: with 2 colors and 4 slots, the lower half gets the first
// and the upper half the second.
func dsGradientColors(blk []byte, cs [][3]byte) {
	if len(cs) == 0 {
		return
	}
	slots := int(blk[dsOffGradLimits]) + 1
	if slots < 2 || slots > dsGradMaxColors {
		slots = dsGradMaxColors
	}
	for j := 0; j < slots; j++ {
		i := 0
		if len(cs) > 1 {
			i = (j*(len(cs)-1)*2 + slots - 1) / (2 * (slots - 1)) // round(j*(n-1)/(slots-1))
		}
		c := cs[i]
		lsApplyColorAt(blk, dsSlotBase+4*(dsGradFirstSlot+j), c[0], c[1], c[2])
	}
}
