package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	"aquapx/internal/aqua"
)

// rangeTarget is one on-device range the settings file controls.
type rangeTarget struct {
	key  string // "sensor/d5pump", "farbwerk/1", ...
	read func() ([2]float64, bool, error)
	set  func(from, to float64) error
	// rec stores a range in the matching settings map.
	rec func(s *aqua.Settings, r [2]float64)
	// want returns the range the settings ask for, if any.
	want func(s aqua.Settings) ([2]float64, bool)
	// Sensor ranges only: src is the data source the output follows now ("" if unknown),
	// wantSrc the one the saved range belongs to, recSrc stores it.
	src     func() string
	wantSrc func(s aqua.Settings) string
	recSrc  func(s *aqua.Settings, src string)
}

// rangeTargets lists the on-device ranges for the devices open now: the D5 Next's pump ring
// and RGBpx LED sensor ranges, the LEAKSHIELD's sensor range and the Farbwerk's four
// temperature ranges.
func (s *Server) rangeTargets() []rangeTarget {
	var ts []rangeTarget
	sensor := func(out string, read func() (aqua.DataSourceState, error), set func(from, to float64) error) rangeTarget {
		return rangeTarget{
			key: "sensor/" + out,
			read: func() ([2]float64, bool, error) {
				st, err := read()
				return [2]float64{float64(st.From), float64(st.To)}, err == nil, err
			},
			set: set,
			rec: func(st *aqua.Settings, r [2]float64) {
				if st.Sensor == nil {
					st.Sensor = map[string][2]float64{}
				}
				st.Sensor[out] = r
			},
			want:    func(st aqua.Settings) ([2]float64, bool) { r, ok := st.Sensor[out]; return r, ok },
			src:     func() string { return s.sensorSource(out) },
			wantSrc: func(st aqua.Settings) string { return st.SensorSource[out] },
			recSrc: func(st *aqua.Settings, src string) {
				if st.SensorSource == nil {
					st.SensorSource = map[string]string{}
				}
				st.SensorSource[out] = src
			},
		}
	}
	if d := s.getDev(); d != nil {
		ts = append(ts,
			sensor("d5pump", func() (aqua.DataSourceState, error) { return d.SensorState(false) },
				func(from, to float64) error { return d.SetSensorRange(false, from, to) }),
			sensor("d5rgbpx", func() (aqua.DataSourceState, error) { return d.SensorState(true) },
				func(from, to float64) error { return d.SetSensorRange(true, from, to) }))
	}
	if l := s.getLS(); l != nil {
		ts = append(ts, sensor("leakshield", l.SensorState, l.SetSensorRange))
	}
	if f := s.getFW(); f != nil {
		for n := 1; n <= 4; n++ {
			n, key := n, strconv.Itoa(n)
			ts = append(ts, rangeTarget{
				key: "farbwerk/" + key,
				read: func() ([2]float64, bool, error) {
					outs, err := f.Read()
					if err != nil {
						return [2]float64{}, false, err
					}
					o := outs[n-1]
					return [2]float64{o.FromC, o.ToC}, true, nil
				},
				set: func(from, to float64) error { return f.SetRange(n, from, to) },
				rec: func(st *aqua.Settings, r [2]float64) {
					if st.Farbwerk == nil {
						st.Farbwerk = map[string][2]float64{}
					}
					st.Farbwerk[key] = r
				},
				want: func(st aqua.Settings) ([2]float64, bool) { r, ok := st.Farbwerk[key]; return r, ok },
			})
		}
	}
	return ts
}

// softSourcesPoll is how often the plugin lists the software sensor sources for the plugin
// page (hwmon sensors can come and go: a device plugged in, a driver loaded).
const softSourcesPoll = time.Minute

// settingsPoll is how often the settings file is checked for changes from the plugin page.
const settingsPoll = 2 * time.Second

