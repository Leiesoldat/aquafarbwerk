## Development Disclaimer

Code development utilizes Anthropic's Claude LLM. I'm not a developer so I can only verify
code generation through actual personal system usage. Please review the code commits before
utilizing this plugin on your system. I'm not responsible if something breaks in your
environment.

# aquapx

Linux RGB control for **Aquacomputer** devices, as a **CoolerControl device-service plugin**
(lighting from the CoolerControl UI) and a **CLI**. A sibling to
[coolerlink](https://github.com/hirparak/coolerlink): where coolerlink drives the Corsair iCUE
Link hub, aquapx drives the Aquacomputer RGB that `liquidctl` and OpenRGB don't.

| Device | USB ID | Lighting |
|---|---|---|
| **D5 Next** pump | `0c70:f00e` | Pump ring + RGBpx LED output: aquasuite's effects with their settings and data sources, Strips switch, brightness |
| **LEAKSHIELD** | `0c70:f014` | aquasuite's effects (incl. Color Gradient) with their settings and data sources, Strips switch, brightness |
| **Farbwerk** (original, 4 outputs) | `0c70:f00a` | Per-output modes incl. CPU/GPU temperature, fading and output options, All on/off |
| **High Flow Next** | `0c70:f012` | Flow indicator color (untested: no High Flow Next to test with yet) |

1.0 brings aquasuite's lighting to Linux: set an output from CoolerControl (its curves and
profiles can drive it), or in the **settings window**, which lays each device out like
aquasuite.

Sensors (temperatures, pump speed, pressure) keep coming from the kernel
`aquacomputer_d5next` driver; aquapx only adds lighting.

## Install

### From a release (no compiling)

