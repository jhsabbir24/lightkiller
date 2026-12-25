package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	engineClass = "LightKillerEngine"
	uiTitle     = "LightKiller"

	wmApp     = 0x8000
	wmTray    = wmApp + 1
	wmStatus  = wmApp + 2 // answers with packed status bits
	wmCopy    = 0x4A
	wmTimer   = 0x113
	wmHotkey  = 0x312
	wmCommand = 0x111

	timerTick   = 1
	timerFade   = 2
	timerSettle = 3

	tickMs    = 1000
	settleMs  = 60 // the screen shows new colours a little after they are set
	fadeMs    = 15
	fadeSteps = 9
)

type engine struct {
	hwnd uintptr
	s    Settings

	active     bool
	pauseUntil time.Time
	failed     bool // Windows refused the colour effect

	exe     string // last real app in front
	look    Look
	decider Decider

	shown, from, target Matrix
	step                int

	fading   bool
	settled  time.Time // when the last colour change is surely on screen
	included bool      // screen readings contain our colours
	probed   bool
	probeWnd uintptr
	seenAt   time.Time
	debug    bool

	stats    Stats
	lastTick time.Time

	ticks      int
	workedMs   int
	recent     []string
	flags      map[string]bool // browser exe -> recolours pages itself
	states     stateReader
	taskbarMsg uint32
}

type message struct {
	Hwnd           uintptr
	Msg            uint32
	WParam, LParam uintptr
	Time           uint32
	X, Y           int32
}

type notifyIcon struct {
	Size        uint32
	Wnd         uintptr
	ID, Flags   uint32
	Callback    uint32
	Icon        uintptr
	Tip         [128]uint16
	State, Mask uint32
	Info        [256]uint16
	Version     uint32
	InfoTitle   [64]uint16
	InfoFlags   uint32
	GUID        windows.GUID
	BalloonIcon uintptr
}

type copyData struct {
	Data uintptr
	Size uint32
	Ptr  uintptr
}

type request struct {
	Set   json.RawMessage `json:"set"`
	Cmd   string          `json:"cmd"`
	Min   int             `json:"min"`
	Place string          `json:"place"` // for "place" and "favorite": a browser or profile
	Dark  bool            `json:"dark"`
	Via   string          `json:"via"` // what was pressed, for the log
}

func runEngine() {
	runtime.LockOSThread()
	mutex, err := windows.CreateMutex(nil, false, utf16(`Local\LightKillerEngine`))
	if err == windows.ERROR_ALREADY_EXISTS {
		return
	}
	defer windows.CloseHandle(mutex)

	e := &engine{s: loadSettings(), shown: identity, target: identity, flags: map[string]bool{}, states: newStateReader(), included: true}
	if pMagInitialize.Find() != nil {
		e.failed = true
	} else if r, _, _ := pMagInitialize.Call(); r == 0 {
		e.failed = true
	}
	if b, err := os.ReadFile(recentFile()); err == nil {
		json.Unmarshal(b, &e.recent)
	}

	e.stats = loadStats()
	e.lastTick = time.Now()

	inst, _, _ := kernel32.NewProc("GetModuleHandleW").Call(0)
	wc := struct {
		Size, Style               uint32
		Proc                      uintptr
		ClsExtra, WndExtra        int32
		Inst, Icon, Cursor, Brush uintptr
		Menu, Class               *uint16
		IconSm                    uintptr
	}{Proc: windows.NewCallback(e.proc), Inst: inst, Class: utf16(engineClass)}
	wc.Size = uint32(unsafe.Sizeof(wc))
	call("RegisterClassExW", ptr(&wc))
	e.taskbarMsg = uint32(call("RegisterWindowMessageW", ptr(utf16("TaskbarCreated"))))
	// A hidden top-level window (not message-only) also hears display and shutdown broadcasts.
	e.hwnd = call("CreateWindowExW", 0, ptr(utf16(engineClass)), ptr(utf16(engineClass)), 0, 0, 0, 0, 0, 0, 0, inst, 0)
	if e.hwnd == 0 {
		return
	}
	wtsapi.NewProc("WTSRegisterSessionNotification").Call(e.hwnd, 0)

	e.tray(0)
	e.registerHotkeys()
	hook := windows.NewCallback(func(_, _, hwnd, _, _, _, _ uintptr) uintptr {
		e.observe()
		return 0
	})
	call("SetWinEventHook", 3, 3, 0, hook, 0, 0, 2) // the active window changed
	e.readBrowserFlags()
	e.update()
	call("SetTimer", e.hwnd, timerTick, tickMs, 0)
	logLine("started %s on=%t active=%t", version, e.s.On, e.active)

	var m message
	for int32(call("GetMessageW", ptr(&m), 0, 0, 0)) > 0 {
		call("TranslateMessage", ptr(&m))
		call("DispatchMessageW", ptr(&m))
	}
}