// RunSettings keeps the devices' ranges in step with the settings file until stop closes.
//
// The first time it sees a device it reads that device's ranges once. A range the file
// doesn't have yet is written into the file (so CoolerControl's plugin page shows it); a range
// the file has that differs is written to the device (it was changed while the plugin wasn't
// running). After that, a range is written to its device only when the file changes it, so
// the plugin doesn't touch the devices on its own. A failed write is retried after a minute.
func (s *Server) RunSettings(stop <-chan struct{}, path string) {
	owner := UIOwner(filepath.Dir(path))
	runSettings(stop, path, settingsPoll, settingsDeps{
		targets:      s.rangeTargets,
		openWindow:   func() error { return launchWindow(owner) },
		windowCopies: func() (string, []string) { return windowCopiesFor(owner) },
		fwOptions:    s.farbwerkOptions,
		usbReset:     s.resetUSB,
		brightness: &brightnessTarget{
			current:  s.cachedBrightness,
			set:      s.setBrightness,
			setOwned: s.setBrightnessOwned,
		},
		strips:          s.setStrips,
		lsLeds:          s.setLeakshieldLeds,
		setPageOwned:    s.setPageOwned,
		applyLighting:   s.applyPageLighting,
		releaseLighting: s.releaseToCC,
		softSources:     aqua.SoftSourceNames,
	})
}

// settingsDeps is what the settings loop acts on (separate for tests).
type settingsDeps struct {
	targets    func() []rangeTarget
	openWindow func() error
	// windowCopies is the window program the button starts and the other copies found; nil in
	// tests.
	windowCopies func() (string, []string)
	// setPageOwned tells the plugin which outputs the settings page controls.
	setPageOwned func(owned map[string]bool)
	// applyLighting applies one output's page-set mode and colors.
	applyLighting func(key string, l aqua.OutputLighting) error
	// releaseLighting puts an output the page stopped setting back on CoolerControl's lighting;
	// nil in tests.
	releaseLighting func(key string)
	// fwOptions returns the Farbwerk's options access, or nil while there's no Farbwerk.
	fwOptions func() *optionsTarget
	// brightness is the D5 Next's master brightness access (nil in tests that don't use it).
	brightness *brightnessTarget
	// strips sets the D5 Next's Strips switch (aquasuite's; on = LEDs on); nil in tests.
	strips func(on bool) error
	// lsLeds sets the LEAKSHIELD's Strips switch (if strips is set) and brightness (if
	// bright >= 0); nil in tests.
	lsLeds func(strips *bool, bright int) error
	// usbReset resets a device (an aqua.USBDevices key); nil in tests that don't use it.
	usbReset func(device string) error
	// softSources lists the software sensor sources for the plugin page; nil in tests.
	softSources func() []aqua.SoftSourceName
}

// brightnessTarget sets the D5 Next's master brightness from the settings.
type brightnessTarget struct {
	current  func() int          // the brightness as far as the plugin knows, -1 if unknown
	set      func(pct int) error // writes it to the D5 Next
	setOwned func(bool)          // the settings (not CoolerControl) control it
}

// optionsTarget reads and writes the Farbwerk outputs' options (strip type, fading with its
// speed and curve, refresh speed, low-pass filter, optimized colors).
type optionsTarget struct {
	read func() (map[string]aqua.FarbwerkOutputOptions, error)
	set  func(key string, o aqua.FarbwerkOutputOptions) error
}

// farbwerkOptions is the optionsTarget for the open Farbwerk, if any.
func (s *Server) farbwerkOptions() *optionsTarget {
	f := s.getFW()
	if f == nil {
		return nil
	}
	return &optionsTarget{
		read: func() (map[string]aqua.FarbwerkOutputOptions, error) {
			outs, err := f.Read()
			if err != nil {
				return nil, err
			}
			m := map[string]aqua.FarbwerkOutputOptions{}
			for i, o := range outs {
				m[strconv.Itoa(i+1)] = o.Options()
			}
			return m, nil
		},
		set: func(key string, o aqua.FarbwerkOutputOptions) error {
			n, err := strconv.Atoi(key)
			if err != nil {
				return err
			}
			return f.SetOptions(n, o)
		},
	}
}

// windowRequestMaxAge: a window request older than this (e.g. one saved while the plugin
// wasn't running) is dropped instead of opening a window long after the click.
const windowRequestMaxAge = time.Minute

