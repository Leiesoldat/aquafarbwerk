package aqua

import (
	"math"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// The user's example: blue/green/orange/red across 1500-5000 rpm; 2900 rpm lies between green
// (2667) and orange (3833), 20% of the way, so it's mostly green.
func TestBlendColour(t *testing.T) {
	blue, green, orange, red := [3]byte{0, 0, 255}, [3]byte{0, 255, 0}, [3]byte{255, 128, 0}, [3]byte{255, 0, 0}
	cs := [][3]byte{blue, green, orange, red}
	got := BlendColour(cs, 1500, 5000, 2900)
	// p = 0.4, x = 1.2: 80% green + 20% orange.
	want := [3]byte{51, 230, 0}
	if got != want {
		t.Errorf("2900 rpm = %v, want %v", got, want)
	}
	for _, c := range []struct {
		v    float64
		want [3]byte
	}{{1000, blue}, {1500, blue}, {5000, red}, {9000, red}} {
		if got := BlendColour(cs, 1500, 5000, c.v); got != c.want {
			t.Errorf("%v rpm = %v, want %v", c.v, got, c.want)
		}
	}
	if got := BlendColour([][3]byte{blue, red}, 20, 40, 30); got != [3]byte{128, 0, 128} {
		t.Errorf("2 colours midpoint = %v", got)
	}
	if got := BlendColour([][3]byte{green}, 0, 1, 0.5); got != green {
		t.Errorf("1 colour = %v", got)
	}
}

func TestHwmonLabelled(t *testing.T) {
	root := t.TempDir()
	old := hwmonRoot
	hwmonRoot = root
	defer func() { hwmonRoot = old }()
	w := func(p, s string) {
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, []byte(s), 0o644)
	}
	w(filepath.Join(root, "hwmon3", "name"), "d5next\n")
	w(filepath.Join(root, "hwmon3", "temp1_label"), "Coolant temp\n")
	w(filepath.Join(root, "hwmon3", "temp1_input"), "20900\n")
	w(filepath.Join(root, "hwmon3", "fan1_label"), "Pump speed\n")
	w(filepath.Join(root, "hwmon3", "fan1_input"), "2900\n")
	w(filepath.Join(root, "hwmon3", "fan2_label"), "Fan speed\n")
	w(filepath.Join(root, "hwmon3", "fan2_input"), "0\n")
	water, _ := BlendSourceByName("water")
	pump, _ := BlendSourceByName("pumpspeed")
	if v := water.Read(); v != 20.9 {
		t.Errorf("water = %v", v)
	}
	if v := pump.Read(); v != 2900 {
		t.Errorf("pump = %v", v)
	}
	pr, _ := BlendSourceByName("pressure")
	if !math.IsNaN(pr.Read()) {
		t.Error("pressure without a LEAKSHIELD should be NaN")
	}
}

// The loop writes the mixed colour, follows a range change from the shared file, and skips
// writes when nothing visibly changes.
func TestRunBlend(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	var mu sync.Mutex
	var writes [][3]byte
	v := 2900.0
	src := BlendSource{"pumpspeed", "Pump Speed", "rpm", 1500, 5000, func() float64 { mu.Lock(); defer mu.Unlock(); return v }}
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		RunBlend(stop, "leakshield", src, [][3]byte{{0, 0, 255}, {255, 0, 0}}, path, 5*time.Millisecond,
			func(r, g, b byte) error {
				mu.Lock()
				writes = append(writes, [3]byte{r, g, b})
				mu.Unlock()
				return nil
			})
		close(done)
	}()
	time.Sleep(40 * time.Millisecond)
	mu.Lock()
	n := len(writes)
	first := writes[0]
	mu.Unlock()
	if n != 1 {
		t.Errorf("steady reading wrote %d times, want 1", n)
	}
	if first != BlendColour([][3]byte{{0, 0, 255}, {255, 0, 0}}, 1500, 5000, 2900) {
		t.Errorf("first colour %v", first)
	}
	if err := SetBlendRange(path, "leakshield", 2000, 2900); err != nil {
		t.Fatal(err)
	}
	time.Sleep(60 * time.Millisecond)
	close(stop)
	<-done
	mu.Lock()
	defer mu.Unlock()
	if writes[len(writes)-1] != [3]byte{255, 0, 0} {
		t.Errorf("after range 2000-2900 the colour is %v, want red", writes[len(writes)-1])
	}
	if err := SetBlendRange(path, "nope", 1, 2); err == nil {
		t.Error("unknown output accepted")
	}
}

// Blend ranges from the older blend.json are still used until the settings file has its own.
func TestBlendRangesLegacyFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "blend.json"), []byte(`{"leakshield":[0,20]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "config.json")
	if r := LoadBlendRanges(path)["leakshield"]; r != [2]float64{0, 20} {
		t.Fatalf("legacy range %v, want 0-20", r)
	}
	if err := SetBlendRange(path, "d5pump", 20, 40); err != nil {
		t.Fatal(err)
	}
	m := LoadBlendRanges(path)
	if m["leakshield"] != [2]float64{0, 20} || m["d5pump"] != [2]float64{20, 40} {
		t.Fatalf("ranges after a change: %v", m)
	}
}

func TestOutputModeKinds(t *testing.T) {
	want := map[string]map[string][2]string{
		"d5pump":     {"static": {"", ""}, "bargraph": {"", ""}}, // no sensor / Blend modes since 2026-12-01
		"leakshield": {"blend-cputemp": {"blend", "cputemp"}, "pressure-gradient": {"sensor", "pressure"}, "pumpspeed-bar": {"sensor", "pumpspeed"}},
		"fw2":        {"gputemp": {"temp", "gputemp"}, "sensor3": {"temp", "fwsensor3"}, "rotating": {"", ""}},
	}
	for _, o := range Outputs() {
		for _, m := range o.Modes {
			if w, ok := want[o.Key][m.Name]; ok {
				if m.Kind != w[0] || m.Source != w[1] {
					t.Errorf("%s/%s: kind %q source %q, want %q %q", o.Key, m.Name, m.Kind, m.Source, w[0], w[1])
				}
				delete(want[o.Key], m.Name)
			}
		}
	}
	for k, rest := range want {
		if len(rest) > 0 {
			t.Errorf("%s: modes not found: %v", k, rest)
		}
	}
}