func (e *engine) proc(hwnd, msg, wp, lp uintptr) uintptr {
	switch uint32(msg) {
	case wmTimer:
		switch wp {
		case timerFade:
			e.fade()
		case timerSettle:
			call("KillTimer", e.hwnd, timerSettle)
			e.finishProbe()
			e.observe()
		default:
			e.tick()
		}
		return 0
	case wmTray:
		switch uint32(lp) {
		case 0x202, 0x405: // click, balloon click
			openUI()
		case 0x205:
			e.menu()
		}
		return 0
	case wmHotkey:
		e.hotkey(int(wp))
		return 0
	case wmStatus:
		return e.status()
	case wmCopy:
		cd := (*copyData)(unsafe.Pointer(lp))
		if cd.Data == 1 && cd.Size > 0 && cd.Size < 1<<16 {
			var r request
			if json.Unmarshal(slices.Clone(unsafe.Slice((*byte)(unsafe.Pointer(cd.Ptr)), cd.Size)), &r) == nil {
				e.handle(r)
				return 1
			}
		}
		return 0
	case 0x7E, 0x218, 0x2B1: // display changed, power, session unlock
		if !e.failed {
			setEffect(e.shown)
		}
		e.update()
		return 1
	case 0x16: // Windows is shutting down
		if wp != 0 {
			e.saveStats()
			e.restoreWinTheme()
		}
		return 0
	case 0x02:
		e.saveStats()
		e.tray(2)
		e.restoreWinTheme()
		if !e.failed {
			setEffect(identity)
		}
		call("PostQuitMessage", 0)
		return 0
	}
	if e.taskbarMsg != 0 && uint32(msg) == e.taskbarMsg {
		e.tray(0)
		return 0
	}
	return call("DefWindowProcW", hwnd, msg, wp, lp)
}

func (e *engine) handle(r request) {
	switch r.Cmd {
	case "pause":
		e.pauseUntil = time.Time{}
		if r.Min > 0 {
			e.pauseUntil = time.Now().Add(time.Duration(r.Min) * time.Minute)
		}
	case "debug":
		e.debug = !e.debug
	case "place":
		if r.Place != "" && len(r.Place) < 200 {
			e.s.setDarkIn(r.Place, r.Dark)
			e.save()
			logLine("%.60q dark=%t (%.40q)", r.Place, r.Dark, r.Via)
		}
	case "favorite":
		if r.Place != "" && len(r.Place) < 200 {
			e.s.setFavorite(r.Place, r.Dark)
			e.save()
			logLine("%.60q favorite=%t (%.40q)", r.Place, r.Dark, r.Via)
		}
	case "reopen":
		reopenLater(r.Place)
		return
	case "quit":
		call("PostMessageW", e.hwnd, 0x10, 0, 0)
		return
	}
	if len(r.Set) > 0 {
		e.set(fmt.Sprintf("window %.40q", r.Via), string(r.Set))
	}
	e.update()
}

func (e *engine) set(source, patch string) {
	n, err := e.s.merge([]byte(patch))
	if err != nil {
		return
	}
	if n.Autostart != e.s.Autostart {
		setAutostart(n.Autostart)
	}
	if n.On != e.s.On || n.Mode != e.s.Mode || n.Schedule != e.s.Schedule {
		logLine("set on=%t mode=%s schedule=%s (%s)", n.On, n.Mode, n.Schedule, source)
	}
	if n.On && !e.s.On {
		e.pauseUntil = time.Time{}
	}
	if n.Break && !e.s.Break {
		e.workedMs = 0
	}
	e.s = n
	e.save()
}