func runSettings(stop <-chan struct{}, path string, poll time.Duration, d settingsDeps) {
	known := map[string][2]float64{}                    // what each device has, as far as we know
	knownSrc := map[string]string{}                     // sensor targets: the source known[key] was read for
	retryAt := map[string]time.Time{}                   // failed writes and reads wait until then
	applied := map[string]string{}                      // page-set lighting last applied per output, as JSON
	stripsLast := ""                                    // the Strips switch last applied ("on" / "off")
	lsLedsLast := ""                                    // the LEAKSHIELD's Strips / brightness last applied
	var knownOpts map[string]aqua.FarbwerkOutputOptions // the Farbwerk's options, once read
	var lastMod time.Time
	var cur aqua.Settings
	var softListedAt time.Time // when the software sensor sources were last listed for the page
	for first := true; ; first = false {
		if !first {
			select {
			case <-stop:
				return
			case <-time.After(poll):
			}
		}
		if fi, err := os.Stat(path); err == nil && (first || !fi.ModTime().Equal(lastMod)) {
			st, err := aqua.LoadSettings(path)
			if err != nil {
				if !fi.ModTime().Equal(lastMod) {
					log.Printf("settings: %v (keeping the previous settings)", err)
				}
				lastMod = fi.ModTime()
				continue
			}
			cur, lastMod = st, fi.ModTime()
			if r := cur.USBReset; r != nil && d.usbReset != nil {
				handleUSBResetRequest(path, *r, d.usbReset)
				cur.USBReset = nil
				if fi, err := os.Stat(path); err == nil {
					lastMod = fi.ModTime() // our own write isn't a change from the page
				}
			}
			if cur.LogRequest != 0 {
				handleLogRequest(path, cur.LogRequest, PluginLog.Lines(200))
				cur.LogRequest = 0
				if fi, err := os.Stat(path); err == nil {
					lastMod = fi.ModTime() // our own write isn't a change from the page
				}
			}
			if cur.OpenWindow != 0 {
				handleWindowRequest(path, cur.OpenWindow, d.openWindow, d.windowCopies)
				cur.OpenWindow = 0
				if fi, err := os.Stat(path); err == nil {
					lastMod = fi.ModTime() // our own clearing write isn't a change from the page
				}
			}
		}
		aqua.SetSoftSensorConfig(cur.SoftSensors)
		if d.softSources != nil && time.Since(softListedAt) >= softSourcesPoll {
			softListedAt = time.Now()
			if list := d.softSources(); !reflect.DeepEqual(list, cur.SoftSourcesAvailable) {
				err := aqua.UpdateSettings(path, func(st *aqua.Settings) error {
					st.SoftSourcesAvailable = list
					return nil
				})
				if err == nil {
					cur.SoftSourcesAvailable = list
					if fi, err := os.Stat(path); err == nil {
						lastMod = fi.ModTime() // our own write isn't a change from the page
					}
				}
			}
		}
		applyPageLighting(cur, applied, retryAt, d)
		applyBrightness(cur, retryAt, d.brightness)
		applyStrips(cur, &stripsLast, retryAt, d.strips)
		applyLeakshieldLeds(cur, &lsLedsLast, retryAt, d.lsLeds)
		if d.fwOptions != nil {
			if t := d.fwOptions(); t != nil {
				if st, changed := syncFarbwerkOptions(path, cur, &knownOpts, retryAt, t); changed {
					cur = st
					if fi, err := os.Stat(path); err == nil {
						lastMod = fi.ModTime()
					}
				}
			}
		}
		var fill []rangeTarget
		var fillVals [][2]float64
		var fillSrc []string // sensor targets: the source fillVals belongs to ("" to leave)
		var switched []bool  // the output changed source: overwrite the saved range
		for _, t := range d.targets() {
			if time.Now().Before(retryAt[t.key]) {
				continue
			}
			src := ""
			if t.src != nil {
				src = t.src()
			}
			saved := ""
			if t.wantSrc != nil {
				saved = t.wantSrc(cur)
			}
			if src != "" && saved != "" && src != saved {
				// The output follows another source than the saved range's (or the file
				// predates sources): the range is the device's now (aquasuite's default for
				// the new source, set with the mode), not the saved one in other units.
				r, fresh := known[t.key]
				if knownSrc[t.key] != src || !fresh { // read once per switch (the D5 Next dislikes extra reads)
					var ok bool
					var err error
					r, ok, err = t.read()
					if !ok {
						log.Printf("settings: reading %s: %v (retrying in a minute)", t.key, err)
						retryAt[t.key] = time.Now().Add(time.Minute)
						continue
					}
					known[t.key], knownSrc[t.key] = r, src
				}
				fill = append(fill, t)
				fillVals = append(fillVals, r)
				fillSrc = append(fillSrc, src)
				switched = append(switched, true)
				log.Printf("settings: %s follows %s now, range %g-%g", t.key, src, r[0], r[1])
				continue
			}
			have, seen := known[t.key]
			if !seen {
				r, ok, err := t.read()
				if !ok {
					log.Printf("settings: reading %s: %v (retrying in a minute)", t.key, err)
					retryAt[t.key] = time.Now().Add(time.Minute)
					continue
				}
				known[t.key], have = r, r
			}
			want, ok := t.want(cur)
			switch {
			case !ok:
				fill = append(fill, t)
				fillVals = append(fillVals, have)
				fillSrc = append(fillSrc, src)
				switched = append(switched, false)
			case src != "" && saved == "":
				// A saved range without its source (a file from before sources): it belongs to
				// the source followed now; record that and keep the range.
				fill = append(fill, t)
				fillVals = append(fillVals, have)
				fillSrc = append(fillSrc, src)
				switched = append(switched, false)
			case !aqua.ValidRange(want):
				// The page validates; a bad hand edit is ignored rather than written.
			case want != have:
				if err := t.set(want[0], want[1]); err != nil {
					if errors.Is(err, aqua.ErrNoSensor) {
						// A range saved for an old sensor mode (the D5 Next and LEAKSHIELD no
						// longer have them): nothing to apply it to; kept, checked again quietly.
						retryAt[t.key] = time.Now().Add(time.Minute)
						continue
					}
					log.Printf("settings: setting %s to %g-%g: %v (retrying in a minute)", t.key, want[0], want[1], err)
					retryAt[t.key] = time.Now().Add(time.Minute)
					continue
				}
				log.Printf("settings: %s range -> %g-%g", t.key, want[0], want[1])
				known[t.key] = want
			}
		}
		if len(fill) > 0 {
			err := aqua.UpdateSettings(path, func(st *aqua.Settings) error {
				for i, t := range fill {
					if _, ok := t.want(*st); !ok || switched[i] { // the page may have saved meanwhile
						t.rec(st, fillVals[i])
					}
					if fillSrc[i] != "" {
						t.recSrc(st, fillSrc[i])
					}
				}
				return nil
			})
			if err != nil {
				log.Printf("settings: recording the devices' ranges: %v", err)
			} else if st, err := aqua.LoadSettings(path); err == nil {
				cur = st
				if fi, err := os.Stat(path); err == nil {
					lastMod = fi.ModTime()
				}
			}
		}
	}
}

