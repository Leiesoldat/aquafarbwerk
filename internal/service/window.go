package service

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// windowProgram is the Qt settings window, as exported from the distrobox (see ui-qt/README.md),
// relative to the owner's home directory. It's the only program the plugin page's button can
// start.
const windowProgram = ".local/bin/aquapx-settings-qt"

// launchWindow starts the Qt settings window in uid's desktop session: systemd-run in their
// user manager (which has the session's display variables in a Plasma session), as them.
// Errors include both attempts' output for the log.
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
	unit := "aquapx-settings-" + strconv.FormatInt(time.Now().Unix(), 10)

	// First: systemd's own way into a user's session.
	viaMachine, err := run("systemd-run", "--user", "--machine="+u.Username+"@",
		"--collect", "--quiet", "--unit="+unit, prog)
	if err == nil {
		return nil
	}
	// That goes through systemd-machined, which a plugin's service can't always reach
	// ("Connection reset by peer"). Fallback: become the user (setpriv, no PAM) and talk to
	// their user manager directly over its socket in /run/user/<uid>.
	runtime := "/run/user/" + strconv.Itoa(uid)
	viaBus, err2 := run("setpriv", "--reuid="+u.Uid, "--regid="+u.Gid, "--init-groups", "--",
		"env", "XDG_RUNTIME_DIR="+runtime, "DBUS_SESSION_BUS_ADDRESS=unix:path="+runtime+"/bus",
		"systemd-run", "--user", "--collect", "--quiet", "--unit="+unit, prog)
	if err2 == nil {
		return nil
	}
	return fmt.Errorf("systemd-run --machine: %v: %s; as the user: %v: %s", err, viaMachine, err2, viaBus)
}

// run runs a command with a timeout and returns its trimmed output.
func run(name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}
