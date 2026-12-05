package aqua

// LEAKSHIELD: same config-report protocol as the D5 Next (report 0x03, CRC-16/USB over
// [1:len-2] big-endian in the last two bytes, then the constant 11-byte save report 0x02), with
// its own 750-byte layout. The RGB is a single HSV record [hue uint16 BE][saturation][value] at 620.
//
// Decoded 2026-11-25 from aquasuite USBPcap captures (Windows, aquasuite -> LEAKSHIELD) by
// diffing SET_REPORT writes that changed one setting at a time (red/blue/green hue, brightness,
// pastel saturation): only those four bytes + the CRC ever changed. Every captured write was
// accepted and every CRC validated, and the save report was byte-identical to the D5 Next's.
// The captures show aquasuite sends that save report as an OUTPUT report (SET_REPORT wValue
// 0x0202), not a feature report, so writeConfig replays it with Write (hidraw write; IF1 has no
// interrupt-OUT endpoint, so the kernel issues it as a control SET_REPORT(Output)).
//
// The captures only contain writes; a live GET_FEATURE(0x03) was verified on hardware
// (2026-11-26) to return the same 750-byte layout. readConfig's length + CRC self-check still
// gates every write, and Probe captures a raw read for diagnostics.

import (
	"fmt"
	"math"
	"sync"
	"time"

	ghid "github.com/sstallion/go-hid"
)

const (
	lsVID = 0x0c70
	lsPID = 0xf014

	// lsInterface is the HID interface carrying the config feature reports. Unlike the D5 Next
	// (one HID interface), the LEAKSHIELD exposes TWO HID interfaces (1 and 2, plus a vendor
	// interface 0); the captured SET_REPORTs all target wIndex=1.
	lsInterface = 1

	lsReport = 0x03
	lsLen    = 750 // report id + 749-byte body (wLength 0x02ee in the captures)

	// Field offsets within the 750-byte report 0x03 (see re/PROTOCOL.md).
	// aquasuite's Strips switch and brightness under the LEAKSHIELD's effect (capture
	// 2026-12-04): Strips is bit 0x02 of 573, set = off, as on the D5 Next (byte 239); confirmed
	// on hardware (the capture's 0x06 -> 0x04 was turning it on). The brightness is 571,
	// 0..255 (0xff = 100 %).
	lsOffMaster  = 571
	lsOffStrips  = 573
	lsStripsOffB = 0x02
	lsOffHue     = 620 // hue uint16 big-endian, scale 1536/360deg (red 0x0000, green 0x01ff, blue 0x03ff)
	lsOffSat     = 622 // saturation 0..255 (0xff full color, 0x7f pastel)
	lsOffBright  = 623 // brightness/value 0..255
	lsOffCRC     = 748 // CRC-16/USB over [1:748], big-endian

	// lsProbeLen is the buffer used by Probe: larger than lsLen so a longer-than-expected
	// report is visible (n > lsLen) instead of being silently truncated.
	lsProbeLen = 1024
)

// Leakshield is an open connection to the LEAKSHIELD's config HID interface. Live colors go
// through SetColorLive (no save report) — see D5Next.
type Leakshield struct {
	dev *ghid.Device
	// Path and Interface identify the opened hidraw node (for probe diagnostics).
	Path      string
	Interface int
	// mu serializes read-modify-write cycles — see D5Next.mu (concurrent feature reports on
	// one hidapi handle EPIPE and wedge the device).
	mu sync.Mutex
}

