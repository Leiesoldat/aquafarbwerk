package aqua

// Farbwerk (original, 4 RGB outputs, USB 0c70:f00a), decoded 2026-11-27 from aquasuite USB
// captures (testdata/farbwerk_*.txt, re/PROTOCOL.md):
//
//   - Config: HID feature report 0x03, 237 bytes, CRC-16/USB over [1:235] big-endian at 235,
//     then the save report 0x02 as an OUTPUT report (like the LEAKSHIELD), with 0x03 where the
//     D5 Next's has 0x02. Unlike the other devices, the original Farbwerk often stalls a read
//     of report 0x03 (aquasuite never reads it), so aquapx keeps the last written config in a
//     file and uses that when the device doesn't answer (see readConfig).
//   - Four 48-byte blocks, one per RGB output, at 18, 66, 114, 162 (see fwOff* below).
//   - Software sensors: aquasuite sends output report 0x04 once a second with four
//     temperatures (°C x 100). The "Temperature controlled by software sensor" modes follow
//     them; nothing sends them on Linux unless aquapx does (FarbwerkSensors).
//
// A solid color ("static", and black for "off") is aquasuite's Color preset mode (0x08) with
// color 1; until 2026-12-01 it was a software-sensor mode with both gradient colors equal
// (fwSolidSensor, fed a constant by the plugin), which needed that feed to keep running.

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	ghid "github.com/sstallion/go-hid"
)

const (
	fwVID = 0x0c70
	fwPID = 0xf00a

	fwReport = 0x03
	fwLen    = 237 // report id + 236-byte body
	fwOffCRC = 235 // CRC-16/USB over [1:235], big-endian

	fwOutputs    = 4
	fwBlockStart = 18
	fwBlockLen   = 48

	// Offsets within an output block.
	fwOffMode     = 0  // low 7 bits: mode (FarbwerkModes); bit 7: fading effect
	fwOffFadeSpd  = 1  // fading effect speed: 176 - 8 x aquasuite's step (1-20)
	fwOffRefresh  = 2  // refresh speed, with fwOffRefresh2 (see FarbwerkRefreshSpeeds)
	fwOffFilter   = 3  // controller source low-pass filter, the value aquasuite shows
	fwOffFromTemp = 4  // gradient from, °C x 100, u16 BE
	fwOffToTemp   = 6  // gradient to, °C x 100, u16 BE
	fwOffColor1   = 8  // color 1 (cold end): hue, sat, val, each u16 BE 0..4095
	fwOffColor2   = 14 // color 2 (hot end), same format
	fwOffOptim    = 21 // optimized colors: u16 BE, fwOptimOn or fwOptimOff
	fwOffStrip    = 23 // strip type (0 = 12V Green/Red/Blue, 1 = 12V Blue/Red/Green)
	fwOffCurve    = 26 // fading curve: 6 points, u16 BE 0..4095 (0-100 % brightness)
	fwOffRefresh2 = 41 // second refresh speed byte

	fwOptimOn  = 0x6487
	fwOptimOff = 0xffff

	fwFadeBit = 0x80
	fwScale   = 4095 // color component full scale

	fwSensorReport = 0x04
	fwSensorLen    = 15
	fwSensorUnset  = 0x7fff
	fwSensorSet    = 0x06 // per-sensor "present" byte

	fwReadTries      = 4
	fwRetryDelay     = 60 * time.Millisecond
	fwMaxReadFails   = 3
	fwSensorQuiet    = 100 * time.Millisecond // gap after a sensor report before a config read
	fwReadRetryAfter = time.Minute            // after giving up on reads, ask the device again after this
	fwWriteTries     = 4

	// fwSolidSensor is the software sensor (0-based) whose mode carries solid colors.
	fwSolidSensor = 3
)

// Write pacing. aquasuite's config writes are seconds apart (user-paced), each followed by the
// save report ~10 ms later; the Farbwerk refuses a config write ("broken pipe") that arrives
// while it is still storing the previous one. CoolerControl re-applies every channel at once
// on startup, so changes arriving together are merged into one write (fwBatchDelay), a write
// waits fwSaveGap after the last save, and a refused write is retried with a growing delay.
var (
	fwBatchDelay = 250 * time.Millisecond
	fwSaveGap    = time.Second
	fwWriteRetry = 300 * time.Millisecond
)

// fwSaveReport is the constant 11-byte save report, sent as an OUTPUT report after a config
// write (captured, CRC verified).
var fwSaveReport = []byte{0x02, 0x00, 0x00, 0x00, 0x03, 0x00, 0x00, 0x00, 0x00, 0xf4, 0xfb}