// handleWindowRequest opens the settings window for a fresh request and clears the request.
// handleUSBResetRequest carries out the page's "Reset USB" request r (unless it's stale, like
// a window request), records how it went and clears it.
func handleUSBResetRequest(path string, r aqua.USBResetRequest, reset func(string) error) {
	res := &aqua.USBResetResult{Device: r.Device, At: r.At}
	if age := time.Since(time.UnixMilli(r.At)); age < windowRequestMaxAge && age > -windowRequestMaxAge {
		if err := reset(r.Device); err != nil {
			res.Error = err.Error()
		}
	} else {
		log.Printf("usb reset: ignoring a request from %v ago", age.Round(time.Second))
		res.Error = "the request was too old (saved while the plugin wasn't running?)"
	}
	err := aqua.UpdateSettings(path, func(st *aqua.Settings) error {
		if st.USBReset != nil && st.USBReset.At == r.At {
			st.USBReset = nil
		}
		st.USBResetResult = res
		return nil
	})
	if err != nil {
		log.Printf("usb reset: recording the result: %v", err)
	}
}

// handleLogRequest answers the page's "Plugin log" request made at at with lines, and clears
// the request.
func handleLogRequest(path string, at int64, lines []string) {
	err := aqua.UpdateSettings(path, func(st *aqua.Settings) error {
		if st.LogRequest == at {
			st.LogRequest = 0
		}
		st.LogResult = &aqua.LogResult{At: at, Lines: lines}
		return nil
	})
	if err != nil {
		log.Printf("plugin log: answering the page: %v", err)
	}
}

