# aquapx settings (webview window)

A standalone window with aquapx's settings: the same page as the plugin page in CoolerControl
(`../ui/index.html`), in a native WebKit window. It talks to the plugin over the settings
socket `/run/aquapx-ui.sock` instead of through CoolerControl, so it works without
CoolerControl's UI open. Start it from the app menu.

## Build (Fedora distrobox)

```
sudo dnf install golang gcc-c++ webkit2gtk4.1-devel gtk3-devel
./build.sh
```

`build.sh` copies the page in, fetches the webview module and builds `aquapx-settings`. The
window fills the page's output list (for its Lighting section) from the plugin when it starts.
GitHub Actions also builds it on every push to this branch (artifact `webview`).

The plugin page's **Open settings window** button starts this window too if it's exported to
`~/.local/bin/aquapx-settings` (a Qt settings window AppImage, if present, is preferred).

## Install

The binary needs the WebKit libraries from the distrobox, so export it from the container:
running the exported command on the host runs it inside the container.

```
# inside the distrobox, in this directory:
distrobox-export --bin "$(pwd)/aquapx-settings" --export-path ~/.local/bin
cp aquapx-settings.desktop ~/.local/share/applications/
```

The plugin must be installed with `sudo bash install.sh` from your user account: that records
your uid in the plugin directory (`ui-owner`), and the plugin makes the socket yours. The
window finds the socket at `/run/aquapx-ui.sock`, or `/run/host/run/aquapx-ui.sock` inside a
distrobox (override with `AQUAPX_UI_SOCKET`).
