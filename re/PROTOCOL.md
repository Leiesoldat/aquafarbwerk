# Aquacomputer D5 Next — RGB protocol (reverse-engineered 2026-08-10)

Decoded from the 21 USB captures in OpenRGB issue #2111 (`captures/`) using `decode.py`,
cross-checked against a live read of this rig's D5 Next. **No open-source project controls
Aquacomputer RGB yet — this is new.**

## Device / transport
- **D5 Next**: USB `0c70:f00e`. Two interfaces:
  - **IF0** vendor-specific (WinUSB), EP 0x02 OUT / 0x81 IN — *not* used for these RGB effects.
  - **IF1 HID**, EP 0x83 IN — sensors (kernel `aquacomputer_d5next`) + **feature-report config**.
- RGB is set via **HID SET_REPORT (feature) on report `0x03`** — hidraw, like coolerlink.
  Setup: `bmRequestType=0x21 bRequest=0x09 wValue=0x0303 wIndex=0x0001 wLength=0x0329`.
- Config report `0x03` = **809 bytes** (0x329), read/write. **Read-modify-write**: it also holds
  pump/fan curves — only touch the fields below.
- After writing `0x03`, aquasuite sends a **save report `0x02`** (11 bytes, own CRC) to persist.

## CRC (verified on 4 captures)
- **CRC-16/USB**: poly 0x8005, init 0xFFFF, refin+refout true, xorout 0xFFFF.
- Covers report bytes **[1:807]** (after the report-ID byte, excluding the 2 CRC bytes).
- Stored **big-endian** at bytes **807–808**.

## Field map (report 0x03, byte offsets)
| Offset | Field | Notes |
|---|---|---|
| 0 | report ID | 0x03 |
| **237** (0x0ed) | master **brightness** | 0x00=off … 0xff=full |
| **239** (0x0ef) | on/off flag | 0x02 seen in "Off" capture |
| **663** (0x297) | **effect selector** | start of the 67-byte effect block [663:730), same layout and values as the LEAKSHIELD block at 577 (see below); 23 effects decoded 2026-11-27, table in `internal/aqua/d5next_effects.go` |
| 664 (+1) | control by data source | 0x40: first control (+7..10 range), 0x80: second (+13..16 range); see below |
| 665 (+2) | direction flags | 0x02 = reverse direction (Rotating rainbow) |
| 682–683 (+19..20) | effect speed | u16 BE, 0–100 (Rotating rainbow; aquasuite default 50) |
| 684–685 (+21..22) | color range | u16 BE, 0–100 (Rotating rainbow; default 100) |
| **706–707** (0x2c2) | **hue** (uint16 BE) | scale ≈ 1536/360°: red=0x0000, green=0x01ff(≈120°), blue=0x03ff(≈240°) |
| **708** (0x2c4) | **saturation** | 0xff=full color, 0x00=white |
| **709** (0x2c5) | **value** (brightness of this color) | 0xff=full |
| 807–808 (0x327) | CRC-16/USB | see above |

