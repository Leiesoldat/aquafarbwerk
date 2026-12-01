// Package aqua controls the RGB of Aquacomputer devices (D5 Next pump, High Flow Next,
// LEAKSHIELD and the original Farbwerk) over USB HID, by read-modify-write of their config
// feature report.
//
// Protocol reverse-engineered from aquasuite captures and on hardware (see re/PROTOCOL.md):
// the LED settings live inside the device's big config report (D5 Next: report 0x03, 809 bytes) which also
// holds pump/fan config, so writes are always read-modify-write touching ONLY the LED fields,
// with a fresh CRC-16/USB. A read's CRC is self-checked first — that both guards against a
// bad read and confirms our field offsets match this unit's framing before we ever write.
package aqua

import (
	"encoding/hex"
	"fmt"
	"log"
	"math"
	"sync"
	"time"

	ghid "github.com/sstallion/go-hid"
)

const (
	d5nVID = 0x0c70
	d5nPID = 0xf00e

	d5nReport = 0x03
	d5nLen    = 809 // report id + 808-byte body

	// Field offsets within the 809-byte report 0x03 (see PROTOCOL.md).
	offBright = 237 // master brightness 0..255
	offOnOff  = 239 // 0x00 = on, 0x02 = off
	offEffect = 663 // effect selector (see Effects)
	offHue    = 706 // hue uint16 big-endian, scale 1536/360deg
	offSat    = 708 // saturation 0..255
	offCRC    = 807 // CRC-16/USB over [1:807], big-endian
)

// hueFull is the device's hue value for a full 360-degree colour wheel.
const hueFull = 1536

// saveReport is the constant 11-byte "commit" feature report (0x02) aquasuite sends after a
// config write to persist it; identical across all captures, so replayed verbatim.
var saveReport = []byte{0x02, 0x00, 0x00, 0x00, 0x02, 0x00, 0x00, 0x00, 0x00, 0x34, 0xc6}

// Effects maps each D5 Next effect name to its selector byte (offset 663), derived from the
// captured effect blocks (d5next_effects.go).
var Effects = func() map[string]byte {
	m := map[string]byte{}
	for _, n := range D5NextEffects() {
		h, _ := d5EffectBlock(n)
		b, _ := hex.DecodeString(h[:2])
		m[n] = b[0]
	}
	return m
}()

// D5Next is an open connection to the pump's HID interface. Frequently-updated colours (the
// status and Blend loops) go through SetColorLive, which skips the save report so they cause
// no EEPROM wear; every other write is saved.
type D5Next struct {
	dev *ghid.Device
	// mu serialises whole read-modify-write cycles. hidapi handles are NOT safe for concurrent
	// feature-report access — overlapping GET_FEATUREs on one handle make the device EPIPE
	// ("Broken pipe") and wedge until a USB reset.
	mu sync.Mutex
	// pausedUntil: after a request still fails once retried, the pump isn't asked again until
	// then (guarded by mu). See d5Pause.
	pausedUntil time.Time
	// stripsOff: aquasuite's Strips switch is off (SetStrips). Every config write then keeps
	// the on/off flag (offOnOff) at off, so an effect written for the pump ring, which clears
	// it, doesn't turn the LEDs back on. Guarded by mu.
	stripsOff bool
	pauseLogged bool
}

// d5Pause is how long the D5 Next is left alone after a request fails even when retried. A
// wedged control interface (overlapping requests, e.g. with liquidctl, which sets the pump
// speed through the same report) needs quiet time to recover, and requests every second from
// the Blend and status loops would keep it busy.
var d5Pause = 30 * time.Second

// d5Request runs one request with retries, honouring and setting the pause. Caller holds mu.
func (d *D5Next) d5Request(what string, do func() error) error {
	if wait := time.Until(d.pausedUntil); wait > 0 {
		return fmt.Errorf("%s: D5 Next not answering; leaving it alone for %v", what, wait.Round(time.Second))
	}
	err := d5Retry(do)
	if err != nil {
		d.pausedUntil = time.Now().Add(d5Pause)
		if !d.pauseLogged {
			log.Printf("D5 Next: %s failed after %d tries (%v); pausing requests for %v. If this keeps happening, reset it: sudo usbreset 0c70:f00e", what, d5Tries, err, d5Pause)
			d.pauseLogged = true
		}
		return fmt.Errorf("%s: %w", what, err)
	}
	if d.pauseLogged {
		log.Printf("D5 Next: answering again")
		d.pauseLogged = false
	}
	return nil
}

