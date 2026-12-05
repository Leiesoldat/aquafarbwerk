package service

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	dsv1 "aquapx/gen/coolercontrol/device_service/v1"
	"aquapx/internal/aqua"
)

// fakeRange is a device range for the settings loop.
type fakeRange struct {
	mu     sync.Mutex
	val    [2]float64
	writes int
}

func (f *fakeRange) target(key string) rangeTarget {
	return rangeTarget{
		key: "sensor/" + key,
		read: func() ([2]float64, bool, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			return f.val, true, nil
		},
		set: func(from, to float64) error {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.val, f.writes = [2]float64{from, to}, f.writes+1
			return nil
		},
		rec: func(s *aqua.Settings, r [2]float64) {
			if s.Sensor == nil {
				s.Sensor = map[string][2]float64{}
			}
			s.Sensor[key] = r
		},
		want: func(s aqua.Settings) ([2]float64, bool) { r, ok := s.Sensor[key]; return r, ok },
	}
}

func (f *fakeRange) get() ([2]float64, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.val, f.writes
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

// The devices' ranges are filled into a new settings file without writing the devices; a
// range then changed in the file (as the plugin page saves it) is written to its device once.
func TestRunSettingsFillsThenApplies(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	pump := &fakeRange{val: [2]float64{20, 70}}
	ls := &fakeRange{val: [2]float64{0, 2500}}
	stop := make(chan struct{})
	defer close(stop)
	go runSettings(stop, path, 20*time.Millisecond, testDeps(func() []rangeTarget {
		return []rangeTarget{pump.target("d5pump"), ls.target("leakshield")}
	}, nil))

	waitFor(t, "the ranges to be filled in", func() bool {
		s, _ := aqua.LoadSettings(path)
		return s.Sensor["d5pump"] == [2]float64{20, 70} && s.Sensor["leakshield"] == [2]float64{0, 2500}
	})
	if _, n := pump.get(); n != 0 {
		t.Fatalf("filling in wrote the device %d times", n)
	}

	time.Sleep(20 * time.Millisecond) // a later modification time than the fill
	if err := aqua.UpdateSettings(path, func(s *aqua.Settings) error {
		s.Sensor["d5pump"] = [2]float64{20, 30}
		s.Blend = map[string][2]float64{"d5pump": {25, 60}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the pump range to be applied", func() bool { v, _ := pump.get(); return v == [2]float64{20, 30} })
	time.Sleep(100 * time.Millisecond)
	if _, n := pump.get(); n != 1 {
		t.Fatalf("pump range written %d times, want 1", n)
	}
	if _, n := ls.get(); n != 0 {
		t.Fatalf("unchanged LEAKSHIELD range written %d times", n)
	}
	if r := aqua.LoadBlendRanges(path)["d5pump"]; r != [2]float64{25, 60} {
		t.Fatalf("blend range %v, want 25-60", r)
	}
}

// A range changed while the plugin wasn't running is applied at start.
func TestRunSettingsAppliesAtStart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"sensor":{"leakshield":[0,20]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	ls := &fakeRange{val: [2]float64{0, 1000}}
	stop := make(chan struct{})
	defer close(stop)
	go runSettings(stop, path, 20*time.Millisecond, testDeps(func() []rangeTarget { return []rangeTarget{ls.target("leakshield")} }, nil))
	waitFor(t, "the range to be applied", func() bool { v, _ := ls.get(); return v == [2]float64{0, 20} })
}

// A sensor range belongs to its source: a file from before sources keeps its range and gets
// the source recorded; when the output switches source (the device then has aquasuite's
// default for it), the device's range replaces the saved one instead of being overwritten.
func TestRunSettingsSourceSwitch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"sensor":{"d5pump":[25,60]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	pump := &fakeRange{val: [2]float64{20, 70}}
	var mu sync.Mutex
	src := "water"
	tgt := pump.target("d5pump")
	tgt.src = func() string { mu.Lock(); defer mu.Unlock(); return src }
	tgt.wantSrc = func(st aqua.Settings) string { return st.SensorSource["d5pump"] }
	tgt.recSrc = func(st *aqua.Settings, s string) {
		if st.SensorSource == nil {
			st.SensorSource = map[string]string{}
		}
		st.SensorSource["d5pump"] = s
	}
	stop := make(chan struct{})
	defer close(stop)
	go runSettings(stop, path, 20*time.Millisecond, testDeps(func() []rangeTarget { return []rangeTarget{tgt} }, nil))

	waitFor(t, "the source to be recorded and the saved range applied", func() bool {
		s, _ := aqua.LoadSettings(path)
		v, _ := pump.get()
		return s.SensorSource["d5pump"] == "water" && s.Sensor["d5pump"] == [2]float64{25, 60} && v == [2]float64{25, 60}
	})

	// Switch to pump speed: the device now has aquasuite's default for it.
	pump.mu.Lock()
	pump.val = [2]float64{0, 2500}
	pump.mu.Unlock()
	mu.Lock()
	src = "pumpspeed"
	mu.Unlock()
	_, writes := pump.get()
	waitFor(t, "the device's range to replace the saved one", func() bool {
		s, _ := aqua.LoadSettings(path)
		return s.SensorSource["d5pump"] == "pumpspeed" && s.Sensor["d5pump"] == [2]float64{0, 2500}
	})
	time.Sleep(100 * time.Millisecond)
	if v, n := pump.get(); n != writes || v != [2]float64{0, 2500} {
		t.Fatalf("after the switch the device got %v (%d writes, was %d): the old range was written back", v, n, writes)
	}
}

// The page's "Reset USB" button: the plugin resets the device once, records the result and
// clears the request; a stale request isn't carried out.
func TestRunSettingsUSBReset(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	now := time.Now().UnixMilli()
	if err := os.WriteFile(path, []byte(fmt.Sprintf(`{"usb_reset":{"device":"farbwerk","at":%d}}`, now)), 0o644); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var resets []string
	d := testDeps(func() []rangeTarget { return nil }, nil)
	d.usbReset = func(dev string) error {
		mu.Lock()
		defer mu.Unlock()
		resets = append(resets, dev)
		if dev == "leakshield" {
			return fmt.Errorf("LEAKSHIELD: 0c70:f014 isn't connected")
		}
		return nil
	}
	stop := make(chan struct{})
	defer close(stop)
	go runSettings(stop, path, 20*time.Millisecond, d)
	waitFor(t, "the reset to be done and recorded", func() bool {
		s, _ := aqua.LoadSettings(path)
		return s.USBReset == nil && s.USBResetResult != nil && s.USBResetResult.Device == "farbwerk" && s.USBResetResult.Error == ""
	})
	time.Sleep(20 * time.Millisecond)
	if err := aqua.UpdateSettings(path, func(s *aqua.Settings) error {
		s.USBReset = &aqua.USBResetRequest{Device: "leakshield", At: time.Now().Add(-10 * time.Minute).UnixMilli()}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the stale request to be dropped", func() bool {
		s, _ := aqua.LoadSettings(path)
		return s.USBReset == nil && s.USBResetResult != nil && s.USBResetResult.Device == "leakshield" && s.USBResetResult.Error != ""
	})
	mu.Lock()
	defer mu.Unlock()
	if len(resets) != 1 || resets[0] != "farbwerk" {
		t.Fatalf("resets %v, want [farbwerk]", resets)
	}
}

// The page's "Open settings window" button: a fresh request opens the window once and is
// cleared; a stale one (saved while the plugin wasn't running) is cleared without opening.
func TestRunSettingsWindowRequest(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	stale := time.Now().Add(-10 * time.Minute).UnixMilli()
	if err := os.WriteFile(path, []byte(fmt.Sprintf(`{"open_window":%d}`, stale)), 0o644); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	opened := 0
	stop := make(chan struct{})
	defer close(stop)
	go runSettings(stop, path, 20*time.Millisecond, testDeps(func() []rangeTarget { return nil }, func() error {
		mu.Lock()
		opened++
		mu.Unlock()
		return nil
	}))
	count := func() int { mu.Lock(); defer mu.Unlock(); return opened }
	waitFor(t, "the stale request to be cleared", func() bool {
		s, _ := aqua.LoadSettings(path)
		return s.OpenWindow == 0
	})
	if count() != 0 {
		t.Fatal("a stale request opened the window")
	}

	time.Sleep(20 * time.Millisecond)
	if err := aqua.UpdateSettings(path, func(s *aqua.Settings) error {
		s.OpenWindow = time.Now().UnixMilli()
		s.Blend = map[string][2]float64{"d5pump": {25, 60}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the window to open", func() bool { return count() == 1 })
	waitFor(t, "the request to be cleared", func() bool {
		s, _ := aqua.LoadSettings(path)
		return s.OpenWindow == 0
	})
	time.Sleep(100 * time.Millisecond)
	if count() != 1 {
		t.Fatalf("window opened %d times for one request", count())
	}
	if s, _ := aqua.LoadSettings(path); s.Blend["d5pump"] != [2]float64{25, 60} {
		t.Fatalf("clearing the request lost the ranges: %+v", s)
	}
}

// testDeps fills in no-op lighting hooks.
func testDeps(targets func() []rangeTarget, openWindow func() error) settingsDeps {
	if openWindow == nil {
		openWindow = func() error { return nil }
	}
	return settingsDeps{
		targets:       targets,
		openWindow:    openWindow,
		setPageOwned:  func(map[string]bool) {},
		applyLighting: func(string, aqua.OutputLighting) error { return nil },
	}
}

// Page-set lighting: applied once per change, owned outputs reported, an output taken back
// by CoolerControl dropped, and invalid lighting ignored as a whole.
func TestRunSettingsPageLighting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	var mu sync.Mutex
	var applies []string
	owned := map[string]bool{}
	d := testDeps(func() []rangeTarget { return nil }, nil)
	d.setPageOwned = func(o map[string]bool) { mu.Lock(); owned = o; mu.Unlock() }
	d.applyLighting = func(key string, l aqua.OutputLighting) error {
		mu.Lock()
		applies = append(applies, key+" "+l.Mode)
		mu.Unlock()
		return nil
	}
	set := func(l map[string]aqua.OutputLighting) {
		time.Sleep(20 * time.Millisecond)
		if err := aqua.UpdateSettings(path, func(s *aqua.Settings) error { s.Lighting = l; return nil }); err != nil {
			t.Fatal(err)
		}
	}
	state := func() ([]string, map[string]bool) {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), applies...), owned
	}
	set(map[string]aqua.OutputLighting{
		"fw1":    {Mode: "cputemp", Colors: []string{"#0000ff", "#ff0000"}},
		"d5pump": {Mode: "static", Colors: []string{"#00ff00"}},
	})
	stop := make(chan struct{})
	defer close(stop)
	go runSettings(stop, path, 20*time.Millisecond, d)
	waitFor(t, "both outputs applied", func() bool { a, _ := state(); return len(a) == 2 })
	if _, o := state(); !o["fw1"] || !o["d5pump"] || o["leakshield"] {
		t.Fatalf("owned = %v", o)
	}

	// Change one output, hand the other back to CoolerControl.
	set(map[string]aqua.OutputLighting{"fw1": {Mode: "gputemp", Colors: []string{"#0000ff", "#ff0000"}}})
	waitFor(t, "the change applied", func() bool { a, _ := state(); return len(a) == 3 })
	time.Sleep(100 * time.Millisecond)
	a, o := state()
	if len(a) != 3 || a[2] != "fw1 gputemp" {
		t.Fatalf("applies = %v", a)
	}
	if o["d5pump"] || !o["fw1"] {
		t.Fatalf("owned after handing d5pump back = %v", o)
	}

	// Invalid lighting (wrong color count) is ignored as a whole: nothing owned or applied.
	set(map[string]aqua.OutputLighting{"fw2": {Mode: "cputemp", Colors: []string{"#0000ff"}}})
	waitFor(t, "nothing owned", func() bool { _, o := state(); return len(o) == 0 })
	if a, _ := state(); len(a) != 3 {
		t.Fatalf("invalid lighting applied: %v", a)
	}
}

func TestOutputKeyRoutes(t *testing.T) {
	for _, o := range aqua.Outputs() {
		d, c, ok := outputRoute(o.Key)
		if !ok || outputKey(d, c) != o.Key {
			t.Errorf("%s: route %s/%s doesn't map back", o.Key, d, c)
		}
	}
	if k := outputKey(fwID, "Rgb Output 2"); k != "fw2" {
		t.Errorf("title-cased Farbwerk channel -> %q, want fw2", k)
	}
	if k := outputKey(fwID, fwAllChannel); k != "" {
		t.Errorf("Farbwerk All -> %q, want none", k)
	}
}

// Farbwerk options: filled in from the device, then written when the file changes them.
func TestSyncFarbwerkOptions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	dev := map[string]aqua.FarbwerkOutputOptions{"1": {Strip: "grb"}, "4": {Strip: "brg", Fading: true}}
	var sets []string
	tgt := &optionsTarget{
		read: func() (map[string]aqua.FarbwerkOutputOptions, error) { return dev, nil },
		set: func(k string, o aqua.FarbwerkOutputOptions) error {
			sets = append(sets, fmt.Sprintf("%s %s %v", k, o.Strip, o.Fading))
			return nil
		},
	}
	var known map[string]aqua.FarbwerkOutputOptions
	retry := map[string]time.Time{}
	cur, _ := aqua.LoadSettings(path)
	cur, changed := syncFarbwerkOptions(path, cur, &known, retry, tgt)
	if !changed || cur.FarbwerkOptions["4"] != dev["4"] || len(sets) != 0 {
		t.Fatalf("fill: changed=%v opts=%v sets=%v", changed, cur.FarbwerkOptions, sets)
	}
	cur.FarbwerkOptions["1"] = aqua.FarbwerkOutputOptions{Strip: "brg", Fading: true}
	cur.FarbwerkOptions["4"] = aqua.FarbwerkOutputOptions{Strip: "rgb"} // unknown: ignored
	syncFarbwerkOptions(path, cur, &known, retry, tgt)
	syncFarbwerkOptions(path, cur, &known, retry, tgt) // no change: no second write
	if len(sets) != 1 || sets[0] != "1 brg true" {
		t.Fatalf("sets = %v", sets)
	}
}

// Options a config.json from before refresh speed, low-pass filter and optimized colors lacks
// are filled in from the device without a write; a later change is written.
func TestSyncFarbwerkOptionsNewFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"farbwerk_options":{"1":{"strip":"grb","fading":false}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	ip := func(v int) *int { return &v }
	on := true
	dev := map[string]aqua.FarbwerkOutputOptions{"1": {Strip: "grb", Refresh: ip(10), Filter: ip(16), Optimized: &on}}
	var sets []aqua.FarbwerkOutputOptions
	tgt := &optionsTarget{
		read: func() (map[string]aqua.FarbwerkOutputOptions, error) { return dev, nil },
		set:  func(k string, o aqua.FarbwerkOutputOptions) error { sets = append(sets, o); return nil },
	}
	var known map[string]aqua.FarbwerkOutputOptions
	retry := map[string]time.Time{}
	cur, _ := aqua.LoadSettings(path)
	cur, changed := syncFarbwerkOptions(path, cur, &known, retry, tgt)
	saved, _ := aqua.LoadSettings(path)
	if !changed || len(sets) != 0 || !saved.FarbwerkOptions["1"].Equal(dev["1"]) || !cur.FarbwerkOptions["1"].Equal(dev["1"]) {
		t.Fatalf("fill: changed=%v sets=%v saved=%+v", changed, sets, saved.FarbwerkOptions["1"])
	}
	o := cur.FarbwerkOptions["1"]
	o.Refresh = ip(20)
	cur.FarbwerkOptions["1"] = o
	syncFarbwerkOptions(path, cur, &known, retry, tgt)
	syncFarbwerkOptions(path, cur, &known, retry, tgt)
	if len(sets) != 1 || *sets[0].Refresh != 20 || *sets[0].Filter != 16 {
		t.Fatalf("sets = %+v", sets)
	}
	o.Refresh = ip(25) // not a slider step: ignored
	cur.FarbwerkOptions["1"] = o
	syncFarbwerkOptions(path, cur, &known, retry, tgt)
	if len(sets) != 1 {
		t.Fatalf("bad refresh written: %+v", sets)
	}
}

// D5 brightness from the settings: owned while set, written only when it differs.
func TestApplyBrightness(t *testing.T) {
	cur, owned := 40, false
	var writes []int
	bt := &brightnessTarget{
		current:  func() int { return cur },
		set:      func(p int) error { writes = append(writes, p); cur = p; return nil },
		setOwned: func(o bool) { owned = o },
	}
	retry := map[string]time.Time{}
	applyBrightness(aqua.Settings{}, retry, bt)
	if owned || len(writes) != 0 {
		t.Fatalf("unset: owned=%v writes=%v", owned, writes)
	}
	v := 75
	applyBrightness(aqua.Settings{D5Brightness: &v}, retry, bt)
	applyBrightness(aqua.Settings{D5Brightness: &v}, retry, bt)
	if !owned || len(writes) != 1 || writes[0] != 75 {
		t.Fatalf("set: owned=%v writes=%v", owned, writes)
	}
	applyBrightness(aqua.Settings{}, retry, bt)
	if owned {
		t.Fatal("still owned after the setting was removed")
	}
}

// Strips off: the output gets its "off" mode; on again restores the kept mode and colors.
func TestPageLightingOff(t *testing.T) {
	var got []string
	d := testDeps(func() []rangeTarget { return nil }, nil)
	d.applyLighting = func(key string, l aqua.OutputLighting) error {
		got = append(got, l.Mode+fmt.Sprint(l.Colors))
		return nil
	}
	applied, retry := map[string]string{}, map[string]time.Time{}
	on := aqua.OutputLighting{Mode: "static", Colors: []string{"#ff0000"}}
	off := on
	off.Off = true
	applyPageLighting(aqua.Settings{Lighting: map[string]aqua.OutputLighting{"d5rgbpx": off}}, applied, retry, d)
	applyPageLighting(aqua.Settings{Lighting: map[string]aqua.OutputLighting{"d5rgbpx": on}}, applied, retry, d)
	if len(got) != 2 || got[0] != "off[]" || got[1] != "static[#ff0000]" {
		t.Fatalf("applied %v", got)
	}
}

func TestFindWindowProgram(t *testing.T) {
	home := t.TempDir()
	if _, err := findWindowProgram(home); err == nil {
		t.Fatal("found a window in an empty home")
	}
	mk := func(rel string, mode os.FileMode, age time.Duration) string {
		p := filepath.Join(home, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), mode); err != nil {
			t.Fatal(err)
		}
		tm := time.Now().Add(-age)
		_ = os.Chtimes(p, tm, tm)
		return p
	}
	mk(".local/bin/aquapx-settings-qt", 0o755, 0)
	old := mk("AppImages/aquapx-settings-0.2.0-x86_64.appimage", 0o755, time.Hour)
	mk("AppImages/aquapx-settings-notexec.appimage", 0o644, 0)
	got, err := findWindowProgram(home)
	if err != nil || got != old {
		t.Fatalf("got %q, %v; want the Gear Lever AppImage %q", got, err, old)
	}
	newer := mk("AppImages/aquapx-settings-0.3.0-x86_64.appimage", 0o755, 0)
	if got, _ := findWindowProgram(home); got != newer {
		t.Fatalf("got %q, want the newest %q", got, newer)
	}
	// Gear Lever's own name for it (from the app's name), newer still: same location, so it wins.
	gl := mk("AppImages/aquapx_settings.appimage", 0o755, -time.Minute)
	if got, _ := findWindowProgram(home); got != gl {
		t.Fatalf("got %q, want Gear Lever's %q", got, gl)
	}
}

// The Strips switch is written when it changes, and at start only when it's off.
func TestApplyStrips(t *testing.T) {
	var calls []bool
	set := func(on bool) error { calls = append(calls, on); return nil }
	retry := map[string]time.Time{}
	last := ""
	applyStrips(aqua.Settings{}, &last, retry, set) // on at start: left alone
	applyStrips(aqua.Settings{D5StripsOff: true}, &last, retry, set)
	applyStrips(aqua.Settings{D5StripsOff: true}, &last, retry, set) // unchanged
	applyStrips(aqua.Settings{}, &last, retry, set)
	if len(calls) != 2 || calls[0] || !calls[1] {
		t.Errorf("calls %v, want [false true]", calls)
	}
	last, calls = "", nil
	applyStrips(aqua.Settings{D5StripsOff: true}, &last, retry, set) // off at start: written
	if len(calls) != 1 || calls[0] {
		t.Errorf("calls %v, want [false]", calls)
	}
}

func TestLogRing(t *testing.T) {
	r := NewLogRing(3)
	for _, s := range []string{"a\n", "b\nc", "\nd\n", "e\n"} {
		r.Write([]byte(s))
	}
	if got := strings.Join(r.Lines(10), ","); got != "c,d,e" {
		t.Errorf("lines %q, want c,d,e", got)
	}
	if got := strings.Join(r.Lines(2), ","); got != "d,e" {
		t.Errorf("last 2 %q, want d,e", got)
	}
}

// The page's log request is answered in the settings file and cleared.
func TestHandleLogRequest(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"log_request": 42}`), 0o600); err != nil {
		t.Fatal(err)
	}
	handleLogRequest(path, 42, []string{"x", "y"})
	st, err := aqua.LoadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if st.LogRequest != 0 || st.LogResult == nil || st.LogResult.At != 42 || len(st.LogResult.Lines) != 2 {
		t.Errorf("settings %+v / %+v", st, st.LogResult)
	}
}

// Every copy of the window is found, with the one the button starts first.
func TestFindWindowCopies(t *testing.T) {
	home := t.TempDir()
	mk := func(rel string) string {
		p := filepath.Join(home, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if best, others := findWindowCopies(home); best != "" || len(others) != 0 {
		t.Fatalf("empty home: %q %v", best, others)
	}
	build := mk(".local/bin/aquapx-settings-qt")
	if best, others := findWindowCopies(home); best != build || len(others) != 0 {
		t.Fatalf("one copy: %q %v", best, others)
	}
	app := mk("AppImages/aquapx_settings.appimage")
	if best, others := findWindowCopies(home); best != app || len(others) != 1 || others[0] != build {
		t.Fatalf("two copies: %q %v", best, others)
	}
}

// An output the page stops setting goes back to CoolerControl's lighting (once).
func TestPageLightingRelease(t *testing.T) {
	var released []string
	d := testDeps(func() []rangeTarget { return nil }, nil)
	d.releaseLighting = func(key string) { released = append(released, key) }
	applied, retry := map[string]string{}, map[string]time.Time{}
	on := aqua.OutputLighting{Mode: "static", Colors: []string{"#ff0000"}}
	applyPageLighting(aqua.Settings{Lighting: map[string]aqua.OutputLighting{"fw1": on}}, applied, retry, d)
	applyPageLighting(aqua.Settings{}, applied, retry, d)
	applyPageLighting(aqua.Settings{}, applied, retry, d)
	if len(released) != 1 || released[0] != "fw1" {
		t.Errorf("released %v, want [fw1]", released)
	}
}

// CoolerControl's lighting is remembered per output, also while the page owns it, and shown
// as settings-file lighting.
func TestCCLightingRemembered(t *testing.T) {
	s := &Server{}
	s.setPageOwned(map[string]bool{"fw2": true})
	req := &dsv1.LightingRequest{DeviceId: fwID, ChannelId: "RGB Output 2",
		Setting: &dsv1.LightingSetting{Mode: "off"}}
	if _, err := s.Lighting(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	got := s.ccLightingSettings()
	if l, ok := got["fw2"]; !ok || l.Mode != "off" {
		t.Errorf("remembered %+v", got)
	}
}

// The window's outputs are known from the settings file at start, so CoolerControl's start-up
// lighting requests don't override them before RunSettings runs.
func TestLoadPageOwned(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"lighting":{"fw4":{"mode":"static","colors":["#002426"]}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	s := &Server{}
	s.LoadPageOwned(path)
	if !s.isPageOwned("fw4") || s.isPageOwned("fw1") {
		t.Errorf("owned %v, want only fw4", s.pageOwned)
	}
	s2 := &Server{}
	s2.LoadPageOwned(filepath.Join(t.TempDir(), "missing.json"))
	if len(s2.pageOwned) != 0 {
		t.Errorf("missing file: owned %v", s2.pageOwned)
	}
}

// The LEAKSHIELD's Strips / brightness are written when set and changed, never while unset.
func TestApplyLeakshieldLeds(t *testing.T) {
	var calls []string
	set := func(strips *bool, bright int) error {
		st := "unset"
		if strips != nil {
			st = fmt.Sprint(*strips)
		}
		calls = append(calls, fmt.Sprintf("%s %d", st, bright))
		return nil
	}
	retry := map[string]time.Time{}
	last := ""
	applyLeakshieldLeds(aqua.Settings{}, &last, retry, set)
	if len(calls) != 0 {
		t.Fatalf("unset values written: %v", calls)
	}
	off, on, b := false, true, 40
	applyLeakshieldLeds(aqua.Settings{LSStrips: &off, LSBrightness: &b}, &last, retry, set)
	applyLeakshieldLeds(aqua.Settings{LSStrips: &off, LSBrightness: &b}, &last, retry, set)
	applyLeakshieldLeds(aqua.Settings{LSStrips: &on}, &last, retry, set)
	if fmt.Sprint(calls) != "[false 40 true -1]" {
		t.Errorf("calls %v", calls)
	}
}
