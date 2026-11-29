package aqua

import "testing"

// hfnTestConfig is a config whose colour records have the spinner's brightness contrast:
// alternating bright (200) and dim (50) records.
func hfnTestConfig() []byte {
	cfg := make([]byte, hfnLen)
	for k, i := range colorEntries() {
		if k%2 == 0 {
			cfg[i+3] = 200
		} else {
			cfg[i+3] = 50
		}
	}
	return cfg
}

func hfnVals(cfg []byte) []byte {
	var out []byte
	for _, i := range colorEntries() {
		out = append(out, cfg[i+3])
	}
	return out
}

// Repeated writes must not compound: a dim colour followed by white is full brightness again,
// with the records' contrast intact.
func TestHFNColorDoesNotCompound(t *testing.T) {
	cfg := hfnTestConfig()
	for _, c := range [][3]byte{{128, 0, 0}, {64, 64, 0}, {255, 255, 255}} {
		if err := hfnApplyColor(cfg, c[0], c[1], c[2]); err != nil {
			t.Fatal(err)
		}
	}
	for k, v := range hfnVals(cfg) {
		want := byte(255)
		if k%2 == 1 {
			want = 64 // 50/200 of 255, rounded
		}
		if v != want {
			t.Fatalf("record %d value %d, want %d", k, v, want)
		}
	}
}

// A half-brightness colour puts the brightest record at half and keeps the others' ratio.
func TestHFNColorKeepsContrast(t *testing.T) {
	cfg := hfnTestConfig()
	if err := hfnApplyColor(cfg, 0, 0, 128); err != nil {
		t.Fatal(err)
	}
	v := hfnVals(cfg)
	if v[0] != 128 || v[1] != 32 {
		t.Fatalf("values %d/%d, want 128/32", v[0], v[1])
	}
}

// After black (no ratios left) the next colour is still visible.
func TestHFNColorRecoversFromBlack(t *testing.T) {
	cfg := hfnTestConfig()
	_ = hfnApplyColor(cfg, 0, 0, 0)
	_ = hfnApplyColor(cfg, 0, 255, 0)
	for k, v := range hfnVals(cfg) {
		if v != 255 {
			t.Fatalf("record %d value %d after black then green, want 255", k, v)
		}
	}
}
