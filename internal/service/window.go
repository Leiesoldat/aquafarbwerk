package service

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"time"
)

// windowProgram is the Qt settings window, as exported from the distrobox (see ui-qt/README.md),
// relative to the owner's home directory. It's the only program the plugin page's button can
// start.
const windowProgram = ".local/bin/aquapx-settings-qt"

// launchWindow starts the Qt settings window in uid's desktop session: systemd-run in their
// user manager (which has the session's display variables in a Plasma session), as them.
func launchWindow(uid int) error {
	if uid < 0 {
		return fmt.Errorf("no desktop user recorded (reinstall with sudo bash install.sh from your account)")
	}
	u, err := user.LookupId(strconv.Itoa(uid))
	if err != nil {
		return fmt.Errorf("desktop user %d: %w", uid, err)
	}
	prog := filepath.Join(u.HomeDir, windowProgram)
	if fi, err := os.Stat(prog); err != nil || fi.IsDir() {
		return fmt.Errorf("%s not found: build and export the Qt settings window (ui-qt/README.md)", prog)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "systemd-run", "--user", "--machine="+u.Username+"@",
		"--collect", "--quiet", "--unit=aquapx-settings-"+strconv.FormatInt(time.Now().Unix(), 10),
		prog).CombinedOutput()
	if err != nil {
		return fmt.Errorf("systemd-run: %v: %s", err, out)
	}
	return nil
}
