package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	magDLL   = windows.NewLazySystemDLL("Magnification.dll")
	dwmapi   = windows.NewLazySystemDLL("dwmapi.dll")
	wtsapi   = windows.NewLazySystemDLL("wtsapi32.dll")

	pMagInitialize = magDLL.NewProc("MagInitialize")
	pMagSetEffect  = magDLL.NewProc("MagSetFullscreenColorEffect")
	pMagGetEffect  = magDLL.NewProc("MagGetFullscreenColorEffect")
)

func call(name string, args ...uintptr) uintptr {
	r, _, _ := user32.NewProc(name).Call(args...)
	return r
}

func gdi(name string, args ...uintptr) uintptr {
	r, _, _ := gdi32.NewProc(name).Call(args...)
	return r
}

func utf16(s string) *uint16  { p, _ := windows.UTF16PtrFromString(s); return p }
func ptr[T any](p *T) uintptr { return uintptr(unsafe.Pointer(p)) }

type rect struct{ L, T, R, B int32 }

func (r rect) area() float64 {
	if r.R <= r.L || r.B <= r.T {
		return 0
	}
	return float64(r.R-r.L) * float64(r.B-r.T)
}

func (r rect) clip(o rect) rect {
	return rect{max(r.L, o.L), max(r.T, o.T), min(r.R, o.R), min(r.B, o.B)}
}

func setEffect(m Matrix) bool {
	r, _, _ := pMagSetEffect.Call(uintptr(unsafe.Pointer(&m)))
	return r != 0
}

func getEffect() (m Matrix, ok bool) {
	r, _, _ := pMagGetEffect.Call(uintptr(unsafe.Pointer(&m)))
	return m, r != 0
}

func screenBounds() rect { // whole virtual desktop
	x, y := int32(call("GetSystemMetrics", 76)), int32(call("GetSystemMetrics", 77))
	return rect{x, y, x + int32(call("GetSystemMetrics", 78)), y + int32(call("GetSystemMetrics", 79))}
}

type monitorInfo struct {
	Size          uint32
	Monitor, Work rect
	Flags         uint32
}

func monitorOf(hwnd uintptr) rect {
	mi := monitorInfo{}
	mi.Size = uint32(unsafe.Sizeof(mi))
	call("GetMonitorInfoW", call("MonitorFromWindow", hwnd, 2), ptr(&mi))
	return mi.Monitor
}

func windowRect(hwnd uintptr) rect {
	var r rect
	if hr, _, _ := dwmapi.NewProc("DwmGetWindowAttribute").Call(hwnd, 9, ptr(&r), unsafe.Sizeof(r)); hr != 0 {
		call("GetWindowRect", hwnd, ptr(&r))
	}
	return r
}

func className(hwnd uintptr) string {
	var b [128]uint16
	call("GetClassNameW", hwnd, ptr(&b[0]), uintptr(len(b)))
	return windows.UTF16ToString(b[:])
}

func exeOf(hwnd uintptr) string {
	var pid uint32
	call("GetWindowThreadProcessId", hwnd, ptr(&pid))
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	var b [1024]uint16
	n := uint32(len(b))
	if windows.QueryFullProcessImageName(h, 0, &b[0], &n) != nil {
		return ""
	}
	return strings.ToLower(filepath.Base(windows.UTF16ToString(b[:n])))
}

// averages gives the mean colour of the active window and of everything around it.
// ok is false when Windows gives no picture, such as on the lock screen.
func averages(desk, win rect) (in, out RGB, cover float64, ok bool) {
	const w, h = 96, 48
	if desk.area() < 1 {
		return
	}
	screen := call("GetDC", 0)
	if screen == 0 {
		return
	}
	defer call("ReleaseDC", 0, screen)
	mem := gdi("CreateCompatibleDC", screen)
	defer gdi("DeleteDC", mem)
	bmp := gdi("CreateCompatibleBitmap", screen, w, h)
	defer gdi("DeleteObject", bmp)
	old := gdi("SelectObject", mem, bmp)
	gdi("SetStretchBltMode", mem, 3)
	dw, dh := float64(desk.R-desk.L), float64(desk.B-desk.T)
	done := gdi("StretchBlt", mem, 0, 0, w, h, screen, uintptr(desk.L), uintptr(desk.T), uintptr(desk.R-desk.L), uintptr(desk.B-desk.T), 0x00CC0020)
	gdi("SelectObject", mem, old)
	if done == 0 {
		return
	}
	type header struct {
		Size          uint32
		Width, Height int32
		Planes, Bits  uint16
		Compression   uint32
		Rest          [5]uint32
	}
	hd := header{Size: 40, Width: w, Height: -h, Planes: 1, Bits: 32}
	var px [w * h][4]byte
	if gdi("GetDIBits", screen, bmp, 0, h, ptr(&px[0]), ptr(&hd), 0) == 0 {
		return
	}
	nIn, nOut := 0.0, 0.0
	for i, p := range px {
		x := float64(desk.L) + (float64(i%w)+0.5)*dw/w
		y := float64(desk.T) + (float64(i/w)+0.5)*dh/h
		c := RGB{float64(p[2]) / 255, float64(p[1]) / 255, float64(p[0]) / 255}
		sum, n := &out, &nOut
		if x >= float64(win.L) && x < float64(win.R) && y >= float64(win.T) && y < float64(win.B) {
			sum, n = &in, &nIn
		}
		for k := range c {
			sum[k] += c[k]
		}
		*n++
	}
	for k := range in {
		in[k] /= max(1, nIn)
		out[k] /= max(1, nOut)
	}
	return in, out, nIn / (w * h), nIn > 0
}

