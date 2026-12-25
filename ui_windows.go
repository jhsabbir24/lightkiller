package main

import (
	"embed"
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/webviewloader"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

//go:embed ui
var uiFiles embed.FS

func webDataDir() string { return filepath.Join(os.Getenv("LOCALAPPDATA"), "LightKiller") }

func findUI() uintptr { return call("FindWindowW", ptr(utf16("webview")), ptr(utf16(uiTitle))) }

func openUI() {
	if h := findUI(); h != 0 {
		call("ShowWindow", h, 9)
		call("SetForegroundWindow", h)
		return
	}
	if p, err := os.Executable(); err == nil {
		exec.Command(p, "--settings").Start()
	}
}

func uiPage() string {
	page, _ := uiFiles.ReadFile("ui/index.html")
	s := string(page)
	for _, f := range []string{"bengali-400", "bengali-600", "latin-400", "latin-600"} {
		b, _ := uiFiles.ReadFile("ui/" + f + ".woff2")
		s = strings.ReplaceAll(s, f+".woff2", "data:font/woff2;base64,"+base64.StdEncoding.EncodeToString(b))
	}
	return s
}

type browserInfo struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Dark  bool   `json:"dark"`  // follows the main switch
	Now   bool   `json:"now"`   // has dark pages
	Waits bool   `json:"waits"` // must reopen before it matches the settings

	Profiles []profileInfo `json:"profiles"` // Chrome only
}

type profileInfo struct {
	Dir   string `json:"dir"`
	Name  string `json:"name"`
	Email string `json:"email"`
	Dark  bool   `json:"dark"`
	Now   bool   `json:"now"`
	Fav   bool   `json:"fav"`
}

var browserStates = newStateReader() // used by the window's own thread only

func listBrowsers(s Settings) []browserInfo {
	out := []browserInfo{}
	on := s.pagesOn(time.Now())
	for _, b := range darkBrowsers {
		state := browserStates.read(b)
		if len(state.profiles) == 0 {
			continue
		}
		info := browserInfo{ID: b.ID, Name: b.Name, Now: state.flag, Waits: b.waits(browserStates, s, on), Dark: !slices.Contains(s.Light, b.ID), Profiles: []profileInfo{}}
		for _, p := range state.profiles {
			at, now := place(b.ID, p.Dir), p.Dark || state.flag
			info.Now = info.Now || now
			if hasProfiles(b.ID) {
				info.Profiles = append(info.Profiles, profileInfo{p.Dir, p.Name, p.Email, !slices.Contains(s.Light, at), now, slices.Contains(s.Favorites, at)})
			}
		}
		out = append(out, info)
	}
	return out
}

func browserPath(exe string) string {
	for _, root := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
		k, err := registry.OpenKey(root, `Software\Microsoft\Windows\CurrentVersion\App Paths\`+exe, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		p, _, err := k.GetStringValue("")
		k.Close()
		if err == nil {
			return strings.Trim(p, `"`)
		}
	}
	return ""
}

func uiState() map[string]any {
	recent := []string{}
	if b, err := os.ReadFile(recentFile()); err == nil {
		json.Unmarshal(b, &recent)
	}
	st := engineStatus()
	s := loadSettings()
	return map[string]any{
		"settings": s, "pagesOn": s.pagesOn(time.Now()), "recent": recent, "browsers": listBrowsers(s), "version": version,
		"week": loadStats().week(time.Now()),
		"status": map[string]any{
			"alive": st != 0, "active": st&1 != 0, "paused": st&2 != 0, "failed": st&4 != 0,
			"look": st >> 4 & 7, "pauseLeft": st >> 8 & 0xfff,
		},
	}
}

func runUI() {
	runtime.LockOSThread()
	if h := findUI(); h != 0 {
		call("ShowWindow", h, 9)
		call("SetForegroundWindow", h)
		return
	}
	if v, err := webviewloader.GetInstalledVersion(); err != nil || v == "" {
		if messageBox(uiTitle, text(loadSettings().Lang, "needWebView"), windows.MB_YESNO|windows.MB_ICONWARNING) == 6 {
			shellOpen("https://developer.microsoft.com/microsoft-edge/webview2/", "")
		}
		return
	}
	dpi := call("GetDpiForSystem")
	if dpi == 0 {
		dpi = 96
	}
	scale := func(v uint) uint { return v * uint(dpi) / 96 }
	width, height := scale(1180), scale(820)
	var area rect // a large text size can make that more than the screen holds
	if call("SystemParametersInfoW", 48, 0, ptr(&area), 0) != 0 {
		width, height = min(width, uint(area.R-area.L)*96/100), min(height, uint(area.B-area.T)*96/100)
	}
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		DataPath: webDataDir(), AutoFocus: true,
		WindowOptions: webview2.WindowOptions{Title: uiTitle, Width: width, Height: height, Center: true, IconId: 1},
	})
	if w == nil {
		return
	}
	dark := uint32(1)
	dwmapi.NewProc("DwmSetWindowAttribute").Call(uintptr(w.Window()), 20, uintptr(unsafe.Pointer(&dark)), 4)
	w.SetSize(int(min(scale(640), width)), int(min(scale(520), height)), webview2.HintMin)
	w.Bind("getState", uiState)
	w.Bind("setSettings", func(patch json.RawMessage, via string) bool { return sendEngine(request{Set: patch, Via: via}) })
	w.Bind("setPlace", func(place string, dark bool) bool {
		return sendEngine(request{Cmd: "place", Place: place, Dark: dark, Via: "browsers page"})
	})
	w.Bind("setFavorite", func(place string, on bool) bool {
		return sendEngine(request{Cmd: "favorite", Place: place, Dark: on, Via: "browsers page"})
	})
	w.Bind("reopen", func(id string) bool { return sendEngine(request{Cmd: "reopen", Place: id}) })
	w.Bind("pauseFor", func(min int) bool { return sendEngine(request{Cmd: "pause", Min: min}) })
	w.Bind("openLog", func() {
		shellOpen("notepad.exe", `"`+filepath.Join(dataDir(), "log.txt")+`"`)
	})
	w.SetHtml(uiPage())
	w.Run()
}
