# LightKiller

Dark mode for the whole Windows PC, made for people who work at night.

Developed by **Sabbir**.

- **One switch** makes Windows, Chrome and Edge dark or light together.
- **Dark websites** in Chrome, Edge, Brave and Vivaldi without an extension. Photos keep their colours.
- **Your choice per profile**: in Chrome you pick the favorite profiles that go dark. All other profiles stay as they are. Edge has one switch.
- **Reopen Chrome** with one button when something changes. All windows and tabs come back.
- **Eye comfort**: brightness, warm light, greyscale and eye break reminders.
- **Schedule**: always, sunset to sunrise, or your own hours.
- **Overview** with dark hours for the last seven days. The record stays on the PC.
- English, with Bangla as an option.

Optional: a full-screen colour filter with six themes, and rules for single apps (experimental).

## Install

Download and run [`LightKiller-Setup.exe`](download/LightKiller-Setup.exe). No admin rights are needed. The file is not code signed, so Windows may show a SmartScreen warning. Remove it from Windows Settings > Apps.

Needs Windows 10 or 11 (64-bit) and the Microsoft Edge WebView2 Runtime, which Windows 11 includes.

### Choose your Chrome profiles

Open the Browsers page in LightKiller, press Add next to each profile that should be dark, then press Reopen Chrome.

## Shortcuts

| Keys | Action |
| --- | --- |
| Ctrl + Alt + D | On or off |
| Ctrl + Alt + Page Up / Page Down | Brighter or dimmer |
| Ctrl + Alt + I | Flip the colours of the current app and remember it |
| Ctrl + Alt + T | Next filter theme |

## Limits

- Firefox and Opera only darken sites that have their own dark mode.
- Browsers read their dark setting when they start, so changes in an open browser need it to reopen. Text in unfinished forms, running downloads and Incognito windows are lost then. A pause does not change websites for the same reason.
- Dark logos that are pictures can be hard to see, because the browser leaves larger pictures as they are.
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
| `browsers.go` | Finds browsers and profiles and changes their dark setting |
| `reopen_windows.go` | Closes a browser and brings it back with its tabs |
| `install_windows.go` | Install and uninstall |

`tests/reopen.ps1` checks dark profiles and reopening with the installed Chrome in a throwaway folder.

Fonts: Inter and Hind Siliguri, both under the SIL Open Font License (`ui/OFL-*.txt`).