// Farbwerk mode values (block byte +0, low 7 bits).
const (
	FwModeSensor1   = 0x00 // physical temperature sensors 1-4: 0x00-0x03
	FwModeSoftware1 = 0x04 // software sensors 1-4: 0x04-0x07
	FwModePreset    = 0x08 // color preset
	FwModeExternal  = 0x09 // external controller source (aquabus, Bluetooth, USB)
	FwModeRotating  = 0x0a // rotating color change
	FwModeSector    = 0x0b // rotating color change within sector
	FwModeSound     = 0x0c // sound controlled
	FwModeAmbient   = 0x0d // AMBIENTpx
)

// fwDevice is the part of a HID handle the Farbwerk code uses (*ghid.Device; a fake in tests).
type fwDevice interface {
	GetFeatureReport(p []byte) (int, error)
	SendFeatureReport(p []byte) (int, error)
	Write(p []byte) (int, error)
	Close() error
}

// fwBatch is one coalesced config write; every caller merged into it gets its result.
type fwBatch struct {
	done chan struct{}
	err  error
}

// Farbwerk is an open connection to the Farbwerk's HID interface.
type Farbwerk struct {
	dev fwDevice
	mu  sync.Mutex // serializes feature/output report traffic on the handle

	// ConfigPath overrides FarbwerkConfigPath (tests). Source is where the last config read
	// came from: "device", "saved" or "template".
	ConfigPath string
	Source     string
	readFails  int       // consecutive failed readConfig calls; at fwMaxReadFails the device isn't asked for fwReadRetryAfter
	readGaveUp time.Time // when readFails reached fwMaxReadFails
	lastSensor time.Time // when the last software sensor report was sent
	lastSave   time.Time // when the last config was written and saved
	pending    []byte    // config with changes waiting for the next batched write
	batch      *fwBatch  // the batched write pending will go out in
}

// OpenFarbwerk opens the Farbwerk's HID interface (Enumerate+OpenPath, see OpenD5Next).
func OpenFarbwerk() (*Farbwerk, error) {
	if err := hidInit(); err != nil {
		return nil, fmt.Errorf("hid init: %w", err)
	}
	var path string
	err := ghid.Enumerate(fwVID, fwPID, func(info *ghid.DeviceInfo) error {
		if path == "" {
			path = info.Path
		}
		return nil
	})
	if err != nil {
		_ = hidExit()
		return nil, fmt.Errorf("enumerate %04x:%04x: %w", fwVID, fwPID, err)
	}
	if path == "" {
		_ = hidExit()
		return nil, fmt.Errorf("Farbwerk %04x:%04x not found", fwVID, fwPID)
	}
	dev, err := ghid.OpenPath(path)
	if err != nil {
		_ = hidExit()
		return nil, fmt.Errorf("open Farbwerk: %w", err)
	}
	return &Farbwerk{dev: dev}, nil
}

// Close releases the device.
func (f *Farbwerk) Close() error {
	if f.dev != nil {
		_ = f.dev.Close()
	}
	return hidExit()
}

// readConfig returns the current config. The original Farbwerk sometimes stalls GET_FEATURE
// 0x03 ("broken pipe"), most likely while it is still handling the once-a-second software
// sensor report, and aquasuite never reads it at all. So a read is retried a few times; if it
// still fails, the copy saved after every write (FarbwerkConfigPath) is used, or the built-in
// template the first time (fwTemplateHex). After fwMaxReadFails failed calls in a row the
// device isn't asked for fwReadRetryAfter (it may need a USB reset meanwhile).
func (f *Farbwerk) readConfig() ([]byte, error) {
	if f.readFails >= fwMaxReadFails && time.Since(f.readGaveUp) >= fwReadRetryAfter {
		f.readFails = 0 // try the device again: it may have been reset
	}
	if f.readFails < fwMaxReadFails {
		if d := fwSensorQuiet - time.Since(f.lastSensor); d > 0 {
			time.Sleep(d) // let the Farbwerk finish handling the sensor report first
		}
		var lastErr error
		for try := 0; try < fwReadTries; try++ {
			if try > 0 {
				time.Sleep(fwRetryDelay)
			}
			buf := make([]byte, fwLen)
			buf[0] = fwReport
			n, err := f.dev.GetFeatureReport(buf)
			if err == nil && n == fwLen && fwCRCOK(buf) {
				f.readFails = 0
				f.Source = "device"
				return buf, nil
			}
			if err == nil {
				err = fmt.Errorf("%d bytes / bad CRC", n)
			}
			lastErr = err
		}
		f.readFails++
		log.Printf("farbwerk: config read failed %d times (%v); using the saved copy", fwReadTries, lastErr)
		if f.readFails == fwMaxReadFails {
			f.readGaveUp = time.Now()
			log.Printf("farbwerk: config reads keep failing; using the saved copy for %v before asking again", fwReadRetryAfter)
		}
	}
	return fwStoredConfig(f.configPath(), &f.Source)
}

