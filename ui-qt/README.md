# aquapx settings (Qt6 window)

Two tabs:

- **Farbwerk**: a panel per RGB output: mode, strip type, "Copy settings from" another output,
  the colours (colour wheel, R/G/B in %, hex, a palette and a brightness bar; colour 1 and
  colour 2 for temperature modes, with the gradient between them drawn around the wheel), the
  temperature source's live reading, the gradient range and the fading effect. Mode and colours
  apply when **Set mode and colours here** is ticked (CoolerControl's lighting setting for that
  output is then ignored); strip type, range and fading always apply. Refresh speed, low-pass
  filter and optimised colours aren't decoded yet.
- **Ranges**: Blend and on-device sensor-mode ranges, described below.

A standalone Qt6 window for aquapx's ranges: Blend modes, the devices' sensor modes and the
Farbwerk temperature modes. Each output has a range bar drawing its range, with the live sensor
reading marked where the plugin knows which sensor the output follows (the Blend source it's
following now; water temperature for the D5 Next's sensor modes). It talks to the plugin over
the settings socket `/run/aquapx-ui.sock`, so it works without CoolerControl's UI open.

## Build (Fedora distrobox)

```
sudo dnf install cmake gcc-c++ qt6-qtbase-devel
cmake -B build -S . -DCMAKE_BUILD_TYPE=Release
cmake --build build
```

## Install

Export it from the distrobox so it runs with the container's Qt:

```
# inside the distrobox, in this directory:
distrobox-export --bin "$(pwd)/build/aquapx-settings-qt" --export-path ~/.local/bin
cp aquapx-settings-qt.desktop ~/.local/share/applications/
```

The plugin must be installed with `sudo bash install.sh` from your user account: that records
your uid in the plugin directory (`ui-owner`), and the plugin makes the socket yours. The
window finds the socket at `/run/aquapx-ui.sock`, or `/run/host/run/aquapx-ui.sock` inside a
distrobox (override with `AQUAPX_UI_SOCKET`).

## Opening it from CoolerControl

aquapx's plugin page in CoolerControl has an **Open settings window** button (shown when
CoolerControl is open on this computer). The page can't start programs, so the button saves a
request in the plugin's `config.json`; the plugin, which watches that file, starts
`~/.local/bin/aquapx-settings-qt` in your desktop session within about 2 seconds:

```
systemd-run --user --machine=<you>@ --collect ~/.local/bin/aquapx-settings-qt
```

Only that program, at that path, can be started this way. A request older than a minute (saved
while the plugin wasn't running) is dropped. If nothing opens, check the plugin log:

```
journalctl -u cc-plugin-aquapx.service -b | grep "settings window"
```
