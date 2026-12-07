package service

import (
	"strings"
	"sync"
)

// LogRing keeps the plugin's most recent log lines, so the plugin page can show them without
// a terminal (journalctl). It's an io.Writer for the log package; main tees the log into it.
type LogRing struct {
	mu    sync.Mutex
	lines []string
	max   int
	part  string // a line written in pieces, until its newline
}

// NewLogRing keeps the last max lines.
func NewLogRing(max int) *LogRing { return &LogRing{max: max} }

// PluginLog is the ring main tees the log into; the settings loop reads it for the page.
var PluginLog = NewLogRing(300)

func (r *LogRing) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.part + string(p)
	parts := strings.Split(s, "\n")
	r.part = parts[len(parts)-1]
	for _, l := range parts[:len(parts)-1] {
		r.lines = append(r.lines, l)
	}
	if over := len(r.lines) - r.max; over > 0 {
		r.lines = append([]string(nil), r.lines[over:]...)
	}
	return len(p), nil
}

// Lines returns up to n of the most recent lines, oldest first.
func (r *LogRing) Lines(n int) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if n > len(r.lines) {
		n = len(r.lines)
	}
	return append([]string(nil), r.lines[len(r.lines)-n:]...)
}