// fwStoredConfig loads the saved config copy, or the template when there is none (or it's
// damaged). src is set to "saved" or "template".
func fwStoredConfig(path string, src *string) ([]byte, error) {
	if path != "" {
		if b, err := os.ReadFile(path); err == nil {
			if cfg, err := hex.DecodeString(strings.TrimSpace(string(b))); err == nil && len(cfg) == fwLen && fwCRCOK(cfg) {
				*src = "saved"
				return cfg, nil
			}
			log.Printf("farbwerk: saved config %s is damaged; using the template", path)
		}
	}
	cfg, err := hex.DecodeString(fwTemplateHex)
	if err != nil || len(cfg) != fwLen || !fwCRCOK(cfg) {
		return nil, fmt.Errorf("built-in Farbwerk template is invalid")
	}
	*src = "template"
	// The template is one captured Farbwerk's whole config: every setting of this unit that
	// the write doesn't change (other outputs' modes, ranges, strip types) becomes the
	// template's.
	log.Printf("farbwerk: no saved config copy; starting from the built-in template, so this write also sets the other outputs to the template's settings")
	return cfg, nil
}

func (f *Farbwerk) configPath() string {
	if f.ConfigPath != "" {
		return f.ConfigPath
	}
	return FarbwerkConfigPath()
}

// FarbwerkConfigPath is where the last written Farbwerk config is kept (shared by the plugin
// and the CLI), next to the "All off" levels.
func FarbwerkConfigPath() string {
	return filepath.Join(filepath.Dir(FarbwerkStatePath()), "farbwerk-config.hex")
}

func (f *Farbwerk) writeConfig(cfg []byte) error {
	if len(cfg) != fwLen {
		return fmt.Errorf("bad config length %d", len(cfg))
	}
	fwFixCRC(cfg)
	if d := fwSaveGap - time.Since(f.lastSave); d > 0 {
		time.Sleep(d) // let the Farbwerk finish storing the previous config
	}
	var err error
	for try := 0; try < fwWriteTries; try++ {
		if try > 0 {
			log.Printf("farbwerk: config write refused (%v); retrying", err)
			time.Sleep(fwWriteRetry << (try - 1))
		}
		if d := fwSensorQuiet - time.Since(f.lastSensor); d > 0 {
			time.Sleep(d)
		}
		if _, err = f.dev.SendFeatureReport(cfg); err == nil {
			break
		}
	}
	if err != nil {
		return fmt.Errorf("set report 0x03 (refused %d times): %w", fwWriteTries, err)
	}
	if p := f.configPath(); p != "" {
		if err := saveFile(p, []byte(hex.EncodeToString(cfg)+"\n")); err != nil {
			log.Printf("farbwerk: couldn't save config copy to %s: %v", p, err)
		}
	}
	_, err = f.dev.Write(fwSaveReport)
	f.lastSave = time.Now()
	if err != nil {
		return fmt.Errorf("save report 0x02 (output): %w", err)
	}
	return nil
}