func (e *engine) save() {
	if b, err := json.MarshalIndent(e.s, "", "  "); err == nil {
		writeAtomic(settingsFile(), b)
	}
}

func (e *engine) paused() bool { return time.Now().Before(e.pauseUntil) }

func (e *engine) status() uintptr {
	v := uintptr(1) << 31 // engine is alive
	if e.active {
		v |= 1
	}
	if e.paused() {
		v |= 2 | uintptr(min(int(time.Until(e.pauseUntil).Minutes())+1, 4095))<<8
	}
	if e.failed {
		v |= 4
	}
	return v | uintptr(e.look)<<4
}

// update recomputes whether colours should be on, then what they should be.
func (e *engine) update() {
	on := e.s.On && !e.paused() && e.s.scheduledOn(time.Now())
	changed := on != e.active
	e.active = on
	if on && e.s.WinTheme {
		if e.s.SavedTheme == nil {
			t := readWinTheme()
			e.s.SavedTheme = &t
			e.save()
			writeWinTheme(SavedTheme{0, 0})
		}
	} else {
		e.restoreWinTheme()
	}
	if changed {
		e.tray(1)
	}
	e.observe()
}

func (e *engine) restoreWinTheme() {
	if e.s.SavedTheme == nil {
		return
	}
	writeWinTheme(*e.s.SavedTheme)
	e.s.SavedTheme = nil
	e.save()
}

// observe looks at the screen and moves the colours to what fits.
func (e *engine) observe() {
	if !e.active {
		e.look = LookOff
		e.fadeTo(identity)
		return
	}
	if e.fading || time.Now().Before(e.settled) {
		if e.look != LookOff { // new theme or slider values still apply at once
			e.fadeTo(colourMatrix(e.s, e.look))
		}
		return // readings are mixed now; the settle timer looks again
	}
	hwnd := call("GetForegroundWindow")
	if hwnd != 0 {
		hwnd = call("GetAncestor", hwnd, 3)
	}
	full := screenBounds()
	mon := full
	wr := full
	class := ""
	if hwnd != 0 {
		class = className(hwnd)
		mon = monitorOf(hwnd)
		wr = windowRect(hwnd).clip(mon)
	}
	exe := exeOf(hwnd)
	own := exe == ownExe()
	switch class {
	case "Shell_TrayWnd", "Shell_SecondaryTrayWnd", "XamlExplorerHostIslandWindow", "Windows.UI.Core.CoreWindow",
		"NotifyIconOverflowWindow", "TopLevelWindowForOverflowXamlIsland", "ForegroundStaging", "MultitaskingViewFrame", "#32768":
		if e.look != LookOff { // start menu, task switcher and the like: change nothing
			e.fadeTo(colourMatrix(e.s, e.look))
			return
		}
	case "Progman", "WorkerW", "":
		exe, wr = "", mon
	}
	if wr.area() < 200*150 {
		wr = mon
	}
	var inside, around RGB
	cover, ok := 0.0, true
	if e.s.Mode == "auto" { // only this mode needs to look at the screen
		inside, around, cover, ok = averages(full, wr)
	}
	e.seenAt = time.Now()
	if !ok {
		return
	}
	m := identity
	if e.included {
		m = e.shown
	}
	sc := Scene{Exe: exe, Window: m.undo(inside), Rest: m.undo(around), Cover: cover, BrowserDark: e.flags[exe]}
	if class != "" && exe != "" && !own {
		style := call("GetWindowLongPtrW", hwnd, ^uintptr(15)) // GWL_STYLE
		sc.Fullscreen = windowRect(hwnd) == mon && style&0xC00000 != 0xC00000
		e.remember(exe)
	}
	key := e.s.Mode + e.s.Rules[exe] + fmt.Sprint(sc.Fullscreen, e.s.FullscreenOff, sc.BrowserDark)
	e.look = e.decider.decide(hwnd, key, chooseLook(e.s, sc))
	if e.debug {
		logLine("look=%d window=%.2f rest=%.2f cover=%.2f fullscreen=%t %s", e.look, sc.Window, sc.Rest, sc.Cover, sc.Fullscreen, exe)
	}
	e.fadeTo(colourMatrix(e.s, e.look))
}