Color model = **HSV in one 4-byte record** `[hue16][sat][val]` at 706–709 (color slot 0 of the
effect block; same record shape as the LEAKSHIELD's). The master brightness at 237 is separate:
it dims everything (pump ring and RGBpx LEDs) on top of each color's own value. aquapx sets a
color by writing the record and leaves 237 to the brightness channel.

## Write procedure (as implemented and verified on hardware)
1. hidraw `GET_FEATURE(0x03)` → 809 bytes (live baseline); refuse to continue unless its CRC
   checks out.
2. Patch only the lighting bytes (effect block, brightness).
3. CRC-16/USB over [1:807] → big-endian @807–808.
4. hidraw `SET_FEATURE(0x03)`.
5. Save report `0x02` (11 bytes, constant `02 00 00 00 02 00 00 00 00 34 c6`; `34c6` =
   CRC-16/USB of [1:9]; the Farbwerk has its own, see its section). The D5 Next and High
   Flow Next take it as a **feature** report; the LEAKSHIELD and Farbwerk only as an **output**
   report (as aquasuite sends it to them). Each was verified on its own device. Leaving it out applies the change live without persisting it
   (aquapx does that for the System Load and Blend recolors).

## Open items
- Per-LED direct addressing (64 LEDs): these effect captures store a single HSV, not a per-LED
  array — direct/AMBIENTpx likely uses the vendor IF0 (EP 0x02). Out of scope.
- Effect settings for animated modes other than Rotating rainbow (see "D5 Next effect settings" below).

## Toolkit
- `decode.py` — pcapng + USBPcap parser, extracts host→device payloads.
- The 21 mode captures are attached to OpenRGB issue #2111; they aren't in this repo.
- Live baseline: `python3 -c "import hid;h=hid.device();h.open(0x0c70,0xf00e);print(bytes(h.get_feature_report(3,0x32a)).hex())"`

---

# High Flow Next (`0c70:f012`) — RGB (reverse-engineered live, 2026-08-11)

No captures exist for this device (OpenRGB #2111 is D5 Next only); decoded on hardware by
probing candidate fields and observing the LEDs.

- Config = **HID feature report `0x03`, 682 bytes**, same **CRC-16/USB over [1:680]**, big-endian
  at 680–681. Same read-modify-write + save-report(`0x02`) procedure as the D5 Next.
- Layout = **eight ~70-byte LED-group blocks** at offsets
  **98, 168, 238, 308, 378, 448, 518, 588**.
- Within each block, the **color window starts at +40** and holds **six 4-byte records**
  (stride 4): **`[hue uint16 BE][saturation][value]`**. Hue is on the same **1536/360°** scale as
  the D5 Next. (Do NOT walk this window at stride 2 guessing hues by value — that writes hues
  into the sat/val bytes.)
- **Saturation is required for white**: white is hue-less (sat 0). Writing hue alone renders
  "white" as hue 0 = RED.
- **Value (brightness) ratios must be kept**: the rotating spinner is rendered by brightness
  CONTRAST between records (dim background entries ~0x03-0x3c vs bright 0xff highlights).
  Flattening every record to one value makes the indicator a uniform block and the spinner
  vanishes. aquapx gives the brightest record the color's value and scales the others with it
  (scaling each record from its own current value compounded on every write).
- **Two color layers**: the six records of a block cover both the base/background color and
  the spinner palette, so all 48 (8 blocks × 6) are written. Writing only some gives e.g. a
  blue spinner over red LEDs. (An earlier decode read the window as 2-byte hues terminated by
  0xffff "markers" and found 51 slots; that wrote hues into the saturation and value bytes.)
- Hue, saturation and per-record brightness are decoded; effect-selection is not, so the device keeps
  running its onboard flow-indicator effect (speed tracks flow) in the chosen color.
- **Sensors are unaffected** by these writes (verified: flow, water temp, quality all sane after).
- Keep a baseline before experimenting: `aquapx hfn dump` (or the live read above with PID
  `0xf012`).

---

# LEAKSHIELD (`0c70:f014`) — RGB (reverse-engineered from captures, 2026-11-25)

Decoded from aquasuite USBPcap captures (Windows 11, aquasuite → LEAKSHIELD) by diffing
config writes that changed one color setting at a time: red→blue, green (pure and 135°),
brightness full→50%→full, pastel green (50% saturation).

- Config = **HID feature report `0x03`, 750 bytes** (0x2ee), IF1, same **CRC-16/USB over [1:748]**,
  big-endian at 748–749. Setup: `21 09 03 03 01 00 ee 02`.
- Same write + save-report procedure as the D5 Next / High Flow Next. aquasuite sends report `0x03`
  then the save report `0x02` as an **OUTPUT report** (`21 09 02 02 01 00 0b 00`, wValue 0x0202 —
  *not* a feature report), which was **byte-identical in every capture**:
  `02 00 00 00 02 00 00 00 00 34 c6` (`34c6` = CRC-16/USB of bytes [1:9]) — safe to send as a constant.
- Every write in the captures was accepted (status 0) and every CRC validated.

| Offset | Field | Notes |
|---|---|---|
| 0 | report ID | 0x03 |
| **620–621** (0x26c) | **hue** (uint16 BE) | same **1536/360°** scale: red=0x0000, green=0x01ff (120°), blue=0x03ff (240°); 0x023f = 135° |
| **622** (0x26e) | **saturation** | 0xff=full color, 0x7f=pastel (50%); 0x00=white (inferred) |
| **623** (0x26f) | **brightness** (value) | 0xff=full, 0x7f=50% |
| 748–749 (0x2ec) | CRC-16/USB | over [1:748] |

- Color model = **HSV in one contiguous 4-byte record** `[hue16][sat][val]` — same record shape as
  the High Flow Next color window, but a single color and brightness is per-color (not a separate
  master byte like the D5 Next @237).
- No other bytes changed across any color/brightness/saturation capture.
- Live `GET_FEATURE(0x03)` **verified on hardware** (2026-11-26): returns the same 750-byte layout
  with a valid CRC, so read-modify-write works as on the other devices.

## LEAKSHIELD effects (decoded 2026-11-26)

**Effect settings (decoded 2026-12-04)**: an aquasuite capture of Rotating rainbow on the
LEAKSHIELD, changing each setting in turn, shows its block [577:644] has the D5 Next's effect
block layout byte for byte (see "D5 Next effect settings"): speed +19..20, color range
+21..22, reverse direction 0x02 at +2, data source +3..4 (Pressure 0x0000, aquasuite's
default; Pump Speed 0x0004) with its range 0–1000 mbar written to +7..10 and +13..16,
attenuation rising +5 / falling +6, speed / brightness by data source 0x40 / 0x80 at +1.
aquapx applies the D5 Next's effect definitions to it (`Leakshield.SetEffectParams`).

**Color gradient (LEAKSHIELD only, decoded 2026-12-04)** uses Bar graph's layout: colors in
slots 2–5 (+51, +55, +59, +63), the first at the bar's start and one at each limit; the
number of limits (colors − 1) at +25..26; the limits at +27.. (u16, in the data source's
units); the bar's ends at +19..20 / +21..22 (0–1000 by default, also with no data source);
rotation +23..24 (0–100); reverse direction 0x08 and reverse rotation 0x10 at +2 (0x07 set by
default). The data source is optional and can control the rotation (0x40 at +1, range
+7..10). aquasuite allows up to 3 limits (4 colors).

**Strips and brightness (decoded 2026-12-04)**, aquasuite's bar under the LEAKSHIELD's effect:
Strips is bit 0x02 of byte **573** (set = off, as on the D5 Next; confirmed on hardware: the
capture's 0x06 → 0x04 was turning it on), the brightness byte
**571**, 0x00–0xff for 0–100 % (0xff → 0xb3 → 0x59 → 0x1b → 0x00 in the capture).

From one aquasuite capture stepping through every effect in order (base color red). Only
**[577:644]** changes between effects; every write's CRC validated.

- **Effect selector = byte 577 (0x241)**, with the **same values as the D5 Next** (@663). Color
  gradient (0x21) is LEAKSHIELD-only; Color switch and Bar graph exist on the D5 Next too.
- 579 = effect sub-parameter (0x04 color change, 0x06 blinking/bar graph, 0x07 color gradient,
  else 0x00). 586–619 = per-effect parameters (speed/timing; not individually decoded).
- From **620**: a list of 4-byte HSV **color slots** `[hue16 BE][sat][val]` (slot *k* at 620+4*k*).
  Single color uses slot 0 (= the static color record above). Several effects start with a
  dim background record (`00 00 00 0f`) in slot 0 and put the foreground color in slot 1.
- aquasuite rewrites the whole [577:644] block on every effect change, so aquapx replays each
  effect's captured block and writes the base color into its primary slot.

| aquasuite name | aquapx mode | Selector @577 | Base-color slot |
|---|---|---|---|
| Rotating rainbow | `rainbow` | 0x03 | — (self-colored) |
| Swiping rainbow | `swipingrainbow` | 0x13 | — |
| Single color | `static` | 0x01 | 0 |
| Breathing | `breathing` | 0x02 | 0 |
| Color shift | `colorshift` | 0x0c | 0 |
| Color change | `colorchange` | 0x05 | 0 (+ 2 more palette colors) |
| Blinking | `blinking` | 0x04 | 1 |
| Color sequence | `colorsequence` | 0x0b | 0 (+ 1 more) |
| Sequence | `sequence` | 0x07 | 1 (+ 1 more) |
| Scanner | `scanner` | 0x08 | 1 (+ 1 more) |
| Laser | `laser` | 0x09 | 1 (+ 1 more) |
| Wave | `wave` | 0x0a | 1 |
| Flame | `flame` | 0x0e | — (3 flame colors) |
| **Color switch** | `colorswitch` | **0x12** | — (6-color palette) |
| **Bar graph** | `bargraph` | **0x0d** | — (5-color palette; source/range params at 579+) |
| **Color gradient** | `colorgradient` | **0x21** | — (gradient stops) |

- The parameter fields (speed, direction, ...) and the extra palette colors follow the D5
  Next's effect definitions, since the block layouts match (see "Effect settings (decoded
  2026-12-04)" above); the data source and range are in the next section.

## Data-source (sensor-controlled) effects (decoded 2026-11-28)

Six aquasuite captures (`internal/aqua/testdata/datasource_writes.txt`). The D5 Next pump
block (663), RGBpx block (243) and LEAKSHIELD block (577) share one layout; offsets are
relative to the block start:

| Offset | Field |
|---|---|
| +1 | flags: 0x40 = brightness follows the source (Bar graph: rotation), 0x80 = saturation follows it |
| +3..4 | data source ID, u16 BE (0xffff = none). D5 Next water temp 0x0000; LEAKSHIELD pressure 0x0000, pump speed 0x0004 |
| +7..10 | range from / to, u16 BE, whole units of the source (°C, rpm, mbar) |
| +13..16 | second copy of the range (aquasuite always writes both) |
| +20 | Color switch: number of limits L; its L+1 colors are slots 0..L |
| +26 | Color gradient: number of limits L (default 3); its L+1 colors are slots 2..2+L |

aquasuite writes the source's default range whenever a source is chosen: water 20–70 °C,
pump speed 0–2500 rpm, pressure 0–1000 mbar. A LEAKSHIELD's pressure normally sits near
10 mbar, far below that default, so set a narrower range. None of these devices received
software-sensor values (CPU/GPU) in any capture, so only their own sensors are offered.

## Concurrency (learned the hard way)

hidapi handles are **not safe for concurrent feature-report access**. Two goroutines doing
overlapping `GET_FEATURE` on one handle made both devices return `EPIPE` ("Broken pipe") and
stay wedged (sensors kept working via the kernel driver, but every feature report failed) until
a **USBDEVFS_RESET + ~25s settle** cleared it. aquapx serializes whole read-modify-write cycles
behind a per-device mutex, and the plugin runs a single status loop for all its devices. The
mutex only covers one process: the CLI and the plugin don't coordinate, so avoid running CLI
commands that write to a device in rapid succession while the plugin is also writing to it.

## D5 Next effects (decoded 2026-11-27)

One aquasuite capture stepping through all 23 D5 Next effects (base color red, every CRC
valid). Only **[663:730]** changes between effects. The block has the same layout as the
LEAKSHIELD's [577:644]: selector, sub-parameter at +2, parameters, then 4-byte HSV color slots
from +43 (= 706, the hue field). The 15 effects both devices share are byte-identical.

D5 Next-only selectors: Rain `0x0f`, Snowfall `0x10`, Stardust `0x11` (dim background in slot 0,
drop/flake color in slot 1), Sound flash `0x14`, Sound bars `0x15`, Sound slider `0x16`,
Sound shift `0x17`, AMBIENTpx `0x18`. The sound effects and AMBIENTpx animate from data
aquasuite streams from the PC, which isn't decoded yet.

## D5 Next RGBpx LED output (decoded 2026-11-27)

A second capture stepped through the same 23 effects on the RGB output header (LED strip), with
the pump ring left on AMBIENTpx. Only **[243:310]** changes, and every write's CRC is valid. It's
a second 67-byte effect block with the same layout and values as the pump's [663:730]. All 23
blocks are identical except Sound bars byte +4: 0x0e on the strip, 0x14 on the pump, probably
the bar length. Nothing else changed, so no strip-specific brightness, on/off or LED-count byte
was seen. The master brightness (237), just before the strip block, dims both the pump ring and the
RGBpx LEDs (verified on hardware 2026-11-27). Whether the on/off flag (239) also covers the
RGBpx LEDs is untested.

## Farbwerk (original, 0c70:f00a) (decoded 2026-11-27)

Five aquasuite captures, all changes on RGB output 4, 28 config writes, every CRC valid.
Four more on 2026-11-30 (refresh speed 10/15/20, low-pass filter 5/10/16, optimized colors
on/off, brightness) confirm +2/+41, +3, +21..22 and the color value below: 14 writes, every
CRC valid. The mode names come from aquasuite's mode list, whose order matches the values.
Two more: refresh speed stepped 1→20 (20 writes) and the fading curve's six points then
effect speed 1→20 (27 writes), every CRC valid. And Color preset → Rotating color change →
within sector: only the mode byte changes (0x88 → 0x8a → 0x8b, fading bit kept). In aquasuite,
Color preset uses color 1 (pulsed by the fading effect, with its speed and curve); within
sector rotates through the hues from color 1 to color 2; both rotating modes show refresh
speed and optimized colors, not the fading options.

- Config: feature report `0x03`, 237 bytes, CRC-16/USB over [1:235] big-endian at 235. Save:
  output report `02 00 00 00 03 00 00 00 00 f4 fb`.
- Four 48-byte output blocks at 18, 66, 114, 162:

| Offset | Field |
|---|---|
| +0 | mode (low 7 bits), in aquasuite's list order: 0x00–0x03 sensor 1–4, 0x04–0x07 software sensor 1–4, 0x08 color preset, 0x09 external controller source (aquabus, Bluetooth, USB), 0x0a rotating color change, 0x0b rotating color change within sector, 0x0c sound controlled, 0x0d AMBIENTpx; bit 7 = fading effect |
| +1 | fading effect speed: 176 − 8 × UI step (1–20 = 168…16, step 8); aquasuite's default 0x32 (50) isn't a step |
| +2 | refresh speed, with +41. UI 1–20 = +2 100 80 60 50 40 35 30 25 20 14 12 10 8 6 5 4 3 2 1 0, +41 8 (steps 1–11) 7 6 4 3 3 2 0 0 0 |
| +3 | controller source low-pass filter, the value aquasuite shows (5, 10, 16 captured) |
| +4..5 / +6..7 | gradient from / to, °C × 100, u16 BE |
| +8..13 / +14..19 | color 1 / color 2: hue, sat, val, each u16 BE on 0–4095 (val = the brightness slider, for the selected color only) |
| +21..22 | "optimized colors": 0x6487 on, 0xffff off |
| +23 | strip type: 0 = 12V Green/Red/Blue, 1 = 12V Blue/Red/Green |
| +24..25 | 0x0000 in earlier captures, 0x01f0 in the fading capture (changed before it; unknown) |
| +26..37 | fading effect brightness curve: 6 points, u16 BE 0–4095 (0–100 %); the graph's two ends are fixed at 0 % and not stored |

- Software sensors: output report `0x04`, 15 bytes, once a second:
  `04 [t1..t4] [s1..s4 u16 BE] [CRC-16/USB over 1..12]`, t = 0x06 set / 0x00 unset,
  s = °C × 100, 0x7fff = unset.

## D5 Next effect settings (decoded 2026-11-30)

An aquasuite capture of Rotating rainbow's settings on the pump ring (26 writes, every CRC
valid, only the effect block [663:730) changing; `internal/aqua/testdata/d5_rainbow_params.txt`):

| Block offset | Field |
|---|---|
| +1 | 0x40 = control speed by data source, 0x80 = control brightness by data source |
| +2 | 0x02 = reverse direction |
| +3..4 | data source (0x0000 = water temperature) |
| +5 / +6 | Attenuation ("filtering of fluctuating values"): rising / falling values, 1–100 (defaults 10 / 15 in every effect block but Sound bars) |
| +7..10 | speed-by-source range: from / to, u16 BE, °C (0 % / 100 % speed) |
| +13..16 | brightness-by-source range, same format |
| +19..20 | speed, u16 BE 0–100 (shown in aquasuite only while not by data source) |
| +21..22 | color range, u16 BE 0–100 |

The capture showed the two ranges are separate: each belongs to one of the two switches. For
Single color the switches are brightness and saturation, for Bar graph the first is rotation.
Attenuation came from a second capture stepping its two sliders (20 writes, every CRC valid,
`internal/aqua/testdata/d5_attenuation.txt`). The RGBpx LED's block has the same layout; its
settings are untested.

### D5 Next data sources (decoded 2026-11-30)

A capture choosing each data source in turn (14 writes, every CRC valid,
`internal/aqua/testdata/d5_datasources.txt`) gives the source IDs at block +3..4 and the range
aquasuite sets when one is chosen (+7..10 and +13..16):

| ID | Source | Default range |
|---|---|---|
| 0x0000 | Water Temp. | 20–70 °C |
| 0x0001 | Flow | 0–300 l/h |
| 0x0002–0x0009 | Software sensors 1–8 (filled by aquasuite from the PC) | kept (°C) or 0–1000 |
| 0x000a | Fan (rpm, the fan header) | 0–2500 |
| 0x000b | Fan (%) | 0–100 |
| 0x000c | Pump (rpm) | 0–2500 |
| 0x000d | Pump (%) | 0–100 |

### Swiping rainbow settings (decoded 2026-11-30)

A capture of Swiping rainbow's settings on the pump ring (51 writes, every CRC valid, only the
effect block changing; `internal/aqua/testdata/d5_swiping_params.txt`). The sliders are u16 BE
from +19 on in aquasuite's order, as for Rotating rainbow, but the reverse flag is another bit:

