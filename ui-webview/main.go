// Command aquapx-settings is a standalone settings window for aquapx: the plugin's own
// CoolerControl page (ui/index.html) in a native WebKit window, talking to the plugin over its
// settings socket instead of through CoolerControl.
//
// Build with build.sh (it copies the page in and fetches the webview module); see README.md.
package main

import (
	"bufio"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"time"

	webview "github.com/webview/webview_go"
)

//go:embed page.html
var page string

// socketPaths are tried in order: AQUAPX_UI_SOCKET, the host path, and the host path as a
// distrobox container sees it.
func socketPaths() []string {
	var ps []string
	if p := os.Getenv("AQUAPX_UI_SOCKET"); p != "" {
		ps = append(ps, p)
	}
	return append(ps, "/run/aquapx-ui.sock", "/run/host/run/aquapx-ui.sock")
}

// call sends one request to the plugin and returns its response.
func call(req map[string]any) (map[string]any, error) {
	var c net.Conn
	var err error
	for _, p := range socketPaths() {
		if c, err = net.DialTimeout("unix", p, 2*time.Second); err == nil {
			break
		}
	}
	if c == nil {
		return nil, fmt.Errorf("can't reach the aquapx plugin (%v); is CoolerControl running with aquapx installed?", err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	b, _ := json.Marshal(req)
	if _, err := c.Write(append(b, '\n')); err != nil {
		return nil, err
	}
	line, err := bufio.NewReader(c).ReadBytes('\n')
	if err != nil {
		return nil, err
	}
	var resp map[string]any
	if err := json.Unmarshal(line, &resp); err != nil {
		return nil, err
	}
	if ok, _ := resp["ok"].(bool); !ok {
		msg, _ := resp["error"].(string)
		return nil, errors.New(msg)
	}
	return resp, nil
}

// shim stands in for CoolerControl's cc-plugin-lib.js, so the page runs unchanged.
const shim = `
window.getPluginConfig = async function () { return await aquapxGet(); };
window.savePluginConfig = async function (cfg) { await aquapxSave(cfg); return true; };
window.runPluginScript = function (fn) { fn(); };
`

func main() {
	w := webview.New(false)
	defer w.Destroy()
	w.SetTitle("aquapx settings")
	w.SetSize(900, 1050, webview.HintNone)
	if err := w.Bind("aquapxGet", func() (any, error) {
		resp, err := call(map[string]any{"op": "get"})
		if err != nil {
			return nil, err
		}
		return resp["settings"], nil
	}); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := w.Bind("aquapxSave", func(cfg map[string]any) error {
		_, err := call(map[string]any{"op": "set", "settings": cfg})
		return err
	}); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	w.Init(shim)
	w.SetHtml(fillOutputs(page))
	w.Run()
}

// outputsMarker is where the page takes the outputs and their modes (install.sh fills it in
// with "aquapx ui-page" for CoolerControl; here they come from the plugin).
const outputsMarker = "/*AQUAPX_OUTPUTS*/null"

// fillOutputs puts the plugin's output list into the page, so its Lighting section shows.
// Without the plugin the marker stays and the page hides that section.
func fillOutputs(page string) string {
	resp, err := call(map[string]any{"op": "get"})
	if err != nil {
		fmt.Fprintln(os.Stderr, "aquapx-settings:", err)
		return page
	}
	b, err := json.Marshal(resp["outputs"])
	if err != nil || resp["outputs"] == nil {
		return page
	}
	// JSON inside a <script>: escape "<" so the data can't end the script element.
	return strings.Replace(page, outputsMarker, strings.ReplaceAll(string(b), "<", `\u003c`), 1)
}
