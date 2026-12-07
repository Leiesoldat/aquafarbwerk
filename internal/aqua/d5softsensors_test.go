package aqua

import (
	"math"
	"testing"
)

func TestD5SensorPacket(t *testing.T) {
	var temps [D5SoftSensors]float64
	for i := range temps {
		temps[i] = math.NaN()
	}
	temps[0], temps[1] = 1.17, 22.5
	p := d5SensorPacket(temps)
	if len(p) != 27 || p[0] != 0x04 {
		t.Fatalf("len %d, id %#x", len(p), p[0])
	}
	if p[1] != 0x00 || p[2] != 117 || p[3] != 0x08 || p[4] != 0xca {
		t.Errorf("sensors 1-2: % x", p[1:5])
	}
	for i := 2; i < D5SoftSensors; i++ {
		if p[1+2*i] != 0x7f || p[2+2*i] != 0xff {
			t.Errorf("sensor %d not unset: % x", i+1, p[1+2*i:3+2*i])
		}
	}
	if p[17] != 0x03 || p[18] != 0x03 || p[19] != 0x00 {
		t.Errorf("flags: % x", p[17:25])
	}
	c := CRC16USB(p[1:25])
	if p[25] != byte(c>>8) || p[26] != byte(c) {
		t.Errorf("CRC % x, want %04x", p[25:27], c)
	}
	temps[0] = -5
	if p := d5SensorPacket(temps); p[1] != 0 || p[2] != 0 {
		t.Errorf("negative not clamped to 0: % x", p[1:3])
	}
}