| Block offset | Field | Default |
|---|---|---|
| +2 | 0x01 = reverse direction (Rotating rainbow uses 0x02) | off |
| +19..20 | point speed, 1–100 | 35 |
| +21..22 | point smoothness, 1–100 | 10 |
| +23..24 | point size, 1–100 | 5 |
| +25..26 | color change speed, 1–100 | 90 |
| +27..28 | color range, 1–100 | 25 |
| +43..46 | point color (color slot 0, HSV) | white |
| +47..50 | strip color (color slot 1, HSV) | yellow |

So the sliders' meaning is per effect; `EffectDefs` in `internal/aqua/d5next_effects.go` holds
each decoded effect's.

Single color has the same two data-source switches (aquasuite: "Control brightness by data
source" and "Control saturation by data source", independent, each with its own range) and
Attenuation, and no sliders. aquapx's sensor modes ("Water Temp: Brightness", ...) set one
switch each; the effect settings can set both.

Breathing (from a screenshot, not a capture): Speed, Intensity, Delay max. brightness and Delay
min. brightness are the u16 slots at +19, +21, +23 and +25; the screenshot's slider positions
match the captured block's values there (60, 80, 5, 20).

Color shift (from a screenshot): Speed, Color range and Total area at +19, +21 and +23 (the
captured block has 30, 50, 25, matching the screenshot); data-source switches speed and
brightness. Reverse direction is +2 0x02 (a capture switching it on, then off), as Rotating
rainbow's; Swiping rainbow's is 0x01, so each effect's needs a capture.

### Color change settings (decoded 2026-11-30)

A capture of Color change on the pump ring (14 writes, every CRC valid,
`internal/aqua/testdata/d5_colorchange_params.txt`):

| Block offset | Field | Default |
|---|---|---|
| +2 | 0x04 = Fade, 0x08 = Random color, 0x10 = Slide colors | Fade on |
| +19..20 | speed, 1–100 | 40 |
| +21..22 | number of colors in the list (slots 0..n−1; later slots keep old colors) | 2 |
| +43.. | the color list, one HSV slot each (room for 6) | red, yellow |

Choosing a data source without switching a control on still stores the source (+3..4) and its
default range in both ranges.

### Blinking settings (decoded 2026-11-30)

A capture of Blinking on the pump ring (28 writes, every CRC valid,
`internal/aqua/testdata/d5_blinking_params.txt`):

| Block offset | Field | Default |
|---|---|---|
| +1 | 0x40 / 0x80: speed / brightness by data source | off |
| +2 | 0x02 Fade in, 0x04 Fade out, 0x08 Random color, 0x10 Slide colors | Fade in, Fade out |
| +19..20 | speed, 1–100 | 40 |
| +21..22 | number of colors in the list | 1 |
| +43..46 | background color (slot 0) | #0f0f0f |
| +47.. | the color list from slot 1 (room for 5) | red |

Removing the data source sets +3..4 to 0xffff and both ranges to 0–1000.

### Color sequence settings (decoded 2026-11-30)

A capture of Color sequence on the pump ring (21 writes, every CRC valid,
`internal/aqua/testdata/d5_colorsequence_params.txt`):

| Block offset | Field | Default |
|---|---|---|
| +1 | 0x40 / 0x80: speed / brightness by data source | off |
| +2 | 0x02 reverse direction, 0x08 Random color | off |
| +19..20 | speed, 1–100 | 30 |
| +21..22 | smoothness, 0–100 | 40 |
| +23..24 | unknown, always 1 | 1 |
| +25..26 | number of colors in the list | 2 |
| +27..28 | color change speed, 1–100 | 80 |
| +43.. | the color list from slot 0 (room for 6) | red, yellow |

Removing a color only lowers the count; the dropped slot keeps its color.

### Sequence settings (decoded 2026-11-30)

A capture of Sequence on the pump ring (29 writes, every CRC valid,
`internal/aqua/testdata/d5_sequence_params.txt`):

| Block offset | Field | Default |
|---|---|---|
| +1 | 0x40 / 0x80: speed / brightness by data source | off |
| +2 | 0x02 reverse direction, 0x04 Fade, 0x08 Random color | off |
| +19..20 | speed, 1–100 | 25 |
| +21..22 | smoothness, 0–100 | 30 |
| +23..24 | number of colors in the list | 2 |
| +25..26 | delay after sequence, 1–100 | 10 |
| +27..28 | delay before sequence, 1–100 | 5 |
| +43..46 | background color (slot 0) | #0f0f0f |
| +47.. | the color list from slot 1 (room for 5) | red, blue |

### Scanner settings (decoded 2026-11-30)

A capture of Scanner on the pump ring (26 writes, every CRC valid,
`internal/aqua/testdata/d5_scanner_params.txt`). Scanner has two fixed colors, not a list:

| Block offset | Field | Default |
|---|---|---|
| +1 | 0x40 / 0x80: speed / brightness by data source | off |
| +2 | 0x02 reverse direction, 0x08 Random color, 0x20 Color mode 2, 0x40 Color change, 0x80 Circular | off |
| +3..4 | data source; 0xffff with ranges 0–1000 when aquasuite removes it | water |
| +19..20 | speed, 0–100 | 25 |
| +21..22 | smoothness, 0–100 | 40 |
| +23..24 | width, 1–100 | 20 |
| +43..46 | background color (slot 0) | #0f0f0f |
| +47..50, +51..54 | colors 1 and 2 (slots 1, 2) | red, green |

### Laser settings (decoded 2026-11-30)

A capture of Laser on the pump ring (27 writes, `internal/aqua/testdata/d5_laser_params.txt`)
shows the same fields as Scanner at the same offsets; only the default colors differ (green
and blue).

### Wave settings (decoded 2026-11-30)

A capture of Wave on the pump ring (28 writes, every CRC valid,
`internal/aqua/testdata/d5_wave_params.txt`):

| Block offset | Field | Default |
|---|---|---|
| +1 | 0x40 / 0x80: speed / brightness by data source | off |
| +2 | 0x02 reverse direction, 0x08 Random color, 0x80 Circular | off |
| +19..20 | speed, 0–100 | 25 |
| +21..22 | smoothness, 0–100 | 40 |
| +23..24 | width, 1–100 | 20 |
| +25..26 | number of colors in the list | 1 |
| +43..46 | background color (slot 0) | #0f0f0f |
| +47.. | the color list from slot 1 (room for 5) | red |

### Flame settings (decoded 2026-11-30)

A capture of Flame on the pump ring (7 writes, every CRC valid,
`internal/aqua/testdata/d5_flame_params.txt`). Flame has no switches and one data-source
control (intensity):

| Block offset | Field | Default |
|---|---|---|
| +1 | 0x40: intensity by data source, range at +7..10 (confirmed by a second capture) | off |
| +19..20 | intensity, 1–100 | 50 |
| +43..46 | background color (slot 0) | hue 200, sat 200, value 25 |
| +47..50, +51..54 | colors 1 and 2 (slots 1, 2) | #967500, #ff7800 |

aquasuite picks colors in HSV; some (its default background, and both colors in the
capture) have no exact RGB equivalent, so aquapx writes the nearest.

### Rain settings (decoded 2026-11-30)

A capture of Rain on the pump ring (35 writes, every CRC valid,
`internal/aqua/testdata/d5_rain_params.txt`):

| Block offset | Field | Default |
|---|---|---|
| +1 | 0x40 / 0x80: speed / brightness by data source | off |
| +2 | 0x02 reverse direction, 0x08 Random color, 0x10 Snow | off |
| +19..20 | drop speed, 1–100 | 40 |
| +21..22 | drop items, 1–4 | 4 |
| +23..24 | drop size, 1–100 | 25 |
| +25..26 | drop smoothness, 1–100 | 30 |
| +43..46 | background color (slot 0) | value 1 (#010101) |
| +47..50 | drop color (slot 1) | white (stored with hue 120) |

### Snowfall settings (decoded 2026-11-30)

A capture of Snowfall on the pump ring (34 writes, `internal/aqua/testdata/d5_snowfall_params.txt`)
shows Rain's fields at the same offsets. Defaults differ: drop speed 50, 3 items, size 10,
smoothness 15, and Snow (+2 0x10) on.

### Stardust settings (decoded 2026-11-30)

A capture of Stardust on the pump ring (27 writes, `internal/aqua/testdata/d5_stardust_params.txt`)
shows Rain's fields at the same offsets, with defaults drop speed 25, 3 items, size 60,
smoothness 15 and Snow off.

aquasuite's color picker keeps its own hue/saturation and shows a rounded hex: the pink it
displayed as #EF93FF was written as hue 1240, saturation 107, where #EF93FF converts to hue 1242,
saturation 108. A color copied from aquasuite's hex field therefore lands within a couple of
steps of what aquasuite wrote, which isn't visible.

### Color switch settings (decoded 2026-11-30)

A capture of Color switch on the pump ring (30 writes, every CRC valid,
`internal/aqua/testdata/d5_colorswitch_params.txt`). The data source's value picks one of up to
six colors, separated by up to five limits:

| Block offset | Field | Default |
|---|---|---|
| +1 | 0x40: brightness by data source, range at +7..10 (its only data-source switch) | off |
| +2 | 0x40 Blink, 0x01 Fade | off |
| +3..4 | data source | water |
| +5 / +6 | Attenuation rising / falling (1–100) | 10 / 15 |
| +19..20 | number of limits, 1–5 (the colors are one more) | 1 |
| +21..22 | the bar's start (editable in aquasuite) | 0 |
| +23.. | the limits, u16, ascending | 25 |
| +33..34 | the bar's end (editable in aquasuite) | 100 |
| +43.. | the colors from slot 0 | red, yellow (hue 255) |

Adding a limit in aquasuite splits the first segment: the limits shift up a slot (the new first
one is half the old first) and the first color is duplicated. Removing one only lowers the
count. aquapx writes the whole list of colors and limits, so it doesn't copy that behavior.
The limits and the bar's ends are in the data source's units (confirmed in aquasuite, which
shows them with the source's unit). A second capture (`d5_colorswitch_range.txt`, Pump RPM) moved
the bar's end from 100 to 5000 at +33; its start was 50 at +21, and aquasuite moved the first
limit (25) up onto it, as limits can't lie off the bar.

### Bar graph settings (decoded 2026-11-30)

A capture of Bar graph on the pump ring (39 writes, every CRC valid,
`internal/aqua/testdata/d5_bargraph_params.txt`). Like Color switch, the colors are chosen by
range, here along a bar the source's value fills:

| Block offset | Field | Default |
|---|---|---|
| +1 | 0x40: rotation by data source, range at +7..10 (its only data-source switch); 0x01 / 0x02 / 0x04: Blink for ranges 2 / 3 / 4 (`d5_bargraph_blink.txt`) | off |
| +2 | 0x04 Show bar, 0x02 Show ranges, 0x01 Fade ranges, 0x20 Show peak value, 0x10 Reverse rotation, 0x08 reverse direction, 0x80 range 1's Blink (confirmed one switch at a time, `d5_bargraph_switches.txt`) | 0x06 |
| +3..4 | data source (always used; choosing another resets the ranges at +7..16 to its default) | water |
| +19..20 / +21..22 | the bar's start / end, in the source's units | 0 / 100 |
| +23..24 | rotation, 0–100 | 0 |
| +25..26 | number of limits, 1–3 | 1 |
| +27.. | the limits, ascending | 50 |
| +33..34 | peak hold time, 0–100 (shown under Show peak value) | 0 |
| +43..46 | background (slot 0) | #050505 |
| +47..50 | peak color (slot 1) | white |
| +51.. | the range colors from slot 2 (2–4) | red, yellow (hue 255) |

Adding a limit in aquasuite puts it halfway between the last limit and the bar's end, with the
last color copied; removing one drops that limit and its color, shifting the rest down.

### Sound bars settings (decoded 2026-11-30)

A capture of Sound bars on the pump ring (29 writes, every CRC valid,
`internal/aqua/testdata/d5_soundbars_params.txt`) shows Bar graph's layout without rotation,
data-source switches or per-range Blink: the bar at +19 / +21, the number of limits at +25 and
the limits from +27, Peak hold time at +33 (default 5), the background, peak color and range
colors in slots 0, 1 and 2.., Attenuation at +5 / +6, and the same +2 switches (0x08 reverse
direction, 0x04 Show bar, 0x02 Show ranges, 0x01 Fade ranges, 0x20 Show peak value).

+3..4 is the source, "Volume L+R": 0x0014 on the pump ring and 0x000e on the RGBpx header
(the byte that differed between the two blocks). No audio data was sent during the capture,
only the usual 19-byte apply report after each write, so how aquasuite streams the level is
still unknown; until it is, Sound bars stays CLI-only.

### Strips switch (decoded 2026-11-30)

aquasuite's Strips switch, under the effect panel on the RGBpx page, is config byte 239: 0x02
off, 0x00 on (`D5_RGBpx_Strips_On-Off` capture: the only change besides the CRC). It's the
flag aquapx already used for the pump ring's "off", but it isn't the ring's alone: per the
user, it turns off both the pump ring and the RGBpx header, and the RGBpx header then shows a
fallback color (gray on the user's system, after a long session without a power cycle; not
in the config captures, so possibly the header's own default; to recheck after a power cycle). Not yet wired to the settings window's Strips switch (which shows black on
the RGBpx header).

Rechecked 2026-12-02 with Rotating rainbow on the RGBpx header, capturing aquasuite (Windows)
and aquapx (Linux, usbmon) doing the same steps: Strips off / on, brightness 100 % → 50 % →
100 %. Both write exactly the same config changes and nothing else: Strips is 239 (`00`/`02`),
brightness is 237 (`ff` → `80` → `ff`), each followed by the usual save report
`02000000020000000034c6`. The RGBpx header's gray-blue (it shows with Strips off, and shows
through as the brightness goes down) therefore isn't a missing write: it comes from the
D5 Next or from what's connected to the header.

After a reset of the D5 Next in aquasuite the gray-blue was gone: with Strips off the RGBpx
header went dark (`D5_Next_-_RGBpx_Off_Linux` capture; aquapx's Strips writes again changed
only 239). Comparing the config aquapx read before and after the reset:

- **241: `01` → `00`**, two bytes after the on/off flag and just before the RGBpx effect block
  (243). It was `00` in the earliest aquasuite captures (2026-11-26) and `01` from the
  2026-11-28 ones on; aquapx never writes it (only 237, 239 and the effect blocks). The most
  likely cause of the fallback; unconfirmed (would need 241 set back to `01` on purpose).
- 24 (`10` → `00`), 34 (`08` → `06`), 801 (`00` → `04`): unknown.
- 311–640: aquasuite's defaults for the pump and fan control (curves, controllers): not
  lighting.
- 671–673 and 677–679: the pump ring's two data-source ranges back to 0–100 (from 20–70).

### D5 Next software sensors (decoded 2026-12-02)

aquasuite feeds the D5 Next's software sensors with a bulk OUT transfer on endpoint 2, about
once a second (`D5_Next_-_RGBpx_Not_Off_Aquasuite` capture, 31 packets), 27 bytes:

`04 [s1..s8 u16 BE] [t1..t8] [CRC-16/USB over 1..24, BE]`

- s = °C × 100, `0x7fff` = no value (aquasuite shows "- - -")
- t = `0x03` for a sensor that has a value, `0x00` otherwise

In the capture, sensor 1 (the user's "Cooling Delta") went 0.98–1.17 °C and sensor 2 ("GPU
Core") 22–23 °C; sensors 3–8 were unset. The Farbwerk's report `0x04` is the same idea with 4
sensors (flags first). With this, aquapx can feed the D5 Next's software sensors 1–8, and they
can become selectable data sources (todo: Selectable software sensors).

This is the vendor interface (IF0), not the HID one, so aquapx sends it through usbfs: claim
interface 0, one bulk transfer to EP 0x02, release (`aqua.D5SetSoftwareSensors`, CLI
`aquapx d5 softsensor`). The kernel's `aquacomputer_d5next` driver shows the sensors back,
read-only, as hwmon `temp2`..`temp9` ("Virtual sensor 1..8"); unset ones have no reading.
Checked on hardware 2026-12-07: a value sent once reads back through the driver and is kept
for about 15 seconds, then the sensor goes back to unset, so it has to be resent (aquasuite
sends once a second).

### Farbwerk solid colors (2026-12-01)

aquapx's "static" and "off" for a Farbwerk output now use aquasuite's Color preset mode (0x08)
with color 1 (black for off), keeping the output's fading bit: with the fading effect on,
Color preset pulses its brightness along the fading curve, as in aquasuite. Before, a solid
color was software sensor 4's temperature mode with both gradient colors equal, which only
worked while aquapx kept feeding sensor 4.
