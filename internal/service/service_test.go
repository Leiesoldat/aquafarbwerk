package service

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"aquapx/internal/aqua"
)

// A stopped Blend loop must never write again: stopBlend returns only once the loop has
// exited, so the mode that replaces it is the last write.
func TestStopBlendWaitsForLoop(t *testing.T) {
	s := New()
	var writes, inFlight atomic.Int32
	var inWrite sync.WaitGroup
	reading := 20.0
	src := aqua.BlendSource{Name: "test", From: 0, To: 100, Read: func() float64 {
		reading += 10 // a new colour every tick
		return reading
	}}
	inWrite.Add(1)
	first := true
	set := func(r, g, b byte) error {
		writes.Add(1)
		inFlight.Add(1)
		defer inFlight.Add(-1)
		if first {
			first = false
			inWrite.Done()
		}
		time.Sleep(50 * time.Millisecond) // a slow device write
		return nil
	}
	s.startBlend("leakshield", src, [][3]byte{{0, 0, 255}, {255, 0, 0}}, set)
	inWrite.Wait()
	s.stopBlend("leakshield")
	if inFlight.Load() != 0 {
		t.Fatal("stopBlend returned while the loop was still writing")
	}
	n := writes.Load()
	time.Sleep(1500 * time.Millisecond) // longer than the loop's 1 s interval
	if got := writes.Load(); got != n {
		t.Fatalf("%d writes after stopBlend returned", got-n)
	}
	if _, ok := s.blends["leakshield"]; ok {
		t.Fatal("blend loop still registered")
	}
}

// Starting a Blend replaces the output's previous one.
func TestStartBlendReplacesLoop(t *testing.T) {
	s := New()
	var a, b atomic.Int32
	src := aqua.BlendSource{Name: "test", From: 0, To: 100, Read: func() float64 { return 50 }}
	cs := [][3]byte{{0, 0, 255}, {255, 0, 0}}
	s.startBlend("d5pump", src, cs, func(_, _, _ byte) error { a.Add(1); return nil })
	time.Sleep(50 * time.Millisecond)
	s.startBlend("d5pump", src, cs, func(_, _, _ byte) error { b.Add(1); return nil })
	n := a.Load()
	time.Sleep(1200 * time.Millisecond)
	if a.Load() != n {
		t.Fatal("the replaced loop kept writing")
	}
	if b.Load() == 0 {
		t.Fatal("the new loop never wrote")
	}
	s.CloseDevice()
	if len(s.blends) != 0 {
		t.Fatal("CloseDevice left loops running")
	}
}

// With no device open, System Status starts no loop, and ListDevices doesn't advertise a
// D5 Next (nor wait for it a second time).
func TestNoPhantomD5Next(t *testing.T) {
	s := New()
	s.setStatus("d5pump", true)
	if s.status != nil {
		t.Fatal("status loop started with no device")
	}
	if d := s.waitDev(10 * time.Millisecond); d != nil {
		t.Fatal("unexpected device")
	}
	start := time.Now()
	resp, err := s.ListDevices(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > 100*time.Millisecond {
		t.Fatal("ListDevices waited again after giving up on the D5 Next")
	}
	for _, d := range resp.GetDevices() {
		if d.GetId() == deviceID {
			t.Fatal("D5 Next advertised while not connected")
		}
	}
}