func pixel(x, y int32) RGB {
	dc := call("GetDC", 0)
	defer call("ReleaseDC", 0, dc)
	v := uint32(gdi("GetPixel", dc, uintptr(x), uintptr(y)))
	return RGB{float64(v&255) / 255, float64(v>>8&255) / 255, float64(v>>16&255) / 255}
}

const probeSize = 6

// probe shows a tiny white square in the corner of the main monitor. Reading it back tells
// whether this Windows version includes the app's colours in screen readings.
func probe() uintptr {
	const popup, visible, whiteRect = 0x80000000, 0x10000000, 6
	const topmost, toolWindow, noActivate = 8, 0x80, 0x08000000
	return call("CreateWindowExW", topmost|toolWindow|noActivate, ptr(utf16("Static")), 0, popup|visible|whiteRect, 0, 0, probeSize, probeSize, 0, 0, 0, 0)
}

// waitPainting lets this program's windows draw themselves while time passes.
func waitPainting(d time.Duration) {
	var m message
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		for call("PeekMessageW", ptr(&m), 0, 0, 0, 1) != 0 {
			call("DispatchMessageW", ptr(&m))
		}
	}
}

func readsIncludeColours(shown Matrix) bool {
	got, plain, changed := 0.0, 0.0, 0.0
	white := RGB{1, 1, 1}
	seen, want := pixel(probeSize/2, probeSize/2), shown.apply(white)
	for i := range seen {
		got += seen[i]
		plain += white[i]
		changed += want[i]
	}
	d1, d2 := got-plain, got-changed
	return d1*d1 > d2*d2
}

func idleSeconds() uint32 {
	li := struct{ Size, Time uint32 }{Size: 8}
	call("GetLastInputInfo", ptr(&li))
	now, _, _ := kernel32.NewProc("GetTickCount").Call()
	return (uint32(now) - li.Time) / 1000
}

func processIDs(exe string) (ids []uint32) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snap)
	e := windows.ProcessEntry32{}
	e.Size = uint32(unsafe.Sizeof(e))
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		if strings.EqualFold(windows.UTF16ToString(e.ExeFile[:]), exe) {
			ids = append(ids, e.ProcessID)
		}
	}
	return ids
}

var (
	enumExe   string
	enumFound bool
	enumProc  = windows.NewCallback(func(hwnd, _ uintptr) uintptr {
		if call("IsWindowVisible", hwnd) != 0 && call("GetWindowTextLengthW", hwnd) > 0 && exeOf(hwnd) == enumExe {
			enumFound = true
			return 0
		}
		return 1
	})
	enumLock sync.Mutex
)

// hasWindow tells whether the program has a window open, minimised ones included.
func hasWindow(exe string) bool {
	enumLock.Lock()
	defer enumLock.Unlock()
	enumExe, enumFound = strings.ToLower(exe), false
	call("EnumWindows", enumProc, 0)
	return enumFound
}

// endProcesses ends what is left of a program that has no window any more.
func endProcesses(exe string) {
	for _, pid := range processIDs(exe) {
		if h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, pid); err == nil {
			windows.TerminateProcess(h, 0)
			windows.CloseHandle(h)
		}
	}
}

func isRunning(exe string) bool { return len(processIDs(exe)) > 0 }

func messageBox(title, text string, flags uint32) int32 {
	r, _ := windows.MessageBox(0, utf16(text), utf16(title), flags|windows.MB_SETFOREGROUND)
	return r
}

func shellOpen(file, args string) error {
	return windows.ShellExecute(0, utf16("open"), utf16(file), utf16(args), nil, windows.SW_SHOWNORMAL)
}

// ---------- Windows light/dark theme ----------

const themeKey = `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`

func readWinTheme() SavedTheme {
	t := SavedTheme{1, 1}
	k, err := registry.OpenKey(registry.CURRENT_USER, themeKey, registry.QUERY_VALUE)
	if err != nil {
		return t
	}
	defer k.Close()
	if v, _, err := k.GetIntegerValue("AppsUseLightTheme"); err == nil {
		t.Apps = uint32(v)
	}
	if v, _, err := k.GetIntegerValue("SystemUsesLightTheme"); err == nil {
		t.System = uint32(v)
	}
	return t
}

func writeWinTheme(t SavedTheme) {
	if readWinTheme() == t {
		return
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, themeKey, registry.SET_VALUE)
	if err != nil {
		return
	}
	k.SetDWordValue("AppsUseLightTheme", t.Apps)
	k.SetDWordValue("SystemUsesLightTheme", t.System)
	k.Close()
	go call("SendMessageTimeoutW", 0xffff, 0x1A, 0, ptr(utf16("ImmersiveColorSet")), 2, 3000, 0)
}

// ---------- Files ----------

func dataDir() string {
	d := filepath.Join(os.Getenv("APPDATA"), "LightKiller")
	os.MkdirAll(d, 0o755)
	return d
}

func settingsFile() string { return filepath.Join(dataDir(), "config.json") }

func loadSettings() Settings {
	s := defaultSettings()
	if b, err := os.ReadFile(settingsFile()); err == nil {
		if n, err := s.merge(b); err == nil {
			return n
		}
	}
	return s
}

// logLine keeps a short local record that helps when something goes wrong.
func logLine(format string, a ...any) {
	file := filepath.Join(dataDir(), "log.txt")
	if st, err := os.Stat(file); err == nil && st.Size() > 200_000 {
		os.Rename(file, file+".old")
	}
	f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, time.Now().Format("2006-01-02 15:04:05.000 ")+format+"\r\n", a...)
}
