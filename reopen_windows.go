package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// running tells whether this browser is using its profiles. It then holds a lock file open, also
// without a window. Copies that run on another folder do not count.
func (b Browser) running() bool {
	h, err := windows.CreateFile(utf16(filepath.Join(filepath.Dir(b.stateFile()), "lockfile")), windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, 0, 0)
	if err == nil {
		windows.CloseHandle(h) // left over from a crash
		return false
	}
	return !errors.Is(err, os.ErrNotExist)
}

// waits tells whether the browser is open and must reopen before it matches the settings.
func (b Browser) waits(r stateReader, s Settings, on bool) bool {
	profiles, flag := r.read(b).todo(b, s, on)
	return (len(profiles) > 0 || flag) && b.running()
}

// process finds the browser process that uses the normal profile folder.
func (b Browser) process() uint32 {
	const messageOnly = ^uintptr(2)
	h := call("FindWindowExW", messageOnly, 0, ptr(utf16("Chrome_MessageWindow")), ptr(utf16(filepath.Dir(b.stateFile()))))
	var pid uint32
	if h != 0 {
		call("GetWindowThreadProcessId", h, ptr(&pid))
	}
	return pid
}

func windowsOf(pid uint32) (out []uintptr) {
	for h := call("FindWindowExW", 0, 0, 0, 0); h != 0; h = call("FindWindowExW", 0, h, 0, 0) {
		var p uint32
		call("GetWindowThreadProcessId", h, ptr(&p))
		if p == pid && call("IsWindowVisible", h) != 0 && strings.HasPrefix(className(h), "Chrome_WidgetWin") {
			out = append(out, h)
		}
	}
	return out
}

func (b Browser) closedWithin(d time.Duration) bool {
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if !b.running() {
			return true
		}
	}
	return false
}

// reopen closes the browser the way Windows does when it signs out, which keeps all windows and
// tabs of all profiles, changes the profiles, and starts it again.
func (b Browser) reopen(s Settings, on bool) error {
	open := openProfiles(b.stateFile())
	exe := browserPath(b.Exe)
	had := false
	if b.running() {
		pid := b.process()
		if pid == 0 {
			return errors.New("browser process not found")
		}
		p, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.PROCESS_TERMINATE, false, pid)
		if err != nil {
			return err
		}
		defer windows.CloseHandle(p)
		buf := make([]uint16, 1024)
		n := uint32(len(buf))
		if windows.QueryFullProcessImageName(p, 0, &buf[0], &n) == nil {
			exe = windows.UTF16ToString(buf[:n])
		}
		wins := windowsOf(pid)
		had = len(wins) > 0
		for _, h := range wins {
			const endSession, closeApp = 0x16, 1
			var res uintptr
			call("SendMessageTimeoutW", h, endSession, 1, closeApp, 2, 10000, uintptr(unsafe.Pointer(&res)))
			if !b.running() {
				break
			}
		}
		if !b.closedWithin(4 * time.Second) { // browser windows are gone by now, the profile picker ignores that message
			for _, h := range windowsOf(pid) {
				call("PostMessageW", h, 0x10, 0, 0)
			}
			if !b.closedWithin(3*time.Second) && len(windowsOf(pid)) == 0 {
				windows.TerminateProcess(p, 0) // only waiting in the background, nothing to lose
			}
		}
		if !b.closedWithin(15 * time.Second) {
			return errors.New("browser did not close")
		}
	}
	_, err := newStateReader().apply(b, s, on)
	if err != nil {
		logLine("%s: %v", b.ID, err)
	}
	if !had {
		return err
	}
	if e := expectRestart(b.stateFile(), open); e != nil {
		logLine("%s: %v", b.ID, e)
	}
	args := []string{"--restore-last-session"}
	if dir := os.Getenv("LIGHTKILLER_TEST_DATA_DIR"); dir != "" { // see tests/reopen.ps1
		args = append(args, "--user-data-dir="+dir)
	}
	if e := exec.Command(exe, args...).Start(); e != nil {
		return e
	}
	return err
}

// reopenLater does it in a process of its own, because it takes a few seconds.
func reopenLater(id string) {
	if p, err := os.Executable(); err == nil {
		exec.Command(p, "--reopen", id).Start()
	}
}

func reopenNow(id string, quiet bool) bool {
	s := loadSettings()
	for _, b := range darkBrowsers {
		if b.ID != id {
			continue
		}
		mutex, err := windows.CreateMutex(nil, false, utf16(`Local\LightKillerReopen`))
		if err == windows.ERROR_ALREADY_EXISTS { // pressed twice
			return true
		}
		defer windows.CloseHandle(mutex)
		err = b.reopen(s, s.pagesOn(time.Now()))
		logLine("%s reopened: %v", b.ID, err)
		if err != nil && !quiet {
			messageBox(uiTitle, strings.ReplaceAll(text(s.Lang, "reopenFail"), "{b}", b.short()), windows.MB_ICONWARNING)
		}
		return err == nil
	}
	return false
}

// removeHelper clears away the browser extension that version 1.2 used.
func removeHelper() {
	if h, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, utf16(`Local\LightKillerHostStop`)); err == nil {
		windows.SetEvent(h) // its link to the browser keeps the program file in use
		time.Sleep(900 * time.Millisecond)
		windows.CloseHandle(h)
	}
	for _, b := range darkBrowsers {
		registry.DeleteKey(registry.CURRENT_USER, b.Key+`\NativeMessagingHosts\com.lightkiller.host`)
	}
	os.Remove(filepath.Join(installDir(), "browser-host.json"))
	if dir := filepath.Join(installDir(), "Browser helper"); dirExists(dir) {
		removeTree(dir)
	}
}

func dirExists(dir string) bool {
	info, err := os.Stat(dir)
	return err == nil && info.IsDir()
}
