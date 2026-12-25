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
	ID     string `json:"id"`
	Name   string `json:"name"`
	Linked bool   `json:"linked"` // the helper extension is connected
	Dark   bool   `json:"dark"`   // follows the main switch
	Own    bool   `json:"own"`    // its own dark setting is still on, for every profile

	Profiles []profileInfo `json:"profiles"` // Chrome only
}

type profileInfo struct {
	Dir    string `json:"dir"`
	Name   string `json:"name"`
	Email  string `json:"email"`
	Added  bool   `json:"added"`
	Linked bool   `json:"linked"`
	Dark   bool   `json:"dark"`
	Fav    bool   `json:"fav"`
}

var browserStates = stateReader{} // used by the window's own thread only

func listBrowsers(s Settings) []browserInfo {
	out := []browserInfo{}
	for _, b := range darkBrowsers {
		if _, err := os.Stat(b.stateFile()); err != nil {
			continue
		}
		info := browserInfo{ID: b.ID, Name: b.Name, Linked: helperRunning(b.ID), Dark: !slices.Contains(s.Light, b.ID), Profiles: []profileInfo{}}
		state := browserStates.read(b)
		info.Own = state.dark
		if !hasProfiles(b.ID) {
			out = append(out, info)
			continue
		}
		for _, p := range state.profiles {
			linked := helperRunning(place(b.ID, p.Dir))
			info.Profiles = append(info.Profiles, profileInfo{p.Dir, p.Name, p.Email, p.Added || linked, linked, !slices.Contains(s.Light, place(b.ID, p.Dir)), slices.Contains(s.Favorites, place(b.ID, p.Dir))})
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

// openProfile shows a window of that profile, so the helper can be added there.
func openProfile(id, dir string) bool {
	for _, b := range darkBrowsers {
		if b.ID != id || !slices.ContainsFunc(browserStates.read(b).profiles, func(p Profile) bool { return p.Dir == dir }) {
			continue
		}
		if p := browserPath(b.Exe); p != "" {
			return exec.Command(p, "--profile-directory="+dir, "--new-window").Start() == nil
		}
	}
	return false
}

func uiState() map[string]any {
	recent := []string{}
	if b, err := os.ReadFile(recentFile()); err == nil {
		json.Unmarshal(b, &recent)
	}
	st := engineStatus()
	s := loadSettings()
	return map[string]any{
		"settings": s, "recent": recent, "browsers": listBrowsers(s), "helperDir": extensionDir(), "version": version,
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
	w.Bind("openProfile", openProfile)
	w.Bind("pauseFor", func(min int) bool { return sendEngine(request{Cmd: "pause", Min: min}) })
	w.Bind("openLog", func() {
		shellOpen("notepad.exe", `"`+filepath.Join(dataDir(), "log.txt")+`"`)
	})
	w.SetHtml(uiPage())
	w.Run()
}