// OpenLeakshield opens the LEAKSHIELD's config interface (Enumerate+OpenPath — see OpenD5Next).
// It picks the HID interface numbered lsInterface; if the platform doesn't report interface
// numbers (InterfaceNbr == -1), it falls back to the first enumerated path.
func OpenLeakshield() (*Leakshield, error) {
	if err := hidInit(); err != nil {
		return nil, fmt.Errorf("hid init: %w", err)
	}
	var path, first string
	iface, firstIface := -1, -1
	err := ghid.Enumerate(lsVID, lsPID, func(info *ghid.DeviceInfo) error {
		if first == "" {
			first, firstIface = info.Path, info.InterfaceNbr
		}
		if path == "" && info.InterfaceNbr == lsInterface {
			path, iface = info.Path, info.InterfaceNbr
		}
		return nil
	})
	if err != nil {
		_ = hidExit()
		return nil, fmt.Errorf("enumerate %04x:%04x: %w", lsVID, lsPID, err)
	}
	if path == "" {
		path, iface = first, firstIface
	}
	if path == "" {
		_ = hidExit()
		return nil, fmt.Errorf("LEAKSHIELD %04x:%04x not found", lsVID, lsPID)
	}
	dev, err := ghid.OpenPath(path)
	if err != nil {
		_ = hidExit()
		return nil, fmt.Errorf("open LEAKSHIELD %s (interface %d): %w (permissions? try sudo or the udev rule)", path, iface, err)
	}
	return &Leakshield{dev: dev, Path: path, Interface: iface}, nil
}

// Close releases the device.
func (l *Leakshield) Close() error {
	if l.dev != nil {
		_ = l.dev.Close()
	}
	return hidExit()
}

// ProbeResult is the raw, unvalidated result of a GET_FEATURE on the config report, for
// confirming (or decoding) the live layout before trusting it for writes.
type ProbeResult struct {
	Data     []byte // bytes actually returned (len == N)
	N        int    // byte count hidapi reported
	LenOK    bool   // N == lsLen
	CRCOK    bool   // CRC-16/USB over [1:N-2] matches the last two bytes (big-endian)
	CRCCalc  uint16
	CRCStore uint16
}

// Probe reads feature report rid and reports length + CRC status WITHOUT refusing on mismatch.
// Read-only: it never writes to the device. It first asks with an oversized buffer (so a longer
// report is visible); some firmware stalls a GET_REPORT whose wLength exceeds the report size,
// so on error it retries with the exact captured length (750 for report 0x03).
func (l *Leakshield) Probe(rid byte) (*ProbeResult, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	buf := make([]byte, lsProbeLen)
	buf[0] = rid
	n, err := l.dev.GetFeatureReport(buf)
	if err != nil && rid == lsReport {
		first := err
		buf = make([]byte, lsLen)
		buf[0] = rid
		n, err = l.dev.GetFeatureReport(buf)
		if err != nil {
			return nil, fmt.Errorf("get report 0x%02x: %v (with %d-byte buffer), %w (with %d-byte buffer)", rid, first, lsProbeLen, err, lsLen)
		}
	}
	if err != nil {
		return nil, fmt.Errorf("get report 0x%02x: %w", rid, err)
	}
	if n < 0 || n > len(buf) {
		return nil, fmt.Errorf("get report 0x%02x: bad length %d", rid, n)
	}
	p := &ProbeResult{Data: append([]byte(nil), buf[:n]...), N: n, LenOK: n == lsLen}
	if n >= 4 {
		p.CRCCalc = CRC16USB(buf[1 : n-2])
		p.CRCStore = uint16(buf[n-2])<<8 | uint16(buf[n-1])
		p.CRCOK = p.CRCCalc == p.CRCStore
	}
	return p, nil
}

