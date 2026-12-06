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
| **D5 Next** pump | `0c70:f00e` | Pump ring + RGBpx LED output: all onboard effects, brightness, sensor-driven modes |
| **High Flow Next** | `0c70:f012` | Flow indicator color |
| **LEAKSHIELD** | `0c70:f014` | Color, all onboard effects, sensor-driven modes |
| **Farbwerk** (original, 4 outputs) | `0c70:f00a` | Per-output modes incl. CPU/GPU temperature, All on/off |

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

### Pre-release: v0.2.0-rc1

The first pre-release, [v0.2.0-rc1](https://github.com/Leiesoldat/aquafarbwerk/releases/tag/v0.2.0-rc1),
is built from `test/qt-farbwerk` (commit e388301) for testing. It has:

- **`aquapx-settings-0.2.0-rc1-x86_64.AppImage`**: the Qt settings window: tabs for the D5
  Next (pump ring and RGBpx LED in aquasuite's layout, with every effect's settings, the
  Strips switch and the brightness), the LEAKSHIELD and the Farbwerk outputs (with their
  options), plus Reset USB. Started on Debian 12, Fedora and Arch before it was published.
- **`aquapx-0.2.0-rc1-linux-x86_64.tar.gz`**: the matching plugin, CLI and plugin page.
- A `.sha256` for each, and the AppImage's `.zsync` (for updaters).

To install the window, download the AppImage into `~/AppImages` and make it executable:

```
mkdir -p ~/AppImages && cd ~/AppImages
curl -LO https://github.com/Leiesoldat/aquafarbwerk/releases/download/v0.2.0-rc1/aquapx-settings-0.2.0-rc1-x86_64.AppImage
chmod +x aquapx-settings-0.2.0-rc1-x86_64.AppImage
```

Install the plugin from the tarball as described above (unpack, then `sudo bash install.sh`
from your account), so the window can reach the plugin's settings socket. Start the window
from a terminal, or with the plugin page's **Open Settings Window** button.

Notes for this pre-release:

- It's marked as a pre-release, so Gear Lever won't offer it as an update; download it as above.
- If Gear Lever manages it, it renames the file `aquapx_settings.appimage`. The rc1 plugin
  only looks for `aquapx-settings…`, so its button doesn't find that name; the plugin on
  `test/qt-farbwerk` from 5996d2e does. With the rc1 plugin, add a link:
  `ln -s aquapx_settings.appimage ~/AppImages/aquapx-settings.AppImage`.
- Keep one copy of the window: two windows open at once (or an older build) save over each
  other's settings.
- It runs through X11 (XWayland on Wayland desktops).

### Settings window from a test build or from source

For builds newer than the pre-release, get the settings window one of two ways. Either way,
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
command picks up the new build. More in [ui-qt/README.md](ui-qt/README.md).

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

### D5 Next

Two lighting channels, **Pump** (the pump's LED ring) and **RGBpx LED** (the RGBpx output
header), plus a **D5 Next Brightness** channel.

- **Effects**: Rotating Rainbow, Swiping Rainbow, Single Color, Breathing, Color Shift,
  Color Change, Blinking, Color Sequence, Sequence, Scanner, Laser, Wave, Flame, Rain,
  Snowfall, Stardust, Color Switch and Bar Graph, in aquasuite's order. Effects that take a
  color show a color picker. The Pump channel also has System Load (see below).
- **D5 Next Brightness**: CoolerControl's lighting settings have no brightness, so it's a
  0–100% channel that appears like a fan; set a fixed value. It dims both the pump ring and the
  RGBpx LEDs.
- **Sensor modes** (on the device itself), following the D5 Next's own Water Temp, Flow,
  Pump Speed, Pump Power, Fan Speed or Fan Power (the fan header): Brightness and Saturation
  (your color gets brighter / more saturated as the value rises), and on the RGBpx LED Bar
  Graph. Set the range on the [ranges page](#ranges-page), in the source's units; switching to
  another source starts from aquasuite's default for it (water 20–70 °C, flow 0–300 l/h,
  speeds 0–2500 rpm, power 0–100 %).
- **Blend modes**: see below.
- CLI only: Sound Bars, Sound Flash, Sound Slider, Sound Shift and AMBIENTpx. aquasuite
  animates these with audio or screen data from the PC, which aquapx doesn't send.

### LEAKSHIELD

One lighting channel.

- **Effects**: the same list as the D5 Next minus Rain, Snowfall and Stardust, plus Color
  Gradient.
- **Sensor modes** (on the device itself), following Pump Speed or Pressure: Brightness,
  Saturation, Color Gradient (2–4 colors, spread around the ring), Color Switch and Bar
  Graph (aquasuite's palettes). Set the range on the [ranges page](#ranges-page), in whole rpm,
  or mbar for pressure. aquasuite's default pressure range is 0–1000 mbar, but a LEAKSHIELD normally
  reads around 10 mbar, so set a narrow range (e.g. 0–20) to see it change.
- **Blend modes**: see below.

### Farbwerk

Channels **RGB Output 1**–**RGB Output 4** and **All**.

- **Modes**: Off, Single Color, Color Preset, Rotating Color Change, Rotating Color Change
  Within Sector, CPU Temperature, GPU Temperature, Temperature Sensor 1–4. Temperature modes
  take two colors: the cold and the hot end. Color Preset is aquasuite's own single-color
  mode (the fading effect pulses it); Within Sector rotates through the hues from color 1 to
  color 2.
- **CPU / GPU Temperature** use the Farbwerk's software sensors, which aquasuite feeds on
  Windows. The plugin feeds them instead, once a second: sensor 1 = CPU (hwmon `k10temp`,
  `zenpower` or `coretemp`), 2 = GPU (`nvidia-smi`, else `amdgpu`).
- **Temperature range**: set on the [ranges page](#ranges-page), in °C. An empty range (Rotating Color Change leaves
  0–0) gets 30–80 °C for CPU/GPU or 20–50 °C for hardware sensors.
- **Strip type** (color channel order): `aquapx fw strip <1-4> [grb|brg]`.
- **Refresh speed, low-pass filter, optimized colors, fading speed and curve**: on the plugin
  page, in the settings window, or `aquapx fw options <1-4> [refresh=1-20] [filter=0-255]
  [optimized=on|off] [fadespeed=1-20] [curve=p1,...,p6]` (the curve's six middle points in %;
  its ends stay at 0 %).
- **All**: Off sets every output's brightness to 0, keeping modes and colors; On restores
  them (saved in `farbwerk-levels.json` in the plugin directory, so it survives a restart).

### Blend modes (D5 Next pump ring, RGBpx LED, LEAKSHIELD)

"Blend: CPU Temp / GPU Temp / Water Temp / Pump Speed / Pressure" take 2–4 colors spread
evenly across a range, low end first, and show the mix for the current reading. Example: a
1500–5000 rpm blue/green/orange/red blend puts green at 2667 and orange at 3833, so 2900 rpm
shows 80% green + 20% orange.

- The plugin reads the sensor once a second and writes the color as a Single Color
  **without saving it to the device**, only when it visibly changes. It runs only while the
  plugin does.
- Water temperature and pump speed come from the D5 Next's driver (the LEAKSHIELD's driver
  doesn't expose pump speed); pressure (mbar) from the LEAKSHIELD's.
- Set each output's range on the [ranges page](#ranges-page) (picked up live).
  `aquapx blend sources` shows each reading and its default range.

### Settings page: lighting

The same page (the plugins list → aquapx) can also set an output's mode and colors: tick **Set
here** for the output, pick the mode and its colors, and save. While it's ticked, the plugin
ignores CoolerControl's lighting setting for that output, so CoolerControl's own lighting panel
keeps showing its old setting. Untick it to hand the output back to CoolerControl (the output
keeps the page's colors until you change it there). The modes are the same as in CoolerControl;
the list is filled into the page by `install.sh` (`aquapx ui-page`).

### Ranges page

CoolerControl's lighting settings send a mode and colors but no range, so the ranges live on
aquapx's plugin page in CoolerControl (the plugins list → aquapx):

- **Blend modes**: per output, in the unit of the Blend's sensor; empty = the sensor's default.
- **Sensor modes**: the D5 Next's and LEAKSHIELD's on-device ranges (whole numbers).
- **Farbwerk temperature modes**: each output's range in °C.

Saving writes `config.json` in the plugin directory; the plugin applies it within a few
seconds, writing a device only when its range changed. The page shows the devices' current
ranges: the plugin adds them to `config.json` about 15 seconds after it starts. The CLI's
`range` commands update the same file (they need `sudo` for that; otherwise the plugin restores
the page's range at its next start).

### System Load

On the D5 Next pump ring, High Flow Next and LEAKSHIELD: **white when idle, orange when the
GPU averages 20% load or more**, matching coolerlink's iCUE fan effect. The load comes from an
AMD GPU (`gpu_busy_percent` of the amdgpu card with the most VRAM, so a discrete card wins over
an integrated one), else NVIDIA GPU 0 (`nvidia-smi`). Without either it stays white. Each device is in it independently: one loop
drives every device set to System Load, and choosing another mode on one device leaves the
others in it. It writes only on an idle↔busy change, without saving to the device.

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
| | `aquapx fw sensors` | Show the CPU/GPU temps fed to the software sensors |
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

## Not supported yet

- Effect speed, color range and direction for effects other than Rotating rainbow, and the
  extra palette colors of multi-color effects (they stay at aquasuite's defaults).
- CPU/GPU temperature as an *on-device* source on the D5 Next and LEAKSHIELD: aquasuite sends
  them no software sensor values over USB. Use the Blend modes instead.
- Farbwerk: the External controller source, Sound controlled and AMBIENTpx modes (`fw dump`
  names them).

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
