# LightKiller

Dark mode for the whole Windows PC, made for people who work at night.

- **One switch** turns on the Windows dark theme for the taskbar, Explorer and every app that supports it.
- **Dark websites** in Chrome, Edge, Brave and Vivaldi through the browser's own "Auto Dark Mode for Web Contents" setting. Photos and videos keep their colours, and no extension is needed.
- **Eye comfort**: brightness, warm light, greyscale and eye break reminders.
- **Schedule**: always, sunset to sunrise, or your own hours.
- **Overview** with dark hours for the last seven days. The record stays on the PC.
- English, with Bangla as an option.

Optional: a full-screen colour filter with six themes, and rules for single apps (experimental).

## Install

Download and run [`LightKiller-Setup.exe`](download/LightKiller-Setup.exe). No admin rights are needed. The file is not code signed, so Windows may show a SmartScreen warning. Remove it from Windows Settings > Apps.

Needs Windows 10 or 11 (64-bit) and the Microsoft Edge WebView2 Runtime, which Windows 11 includes.

## Shortcuts

| Keys | Action |
| --- | --- |
| Ctrl + Alt + D | On or off |
| Ctrl + Alt + Page Up / Page Down | Brighter or dimmer |
| Ctrl + Alt + I | Flip the colours of the current app and remember it |
| Ctrl + Alt + T | Next filter theme |

## Limits

- Firefox and Opera only darken sites that have their own dark mode.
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
| `browsers.go` | Browser dark page setting |
| `install_windows.go` | Install and uninstall |

Fonts: Inter and Hind Siliguri, both under the SIL Open Font License (`ui/OFL-*.txt`).
