# aquapx settings (Qt6 window)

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