// finishProbe reads the white square that was shown with the first colours.
func (e *engine) finishProbe() {
	if e.probeWnd == 0 {
		return
	}
	e.included = readsIncludeColours(e.shown)
	logLine("screen readings include colours: %t", e.included)
	call("DestroyWindow", e.probeWnd)
	e.probeWnd = 0
}

func (e *engine) fadeTo(m Matrix) {
	if m == e.target {
		return
	}
	e.from, e.target, e.step, e.fading = e.shown, m, 0, true
	call("SetTimer", e.hwnd, timerFade, fadeMs, 0)
}

func (e *engine) fade() {
	e.step++
	t := float32(e.step) / fadeSteps
	e.shown = lerp(e.from, e.target, t*(2-t))
	if e.step >= fadeSteps {
		e.shown = e.target
		e.fading = false
		call("KillTimer", e.hwnd, timerFade)
	}
	if ok := pMagSetEffect.Find() == nil && setEffect(e.shown); ok == e.failed {
		e.failed = !ok
		logLine("Windows accepts colours: %t", ok)
	}
	if e.fading {
		return
	}
	wait := settleMs
	if !e.probed && e.look != LookOff && e.s.Mode == "auto" {
		e.probed, e.probeWnd = true, probe()
		wait = 200
	}
	e.settled = time.Now().Add(time.Duration(wait-10) * time.Millisecond)
	call("SetTimer", e.hwnd, timerSettle, uintptr(wait), 0)
}

func (e *engine) tick() {
	e.ticks++
	if e.ticks%(5000/tickMs) == 0 {
		e.readBrowserFlags()
		if !e.failed && e.shown == e.target {
			if m, ok := getEffect(); ok && !near(m, e.shown) {
				setEffect(e.shown) // the graphics driver was reset
			}
		}
	}
	e.darkenBrowsers()
	e.count()
	e.breakReminder()
	on := e.s.On && !e.paused() && e.s.scheduledOn(time.Now())
	if on != e.active {
		e.update()
	} else if on && (idleSeconds() < 3 || time.Since(e.seenAt) > 5*time.Second) {
		e.observe() // nobody touching the PC: look less often
	}
}

func near(a, b Matrix) bool {
	for i := range a {
		if d := a[i] - b[i]; d > 0.01 || d < -0.01 {
			return false
		}
	}
	return true
}

// count adds the time since the last tick to today's record while someone is using the PC.
func (e *engine) count() {
	now := time.Now()
	passed := now.Sub(e.lastTick)
	if passed > 5*time.Second || passed < 0 { // the PC was asleep
		passed = 0
		e.lastTick = now
	}
	whole := int(passed.Seconds())
	e.lastTick = e.lastTick.Add(time.Duration(whole) * time.Second)
	if idleSeconds() < 120 {
		d := e.stats.today(now)
		if e.active {
			d.Dark += whole
		} else {
			d.Light += whole
		}
	}
	if e.ticks%(30000/tickMs) == 0 {
		e.saveStats()
	}
}

func statsFile() string { return filepath.Join(dataDir(), "stats.json") }

func loadStats() (s Stats) {
	if b, err := os.ReadFile(statsFile()); err == nil {
		json.Unmarshal(b, &s)
	}
	return s
}

func (e *engine) saveStats() {
	if b, err := json.Marshal(e.stats); err == nil {
		writeAtomic(statsFile(), b)
	}
}

func (e *engine) breakReminder() {
	if !e.s.Break {
		return
	}
	if idleSeconds() >= 120 { // already away from the screen
		e.workedMs = 0
		return
	}
	e.workedMs += tickMs
	if e.workedMs >= e.s.BreakMin*60000 {
		e.workedMs = 0
		e.stats.today(time.Now()).Breaks++
		e.balloon(e.t("breakTitle"), e.t("breakText"))
	}
}

