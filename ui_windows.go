package main

import (
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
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

// browserJob waits for the person to close the browser, then changes its setting and opens it again.
type browserJob struct {
	sync.Mutex
	ID    string
	State string // waiting, done, failed, "" when idle
	stop  chan struct{}
}

var job browserJob

type browserInfo struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	On      bool   `json:"on"`
	Running bool   `json:"running"`
}

func listBrowsers() []browserInfo {
	out := []browserInfo{}
	for _, b := range darkBrowsers {
		if _, err := os.Stat(b.stateFile()); err == nil {
			out = append(out, browserInfo{b.ID, b.Name, forceDarkOn(b.stateFile()), isRunning(b.Exe)})
		}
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

func setBrowser(id string, on bool) error {
	i := slices.IndexFunc(darkBrowsers, func(b Browser) bool { return b.ID == id })
	if i < 0 {
		return errors.New("unknown browser")
	}
	b := darkBrowsers[i]
	cancelBrowser()
	job.Lock()
	defer job.Unlock()
	stop := make(chan struct{})
	job.ID, job.State, job.stop = id, "waiting", stop
	go func() {
		wasOpen, noWindow := false, 0
		for isRunning(b.Exe) {
			if hasWindow(b.Exe) {
				wasOpen, noWindow = true, 0
			} else if noWindow++; noWindow == 6 {
				endProcesses(b.Exe) // Edge and Chrome can stay in memory after their last window closes
			}
			select {
			case <-stop:
				return
			case <-time.After(500 * time.Millisecond):
			}
		}
		if wasOpen { // let it finish writing its files
			time.Sleep(1200 * time.Millisecond)
		}
		job.Lock()
		defer job.Unlock()
		if job.stop != stop {
			return
		}
		job.State = "done"
		if isRunning(b.Exe) || setForceDark(b.stateFile(), on) != nil {
			job.State = "failed"
		} else {
			s := loadSettings()
			ids := slices.DeleteFunc(s.BrowserFlags, func(x string) bool { return x == id })
			if on {
				ids = append(ids, id)
			}
			patch, _ := json.Marshal(map[string]any{"browserFlags": append([]string{}, ids...)})
			sendEngine(request{Set: patch, Cmd: "flags"})
		}
		if p := browserPath(b.Exe); wasOpen && p != "" {
			exec.Command(p, "--restore-last-session").Start()
		}
	}()
	return nil
}

func cancelBrowser() {
	job.Lock()
	defer job.Unlock()
	if job.State == "waiting" {
		close(job.stop)
	}
	job.ID, job.State, job.stop = "", "", nil
}

func uiState() map[string]any {
	recent := []string{}
	if b, err := os.ReadFile(recentFile()); err == nil {
		json.Unmarshal(b, &recent)
	}
	st := engineStatus()
	job.Lock()
	j := map[string]string{"id": job.ID, "state": job.State}
	job.Unlock()
	return map[string]any{
		"settings": loadSettings(), "recent": recent, "browsers": listBrowsers(), "job": j, "version": version,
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
	w.Bind("pauseFor", func(min int) bool { return sendEngine(request{Cmd: "pause", Min: min}) })
	w.Bind("setBrowser", setBrowser)
	w.Bind("cancelBrowser", cancelBrowser)
	w.Bind("openLog", func() {
		shellOpen("notepad.exe", `"`+filepath.Join(dataDir(), "log.txt")+`"`)
	})
	w.SetHtml(uiPage())
	w.Run()
	cancelBrowser()
}
