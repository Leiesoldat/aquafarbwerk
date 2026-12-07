# Aquapx Settings (Qt6 window)

A standalone Qt6 window for all of aquapx's settings, with a tab per device: **D5 Next** (Pump ring, RGBpx LED), **LEAKSHIELD** and **Farbwerk** (RGB
Output 1-4). Every output has the same panel:

- **Mode and colors** (applied while **Set mode and colors here** is on; CoolerControl's
  lighting setting for that output is then ignored): a color wheel, R/G/B in %, hex, a palette
  and a brightness bar. Modes with several colors (Farbwerk temperature modes, Blend, color
  gradient) show them as numbered handles on the ring around the wheel, joined by the gradient
  with arrows for its direction: click a handle to edit that color, drag it round the ring to
  change its hue.
- **The mode's range**, with a bar showing the live reading: the Farbwerk temperature range,
  the Blend range (or the sensor's default) or the on-device sensor range.
- **Farbwerk outputs**: strip type and the fading effect.
- **D5 Next pump ring and RGBpx LED** follow aquasuite's RGBpx page, which shows both the
  same way: a header with the effect's name, an LED preview (an approximation of the effect)
  and a gear menu to choose the effect; the color wheel; **Data source +** to make the color
  follow a D5 Next sensor or a Blend; and the effect's own settings. Below the RGBpx LED tab,
  the D5 Next's **Strips** switch, as aquasuite's (off turns off the pump ring, and the RGBpx
  header shows its fallback color; the effects and colors are kept), and its
  **brightness** (it dims the pump ring too; setting it here overrides CoolerControl's D5 Next
  Brightness channel until you press "Let CoolerControl set it").
- **Copy settings from** another output of the same device (Farbwerk outputs from each other;
  the D5 Next's pump ring and RGBpx LED from each other).

Like aquasuite, changes apply on their own about 2 seconds after your last edit (the plugin
then writes them to the device within a couple of seconds, with the save report); **Reload**
reads the settings from the plugin again.

The D5 Next and LEAKSHIELD tabs choose their effect from a "Select LED mode" list like
aquasuite's (the D5 Next tabs' gear, or "Select LED mode…" on the LEAKSHIELD tab): each mode has its
description and an animated LED row, and the tab's own LED row animates the chosen effect in
your color. The previews approximate the effects; the device runs the real ones. The sound
and AMBIENTpx effects are listed grayed out: they need data aquasuite streams from Windows.

For Rotating rainbow and Swiping rainbow, the pump ring and RGBpx LED tabs also set the
effect's own settings, like aquasuite: Rotating rainbow's speed (or speed by a data source),
brightness by a data source, color range and direction; Swiping rainbow's point and strip
colors, point speed, smoothness and size, color change speed, color range and direction;
Single color's brightness and saturation by a data source (both can be on at once);
Breathing's speed, intensity and the delays at maximum and minimum brightness, and speed and
intensity by a data source; Color shift's speed, color range and total area, and speed and
brightness by a data source. Color change's color list (+ / − to add or remove a color), speed, Fade, Random color and
Slide colors, and speed and brightness by a data source; Blinking's background, color list,
speed, Fade in, Fade out, Random color and Slide colors, and speed and brightness by a data
source; Color sequence's color list, speed, smoothness, color change speed, direction and
Random color, and speed and brightness by a data source; Sequence's background, color list,
speed, smoothness, delays after and before the sequence, Fade, Random color and direction, and
speed and brightness by a data source; Scanner's and Laser's background, two colors, speed, smoothness,
width, Color change, Random color, direction, Color mode 2 and Circular, and speed and
brightness by a data source; Wave's background, color list, speed, smoothness, width, direction,
Random color and Circular, and speed and brightness by a data source; Flame's background, two colors and
intensity, and intensity by a data source; Rain's, Snowfall's and Stardust's background and drop color, drop speed, items, size and
smoothness, direction, Random color and Snow, and speed and brightness by a data source; Color switch's ranges laid out as aquasuite's: the bar's
ends in the data source's units with + / − for ranges, and a row per range with its color and limit, Blink and Fade, and brightness by a data source; Bar graph's background, ranges (the same way, each
with its Blink), Show bar, Show ranges, Fade ranges, Show peak value (with its color
and hold time, shown while it's on), direction,
Rotation and Reverse rotation, and rotation by a data source. Reverse direction is offered where its bit is decoded. Modes that follow a sensor (Rotating rainbow, and the water temperature modes)
also have aquasuite's Attenuation: how strongly rising and falling readings are smoothed. Other effects keep aquasuite's settings until theirs are decoded.

Farbwerk tabs also set the controller source low-pass filter, refresh speed (1-20), optimized
colors, and the fading effect's speed (1-20) and brightness curve (drag its six middle points);
"Unknown" means a value aquasuite set that aquapx can't show, and it's kept unless you change
it. Effect speed/direction (D5 Next, LEAKSHIELD) aren't
decoded yet.

The window talks to the plugin over the settings socket `/run/aquapx-ui.sock`, so it works
without CoolerControl's UI open.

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
cmake --install build --component desktop --prefix ~/.local   # menu entry and icon
```

A local build and the AppImage can be used side by side: the local build's app ID is
`aquapx-settings-qt` and the AppImage's is `aquapx-settings-appimage`, so each has its own
`.desktop` entry (the AppImage writes a hidden one in `~/.local/share/applications` when it
starts) and KDE shows the right icon in the title bar for either.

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
