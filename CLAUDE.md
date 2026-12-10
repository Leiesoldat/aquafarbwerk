# CLAUDE.md — aquafarbwerk (aquapx)

Context for Claude Code. This project was started in the Claude app (Cowork) and continues here.

## What this is

- A CoolerControl plugin (plugin id `aquapx`) for Aqua Computer devices: D5 Next, LEAKSHIELD, Farbwerk.
- Repo: https://github.com/Leiesoldat/aquafarbwerk (my fork; formerly named aquafabwerk).
- End goal: in effect, port aquasuite to Linux (Aqua Computer won't make one). CoolerControl's curve controllers drive the lighting, so every device's sensors, brightness and lighting channels stay exposed in CoolerControl.
- Parts: the plugin, the `aquapx` CLI, and the settings window "Aquapx Settings" (Qt).

## Environment

- Host OS: Bazzite (immutable Fedora). GPU is AMD.
- Local clone: `~/opt/aquafarbwerk`.
- Builds and compiles happen in a **Fedora distrobox**, not on the host.
- The `aquapx` CLI is installed to `~/.local/bin`.
- Running aquasuite means a full reboot into Windows, so prefer `aquapx` CLI commands over changing settings in aquasuite.
- The aquaero is currently disabled in CoolerControl after a kernel change to the d5next driver.
- My D5 Next has only the RGBpx header, USB and power connected (nothing on its fan header).
- Farbwerk: an RGB accessory on RGB output 4; no temperature sensors plugged in.

## Rules

- **PRs go only to my fork (Leiesoldat/aquafarbwerk). Never open PRs on the upstream repo it was forked from.**
- `Leiesoldat/cc-plugins` is a reference copy of CoolerControl's cc-plugins. Changes there stay in my copy and are never pushed to the original repo.
- Use **American English** in plugin, settings window and docs text (color, gray, optimized), not the upstream plugin's British spelling.
- Keep the to-do list in `claude/todo.md` and update it whenever the list changes.
- I delete branches on the GitHub website, and I've published releases there because `gh` hasn't been signed in. Ask before pushing, tagging or releasing.

## Status (as of 2026-12-09)

- **v1.0.0 released** on 2026-12-06 (PR #9 merged). `test/qt-farbwerk` was deleted.
- **Current work branch: `test/release-1.1`.**
- D5 Next hardware testing is done.
- Distribution: a plugin + CLI tarball, plus the settings window as AppImages so Debian, Fedora and Arch users don't have to compile. The AppImage name stays fixed except for the version, so Gear Lever can update it.
- Settings window ships as **two AppImages: X11 (older Qt) and Wayland (newer Qt)**, as an A/B test. Download counts decide whether the Wayland one is kept.
- During development I run the distrobox-compiled Qt window, not the AppImage.

## Roadmap

### Release 1.1
- D5 Next: user-selectable software sensors (not hard-coded), an extra color wheel, Cooling Delta.
  - In my aquasuite, soft sensor 1 = Cooling Delta (ambient vs water), soft sensor 2 = GPU Core.
- RGB accessories on the D5 Next's RGB output.
- System Load options (colors etc.). For 1.0 it stays white when idle and orange when busy.
- System Status needs AMD GPU support.
- High Flow Next support (I don't own one yet).
- The plugin/CoolerControl backlog.

### Backlog / later
- Webview settings window (`test/popout-webview`): undecided whether it stays, since the Qt window is working well. Keep it in step with UI changes in case I test it.
- Sound effects and AMBIENTpx are disabled: their audio goes through a display device (VISION, or an aquaero with a display), and VISION isn't part of the plugin.
- 2.0: rename the plugin and add features beyond RGB.