// OpenD5Next opens the D5 Next's HID interface. Uses Enumerate+OpenPath rather than
// Open(vid,pid,"") — go-hid treats an empty-string serial as a filter (not NULL), so the
// vararg Open fails to match. The pump exposes one HID interface (its vendor interface isn't
// a HID device), so the first enumerated path is the right one.
func OpenD5Next() (*D5Next, error) {
	if err := hidInit(); err != nil {
		return nil, fmt.Errorf("hid init: %w", err)
	}
	var path string
	err := ghid.Enumerate(d5nVID, d5nPID, func(info *ghid.DeviceInfo) error {
		if path == "" {
			path = info.Path
		}
		return nil
	})
	if err != nil {
		_ = hidExit()
		return nil, fmt.Errorf("enumerate %04x:%04x: %w", d5nVID, d5nPID, err)
	}
	if path == "" {
		_ = hidExit()
		return nil, fmt.Errorf("D5 Next %04x:%04x not found", d5nVID, d5nPID)
	}
	dev, err := ghid.OpenPath(path)
	if err != nil {
		_ = hidExit()
		return nil, fmt.Errorf("open D5 Next: %w", err)
	}
	return &D5Next{dev: dev}, nil
}

// Close releases the device.
func (d *D5Next) Close() error {
	if d.dev != nil {
		_ = d.dev.Close()
	}
	return hidExit()
}

// ReadConfig returns the live 809-byte config report, after verifying its CRC self-checks
// (which also confirms our field offsets line up with this unit's report framing).
func (d *D5Next) readConfig() ([]byte, error) {
	buf := make([]byte, d5nLen)
	var n int
	var err error
	err = d.d5Request("get report 0x03", func() error {
		buf[0] = d5nReport
		var rerr error
		n, rerr = d.dev.GetFeatureReport(buf)
		return rerr
	})
	if err != nil {
		return nil, err
	}
	if n != d5nLen {
		return nil, fmt.Errorf("unexpected config length %d (want %d)", n, d5nLen)
	}
	calc := CRC16USB(buf[1:offCRC])
	stored := uint16(buf[offCRC])<<8 | uint16(buf[offCRC+1])
	if calc != stored {
		return nil, fmt.Errorf("config CRC self-check failed (calc=%04x stored=%04x): framing/offsets not confirmed, refusing", calc, stored)
	}
	return buf, nil
}

// writeConfig recomputes the CRC over the (already-modified) buffer and writes it back,
// then sends the save/commit report. cfg must be a full 809-byte report 0x03 buffer.
func (d *D5Next) writeConfig(cfg []byte) error { return d.writeConfigSave(cfg, true) }

// writeConfigSave writes the config and, if save, the save report (EEPROM commit).
func (d *D5Next) writeConfigSave(cfg []byte, save bool) error {
	if len(cfg) != d5nLen {
		return fmt.Errorf("bad config length %d", len(cfg))
	}
	if d.stripsOff {
		cfg[offOnOff] = 0x02
	}
	c := CRC16USB(cfg[1:offCRC])
	cfg[offCRC] = byte(c >> 8)
	cfg[offCRC+1] = byte(c)
	if err := d.d5Request("set report 0x03", func() error { _, err := d.dev.SendFeatureReport(cfg); return err }); err != nil {
		return err
	}
	if !save {
		return nil
	}
	return d.d5Request("save report 0x02", func() error { _, err := d.dev.SendFeatureReport(saveReport); return err })
}

// d5Tries and d5RetryDelay: CoolerControl sets the pump's speed through liquidctl, a separate
// process using the same config report, and the D5 Next refuses a request ("broken pipe")
// that overlaps one of liquidctl's. Such a refusal clears within milliseconds, so a request is
// retried a few times. (Resending the same report is harmless: it's the whole report.)
var (
	d5Tries      = 4
	d5RetryDelay = 60 * time.Millisecond
)

