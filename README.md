# LightKiller

Dark mode for the whole Windows PC, made for people who work at night.

Developed by **Sabbir**.

- **One switch** makes Windows, Chrome and Edge dark or light together, without closing anything.
- **Dark websites** in Chrome, Edge, Brave and Vivaldi through a small helper that the app controls. Photos keep their colours, and dark logos are lifted so they stay readable.
- **Your choice per browser**: Chrome and Edge each have their own switch, and in Chrome you pick the favorite profiles that go dark. All other profiles stay as they are.
- **Eye comfort**: brightness, warm light, greyscale and eye break reminders.
- **Schedule**: always, sunset to sunrise, or your own hours.
- **Overview** with dark hours for the last seven days. The record stays on the PC.
- English, with Bangla as an option.

Optional: a full-screen colour filter with six themes, and rules for single apps (experimental).

## Install

Download and run [`LightKiller-Setup.exe`](download/LightKiller-Setup.exe). No admin rights are needed. The file is not code signed, so Windows may show a SmartScreen warning. Remove it from Windows Settings > Apps.

Needs Windows 10 or 11 (64-bit) and the Microsoft Edge WebView2 Runtime, which Windows 11 includes.

### Add it to the browser (once)

Open the Browsers page in LightKiller, add a Chrome profile to Favorites (or press Add it for Edge) and follow the steps. Chrome keeps extensions per profile, so each favorite needs this once. They load the helper from `%LOCALAPPDATA%\Programs\LightKiller\Browser helper`. To keep one site light, press the LightKiller button in the browser toolbar.

## Shortcuts

| Keys | Action |
| --- | --- |
| Ctrl + Alt + D | On or off |
| Ctrl + Alt + Page Up / Page Down | Brighter or dimmer |
| Ctrl + Alt + I | Flip the colours of the current app and remember it |
| Ctrl + Alt + T | Next filter theme |

## Limits

- Firefox and Opera only darken sites that have their own dark mode.
- Chrome does not let any extension change its own pages (settings, new tab, web store).
- Apps without a dark mode stay light unless you give them a rule.

## Build

Needs Go and `go install github.com/tc-hib/go-winres@latest`. Works on Linux, macOS and Windows (with a shell).

```sh
./build.sh LightKiller-Setup.exe
```

| File | Purpose |
| --- | --- |
| `core.go` | Settings, colours, schedule and daily record, without Windows calls |
| `engine_windows.go` | Tray program that does the work |
| `ui_windows.go`, `ui/` | Settings window (WebView2) |
| `extension/` | Browser helper: Dark Reader's engine (MIT) and the logo repair in `logos.js` |
| `host_windows.go` | Connects the helper to the app |
| `browsers.go` | Finds browsers and undoes the setting that version 1.0 used |
| `install_windows.go` | Install and uninstall |

Fonts: Inter and Hind Siliguri, both under the SIL Open Font License (`ui/OFL-*.txt`).