// readConfig returns the live 750-byte config report, after verifying its length and CRC
// self-check (which also confirms the capture-derived offsets line up with the live read).
//
// Right after a write and save the LEAKSHIELD stalls the next read for a moment ("Broken pipe",
// seen 2026-12-04 when an effect's settings followed its mode), so a failed read is retried a
// few times, about 1.5 s in all.
func (l *Leakshield) readConfig() ([]byte, error) {
	buf := make([]byte, lsLen)
	var n int
	var err error
	for try := 0; ; try++ {
		buf[0] = lsReport
		if n, err = l.dev.GetFeatureReport(buf); err == nil || try == 4 {
			break
		}
		time.Sleep(time.Duration(100*(try+1)) * time.Millisecond)
	}
	if err != nil {
		return nil, fmt.Errorf("get report 0x03: %w", err)
	}
	if n != lsLen {
		return nil, fmt.Errorf("unexpected config length %d (want %d): live layout not confirmed, refusing (run 'aquapx ls probe')", n, lsLen)
	}
	calc := CRC16USB(buf[1:lsOffCRC])
	stored := uint16(buf[lsOffCRC])<<8 | uint16(buf[lsOffCRC+1])
	if calc != stored {
		return nil, fmt.Errorf("config CRC self-check failed (calc=%04x stored=%04x): framing/offsets not confirmed, refusing (run 'aquapx ls probe')", calc, stored)
	}
	return buf, nil
}

// writeConfig recomputes the CRC over the (already-modified) buffer and writes it back,
// then sends the save/commit report. cfg must be a full 750-byte report 0x03 buffer.
func (l *Leakshield) writeConfig(cfg []byte) error { return l.writeConfigSave(cfg, true) }

// writeConfigSave writes the config and, if save, the save report.
func (l *Leakshield) writeConfigSave(cfg []byte, save bool) error {
	if len(cfg) != lsLen {
		return fmt.Errorf("bad config length %d", len(cfg))
	}
	c := CRC16USB(cfg[1:lsOffCRC])
	cfg[lsOffCRC] = byte(c >> 8)
	cfg[lsOffCRC+1] = byte(c)
	if _, err := l.dev.SendFeatureReport(cfg); err != nil {
		return fmt.Errorf("set report 0x03: %w", err)
	}
	if !save {
		return nil
	}
	if _, err := l.dev.Write(saveReport); err != nil {
		return fmt.Errorf("save report 0x02 (output): %w", err)
	}
	return nil
}

// SetColor sets a single static color from 8-bit RGB (hue, saturation and brightness). It
// also selects the static effect, so it overrides any running onboard effect.
func (l *Leakshield) SetColor(r, g, b byte) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	cfg, err := l.readConfig()
	if err != nil {
		return err
	}
	if err := lsApplyEffect(cfg, "static", true, r, g, b); err != nil {
		return err
	}
	return l.writeConfig(cfg)
}

// Off switches to the static effect at brightness 0, keeping the current hue and saturation.
// (The LEAKSHIELD's on/off flag, if it has one, isn't decoded; zero brightness is the captured
// way to darken the LEDs.)
func (l *Leakshield) Off() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	cfg, err := l.readConfig()
	if err != nil {
		return err
	}
	hue, sat := [2]byte{cfg[lsOffHue], cfg[lsOffHue+1]}, cfg[lsOffSat]
	if err := lsApplyEffect(cfg, "static", false, 0, 0, 0); err != nil {
		return err
	}
	cfg[lsOffHue], cfg[lsOffHue+1], cfg[lsOffSat], cfg[lsOffBright] = hue[0], hue[1], sat, 0
	return l.writeConfig(cfg)
}

// LeakshieldState is a human-readable summary of the current LED config.
type LeakshieldState struct {
	Effect     string // effect name ("" if the selector value is unknown)
	EffectByte byte
	Hue        uint16
	HueDeg     float64
	Saturation byte
	Brightness byte
}

// Read returns the current LED state and the raw (validated) config.
func (l *Leakshield) Read() (*LeakshieldState, []byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	cfg, err := l.readConfig()
	if err != nil {
		return nil, nil, err
	}
	hue := uint16(cfg[lsOffHue])<<8 | uint16(cfg[lsOffHue+1])
	s := &LeakshieldState{
		Effect:     leakshieldEffectName(cfg[lsOffEffect]),
		EffectByte: cfg[lsOffEffect],
		Hue:        hue,
		HueDeg:     float64(hue) / hueFull * 360,
		Saturation: cfg[lsOffSat],
		Brightness: cfg[lsOffBright],
	}
	return s, cfg, nil
}