func handleWindowRequest(path string, at int64, openWindow func() error, copies func() (string, []string)) {
	res := &aqua.WindowResult{At: at}
	age := time.Since(time.UnixMilli(at))
	if age < windowRequestMaxAge && age > -windowRequestMaxAge {
		if err := openWindow(); err != nil {
			log.Printf("settings window: %v", err)
			res.Error = err.Error()
		} else {
			log.Printf("settings window: opened")
		}
	} else {
		log.Printf("settings window: ignoring a request from %v ago", age.Round(time.Second))
		res.Error = "the request was too old (saved while the plugin wasn't running?)"
	}
	if copies != nil {
		res.Program, res.Others = copies()
		if len(res.Others) > 0 {
			log.Printf("settings window: more than one copy found; started %s, also found %s "+
				"(keep one: the button prefers ~/AppImages, then ~/Applications, then ~/.local/bin)",
				res.Program, strings.Join(res.Others, ", "))
		}
	}
	err := aqua.UpdateSettings(path, func(st *aqua.Settings) error {
		if st.OpenWindow == at {
			st.OpenWindow = 0
		}
		st.WindowResult = res
		return nil
	})
	if err != nil {
		log.Printf("settings window: clearing the request: %v", err)
	}
}

// applyPageLighting tells the plugin which outputs the page controls and applies any page-set
// lighting that changed since it was last applied (all of it, the first time).
func applyPageLighting(cur aqua.Settings, applied map[string]string, retryAt map[string]time.Time, d settingsDeps) {
	valid := cur.Lighting
	if err := aqua.ValidateLighting(cur.Lighting); err != nil {
		log.Printf("settings: %v (ignoring the page's lighting)", err)
		valid = nil
	}
	owned := map[string]bool{}
	for key := range valid {
		owned[key] = true
	}
	d.setPageOwned(owned)
	for key := range applied {
		if !owned[key] {
			delete(applied, key) // back to CoolerControl; applied again if the page takes it back
			if d.releaseLighting != nil {
				d.releaseLighting(key)
			}
		}
	}
	keys := make([]string, 0, len(valid))
	for key := range valid {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		l := valid[key]
		b, _ := json.Marshal(l)
		rk := "lighting/" + key
		if applied[key] == string(b) || time.Now().Before(retryAt[rk]) {
			continue
		}
		apply := l
		if l.Off {
			apply = aqua.OutputLighting{Mode: "off"}
		}
		if err := d.applyLighting(key, apply); err != nil {
			log.Printf("settings: lighting %s: %v (retrying in a minute)", key, err)
			retryAt[rk] = time.Now().Add(time.Minute)
			continue
		}
		applied[key] = string(b)
		if l.Off {
			log.Printf("settings: lighting %s -> off (keeping %s %v for when it's on)", key, l.Mode, l.Colors)
		} else {
			log.Printf("settings: lighting %s -> %s %v (set on the aquapx page)", key, l.Mode, l.Colors)
		}
	}
}

// syncFarbwerkOptions does for the Farbwerk options what the loop does for ranges: read them
// once, record those the file lacks, and write the ones the file changes. It returns the
// settings as saved when it recorded options.
func syncFarbwerkOptions(path string, cur aqua.Settings, known *map[string]aqua.FarbwerkOutputOptions,
	retryAt map[string]time.Time, t *optionsTarget) (aqua.Settings, bool) {
	const rk = "farbwerk-options"
	if time.Now().Before(retryAt[rk]) {
		return cur, false
	}
	if *known == nil {
		m, err := t.read()
		if err != nil {
			log.Printf("settings: reading the Farbwerk options: %v (retrying in a minute)", err)
			retryAt[rk] = time.Now().Add(time.Minute)
			return cur, false
		}
		*known = m
	}
	var missing []string // outputs, or options of an output, the file lacks
	for key, have := range *known {
		want, ok := cur.FarbwerkOptions[key]
		if !ok {
			missing = append(missing, key)
			continue
		}
		// Options the file doesn't have yet (written before they existed) keep the device's.
		want, filled := want.FillFrom(have)
		if filled {
			missing = append(missing, key)
		}
		switch {
		case want.Equal(have):
		case want.Problem() != "":
			// the page and window only offer valid values; a bad hand edit is ignored
		default:
			if err := t.set(key, want); err != nil {
				log.Printf("settings: Farbwerk output %s options: %v (retrying in a minute)", key, err)
				retryAt[rk] = time.Now().Add(time.Minute)
				return cur, false
			}
			log.Printf("settings: Farbwerk output %s -> %s", key, describeOptions(want))
			(*known)[key] = want
		}
	}
	if len(missing) == 0 {
		return cur, false
	}
	err := aqua.UpdateSettings(path, func(st *aqua.Settings) error {
		if st.FarbwerkOptions == nil {
			st.FarbwerkOptions = map[string]aqua.FarbwerkOutputOptions{}
		}
		for _, key := range missing {
			if o, ok := st.FarbwerkOptions[key]; ok {
				st.FarbwerkOptions[key], _ = o.FillFrom((*known)[key])
			} else {
				st.FarbwerkOptions[key] = (*known)[key]
			}
		}
		return nil
	})
	if err != nil {
		log.Printf("settings: recording the Farbwerk options: %v", err)
		return cur, false
	}
	st, err := aqua.LoadSettings(path)
	if err != nil {
		return cur, false
	}
	return st, true
}

