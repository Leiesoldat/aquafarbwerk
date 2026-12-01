package aqua

import (
	"os"
	"path/filepath"
	"testing"
)

// A D5 Next output saved on a sensor or Blend mode (no longer offered) is dropped on load, so
// it follows CoolerControl and the rest of the lighting still validates.
func TestD5RetiredModesDropped(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"lighting":{"d5pump":{"mode":"water-bright","colors":["#ff0000"]},`+
		`"d5rgbpx":{"mode":"blend-cputemp","colors":["#0000ff","#ff0000"]},"fw1":{"mode":"static","colors":["#00ff00"]}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := LoadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := st.Lighting["d5pump"]; ok {
		t.Error("d5pump kept water-bright")
	}
	if _, ok := st.Lighting["d5rgbpx"]; ok {
		t.Error("d5rgbpx kept blend-cputemp")
	}
	if st.Lighting["fw1"].Mode != "static" {
		t.Errorf("fw1 = %+v", st.Lighting["fw1"])
	}
	if err := ValidateLighting(st.Lighting); err != nil {
		t.Error(err)
	}
}
