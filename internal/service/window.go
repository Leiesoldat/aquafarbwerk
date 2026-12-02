package service

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// windowCandidates are where the Qt settings window may be, relative to the owner's home
// directory, best location first: the release AppImage as Gear Lever keeps it (~/AppImages by
// default; Gear Lever renames it from the app's name, e.g. aquapx_settings.appimage), the
// AppImage in ~/Applications, and the builds exported from a distrobox (ui-qt/README.md,
// ui-webview/README.md). Only these programs can be started from the plugin page's button.
var windowCandidates = [][]string{
	{"AppImages/aquapx-settings*.appimage", "AppImages/aquapx-settings*.AppImage",
		"AppImages/aquapx_settings*.appimage", "AppImages/aquapx_settings*.AppImage"},
	{"Applications/aquapx-settings*.AppImage", "Applications/aquapx_settings*.AppImage",
		"Applications/aquapx-settings*.appimage", "Applications/aquapx_settings*.appimage"},
	{".local/bin/aquapx-settings*.AppImage", ".local/bin/aquapx-settings-qt",
		".local/bin/aquapx-settings"}, // the last: the webview window, exported from a distrobox (ui-webview)
}

// findWindowCopies returns the program findWindowProgram picks and every other copy of the
// window it found (other files in the same or later locations), so a stale AppImage beside a
// newer build can be pointed out.
func findWindowCopies(home string) (best string, others []string) {
	best, _ = findWindowProgram(home)
	seen := map[string]bool{best: true}
	for _, loc := range windowCandidates {
		for _, pat := range loc {
			matches, _ := filepath.Glob(filepath.Join(home, pat))
			for _, m := range matches {
				fi, err := os.Stat(m)
				if seen[m] || err != nil || fi.IsDir() || fi.Mode()&0o111 == 0 {
					continue
				}
				seen[m] = true
				others = append(others, m)
			}
		}
	}
	return best, others
}

// windowCopiesFor is findWindowCopies in uid's home directory.
func windowCopiesFor(uid int) (string, []string) {
	u, err := user.LookupId(strconv.Itoa(uid))
	if err != nil {
		return "", nil
	}
	return findWindowCopies(u.HomeDir)
}

// findWindowProgram returns the newest executable matching windowCandidates under home, from
// the first location that has one.
func findWindowProgram(home string) (string, error) {
	for _, loc := range windowCandidates {
		var best string
		var bestTime time.Time
		for _, pat := range loc {
			matches, _ := filepath.Glob(filepath.Join(home, pat))
			for _, m := range matches {
				fi, err := os.Stat(m)
				if err != nil || fi.IsDir() || fi.Mode()&0o111 == 0 {
					continue
				}
				if best == "" || fi.ModTime().After(bestTime) {
					best, bestTime = m, fi.ModTime()
				}
			}
		}
		if best != "" {
			return best, nil
		}
	}
	return "", fmt.Errorf("no settings window found in ~/AppImages, ~/Applications or ~/.local/bin: " +
		"download the aquapx-settings AppImage from the releases (or build ui-qt)")
}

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
	prog, err := findWindowProgram(u.HomeDir)
	if err != nil {
		return err
	}
	log.Printf("settings window: starting %s", prog)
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
