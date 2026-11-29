package service

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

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
	go runSettings(stop, path, 20*time.Millisecond, func() []rangeTarget {
		return []rangeTarget{pump.target("d5pump"), ls.target("leakshield")}
	}, func() error { return nil })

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
	go runSettings(stop, path, 20*time.Millisecond, func() []rangeTarget { return []rangeTarget{ls.target("leakshield")} }, func() error { return nil })
	waitFor(t, "the range to be applied", func() bool { v, _ := ls.get(); return v == [2]float64{0, 20} })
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
	go runSettings(stop, path, 20*time.Millisecond, func() []rangeTarget { return nil }, func() error {
		mu.Lock()
		opened++
		mu.Unlock()
		return nil
	})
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