// saveFile writes b to path atomically (temp file + rename).
func saveFile(path string, b []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func fwCRCOK(b []byte) bool {
	return CRC16USB(b[1:fwOffCRC]) == uint16(b[fwOffCRC])<<8|uint16(b[fwOffCRC+1])
}

func fwFixCRC(b []byte) {
	c := CRC16USB(b[1:fwOffCRC])
	b[fwOffCRC], b[fwOffCRC+1] = byte(c>>8), byte(c)
}

// fwBlock returns the offset of output (1-based) n's block.
func fwBlock(n int) (int, error) {
	if n < 1 || n > fwOutputs {
		return 0, fmt.Errorf("Farbwerk output %d out of range 1-%d", n, fwOutputs)
	}
	return fwBlockStart + (n-1)*fwBlockLen, nil
}

// fwPutColor writes an RGB color as three u16 BE (hue, sat, val) on the 0..4095 scale.
func fwPutColor(cfg []byte, off int, r, g, b byte) {
	h, s, v := rgbToHSV(r, g, b)
	hue := uint16(math.Round(h/360*fwScale)) % (fwScale + 1)
	sat := uint16(math.Round(s * fwScale))
	val := uint16(math.Round(v * fwScale))
	for i, x := range []uint16{hue, sat, val} {
		cfg[off+2*i] = byte(x >> 8)
		cfg[off+2*i+1] = byte(x)
	}
}

// fwSetMode sets output n's mode, keeping its fading bit.
func fwSetMode(cfg []byte, n int, mode byte) error {
	o, err := fwBlock(n)
	if err != nil {
		return err
	}
	cfg[o+fwOffMode] = cfg[o+fwOffMode]&fwFadeBit | mode&^fwFadeBit
	return nil
}

// fwApply applies a lighting selection to output n of a config buffer:
//   - "off" / "static": solid color (black for off), as Color preset with color 1 (with the
//     fading effect on, Color preset pulses its brightness along the fading curve, as in
//     aquasuite)
//   - "rotating": rotating color change (colors untouched)
//   - "preset": color preset, color c1; "sector": rotating color change between the hues
//     of c1 and c2 (colors untouched when not given)
//   - a temperature mode (see FarbwerkLightingModes): the mode, with colors c1 (cold end)
//     and c2 (hot end); c2 defaults to c1
//
// Strip type, fading, optimized colors, refresh speed and low-pass filter are left as they
// are (SetOptions sets them), and so is the gradient range unless it is empty (fwEnsureRange).
func fwApply(cfg []byte, n int, mode string, c1, c2 *[3]byte) error {
	o, err := fwBlock(n)
	if err != nil {
		return err
	}
	var m byte
	switch mode {
	case "off":
		return fwApply(cfg, n, "preset", &[3]byte{}, nil)
	case "static":
		if c1 == nil {
			return fmt.Errorf("static needs a color")
		}
		return fwApply(cfg, n, "preset", c1, nil)
	case "rotating":
		// Rotating color change turns color 1's hue and keeps its saturation and brightness,
		// so a gray or white color 1 (System Load leaves white there) never changes: give it
		// full saturation (hue and brightness kept).
		if err := fwSetMode(cfg, n, FwModeRotating); err != nil {
			return err
		}
		if cfg[o+fwOffColor1+2] == 0 && cfg[o+fwOffColor1+3] == 0 {
			cfg[o+fwOffColor1+2], cfg[o+fwOffColor1+3] = byte(fwScale>>8), byte(fwScale&0xff)
		}
		return nil
	case "status":
		// System Load: software sensor 3, which aquapx feeds 0 (idle) or 100 (GPU busy; see
		// FarbwerkSensors), with white at 0 and orange at 100. The mode is saved once; the
		// color then follows the sensor on the device, with no config writes.
		if err := fwSetMode(cfg, n, FwModeSoftware1+2); err != nil {
			return err
		}
		put16(cfg, o+fwOffFromTemp, 0)
		put16(cfg, o+fwOffToTemp, 100*100)
		fwPutColor(cfg, o+fwOffColor1, StatusIdle[0], StatusIdle[1], StatusIdle[2])
		fwPutColor(cfg, o+fwOffColor2, StatusBusy[0], StatusBusy[1], StatusBusy[2])
		return nil
	case "preset", "sector":
		// aquasuite's Color preset (one color, which the fading effect pulses) and Rotating
		// color change within sector (the hues from color 1 to color 2). No gradient range;
		// without colors, the output's current ones are kept.
		m := byte(FwModePreset)
		if mode == "sector" {
			m = FwModeSector
		}
		if err := fwSetMode(cfg, n, m); err != nil {
			return err
		}
		if c1 != nil {
			fwPutColor(cfg, o+fwOffColor1, c1[0], c1[1], c1[2])
		}
		if c2 != nil && mode == "sector" {
			fwPutColor(cfg, o+fwOffColor2, c2[0], c2[1], c2[2])
		}
		return nil
	default:
		v, ok := fwTempModes[mode]
		if !ok {
			return fmt.Errorf("unknown Farbwerk mode %q", mode)
		}
		m = v
	}
	if err := fwSetMode(cfg, n, m); err != nil {
		return err
	}
	fwEnsureRange(cfg, o, mode)
	if c1 != nil {
		if c2 == nil {
			c2 = c1
		}
		fwPutColor(cfg, o+fwOffColor1, c1[0], c1[1], c1[2])
		fwPutColor(cfg, o+fwOffColor2, c2[0], c2[1], c2[2])
	}
	return nil
}

// Default gradient ranges (°C) for temperature modes whose range is empty. Rotating color
// change leaves "gradient to" at 0 (aquasuite writes it back when leaving that mode), so
// switching straight to a temperature mode would otherwise give a 0-0 °C gradient.
var (
	fwRangeHost   = [2]float64{30, 80} // CPU / GPU
	fwRangeSensor = [2]float64{20, 50} // hardware sensors (usually water temperature)
)

// fwEnsureRange sets a default gradient range on the block at o if its range is empty or
// backwards (to <= from). A valid range set in aquasuite is kept.
func fwEnsureRange(cfg []byte, o int, mode string) {
	from := get16(cfg, o+fwOffFromTemp)
	to := get16(cfg, o+fwOffToTemp)
	if to > from {
		return
	}
	r := fwRangeSensor
	if _, soft := fwSoftModes[mode]; soft {
		r = fwRangeHost
	}
	put16(cfg, o+fwOffFromTemp, uint16(r[0]*100))
	put16(cfg, o+fwOffToTemp, uint16(r[1]*100))
}

// fwSoftModes are the Farbwerk modes that follow a software sensor (1-4), by CoolerControl
// mode name. "cputemp" / "gputemp" are aquasuite's Software Sensor 1 / 2 (the names are kept
// so saved CoolerControl and aquapx settings still match; by default sensor 1 carries the CPU
// temperature and 2 the GPU's, see SoftSensorDefaults).
var fwSoftModes = map[string]int{"cputemp": 1, "gputemp": 2, "soft3": 3, "soft4": 4}

// fwTempModes maps CoolerControl mode names to Farbwerk temperature modes.
var fwTempModes = map[string]byte{
	"cputemp": FwModeSoftware1 + 0,
	"gputemp": FwModeSoftware1 + 1,
	"soft3":   FwModeSoftware1 + 2,
	"soft4":   FwModeSoftware1 + 3,
	"sensor1": FwModeSensor1 + 0,
	"sensor2": FwModeSensor1 + 1,
	"sensor3": FwModeSensor1 + 2,
	"sensor4": FwModeSensor1 + 3,
}

// FarbwerkLightingModes is the CoolerControl mode list for each Farbwerk output.
// Temperature modes require two colors (CoolerControl shows as many pickers as MinColors):
// the cold end, then the hot end of the gradient range (aquapx fw range).
func FarbwerkLightingModes() []LightingMode {
	return []LightingMode{
		{"off", "Off", 0, 0},
		{"static", "Single Color", 1, 1},
		{"preset", "Color Preset", 1, 1},
		{"rotating", "Rotating Color Change", 0, 0},
		{"sector", "Rotating Color Change Within Sector", 2, 2},
		{"status", "System Load", 0, 0},
		{"sensor1", "Temperature Sensor 1", 2, 2},
		{"sensor2", "Temperature Sensor 2", 2, 2},
		{"sensor3", "Temperature Sensor 3", 2, 2},
		{"sensor4", "Temperature Sensor 4", 2, 2},
		{"cputemp", "Software Sensor 1", 2, 2},
		{"gputemp", "Software Sensor 2", 2, 2},
		{"soft3", "Software Sensor 3", 2, 2},
		{"soft4", "Software Sensor 4", 2, 2},
	}
}

// Apply applies a lighting selection to output n (1-4). See fwApply.
func (f *Farbwerk) Apply(n int, mode string, c1, c2 *[3]byte) error {
	return f.fwModify(func(cfg []byte) error { return fwApply(cfg, n, mode, c1, c2) })
}

// FarbwerkOutput summarizes one output's settings.
type FarbwerkOutput struct {
	Mode           byte
	Fading         bool
	FromC, ToC     float64
	Color1, Color2 [3]uint16 // hue, sat, val on 0..4095
	StripType      byte
	RefreshRaw     [2]byte // block +2 and +41; Refresh maps them to aquasuite's setting
	Filter         byte    // controller source low-pass filter
	OptimizedRaw   uint16  // fwOptimOn or fwOptimOff; Optimized reads it
	FadeSpeedRaw   byte    // fading effect speed; FadeSpeed maps it to aquasuite's step
	FadeCurve      [6]int  // fading curve points between the fixed 0 % ends, 0..4095
}

// FadeSpeed is the fading effect speed as aquasuite shows it (1-20), or 0 if the device
// holds a value that isn't one of aquasuite's steps (its default, 50, isn't).
func (o FarbwerkOutput) FadeSpeed() int {
	b := int(o.FadeSpeedRaw)
	if b > 168 || b < 16 || (176-b)%8 != 0 {
		return 0
	}
	return (176 - b) / 8
}

// Refresh is the output's refresh speed as aquasuite shows it (a FarbwerkRefreshSpeeds key),
// or 0 if the device holds a value aquapx can't map.
func (o FarbwerkOutput) Refresh() int {
	for k, v := range FarbwerkRefreshSpeeds {
		if v == o.RefreshRaw {
			return k
		}
	}
	return 0
}

// Optimized reports the output's "optimized colors" setting, and whether the device's value
// is one aquapx knows.
func (o FarbwerkOutput) Optimized() (on, known bool) {
	switch o.OptimizedRaw {
	case fwOptimOn:
		return true, true
	case fwOptimOff:
		return false, true
	}
	return false, false
}

// Options returns the output's FarbwerkOutputOptions (unknown values are nil).
func (o FarbwerkOutput) Options() FarbwerkOutputOptions {
	opts := FarbwerkOutputOptions{Strip: FarbwerkStripKey(o.StripType), Fading: o.Fading}
	if r := o.Refresh(); r != 0 {
		opts.Refresh = &r
	}
	f := int(o.Filter)
	opts.Filter = &f
	if on, ok := o.Optimized(); ok {
		opts.Optimized = &on
	}
	if s := o.FadeSpeed(); s != 0 {
		opts.FadeSpeed = &s
	}
	c := o.FadeCurve
	opts.FadeCurve = &c
	return opts
}

// FarbwerkRefreshSpeeds maps aquasuite's refresh speed slider (1-20) to the two bytes it
// writes (block +2 and +41), from a capture of every step.
var FarbwerkRefreshSpeeds = map[int][2]byte{
	1: {100, 8}, 2: {80, 8}, 3: {60, 8}, 4: {50, 8}, 5: {40, 8},
	6: {35, 8}, 7: {30, 8}, 8: {25, 8}, 9: {20, 8}, 10: {14, 8},
	11: {12, 8}, 12: {10, 7}, 13: {8, 6}, 14: {6, 4}, 15: {5, 3},
	16: {4, 3}, 17: {3, 2}, 18: {2, 0}, 19: {1, 0}, 20: {0, 0},
}

// Read returns all four outputs' settings.
func (f *Farbwerk) Read() ([fwOutputs]FarbwerkOutput, error) {
	var out [fwOutputs]FarbwerkOutput
	f.mu.Lock()
	var cfg []byte
	var err error
	if f.pending != nil {
		cfg = append([]byte(nil), f.pending...)
	} else {
		cfg, err = f.readConfig()
	}
	f.mu.Unlock()
	if err != nil {
		return out, err
	}
	u16 := func(i int) uint16 { return uint16(cfg[i])<<8 | uint16(cfg[i+1]) }
	for n := 1; n <= fwOutputs; n++ {
		o, _ := fwBlock(n)
		out[n-1] = FarbwerkOutput{
			Mode:         cfg[o+fwOffMode] &^ fwFadeBit,
			Fading:       cfg[o+fwOffMode]&fwFadeBit != 0,
			FromC:        float64(u16(o+fwOffFromTemp)) / 100,
			ToC:          float64(u16(o+fwOffToTemp)) / 100,
			Color1:       [3]uint16{u16(o + fwOffColor1), u16(o + fwOffColor1 + 2), u16(o + fwOffColor1 + 4)},
			Color2:       [3]uint16{u16(o + fwOffColor2), u16(o + fwOffColor2 + 2), u16(o + fwOffColor2 + 4)},
			StripType:    cfg[o+fwOffStrip],
			RefreshRaw:   [2]byte{cfg[o+fwOffRefresh], cfg[o+fwOffRefresh2]},
			Filter:       cfg[o+fwOffFilter],
			OptimizedRaw: u16(o + fwOffOptim),
			FadeSpeedRaw: cfg[o+fwOffFadeSpd],
		}
		for i := range out[n-1].FadeCurve {
			out[n-1].FadeCurve[i] = int(u16(o + fwOffCurve + 2*i))
		}
	}
	return out, nil
}

// FarbwerkModeName is a readable name for a mode byte (low 7 bits).
func FarbwerkModeName(m byte) string {
	switch {
	case m <= 0x03:
		return fmt.Sprintf("temperature sensor %d", m+1)
	case m <= 0x07:
		return fmt.Sprintf("software sensor %d", m-3)
	}
	switch m {
	case FwModePreset:
		return "color preset"
	case FwModeExternal:
		return "external controller source"
	case FwModeRotating:
		return "rotating color change"
	case FwModeSector:
		return "rotating color change within sector"
	case FwModeSound:
		return "sound controlled"
	case FwModeAmbient:
		return "AMBIENTpx"
	}
	return fmt.Sprintf("unknown 0x%02x", m)
}

// fwSensorPacket builds the software sensor output report. temps holds °C per sensor; NaN
// marks a sensor as not set.
func fwSensorPacket(temps [4]float64) []byte {
	p := make([]byte, fwSensorLen)
	p[0] = fwSensorReport
	for i, t := range temps {
		v := uint16(fwSensorUnset)
		if !math.IsNaN(t) {
			p[1+i] = fwSensorSet
			c := math.Round(t * 100)
			if c < 0 {
				c = 0
			}
			if c > fwSensorUnset-1 {
				c = fwSensorUnset - 1
			}
			v = uint16(c)
		}
		p[5+2*i], p[6+2*i] = byte(v>>8), byte(v)
	}
	c := CRC16USB(p[1:13])
	p[13], p[14] = byte(c>>8), byte(c)
	return p
}

// SetSoftwareSensors sends the four software sensor temperatures (°C; NaN = not set). Like
// aquasuite, send it about once a second while the software-sensor modes are in use.
func (f *Farbwerk) SetSoftwareSensors(temps [4]float64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, err := f.dev.Write(fwSensorPacket(temps))
	f.lastSensor = time.Now()
	if err != nil {
		return fmt.Errorf("software sensor report 0x04: %w", err)
	}
	return nil
}

// FarbwerkLevels holds each output's two color brightness values (val of color 1 and
// color 2, 0..4095): what "All off" saves and "All on" restores.
type FarbwerkLevels [fwOutputs][2]uint16

func fwLevelOffs(n int) (int, int) {
	o, _ := fwBlock(n)
	return o + fwOffColor1 + 4, o + fwOffColor2 + 4
}

// fwAllOff zeroes every output's color brightness, keeping modes, hues and saturations, and
// returns the levels it replaced. lit reports whether any output was lit; if none was (already
// off), the caller should keep its previous snapshot rather than saving zeros.
func fwAllOff(cfg []byte) (saved FarbwerkLevels, lit bool) {
	for n := 1; n <= fwOutputs; n++ {
		a, b := fwLevelOffs(n)
		saved[n-1] = [2]uint16{get16(cfg, a), get16(cfg, b)}
		if saved[n-1][0] != 0 || saved[n-1][1] != 0 {
			lit = true
		}
		put16(cfg, a, 0)
		put16(cfg, b, 0)
	}
	return saved, lit
}

// fwAllOn restores the outputs "All off" turned off: those that are fully off (both levels 0)
// and were lit in the snapshot. Outputs set since "All off", and outputs that were already off
// (e.g. in the Off mode, which is black), are left alone, so without a snapshot it changes
// nothing.
func fwAllOn(cfg []byte, snap *FarbwerkLevels) {
	if snap == nil {
		return
	}
	for n := 1; n <= fwOutputs; n++ {
		a, b := fwLevelOffs(n)
		if get16(cfg, a) != 0 || get16(cfg, b) != 0 {
			continue
		}
		if lv := snap[n-1]; lv[0] != 0 || lv[1] != 0 {
			put16(cfg, a, lv[0])
			put16(cfg, b, lv[1])
		}
	}
}

// AllOff turns every output off by zeroing its brightness (modes and colors are kept), saving
// the previous levels to statePath so AllOn can restore them, even after a restart.
func (f *Farbwerk) AllOff(statePath string) error {
	return f.fwModify(func(cfg []byte) error {
		saved, lit := fwAllOff(cfg)
		if lit && statePath != "" {
			if err := saveFarbwerkLevels(statePath, saved); err != nil {
				return fmt.Errorf("save Farbwerk levels: %w", err)
			}
		}
		return nil
	})
}

// AllOn restores the outputs AllOff turned off, from the snapshot at statePath, and then
// removes the snapshot: it describes one "All off", and a stale one would light outputs set to
// Off since (CoolerControl re-applies "All on" at every start).
func (f *Farbwerk) AllOn(statePath string) error {
	var snap *FarbwerkLevels
	if statePath != "" {
		if s, err := loadFarbwerkLevels(statePath); err == nil {
			snap = &s
		}
	}
	err := f.fwModify(func(cfg []byte) error {
		fwAllOn(cfg, snap)
		return nil
	})
	if err == nil && snap != nil {
		_ = os.Remove(statePath)
	}
	return err
}

func saveFarbwerkLevels(path string, l FarbwerkLevels) error {
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	return saveFile(path, b)
}

func loadFarbwerkLevels(path string) (FarbwerkLevels, error) {
	var l FarbwerkLevels
	b, err := os.ReadFile(path)
	if err != nil {
		return l, err
	}
	return l, json.Unmarshal(b, &l)
}

// fwPluginDir is the CoolerControl plugin directory install.sh uses.
var fwPluginDir = "/var/lib/coolercontrol/plugins/aquapx"

// FarbwerkStatePath is where the "All off" snapshot is kept, shared by the plugin and the CLI:
// the CoolerControl plugin directory if it exists, else next to the executable.
func FarbwerkStatePath() string {
	if fi, err := os.Stat(fwPluginDir); err == nil && fi.IsDir() {
		return filepath.Join(fwPluginDir, "farbwerk-levels.json")
	}
	if exe, err := os.Executable(); err == nil {
		return filepath.Join(filepath.Dir(exe), "farbwerk-levels.json")
	}
	return filepath.Join(os.TempDir(), "aquapx-farbwerk-levels.json")
}

// FarbwerkAllModes is the CoolerControl mode list for the "All" channel.
func FarbwerkAllModes() []LightingMode {
	return []LightingMode{
		{"on", "On", 0, 0},
		{"off", "Off", 0, 0},
	}
}

// Strip types (block +23), from aquasuite's list.
var FarbwerkStripTypes = map[string]byte{
	"grb": 0, // 12V, Green, Red, Blue
	"brg": 1, // 12V, Blue, Red, Green
}

// FarbwerkStripName names a strip type value.
func FarbwerkStripName(v byte) string {
	switch v {
	case 0:
		return "12V, Green, Red, Blue (grb)"
	case 1:
		return "12V, Blue, Red, Green (brg)"
	}
	return fmt.Sprintf("unknown %d", v)
}

// fwModify runs fn on the current config (including changes still waiting to be written) and
// queues the result. Changes arriving within fwBatchDelay of each other go out as one config
// write + save; every caller waits for that write and gets its result.
func (f *Farbwerk) fwModify(fn func(cfg []byte) error) error {
	f.mu.Lock()
	cfg := f.pending
	if cfg == nil {
		c, err := f.readConfig()
		if err != nil {
			f.mu.Unlock()
			return err
		}
		cfg = c
	}
	work := append([]byte(nil), cfg...)
	if err := fn(work); err != nil {
		f.mu.Unlock()
		return err
	}
	f.pending = work
	b := f.batch
	if b == nil {
		b = &fwBatch{done: make(chan struct{})}
		f.batch = b
		go f.flush(b)
	}
	f.mu.Unlock()
	<-b.done
	return b.err
}

// flush writes the pending config after fwBatchDelay, ending batch b.
func (f *Farbwerk) flush(b *fwBatch) {
	time.Sleep(fwBatchDelay)
	f.mu.Lock()
	cfg := f.pending
	f.pending, f.batch = nil, nil
	b.err = f.writeConfig(cfg)
	f.mu.Unlock()
	close(b.done)
}

// SetFading turns output n's fading effect on or off (bit 7 of its mode byte).
func (f *Farbwerk) SetFading(n int, on bool) error {
	return f.fwModify(func(cfg []byte) error {
		o, err := fwBlock(n)
		if err != nil {
			return err
		}
		if on {
			cfg[o+fwOffMode] |= fwFadeBit
		} else {
			cfg[o+fwOffMode] &^= fwFadeBit
		}
		return nil
	})
}

// SetOptions sets output n's options in one write: strip type and fading, and refresh speed,
// low-pass filter, optimized colors, fading speed and fading curve unless nil.
func (f *Farbwerk) SetOptions(n int, opts FarbwerkOutputOptions) error {
	if p := opts.Problem(); p != "" {
		return fmt.Errorf("Farbwerk output %d: bad option %s", n, p)
	}
	return f.fwModify(func(cfg []byte) error { return fwSetOptions(cfg, n, opts) })
}

func fwSetOptions(cfg []byte, n int, opts FarbwerkOutputOptions) error {
	o, err := fwBlock(n)
	if err != nil {
		return err
	}
	cfg[o+fwOffStrip] = FarbwerkStripTypes[opts.Strip]
	if opts.Fading {
		cfg[o+fwOffMode] |= fwFadeBit
	} else {
		cfg[o+fwOffMode] &^= fwFadeBit
	}
	if opts.Refresh != nil {
		r := FarbwerkRefreshSpeeds[*opts.Refresh]
		cfg[o+fwOffRefresh], cfg[o+fwOffRefresh2] = r[0], r[1]
	}
	if opts.Filter != nil {
		// Problem() checks this too; checked here as well so the byte conversion is bounded.
		f := *opts.Filter
		if f < 0 || f > 255 {
			return fmt.Errorf("Farbwerk output %d: low-pass filter %d is outside 0-255", n, f)
		}
		cfg[o+fwOffFilter] = byte(f)
	}
	if opts.Optimized != nil {
		v := uint16(fwOptimOff)
		if *opts.Optimized {
			v = fwOptimOn
		}
		cfg[o+fwOffOptim], cfg[o+fwOffOptim+1] = byte(v>>8), byte(v)
	}
	if opts.FadeSpeed != nil {
		cfg[o+fwOffFadeSpd] = byte(176 - 8*(*opts.FadeSpeed))
	}
	if opts.FadeCurve != nil {
		for i, v := range opts.FadeCurve {
			cfg[o+fwOffCurve+2*i], cfg[o+fwOffCurve+2*i+1] = byte(v>>8), byte(v)
		}
	}
	return nil
}

// FarbwerkStripKey is the FarbwerkStripTypes name of a strip type byte ("" if unknown).
func FarbwerkStripKey(t byte) string {
	for name, v := range FarbwerkStripTypes {
		if v == t {
			return name
		}
	}
	return ""
}

// FarbwerkSensorTemp reads the Farbwerk's own temperature sensor n (1-4) from its kernel
// driver, in °C (NaN if not connected).
func FarbwerkSensorTemp(n int) float64 {
	return hwmonLabeled("farbwerk", "temp", "sensor "+strconv.Itoa(n), 1000)
}

// SetStripType sets output n's strip type (the color channel order of the connected strip).
func (f *Farbwerk) SetStripType(n int, t byte) error {
	return f.fwModify(func(cfg []byte) error {
		o, err := fwBlock(n)
		if err != nil {
			return err
		}
		cfg[o+fwOffStrip] = t
		return nil
	})
}

// SetRange sets output n's gradient range in °C: color 1 at from, color 2 at to.
func (f *Farbwerk) SetRange(n int, from, to float64) error {
	if from < 0 || to > 300 || to <= from {
		return fmt.Errorf("bad range %.1f-%.1f °C (need 0 <= from < to <= 300)", from, to)
	}
	return f.fwModify(func(cfg []byte) error {
		o, err := fwBlock(n)
		if err != nil {
			return err
		}
		put16(cfg, o+fwOffFromTemp, uint16(math.Round(from*100)))
		put16(cfg, o+fwOffToTemp, uint16(math.Round(to*100)))
		return nil
	})
}