// describeOptions is a log line's summary of Farbwerk output options.
func describeOptions(o aqua.FarbwerkOutputOptions) string {
	s := fmt.Sprintf("strip %s, fading %v", o.Strip, o.Fading)
	if o.Refresh != nil {
		s += fmt.Sprintf(", refresh speed %d", *o.Refresh)
	}
	if o.Filter != nil {
		s += fmt.Sprintf(", low-pass filter %d", *o.Filter)
	}
	if o.Optimized != nil {
		s += fmt.Sprintf(", optimized colors %v", *o.Optimized)
	}
	if o.FadeSpeed != nil {
		s += fmt.Sprintf(", fading speed %d", *o.FadeSpeed)
	}
	if o.FadeCurve != nil {
		s += fmt.Sprintf(", fading curve %v", *o.FadeCurve)
	}
	return s
}

// applyStrips writes the settings' Strips switch to the D5 Next when it changes (and once at
// start when it's off). Left on, it isn't forced, so CoolerControl's "off" for the pump ring
// still works.
func applyStrips(cur aqua.Settings, last *string, retryAt map[string]time.Time, set func(on bool) error) {
	if set == nil {
		return
	}
	want := "on"
	if cur.D5StripsOff {
		want = "off"
	}
	if *last == "" && want == "on" {
		*last = want // not forced on at start
		return
	}
	if *last == want || time.Now().Before(retryAt["d5-strips"]) {
		return
	}
	if err := set(want == "on"); err != nil {
		log.Printf("settings: D5 Next strips %s: %v (retrying in a minute)", want, err)
		retryAt["d5-strips"] = time.Now().Add(time.Minute)
		return
	}
	*last = want
	log.Printf("settings: D5 Next strips %s (set in the settings window)", want)
}

// applyLeakshieldLeds writes the LEAKSHIELD's Strips switch and brightness from the settings
// when they change. Unset (nil), they aren't written: the LEAKSHIELD keeps its own.
func applyLeakshieldLeds(cur aqua.Settings, last *string, retryAt map[string]time.Time, set func(strips *bool, bright int) error) {
	if set == nil {
		return
	}
	bright := -1
	if cur.LSBrightness != nil {
		bright = *cur.LSBrightness
	}
	strips := "unset"
	if cur.LSStrips != nil {
		strips = fmt.Sprint(*cur.LSStrips)
	}
	want := fmt.Sprintf("strips %s, brightness %d", strips, bright)
	if *last == "" && cur.LSStrips == nil && bright < 0 {
		*last = want // nothing set here: left alone
		return
	}
	if *last == want || time.Now().Before(retryAt["ls-leds"]) {
		return
	}
	if err := set(cur.LSStrips, bright); err != nil {
		log.Printf("settings: LEAKSHIELD %s: %v (retrying in a minute)", want, err)
		retryAt["ls-leds"] = time.Now().Add(time.Minute)
		return
	}
	*last = want
	log.Printf("settings: LEAKSHIELD %s (set in the settings window)", want)
}

// applyBrightness writes the settings' D5 Next brightness when it differs from what the D5 Next
// has, and tells the plugin whether the settings or CoolerControl control it.
func applyBrightness(cur aqua.Settings, retryAt map[string]time.Time, t *brightnessTarget) {
	if t == nil {
		return
	}
	if cur.D5Brightness == nil {
		t.setOwned(false)
		return
	}
	t.setOwned(true)
	want := *cur.D5Brightness
	if want < 0 || want > 100 || want == t.current() || time.Now().Before(retryAt["d5-brightness"]) {
		return
	}
	if err := t.set(want); err != nil {
		log.Printf("settings: D5 Next brightness %d%%: %v (retrying in a minute)", want, err)
		retryAt["d5-brightness"] = time.Now().Add(time.Minute)
		return
	}
	log.Printf("settings: D5 Next brightness -> %d%% (set in the settings window)", want)
}
