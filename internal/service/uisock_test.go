package service

import (
	"bufio"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"aquapx/internal/aqua"
)

func uiCall(t *testing.T, sock string, req string) map[string]any {
	t.Helper()
	c, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.Write([]byte(req + "\n")); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(c).ReadBytes('\n')
	if err != nil {
		t.Fatal(err)
	}
	var resp map[string]any
	if err := json.Unmarshal(line, &resp); err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestSettingsSocket(t *testing.T) {
	dir := t.TempDir()
	sock := filepath.Join(dir, "ui.sock")
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(`{"sensor":{"d5pump":[20,70]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	s := New()
	go func() { _ = s.ServeUI(sock, path, -1) }()
	for i := 0; i < 100; i++ {
		if _, err := os.Stat(sock); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if fi, err := os.Stat(sock); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("socket mode: %v %v", fi, err)
	}

	got := uiCall(t, sock, `{"op":"get"}`)
	if got["ok"] != true {
		t.Fatalf("get: %v", got)
	}
	st := got["settings"].(map[string]any)["sensor"].(map[string]any)["d5pump"].([]any)
	if st[0] != 20.0 || st[1] != 70.0 {
		t.Fatalf("get settings: %v", got["settings"])
	}
	if _, ok := got["readings"].(map[string]any)["cputemp"]; !ok {
		t.Fatalf("no cputemp reading: %v", got["readings"])
	}

	bad := uiCall(t, sock, `{"op":"set","settings":{"sensor":{"d5pump":[30,20.5]},"farbwerk":{"9":[1,2]}}}`)
	if bad["ok"] == true {
		t.Fatal("bad ranges accepted")
	}
	ok := uiCall(t, sock, `{"op":"set","settings":{"sensor":{"d5pump":[20,30]},"blend":{"leakshield":[0,15]},"farbwerk":{"3":[0,0]}}}`)
	if ok["ok"] != true {
		t.Fatalf("set: %v", ok)
	}
	saved, err := aqua.LoadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Sensor["d5pump"] != [2]float64{20, 30} || saved.Blend["leakshield"] != [2]float64{0, 15} {
		t.Fatalf("saved: %+v", saved)
	}
}