func (e *engine) readBrowserFlags() {
	for _, b := range darkBrowsers {
		st := e.states.read(b)
		e.flags[b.Exe] = st.flag || slices.ContainsFunc(st.profiles, func(p Profile) bool { return p.Dark })
	}
}

// darkenBrowsers brings every closed browser in line with the settings.
func (e *engine) darkenBrowsers() {
	on := e.s.pagesOn(time.Now())
	for _, b := range darkBrowsers {
		if b.running() {
			continue
		}
		n, err := e.states.apply(b, e.s, on)
		if err != nil && e.states.failed[b.ID] != err.Error() {
			logLine("%s: %v", b.ID, err)
			e.states.failed[b.ID] = err.Error()
		}
		if n > 0 {
			logLine("%s: pages dark=%t, %d changes", b.ID, on, n)
		}
		if err == nil && slices.Contains(e.s.BrowserFlags, b.ID) {
			e.s.BrowserFlags = slices.DeleteFunc(slices.Clone(e.s.BrowserFlags), func(x string) bool { return x == b.ID })
			e.save()
		}
	}
}

// waiting is the first open browser that has to reopen before it matches the settings.
func (e *engine) waiting() (Browser, bool) {
	on := e.s.pagesOn(time.Now())
	for _, b := range darkBrowsers {
		if b.waits(e.states, e.s, on) {
			return b, true
		}
	}
	return Browser{}, false
}

func recentFile() string { return filepath.Join(dataDir(), "recent.json") }

func (e *engine) remember(exe string) {
	e.exe = exe
	if len(e.recent) > 0 && e.recent[0] == exe {
		return
	}
	list := slices.DeleteFunc(slices.Clone(e.recent), func(x string) bool { return x == exe })
	e.recent = append([]string{exe}, list...)
	if len(e.recent) > 14 {
		e.recent = e.recent[:14]
	}
	if b, err := json.Marshal(e.recent); err == nil {
		writeAtomic(recentFile(), b)
	}
}

// ---------- Tray ----------

func (e *engine) tray(op uintptr) {
	inst, _, _ := kernel32.NewProc("GetModuleHandleW").Call(0)
	n := notifyIcon{Wnd: e.hwnd, ID: 1, Flags: 7, Callback: wmTray}
	n.Size = uint32(unsafe.Sizeof(n))
	id := uintptr(1)
	if !e.active {
		id = 2
	}
	n.Icon = call("LoadImageW", inst, id, 1, call("GetSystemMetrics", 49), call("GetSystemMetrics", 50), 0x8000)
	tip := e.t("tipOn")
	if !e.active {
		tip = e.t("tipOff")
	}
	copy(n.Tip[:127], windows.StringToUTF16(tip))
	shell32.NewProc("Shell_NotifyIconW").Call(op, ptr(&n))
}

func (e *engine) balloon(title, text string) {
	n := notifyIcon{Wnd: e.hwnd, ID: 1, Flags: 0x10, InfoFlags: 0x80} // respects quiet hours
	n.Size = uint32(unsafe.Sizeof(n))
	copy(n.Info[:255], windows.StringToUTF16(text))
	copy(n.InfoTitle[:63], windows.StringToUTF16(title))
	shell32.NewProc("Shell_NotifyIconW").Call(1, ptr(&n))
}

