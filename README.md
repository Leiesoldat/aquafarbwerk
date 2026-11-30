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
| **High Flow Next** | `0c70:f012` | Flow indicator colour |
| **LEAKSHIELD** | `0c70:f014` | Colour, all onboard effects, sensor-driven modes |
| **Farbwerk** (original, 4 outputs) | `0c70:f00a` | Per-output modes incl. CPU/GPU temperature, All on/off |

Sensors (temperatures, pump speed, pressure) keep coming from the kernel
`aquacomputer_d5next` driver; aquapx only adds lighting.

## Install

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
Farbwerk commands that change the device (`fw set`, `strip`,
`range`, `all`), which update its saved config copy and All-off snapshot there.

The plugin and the CLI don't coordinate their device access, so don't script rapid CLI writes
to a device while CoolerControl is changing it.

## Using it in CoolerControl

### D5 Next

Two lighting channels, **Pump** (the pump's LED ring) and **RGBpx LED** (the RGBpx output
header), plus a **D5 Next Brightness** channel.

- **Effects**: Rotating Rainbow, Swiping Rainbow, Single Colour, Breathing, Colour Shift,
  Colour Change, Blinking, Colour Sequence, Sequence, Scanner, Laser, Wave, Flame, Rain,
  Snowfall, Stardust, Colour Switch and Bar Graph, in aquasuite's order. Effects that take a
  colour show a colour picker. The Pump channel also has System Status (see below).
- **D5 Next Brightness**: CoolerControl's lighting settings have no brightness, so it's a
  0–100% channel that appears like a fan; set a fixed value. It dims both the pump ring and the
  RGBpx LEDs.