Download from the [releases](https://github.com/Leiesoldat/aquafarbwerk/releases):

- **`aquapx-<version>-linux-x86_64.tar.gz`**: the CoolerControl plugin and the `aquapx` CLI.
  Unpack it and, from the unpacked folder, run `sudo bash install.sh` as your normal user
  (not from a root shell: the script installs the CLI and the settings socket for you).
- **The settings window**, as one of two AppImages (pick one):
  - **`aquapx-settings-wayland-<version>-x86_64.AppImage`**: for Wayland desktops (KDE
    Plasma, GNOME, ...). A newer Qt (6.8) running natively on Wayland: sharp at fractional
    scaling (125 %, 150 %) and comes to the front when the plugin page opens it. Falls back
    to X11 where there's no Wayland.
  - **`aquapx-settings-x11-<version>-x86_64.AppImage`**: for X11 desktops and older systems
    (Qt 6.2; on a Wayland desktop it runs through XWayland).

  Put it in `~/AppImages` (or let [Gear Lever](https://flathub.org/apps/it.mijorus.gearlever)
  manage it there; it keeps each one updated from the releases on its own track) or
  `~/Applications`, and make it executable. Keep just one: the plugin page's **Open Settings
  Window** button finds it there. `QT_QPA_PLATFORM=xcb` makes the Wayland one use X11.

Built on Ubuntu 22.04, so they run on current Debian, Fedora (including Atomic desktops such
as Bazzite) and Arch; every release's AppImages are started on Debian 12, Fedora and Arch
before they're published (the Wayland one on a Wayland compositor too). They don't need
libfuse2. Like all AppImages they use the system's OpenGL (libglvnd), Wayland and text
libraries (harfbuzz, fontconfig), which every desktop has.

### From source

Build both programs as your normal user, then install as root:

```
go build -o bin/aquapx-plugin ./cmd/aquapx-plugin
go build -o bin/aquapx ./cmd/aquapx
sudo bash install.sh
```

`install.sh`:
- copies the plugin and its manifest to `/var/lib/coolercontrol/plugins/aquapx/`;
- installs the `aquapx` CLI to your `~/.local/bin` (the user who ran `sudo`; a plain root
  install uses `/usr/local/bin`), so the CLI is always updated with the plugin;
- on SELinux systems (Bazzite, Fedora Atomic, …) labels the plugin `bin_t` — without that,
  systemd is denied executing a file in `/var/lib` and the plugin never starts;
- restarts `coolercontrold`, which also restarts the plugin's service (`cc-plugin-aquapx`).

Use `sudo` only for `install.sh`, not for `git` or `go build`, or the checkout ends up owned
by root (git then refuses to work in it: "detected dubious ownership").

To check which build is running:

```
journalctl -u cc-plugin-aquapx.service -b | grep "starting, build" | tail -1
```

### Settings window from a test build or from source

For builds newer than the latest release, get the settings window one of two ways. Either way,
install the plugin first (above) with `sudo bash install.sh` from your own account, so the
window can use the plugin's settings socket.

**The AppImage from a test build** (no compiling). Every push to a `test/*` branch builds it
as a workflow artifact; downloading artifacts needs the GitHub CLI, signed in (`gh auth
login`; on Bazzite, `brew install gh`). Artifacts are kept for a limited time.

```
mkdir -p ~/AppImages && cd ~/AppImages
run=$(gh run list -R Leiesoldat/aquafarbwerk -b test/qt-farbwerk -w Release -s success -L 1 \
      --json databaseId -q '.[0].databaseId')
gh run download "$run" -R Leiesoldat/aquafarbwerk -n appimage-wayland   # or appimage-x11
chmod +x aquapx-settings-*.AppImage
./aquapx-settings-*.AppImage
```

The plugin page's **Open Settings Window** button finds it in `~/AppImages`.

**Build it in a Fedora distrobox** (on Bazzite and other Atomic desktops, where the host has no
compiler):

```
distrobox create -n aquapx -i registry.fedoraproject.org/fedora-toolbox
distrobox enter aquapx
# inside the distrobox, in your aquafarbwerk checkout (your home folder is shared):
sudo dnf install -y cmake gcc-c++ qt6-qtbase-devel
cd ui-qt
cmake -B build -S . -DCMAKE_BUILD_TYPE=Release
cmake --build build
distrobox-export --bin "$(pwd)/build/aquapx-settings-qt" --export-path ~/.local/bin
cmake --install build --component desktop --prefix ~/.local   # menu entry and icon
exit
```

Then run `aquapx-settings-qt` from the host (it starts inside the distrobox with its Qt), or use
the plugin page's button. Rebuild after `git pull` with the two `cmake` lines; the exported
command picks up the new build. A local build and the AppImage can be installed side by side:
each has its own menu entry and icon. More in [ui-qt/README.md](ui-qt/README.md).

### Device access

The plugin runs privileged. For the CLI, either use `sudo` (with the full path, since `sudo`
doesn't search `~/.local/bin`: `sudo ~/.local/bin/aquapx …`) or add a udev rule:

```
# /etc/udev/rules.d/99-aquacomputer.rules
SUBSYSTEM=="hidraw", ATTRS{idVendor}=="0c70", GROUP="input", MODE="0660", TAG+="uaccess"
```

Commands that only read sensors (`aquapx fw sensors`, `aquapx blend sources`) need neither.
Commands that change files in the plugin directory need `sudo` even with the udev rule:
`aquapx blend range`, the `range` commands (to record the range for the ranges page), and the
Farbwerk commands that change the device (`fw set`, `strip`, `options`,
`range`, `all`), which update its saved config copy and All-off snapshot there.

The plugin and the CLI don't coordinate their device access, so don't script rapid CLI writes
to a device while CoolerControl is changing it.

## Using it in CoolerControl

Each output is a lighting channel in CoolerControl: pick a mode and its color there, or use
CoolerControl's profiles and functions to drive it. For an effect's own settings (speed,
direction, extra colors, data source and range, ...) use the [settings window](#settings-window).

### D5 Next

Two lighting channels, **Pump** (the pump's LED ring) and **RGBpx LED** (the RGBpx output
header), plus a **D5 Next Brightness** channel.

- **Modes**: aquasuite's effects in its order: Rotating Rainbow, Swiping Rainbow, Single Color,
  Breathing, Color Shift, Color Change, Blinking, Color Sequence, Sequence, Scanner, Laser,
  Wave, Flame, Rain, Snowfall, Stardust, Color Switch and Bar Graph, plus Off and
  [System Load](#system-load).
- **D5 Next Brightness**: CoolerControl's lighting settings have no brightness, so it's a
  0–100% channel that appears like a fan; set a fixed value. It dims both the pump ring and the
  RGBpx LEDs. The settings window has the same slider, and the **Strips** switch that turns
  both off.
- Effects that follow a sensor (Color Switch, Bar Graph, and the data-source switches of the
  others) use the D5 Next's readings: Water Temp, Flow, Soft. Sensor 1–8, Pump Speed / Power,
  Fan Speed / Power, with aquasuite's default ranges. Choose the source and range in the
  settings window. The software sensors carry what the plugin feeds them (see
  [software sensors](#software-sensors)).
- CLI only: Sound Bars, Sound Flash, Sound Slider, Sound Shift and AMBIENTpx (aquasuite drives
  these with audio or screen data from the PC, which aquapx doesn't send), and the older
  [sensor and Blend modes](#sensor-and-blend-modes-cli).

### LEAKSHIELD

One lighting channel.

- **Modes**: the D5 Next's list without Rain, Snowfall and Stardust, plus **Color Gradient**
  (up to 4 colors spread over a range of the data source, with rotation), Off and System Load.
- Effects follow the LEAKSHIELD's Pressure or the pump speed; pressure ranges can go below
  zero. Choose them in the settings window, which also has the LEAKSHIELD's Strips switch and
  brightness.

### Farbwerk

Channels **RGB Output 1**–**RGB Output 4** and **All**.

- **Modes**: Off, Single Color, Color Preset, Rotating Color Change, Rotating Color Change
  Within Sector, System Load, Temperature Sensor 1–4, Software Sensor 1–4.
  Temperature modes take two colors: the cold and the hot end; the Farbwerk blends between them
  up the hues (red → yellow → green → cyan → blue → purple → red), so green → red passes
  through blue, as the arc on the settings window's color wheel shows. Color Preset is aquasuite's own
  single-color mode (the fading effect pulses it); Within Sector rotates through the hues from
  color 1 to color 2.
- **Software Sensor 1–4** follow the Farbwerk's software sensors, which aquasuite feeds on
  Windows. The plugin feeds them instead, once a second, from the sources chosen in the
  [software sensors](#software-sensors) settings (none by default). Software Sensor 1 and 2
  were called CPU / GPU Temperature in 1.0, which always fed them the CPU and GPU
  temperature: after updating, choose those as the sources for sensors 1 and 2 to keep that.
- **Temperature range**: set in the settings window or on the [ranges page](#ranges-page), in
  °C. An empty range (Rotating Color Change leaves 0–0) gets 30–80 °C for software sensors or
  20–50 °C for hardware sensors.
- **Strip type, refresh speed, low-pass filter, optimized colors, fading speed and curve**: in
  the settings window, on the plugin page, or with `aquapx fw strip` / `aquapx fw options`
  (see [CLI](#cli)).
- **All**: Off sets every output's brightness to 0, keeping modes and colors; On restores
  them (saved in `farbwerk-levels.json` in the plugin directory, so it survives a restart).

### Software sensors

aquasuite fills the D5 Next's eight and the Farbwerk's four software sensors from the PC. The
plugin does instead, once a second, from a source you choose per sensor: the CPU or GPU
temperature, or any temperature sensor the system lists (hwmon: NVMe drives, the motherboard,
the D5 Next's coolant temperature, ...). Choose them in the settings window (D5 Next →
Software sensors, Farbwerk → Software sensors) or on the plugin page under All Settings.

- The D5 Next keeps a value about 15 seconds, so a sensor goes back to unset when its source
  has no reading or the plugin stops. The kernel driver shows them read-only as "Virtual sensor
  1–8" of the `d5next` hwmon device, so CoolerControl shows them too.
- An effect that follows an unset software sensor shows its top color (Color Switch: the last
  range): the D5 Next reads "unset" as above every range. So if a sensor's feed stops, its
  effects go to their top color.
- The Farbwerk's sensor 3 carries [System Load](#system-load) while an output is in it.
- `sudo aquapx d5 softsensor <n> <°C>` sends values by hand, for testing.

### Settings window

**Aquapx Settings** has a tab per output, laid out like aquasuite's: D5 Next (Pump ring,
RGBpx LED), LEAKSHIELD and Farbwerk. Start it from the menu, or with the **Open Settings
Window** button on aquapx's plugin page in CoolerControl.

- **Select LED mode**: aquasuite's list with each mode's description and an animated preview;
  the gear next to the mode name opens it.
- **Effect settings** as in aquasuite: speed, direction and other switches, colors and color
  lists, data source and range, Attenuation, limits and bar ends.
- **Set here**: while on, the window sets the output and CoolerControl's lighting setting for
  it is ignored (the tab shows what CoolerControl has). Turn it off to hand the output back.
- **Copy settings from** another output, **Reset USB** for a device that stops answering, and
  color themes (Nord, Catppuccin, Atom One, Material, Monokai, Solarized).
- Changes apply on their own, about 2 seconds after the last edit.

### Sensor and Blend modes (CLI)

The D5 Next's and LEAKSHIELD's effects follow a sensor through their own settings, as in
aquasuite, so CoolerControl and the settings window don't offer these separately any more. The
CLI keeps them (`aquapx d5 effects`, `aquapx ls effects`):

- **Sensor modes** (Brightness, Saturation, ... following a device reading), with ranges set by
  `aquapx d5 range` / `aquapx ls range`.
- **Blend modes** ("Blend: CPU Temp / GPU Temp / Water Temp / Pump Speed / Pressure") take 2–4
  colors spread across a range and show the mix for the current reading, written live once a
  second by the plugin (not saved to the device). `aquapx blend sources` shows each reading
  and its default range; `aquapx blend range` sets one.

### Plugin page

aquapx's page in CoolerControl (the plugins list → aquapx) has:

- the **Open Settings Window** button, and a **Device not responding?** box that resets a
  device's USB connection;
- **lighting**: tick **Set here** for an output, pick the mode and its colors, and save (the
  same as the window's Set here). Save writes only what you changed on the page, so changes
  made in the window meanwhile are kept;
- the **ranges** (below) and the Farbwerk options, under **All Settings**;
- the **Plugin log**.

### Ranges page

CoolerControl's lighting settings send a mode and colors but no range, so ranges are set in the
settings window or under **All Settings** on the plugin page:

- **Farbwerk temperature modes**: each output's range in °C.
- **Blend and sensor modes** (CLI): per output, in the sensor's unit; empty = the default.

Saving writes `config.json` in the plugin directory; the plugin applies it within a few
seconds, writing a device only when its range changed. The CLI's `range` commands update the
same file (they need `sudo` for that; otherwise the plugin restores the saved range at its
next start).

### System Load

On every output (D5 Next pump ring and RGBpx LED, LEAKSHIELD, Farbwerk, High Flow Next):
**white when idle, orange when the GPU averages 20% load or more**, matching coolerlink's iCUE
fan effect. The load comes from an AMD GPU (`gpu_busy_percent` of the amdgpu card with the most
VRAM, so a discrete card wins over an integrated one), else NVIDIA GPU 0 (`nvidia-smi`).
Without either it stays white. It isn't an aquasuite mode, but helps to see at a glance that
the plugin is running. The plugin log shows each busy / idle change.

### Channel names

CoolerControl title-cases lighting channel IDs, so "RGBpx LED" shows as "Rgbpx Led" and
"RGB Output 1" as "Rgb Output 1". Rename them on their page in CoolerControl (v5 keeps custom
names in `overrides.toml`); the IDs don't change, so names and settings survive updates.

## CLI

`<color>` is a hex value (`RRGGBB`) or a color name. Commands that change a device need
`sudo` or the udev rule (see [Device access](#device-access)).

| Device | Command | What it does |
|---|---|---|
| D5 Next | `aquapx d5 color <color>` | Pump ring: solid color |
| | `aquapx d5 effect <name> [color]` | Pump ring: effect or sensor mode |
| | `aquapx d5 effects` | List the effect and sensor mode names |
| | `aquapx d5 off` | Pump ring off |
| | `aquapx d5 dump` | Show the pump ring's current settings |
| | `aquapx d5 brightness [0-100]` | Show or set brightness (pump ring and RGBpx LEDs) |
| | `aquapx d5 softsensor <1-8> <°C> [...] [--repeat <s>]` | Feed software sensors 1–8 (the others unset; `clear` unsets all), then show what the kernel driver reads back. Needs `sudo` |
| | `aquapx d5 rgbpx color <color>` | RGBpx LED: solid color (`strip` also works for `rgbpx`) |
| | `aquapx d5 rgbpx effect <name> [color]` | RGBpx LED: effect or sensor mode |
| | `aquapx d5 rgbpx off` | RGBpx LED off |
| | `aquapx d5 rgbpx dump` | Show the RGBpx LED's current settings |
| | `aquapx d5 sensor` | Sensor and range of the pump ring and RGBpx LED |
| | `aquapx d5 range pump <from> <to>` | Pump ring sensor range (water temp, °C) |
| | `aquapx d5 range rgbpx <from> <to>` | RGBpx LED sensor range (water temp, °C) |
| High Flow Next | `aquapx hfn color <color>` | Flow indicator color |
| | `aquapx hfn dump` | Show the current settings |
| LEAKSHIELD | `aquapx ls color <color>` | Solid color |
| | `aquapx ls effect <name> [color]` | Effect or sensor mode |
| | `aquapx ls effects` | List the effect and sensor mode names |
| | `aquapx ls off` | Lighting off |
| | `aquapx ls dump` | Show the current settings |
| | `aquapx ls sensor` | Sensor and range |
| | `aquapx ls range <from> <to>` | Sensor range (rpm, or mbar for pressure) |
| | `aquapx ls probe [rid] [file]` | Read-only dump of a feature report |
| Farbwerk | `aquapx fw dump` | Show all four outputs |
| | `aquapx fw set <1-4> <mode> [c1] [c2]` | Output mode and colors (cold and hot for temperature modes) |
| | `aquapx fw strip <1-4> [grb\|brg]` | Show or set the strip type (color order) |
| | `aquapx fw options <1-4> [k=v ...]` | Show or set refresh speed, low-pass filter, optimized colors, fading speed and curve |
| | `aquapx fw range <1-4> <from> <to>` | Temperature range, °C |
| | `aquapx fw all on` / `off` | All outputs on or off |
| | `aquapx fw sensors` | Show what the plugin feeds the Farbwerk's software sensors (from their sources in the settings) |
| | `aquapx fw feed` | Feed the software sensors in the foreground |
| Blend modes | `aquapx blend sources` | Each sensor reading and its default range |
| | `aquapx blend range <output> <from> <to>` | Set an output's range: `leakshield`, `d5pump` or `d5rgbpx` (needs `sudo`) |

## How it works

Aquacomputer devices run an **onboard effect engine**. RGB settings live in the device's big
config feature report (`0x03`), next to pump/fan settings. aquapx reads the config, changes
only the lighting bytes, recomputes the **CRC-16/USB**, writes it back and sends the save
report. Each device's layout was decoded from aquasuite USB captures (D5 Next originally from
the captures in [OpenRGB issue #2111](https://gitlab.com/CalcProgrammer1/OpenRGB/-/issues/2111));
see [`re/PROTOCOL.md`](re/PROTOCOL.md). Tests replay the captured writes byte for byte
(`internal/aqua/testdata/`).

- **D5 Next**: report 809 bytes. Pump ring effect block at 663–729, RGBpx LED at 243–309
  (same 67-byte layout), master brightness at 237. aquapx writes aquasuite's whole captured
  block for an effect and puts your color in its color slot.
- **LEAKSHIELD**: report 750 bytes on HID interface 1, effect block at 577–643 (same layout
  as the D5 Next's); save is an output report.
- **High Flow Next**: report 682 bytes, eight LED-group blocks of six color records
  (hue, saturation, value). The effect itself isn't decoded, so the device keeps running its
  flow-indicator effect in the chosen color; the records keep their relative brightness, which
  is what draws the spinner. Decoded live on hardware.
- **Farbwerk**: report 237 bytes, four 48-byte output blocks; software sensors in output
  report `0x04`. Unlike the others it doesn't always answer config reads and refuses writes
  that come too fast, so aquapx keeps a copy of the last written config
  (`farbwerk-config.hex`), merges changes arriving together into one write, and waits at least
  a second after each save.

## Troubleshooting

- **Plugin log**: open **Plugin log** at the bottom of aquapx's plugin page in CoolerControl
  (its last 200 lines; **Refresh** fetches them again), or `journalctl -u cc-plugin-aquapx.service -b`
  for the whole boot. It logs every lighting request with its channel.
- **A device answers "broken pipe" to everything**: its USB control interface has hung (seen
  on the Farbwerk, which also stops taking software sensor values). Reset its USB connection
  with the red **Reset USB** button in the settings window, or the **Device not responding?**
  box on the plugin page. Or from a terminal with its USB ID from the
  [device table](#aquapx), e.g. for the Farbwerk:

  ```
  sudo usbreset 0c70:f00a
  ```

  Or shut down fully and switch the PSU off. After a reset the plugin's open handle keeps
  working (the Farbwerk is asked for its config again within a minute). If a device still
  fails afterwards, restart CoolerControl (`sudo systemctl restart coolercontrold`), which
  reopens every device.
- **"permission denied"** from `aquapx blend range` or a Farbwerk command: run it with
  `sudo ~/.local/bin/aquapx …`.
- **After an update the old behavior is still there**: check the build line above, and that
  your checkout is on the branch you expect (`git status -sb`).

## Roadmap

**1.0** (this release): the D5 Next, LEAKSHIELD and Farbwerk as above, tested on hardware; the
settings window as two AppImages (X11 and Wayland).

**1.1** (planned):
- D5 Next: software sensors fed by the plugin (Soft. Sensor 1–8 as data sources), from sensors
  you choose (CPU or GPU temperature, a cooling delta, any hwmon or CoolerControl sensor); the
  same choice for the Farbwerk's software sensors, which adds its Software Sensor 3 and 4
  modes.
- System Load options: its colors, the load source (CPU, GPU or both), threshold and
  smoothing.
- High Flow Next: choosing the effect (only the color can be set today) and a settings window
  tab, once there's one to test with.
- Plugin: applying window changes as soon as they're saved, and coordination between the CLI
  and the plugin when both write to a device.
- A decision on keeping both AppImages, from their download counts.

**Not planned**: Sound effects and AMBIENTpx need audio or screen data from aquasuite on
Windows (through a display device), so they stay CLI-only. A later 2.0 may rename the plugin
and go beyond lighting.

## Safety

Writes change only decoded lighting bytes of the config, so pump and fan settings are left
as they were. On the D5 Next, High Flow Next and LEAKSHIELD every write starts from a config
read whose CRC checks out. The Farbwerk may refuse that read; aquapx then starts from its copy
of the last config it wrote (`farbwerk-config.hex`), so changes made in aquasuite since then
are overwritten by the next aquapx write. If there's no copy yet (the first write on a new
install), it starts from a built-in config captured from one Farbwerk, so that write also gives
the other outputs that config's settings; the plugin log says when this happens. Set every
output once after installing.

## License

GPL-3.0 (derives from the OpenRGB-captured protocol and shares scaffolding with coolerlink).