func d5Retry(do func() error) error {
	var err error
	for try := 0; try < d5Tries; try++ {
		if try > 0 {
			time.Sleep(d5RetryDelay)
		}
		if err = do(); err == nil {
			return nil
		}
	}
	return err
}

// SetColor sets a solid colour (static effect, on) from 8-bit RGB.
func (d *D5Next) SetColor(r, g, b byte) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	cfg, err := d.readConfig()
	if err != nil {
		return err
	}
	if err := d5ApplyEffect(cfg, "static", true, r, g, b); err != nil {
		return err
	}
	return d.writeConfig(cfg)
}

// SetEffect sets a named onboard effect (see D5NextEffects) by replaying aquasuite's block for
// it, with a base colour for the effects that take one (ignored by self-coloured ones, e.g.
// rainbow). Returns an error for an unknown effect name.
func (d *D5Next) SetEffect(name string, r, g, b byte) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d5KnownMode(d5Pump, name) {
		return fmt.Errorf("unknown D5 Next effect %q (have %v, sensor modes %v)", name, D5NextEffects(), modeNamesOf(D5PumpSensorModes()))
	}
	cfg, err := d.readConfig()
	if err != nil {
		return err
	}
	if err := d5ApplyEffect(cfg, name, true, r, g, b); err != nil {
		return err
	}
	return d.writeConfig(cfg)
}

// Off turns the LEDs off (keeps the effect/colour, sets the off flag).
func (d *D5Next) Off() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	cfg, err := d.readConfig()
	if err != nil {
		return err
	}
	cfg[offOnOff] = 0x02
	return d.writeConfig(cfg)
}

// SetStrips is aquasuite's Strips switch: the on/off flag (offOnOff, 0x00 on / 0x02 off, decoded
// 2026-11-30). Off turns off the pump ring, and the RGBpx header shows its fallback colour (grey
// so far); the effects and colours are kept. While off, later config writes keep it off.
// Switching on clears the flag even if the pump ring's lighting was "off".
func (d *D5Next) SetStrips(on bool) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.stripsOff = !on
	cfg, err := d.readConfig()
	if err != nil {
		return err
	}
	want := byte(0x02)
	if on {
		want = 0x00
	}
	if cfg[offOnOff] == want {
		return nil
	}
	cfg[offOnOff] = want
	return d.writeConfig(cfg)
}

// SetBrightness sets the D5 Next's master brightness, 0..100%, leaving effects and colours
// alone. Verified on hardware: it dims both the pump ring and the RGBpx LEDs.
func (d *D5Next) SetBrightness(pct int) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	cfg, err := d.readConfig()
	if err != nil {
		return err
	}
	cfg[offBright] = BrightnessPercentToByte(pct)
	return d.writeConfig(cfg)
}

// Brightness returns the D5 Next's master brightness, 0..100%.
func (d *D5Next) Brightness() (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	cfg, err := d.readConfig()
	if err != nil {
		return 0, err
	}
	return BrightnessByteToPercent(cfg[offBright]), nil
}

// StripSetEffect sets an onboard effect (see D5NextEffects) on the RGB output strip, with
// r,g,b as its base colour where the effect takes one. The pump ring is left untouched.
func (d *D5Next) StripSetEffect(name string, r, g, b byte) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d5KnownMode(d5Strip, name) {
		return fmt.Errorf("unknown D5 Next RGBpx LED effect %q (have %v, sensor modes %v)", name, D5NextEffects(), modeNamesOf(D5RGBpxSensorModes()))
	}
	cfg, err := d.readConfig()
	if err != nil {
		return err
	}
	if err := d5ApplyEffectOn(cfg, d5Strip, name, true, r, g, b); err != nil {
		return err
	}
	return d.writeConfig(cfg)
}

// StripSetColor sets a solid colour on the RGB output strip.
func (d *D5Next) StripSetColor(r, g, b byte) error { return d.StripSetEffect("static", r, g, b) }