// ApplyLightingColors applies a CoolerControl selection with all of its colors: gradient
// modes take 2-4, everything else uses the first.
func (l *Leakshield) ApplyLightingColors(mode string, cs [][3]byte) error {
	m, ok := lsDSModes[mode]
	if !ok || !m.kind.gradient {
		var c [3]byte
		if len(cs) > 0 {
			c = cs[0]
		}
		return l.ApplyLighting(mode, c[0], c[1], c[2])
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	cfg, err := l.readConfig()
	if err != nil {
		return err
	}
	if err := lsApplyEffect(cfg, mode, false, 0, 0, 0); err != nil {
		return err
	}
	dsGradientColors(cfg[lsOffEffect:lsOffBlockEnd], cs)
	return l.writeConfig(cfg)
}

// ApplyLighting applies a CoolerControl lighting selection (mode + base color) to the
// LEAKSHIELD: "off", "static", or any onboard effect or sensor mode (see
// LeakshieldLightingModes).
func (l *Leakshield) ApplyLighting(mode string, r, g, b byte) error {
	switch mode {
	case "off":
		return l.Off()
	case "static", "":
		return l.SetColor(r, g, b)
	}
	return l.SetEffect(mode, r, g, b)
}

// lsApplyColor writes hue/sat/brightness for an RGB color into the LEAKSHIELD's first color
// slot (the static color record at 620).
func lsApplyColor(cfg []byte, r, g, b byte) {
	lsApplyColorAt(cfg, lsOffHue, r, g, b)
}

// lsApplyColorAt writes an RGB color as a 4-byte HSV record [hue16 BE][sat][val] at off.
func lsApplyColorAt(cfg []byte, off int, r, g, b byte) {
	h, s, v := rgbToHSV(r, g, b)
	hue := uint16(math.Round(h/360*hueFull)) % hueFull
	cfg[off] = byte(hue >> 8)
	cfg[off+1] = byte(hue)
	cfg[off+2] = byte(math.Round(s * 255))
	cfg[off+3] = byte(math.Round(v * 255))
}

// SetColorLive sets a solid color without saving it to the device (blend modes).
func (l *Leakshield) SetColorLive(r, g, b byte) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	cfg, err := l.readConfig()
	if err != nil {
		return err
	}
	if err := lsApplyEffect(cfg, "static", true, r, g, b); err != nil {
		return err
	}
	return l.writeConfigSave(cfg, false)
}

// SetStrips sets the LEAKSHIELD's Strips switch (aquasuite's: off = its LEDs off, the effect
// and colors kept).
func (l *Leakshield) SetStrips(on bool) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	cfg, err := l.readConfig()
	if err != nil {
		return err
	}
	want := cfg[lsOffStrips] &^ lsStripsOffB
	if !on {
		want |= lsStripsOffB
	}
	if cfg[lsOffStrips] == want {
		return nil
	}
	cfg[lsOffStrips] = want
	return l.writeConfig(cfg)
}

// SetMasterBrightness sets the LEAKSHIELD's brightness under its effect (aquasuite's slider
// beside Strips), 0..100 %.
func (l *Leakshield) SetMasterBrightness(pct int) error {
	if pct < 0 || pct > 100 {
		return fmt.Errorf("brightness %d %% out of range", pct)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	cfg, err := l.readConfig()
	if err != nil {
		return err
	}
	want := byte((pct*255 + 50) / 100)
	if cfg[lsOffMaster] == want {
		return nil
	}
	cfg[lsOffMaster] = want
	return l.writeConfig(cfg)
}

// Leds returns the LEAKSHIELD's Strips switch (on) and brightness (0-100 %) as set on it.
func (l *Leakshield) Leds() (on bool, pct int, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	cfg, err := l.readConfig()
	if err != nil {
		return false, 0, err
	}
	return cfg[lsOffStrips]&lsStripsOffB == 0, (int(cfg[lsOffMaster])*100 + 127) / 255, nil
}