- **Sensor modes** (on the device itself): "Water Temp: Brightness" and "Water Temp:
  Saturation" (your colour gets brighter / more saturated as the water warms), and on the
  RGBpx LED "Water Temp: Bar Graph". Set the range on the [ranges page](#ranges-page), in °C
  (aquasuite's default is 20–70).
- **Blend modes**: see below.
- CLI only: Sound Bars, Sound Flash, Sound Slider, Sound Shift and AMBIENTpx. aquasuite
  animates these with audio or screen data from the PC, which aquapx doesn't send.

### LEAKSHIELD

One lighting channel.

- **Effects**: the same list as the D5 Next minus Rain, Snowfall and Stardust, plus Colour
  Gradient.
- **Sensor modes** (on the device itself), following Pump Speed or Pressure: Brightness,
  Saturation, Colour Gradient (2–4 colours, spread around the ring), Colour Switch and Bar
  Graph (aquasuite's palettes). Set the range on the [ranges page](#ranges-page), in whole rpm,
  or mbar for pressure. aquasuite's default pressure range is 0–1000 mbar, but a LEAKSHIELD normally
  reads around 10 mbar, so set a narrow range (e.g. 0–20) to see it change.
- **Blend modes**: see below.

### Farbwerk

Channels **RGB Output 1**–**RGB Output 4** and **All**.

- **Modes**: Off, Single Colour, Rotating Colour Change, CPU Temperature, GPU Temperature,
  Temperature Sensor 1–4. Temperature modes take two colours: the cold and the hot end.
- **CPU / GPU Temperature** use the Farbwerk's software sensors, which aquasuite feeds on
  Windows. The plugin feeds them instead, once a second: sensor 1 = CPU (hwmon `k10temp`,
  `zenpower` or `coretemp`), 2 = GPU (`nvidia-smi`, else `amdgpu`).
- **Temperature range**: set on the [ranges page](#ranges-page), in °C. An empty range (Rotating Colour Change leaves
  0–0) gets 30–80 °C for CPU/GPU or 20–50 °C for hardware sensors.
- **Strip type** (colour channel order): `aquapx fw strip <1-4> [grb|brg]`.
- **All**: Off sets every output's brightness to 0, keeping modes and colours; On restores
  them (saved in `farbwerk-levels.json` in the plugin directory, so it survives a restart).

### Blend modes (D5 Next pump ring, RGBpx LED, LEAKSHIELD)

"Blend: CPU Temp / GPU Temp / Water Temp / Pump Speed / Pressure" take 2–4 colours spread
evenly across a range, low end first, and show the mix for the current reading. Example: a
1500–5000 rpm blue/green/orange/red blend puts green at 2667 and orange at 3833, so 2900 rpm
shows 80% green + 20% orange.

- The plugin reads the sensor once a second and writes the colour as a Single Colour
  **without saving it to the device**, only when it visibly changes. It runs only while the
  plugin does.
- Water temperature and pump speed come from the D5 Next's driver (the LEAKSHIELD's driver
  doesn't expose pump speed); pressure (mbar) from the LEAKSHIELD's.
- Set each output's range on the [ranges page](#ranges-page) (picked up live).
  `aquapx blend sources` shows each reading and its default range.

### Ranges page

CoolerControl's lighting settings send a mode and colours but no range, so the ranges live on
aquapx's plugin page in CoolerControl (the plugins list → aquapx):

- **Blend modes**: per output, in the unit of the Blend's sensor; empty = the sensor's default.
- **Sensor modes**: the D5 Next's and LEAKSHIELD's on-device ranges (whole numbers).
- **Farbwerk temperature modes**: each output's range in °C.

Saving writes `config.json` in the plugin directory; the plugin applies it within a few
seconds, writing a device only when its range changed. The page shows the devices' current
ranges: the plugin adds them to `config.json` about 15 seconds after it starts. The CLI's
`range` commands update the same file (they need `sudo` for that; otherwise the plugin restores
the page's range at its next start).

### System Status

On the D5 Next pump ring, High Flow Next and LEAKSHIELD: **white when idle, orange when the
GPU averages 20% load or more**, matching coolerlink's iCUE fan effect. The load comes from an
AMD GPU (`gpu_busy_percent` of the amdgpu card with the most VRAM, so a discrete card wins over
an integrated one), else NVIDIA GPU 0 (`nvidia-smi`). Without either it stays white. Each device is in it independently: one loop
drives every device set to System Status, and choosing another mode on one device leaves the
others in it. It writes only on an idle↔busy change, without saving to the device.

### Channel names

CoolerControl title-cases lighting channel IDs, so "RGBpx LED" shows as "Rgbpx Led" and
"RGB Output 1" as "Rgb Output 1". Rename them on their page in CoolerControl (v5 keeps custom
names in `overrides.toml`); the IDs don't change, so names and settings survive updates.

## CLI

`<colour>` is a hex value (`RRGGBB`) or a colour name. Commands that change a device need
`sudo` or the udev rule (see [Device access](#device-access)).

| Device | Command | What it does |
|---|---|---|
| D5 Next | `aquapx d5 color <colour>` | Pump ring: solid colour |
| | `aquapx d5 effect <name> [colour]` | Pump ring: effect or sensor mode |
| | `aquapx d5 effects` | List the effect and sensor mode names |
| | `aquapx d5 off` | Pump ring off |
| | `aquapx d5 dump` | Show the pump ring's current settings |
| | `aquapx d5 brightness [0-100]` | Show or set brightness (pump ring and RGBpx LEDs) |
| | `aquapx d5 rgbpx color <colour>` | RGBpx LED: solid colour (`strip` also works for `rgbpx`) |
| | `aquapx d5 rgbpx effect <name> [colour]` | RGBpx LED: effect or sensor mode |
| | `aquapx d5 rgbpx off` | RGBpx LED off |
| | `aquapx d5 rgbpx dump` | Show the RGBpx LED's current settings |
| | `aquapx d5 sensor` | Sensor and range of the pump ring and RGBpx LED |
| | `aquapx d5 range pump <from> <to>` | Pump ring sensor range (water temp, °C) |
| | `aquapx d5 range rgbpx <from> <to>` | RGBpx LED sensor range (water temp, °C) |
| High Flow Next | `aquapx hfn color <colour>` | Flow indicator colour |
| | `aquapx hfn dump` | Show the current settings |
| LEAKSHIELD | `aquapx ls color <colour>` | Solid colour |
| | `aquapx ls effect <name> [colour]` | Effect or sensor mode |
| | `aquapx ls effects` | List the effect and sensor mode names |
| | `aquapx ls off` | Lighting off |
| | `aquapx ls dump` | Show the current settings |
| | `aquapx ls sensor` | Sensor and range |
| | `aquapx ls range <from> <to>` | Sensor range (rpm, or mbar for pressure) |
| | `aquapx ls probe [rid] [file]` | Read-only dump of a feature report |
| Farbwerk | `aquapx fw dump` | Show all four outputs |
| | `aquapx fw set <1-4> <mode> [c1] [c2]` | Output mode and colours (cold and hot for temperature modes) |
| | `aquapx fw strip <1-4> [grb\|brg]` | Show or set the strip type (colour order) |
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
  block for an effect and puts your colour in its colour slot.
- **LEAKSHIELD**: report 750 bytes on HID interface 1, effect block at 577–643 (same layout
  as the D5 Next's); save is an output report.
- **High Flow Next**: report 682 bytes, eight LED-group blocks of six colour records
  (hue, saturation, value). The effect itself isn't decoded, so the device keeps running its
  flow-indicator effect in the chosen colour; the records keep their relative brightness, which
  is what draws the spinner. Decoded live on hardware.
- **Farbwerk**: report 237 bytes, four 48-byte output blocks; software sensors in output
  report `0x04`. Unlike the others it doesn't always answer config reads and refuses writes
  that come too fast, so aquapx keeps a copy of the last written config
  (`farbwerk-config.hex`), merges changes arriving together into one write, and waits at least
  a second after each save.

## Troubleshooting

- **Plugin log**: `journalctl -u cc-plugin-aquapx.service -b` (it logs every lighting
  request with its channel).
- **A device answers "broken pipe" to everything**: its USB control interface has hung (seen
  on the Farbwerk, which also stops taking software sensor values). Reset it with its USB ID
  from the [device table](#aquapx), e.g. for the Farbwerk:

  ```
  sudo usbreset 0c70:f00a
  ```

  Or shut down fully and switch the PSU off. After a reset the plugin's open handle keeps
  working (the Farbwerk is asked for its config again within a minute). If a device still
  fails afterwards, restart CoolerControl (`sudo systemctl restart coolercontrold`), which
  reopens every device.
- **"permission denied"** from `aquapx blend range` or a Farbwerk command: run it with
  `sudo ~/.local/bin/aquapx …`.
- **After an update the old behaviour is still there**: check the build line above, and that
  your checkout is on the branch you expect (`git status -sb`).

## Roadmap

What's being tested for the next release, and what's still missing. Updated 2026-11-30.

### In testing for the next release

These are on the `test/qt-farbwerk` branch and aren't on `main` or in a release yet: they're
waiting for hardware testing.

- **Settings window** (Qt6), shipped as an **AppImage** next to the plugin tarball. It can be
  updated with Gear Lever, and runs on Debian, Fedora and Arch (checked in CI). It opens from a
  button on the plugin page and has one tab per output. Layouts follow aquasuite's, and
  changes apply on their own about 2 seconds after the last edit.
- **"Select LED mode" list** like aquasuite's for the D5 Next and LEAKSHIELD: each mode with its
  description and an animated LED preview.
- **D5 Next**:
  - master brightness in the settings window
  - Rotating rainbow's speed, colour range and direction; Swiping rainbow's colours, point
    speed, smoothness and size, colour change speed, colour range and direction
  - Rotating rainbow's speed and brightness following the water temperature
  - Attenuation (smoothing of rising and falling sensor values) for modes that follow a sensor
  - sensor modes following Flow, Pump Speed / Power and Fan Speed / Power, not just Water Temp
- **Farbwerk**:
  - Colour Preset and Rotating Colour Change Within Sector modes
  - refresh speed (1–20), controller source low-pass filter and optimised colours
  - the fading effect with its speed and brightness curve
  - `aquapx fw options` to set these from the CLI
- **Plugin page**: lighting set from the page (taking over from CoolerControl's setting for
  that output), the Farbwerk options, and a collapsible "All Settings" list.

### Not supported yet

**D5 Next**
- Settings (speed, colours, direction, ...) for effects other than Rotating and Swiping
  rainbow; the extra palette colours of multi-colour effects. They stay at aquasuite's
  settings.
- Software sensors as data sources, fed by the plugin from sensors you choose (CPU or GPU
  temperature, a cooling delta, ...). Until then, use the Blend modes.
- An on/off switch for the RGBpx LED strips (aquapx sets them to black instead).
- Sound effects and AMBIENTpx: they need audio or screen data from aquasuite on Windows, so
  they're CLI-only.

**LEAKSHIELD**
- Effect speed and direction, and the extra palette colours.
- A settings window tab in aquasuite's layout.

**High Flow Next**
- Choosing the effect (only the colour can be set).
- A settings window tab.

**Farbwerk**
- Choosing what feeds each software sensor (today sensor 1 is CPU and sensor 2 is GPU
  temperature).
- Single Colour and Off without the plugin running (they use a software sensor today; the
  Colour Preset mode could replace that).
- External controller source, Sound controlled and AMBIENTpx modes.

**Settings window and plugin**
- Native Wayland and the Plasma theme in the AppImage (it runs through XWayland today).
- Applying window changes immediately (today the plugin picks them up within 2 seconds).
- Coordination between the CLI and the plugin when both write to a device.
- Cooling delta needs the aquaero's ambient temperature, and CoolerControl currently doesn't
  show the aquaero after a kernel change to the d5next driver.

## Safety

Writes change only decoded lighting bytes of the config, so pump and fan settings are left
as they were. On the D5 Next, High Flow Next and LEAKSHIELD every write starts from a config
read whose CRC checks out. The Farbwerk may refuse that read; aquapx then starts from its copy
of the last config it wrote (`farbwerk-config.hex`), so changes made in aquasuite since then
are overwritten by the next aquapx write. If there's no copy yet (the first write on a new
install), it starts from a built-in config captured from one Farbwerk, so that write also gives
the other outputs that config's settings; the plugin log says when this happens. Set every
output once after installing.

## Licence

GPL-3.0 (derives from the OpenRGB-captured protocol and shares scaffolding with coolerlink).
