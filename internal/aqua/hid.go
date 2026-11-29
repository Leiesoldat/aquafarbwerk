package aqua

import (
	"sync"

	ghid "github.com/sstallion/go-hid"
)

// hidapi's hid_init/hid_exit are process-wide, but every device's Open and Close used to call
// them directly: closing one device (or a failed open, e.g. the D5 Next retry loop) ran
// hid_exit while other handles were still open. hidInit and hidExit reference-count them.
var (
	hidMu   sync.Mutex
	hidRefs int
)

func hidInit() error {
	hidMu.Lock()
	defer hidMu.Unlock()
	if hidRefs == 0 {
		if err := ghid.Init(); err != nil {
			return err
		}
	}
	hidRefs++
	return nil
}

func hidExit() error {
	hidMu.Lock()
	defer hidMu.Unlock()
	if hidRefs == 0 {
		return nil
	}
	hidRefs--
	if hidRefs == 0 {
		return ghid.Exit()
	}
	return nil
}