func (e *engine) menu() {
	m := call("CreatePopupMenu")
	defer call("DestroyMenu", m)
	add := func(id uintptr, text string, checked bool) {
		flags := uintptr(0)
		if checked {
			flags = 8
		}
		call("AppendMenuW", m, flags, id, ptr(utf16(text)))
	}
	line := func() { call("AppendMenuW", m, 0x800, 0, 0) }
	add(1, e.t("menuOn"), e.s.On)
	if e.paused() {
		add(2, e.t("menuResume"), false)
	} else {
		add(3, e.t("menuPause30"), false)
		add(4, e.t("menuPause120"), false)
	}
	line()
	for i, name := range themeOrder {
		add(uintptr(10+i), e.t("theme_"+name), e.s.Theme == name)
	}
	line()
	waiting, waits := e.waiting()
	if waits {
		add(7, strings.ReplaceAll(e.t("reopenTitle"), "{b}", waiting.short()), false)
	}
	add(5, e.t("menuSettings"), false)
	add(6, e.t("menuQuit"), false)
	var p struct{ X, Y int32 }
	call("GetCursorPos", ptr(&p))
	call("SetForegroundWindow", e.hwnd)
	id := int(call("TrackPopupMenu", m, 0x100|0x2, uintptr(p.X), uintptr(p.Y), 0, e.hwnd, 0))
	switch {
	case id == 1:
		e.toggle()
	case id == 2:
		e.handle(request{Cmd: "pause"})
	case id == 3:
		e.handle(request{Cmd: "pause", Min: 30})
	case id == 4:
		e.handle(request{Cmd: "pause", Min: 120})
	case id == 5:
		openUI()
	case id == 6:
		call("DestroyWindow", e.hwnd)
	case id == 7:
		if messageBox(uiTitle, strings.ReplaceAll(e.t("reopenAsk"), "{b}", waiting.short()), windows.MB_OKCANCEL|windows.MB_ICONINFORMATION) == 1 {
			reopenLater(waiting.ID)
		}
	case id >= 10:
		e.set("menu or shortcut", `{"theme":"`+themeOrder[id-10]+`"}`)
		e.update()
	}
}

func (e *engine) toggle() {
	if e.paused() {
		e.handle(request{Cmd: "pause"})
		return
	}
	e.set("menu or shortcut", fmt.Sprintf(`{"on":%t}`, !e.s.On))
	e.update()
	if b, ok := e.waiting(); ok {
		e.balloon(strings.ReplaceAll(e.t("reopenTitle"), "{b}", b.short()), e.t("reopenText"))
	}
}

// ---------- Shortcuts: Ctrl+Alt+... ----------

func (e *engine) registerHotkeys() {
	for id, key := range map[uintptr]uintptr{1: 'D', 2: 'I', 3: 0x21, 4: 0x22, 5: 'T'} {
		call("RegisterHotKey", e.hwnd, id, 0x4003, key)
	}
}

func (e *engine) hotkey(id int) {
	switch id {
	case 1:
		e.toggle()
		return
	case 2: // the look guessed wrong for this app: flip it and remember
		if !e.active || e.exe == "" {
			return
		}
		rule := "invert"
		if e.look == LookInvert {
			rule = "soft"
		}
		if e.s.Rules[e.exe] != "" {
			rule = "auto"
		}
		b, _ := json.Marshal(map[string]any{"rules": map[string]string{e.exe: rule}})
		e.set("shortcut", string(b))
	case 3:
		e.set("menu or shortcut", fmt.Sprintf(`{"brightness":%d}`, e.s.Brightness+5))
	case 4:
		e.set("menu or shortcut", fmt.Sprintf(`{"brightness":%d}`, e.s.Brightness-5))
	case 5:
		i := slices.Index(themeOrder, e.s.Theme)
		e.set("menu or shortcut", `{"theme":"`+themeOrder[(i+1)%len(themeOrder)]+`"}`)
	}
	e.update()
}

func (e *engine) t(key string) string { return text(e.s.Lang, key) }

// ---------- Talking to the running engine ----------

func findEngine() uintptr {
	return call("FindWindowW", ptr(utf16(engineClass)), 0)
}

func sendEngine(r request) bool {
	h := findEngine()
	b, err := json.Marshal(r)
	if h == 0 || err != nil {
		return false
	}
	cd := copyData{1, uint32(len(b)), ptr(&b[0])}
	var res uintptr
	call("SendMessageTimeoutW", h, wmCopy, 0, ptr(&cd), 2, 3000, ptr(&res))
	runtime.KeepAlive(b)
	return res == 1
}

func engineStatus() uint32 {
	h := findEngine()
	if h == 0 {
		return 0
	}
	var res uintptr
	call("SendMessageTimeoutW", h, wmStatus, 0, 0, 2, 1000, ptr(&res))
	return uint32(res)
}