// StripOff switches the strip to a solid colour at brightness 0. No on/off flag or brightness
// byte for the strip changed in the captures, so this is the same approach as the LEAKSHIELD.
func (d *D5Next) StripOff() error { return d.StripSetEffect("static", 0, 0, 0) }

// StripState summarises the strip's current effect and first colour slot.
type StripState struct {
	Effect     byte
	EffectName string
	Hue        uint16
	Saturation byte
	Value      byte
}

// StripRead returns the strip's current LED state.
func (d *D5Next) StripRead() (*StripState, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	cfg, err := d.readConfig()
	if err != nil {
		return nil, err
	}
	o := offStripEffect + d5SlotBase
	return &StripState{
		Effect:     cfg[offStripEffect],
		EffectName: d5EffectName(cfg[offStripEffect]),
		Hue:        uint16(cfg[o])<<8 | uint16(cfg[o+1]),
		Saturation: cfg[o+2],
		Value:      cfg[o+3],
	}, nil
}

// State is a human-readable summary of the current LED config.
type State struct {
	Brightness byte
	On         bool
	Effect     byte
	EffectName string
	Hue        uint16
	Saturation byte
}

// Read returns the current LED state (for a dump/status command).
func (d *D5Next) Read() (*State, []byte, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	cfg, err := d.readConfig()
	if err != nil {
		return nil, nil, err
	}
	s := &State{
		Brightness: cfg[offBright],
		On:         cfg[offOnOff] == 0x00,
		Effect:     cfg[offEffect],
		Hue:        uint16(cfg[offHue])<<8 | uint16(cfg[offHue+1]),
		Saturation: cfg[offSat],
	}
	s.EffectName = d5EffectName(s.Effect)
	return s, cfg, nil
}

// rgbToHSV converts 8-bit RGB to H[0,360) S[0,1] V[0,1].
func rgbToHSV(r, g, b byte) (float64, float64, float64) {
	rf, gf, bf := float64(r)/255, float64(g)/255, float64(b)/255
	max := math.Max(rf, math.Max(gf, bf))
	min := math.Min(rf, math.Min(gf, bf))
	v := max
	delta := max - min
	var s float64
	if max > 0 {
		s = delta / max
	}
	var h float64
	if delta != 0 {
		switch max {
		case rf:
			h = math.Mod((gf-bf)/delta, 6)
		case gf:
			h = (bf-rf)/delta + 2
		default:
			h = (rf-gf)/delta + 4
		}
		h *= 60
		if h < 0 {
			h += 360
		}
	}
	return h, s, v
}

// SensorState returns the data-source settings of the pump ring (rgbpx=false) or RGBpx LED.
func (d *D5Next) SensorState(rgbpx bool) (DataSourceState, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	cfg, err := d.readConfig()
	if err != nil {
		return DataSourceState{}, err
	}
	ch := d5Pump
	if rgbpx {
		ch = d5Strip
	}
	return dsRead(cfg[ch.blockStart:ch.blockStart+d5BlockLen], D5NextSources), nil
}

// SetSensorRange sets the sensor range (in the sensor's units) of the pump ring or RGBpx LED.
func (d *D5Next) SetSensorRange(rgbpx bool, from, to float64) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	cfg, err := d.readConfig()
	if err != nil {
		return err
	}
	ch := d5Pump
	if rgbpx {
		ch = d5Strip
	}
	if err := dsRangeOn(cfg[ch.blockStart:ch.blockStart+d5BlockLen], from, to); err != nil {
		return err
	}
	return d.writeConfig(cfg)
}

// SetColorLive sets a solid colour on the pump ring (rgbpx=false) or RGBpx LED without
// saving it to the device's EEPROM: for colours recomputed every few seconds (blend modes).
func (d *D5Next) SetColorLive(rgbpx bool, r, g, b byte) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	cfg, err := d.readConfig()
	if err != nil {
		return err
	}
	ch := d5Pump
	if rgbpx {
		ch = d5Strip
	}
	if err := d5ApplyEffectOn(cfg, ch, "static", true, r, g, b); err != nil {
		return err
	}
	return d.writeConfigSave(cfg, false)
}
