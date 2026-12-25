package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	version      = "1.3.0"
	developer    = "Sabbir"
	exeName      = "LightKiller.exe"
	uninstallKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall\LightKiller`
	runKey       = `Software\Microsoft\Windows\CurrentVersion\Run`
)

func ownExe() string {
	p, _ := os.Executable()
	return strings.ToLower(filepath.Base(p))
}

func installDir() string {
	return filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "LightKiller")
}

func installedExe() string { return filepath.Join(installDir(), exeName) }

func isInstalled() bool {
	p, _ := os.Executable()
	return strings.EqualFold(p, installedExe())
}

func setAutostart(on bool) {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return
	}
	defer k.Close()
	if on && isInstalled() {
		k.SetStringValue("LightKiller", `"`+installedExe()+`" --engine`)
	} else if !on {
		k.DeleteValue("LightKiller")
	}
}

func shortcutFiles() []string {
	var out []string
	for _, f := range []*windows.KNOWNFOLDERID{windows.FOLDERID_Programs, windows.FOLDERID_Desktop} {
		if d, err := windows.KnownFolderPath(f, 0); err == nil {
			out = append(out, filepath.Join(d, "LightKiller.lnk"))
		}
	}
	return out
}

func createShortcut(file, target string) error {
	ole.CoInitialize(0)
	defer ole.CoUninitialize()
	o, err := oleutil.CreateObject("WScript.Shell")
	if err != nil {
		return err
	}
	defer o.Release()
	shell, err := o.QueryInterface(ole.IID_IDispatch)
	if err != nil {
		return err
	}
	defer shell.Release()
	v, err := oleutil.CallMethod(shell, "CreateShortcut", file)
	if err != nil {
		return err
	}
	link := v.ToIDispatch()
	defer link.Release()
	oleutil.PutProperty(link, "TargetPath", target)
	oleutil.PutProperty(link, "WorkingDirectory", filepath.Dir(target))
	_, err = oleutil.CallMethod(link, "Save")
	return err
}

func stopEngine() {
	if !sendEngine(request{Cmd: "quit"}) {
		return
	}
	for i := 0; i < 50 && findEngine() != 0; i++ {
		time.Sleep(100 * time.Millisecond)
	}
	time.Sleep(300 * time.Millisecond)
}

func closeUI() {
	if h := findUI(); h != 0 {
		call("PostMessageW", h, 0x10, 0, 0)
		time.Sleep(time.Second)
	}
}

// replaceFile also works while the old program is still closing: Windows lets a running file be
// moved aside, only not overwritten.
func replaceFile(from, to string) (err error) {
	old := to + ".old"
	for i := 0; i < 15; i++ {
		os.Remove(old)
		if err = os.Rename(from, to); err == nil {
			return nil
		}
		if i > 4 && os.Rename(to, old) == nil {
			if err = os.Rename(from, to); err == nil {
				return nil
			}
			os.Rename(old, to)
		}
		time.Sleep(300 * time.Millisecond)
	}
	return err
}

func install() error {
	src, err := os.Executable()
	if err != nil {
		return err
	}
	closeUI()
	stopEngine()
	removeHelper()
	if err := os.MkdirAll(installDir(), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := installedExe() + ".new"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = replaceFile(tmp, installedExe())
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	for _, f := range shortcutFiles() {
		createShortcut(f, installedExe()) // a missing shortcut is no reason to stop
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, uninstallKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	for name, v := range map[string]string{
		"DisplayName": "LightKiller", "Publisher": developer, "DisplayVersion": version, "DisplayIcon": installedExe(),
		"InstallLocation": installDir(), "UninstallString": `"` + installedExe() + `" --uninstall`,
	} {
		k.SetStringValue(name, v)
	}
	k.SetDWordValue("NoModify", 1)
	k.SetDWordValue("NoRepair", 1)
	if loadSettings().Autostart {
		if r, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE); err == nil {
			r.SetStringValue("LightKiller", `"`+installedExe()+`" --engine`)
			r.Close()
		}
	}
	return exec.Command(installedExe()).Start()
}

// removeTree retries, because the settings window's helper processes let go of their files late.
func removeTree(dir string) (err error) {
	for i := 0; i < 20; i++ {
		if err = os.RemoveAll(dir); err == nil {
			if _, serr := os.Stat(dir); os.IsNotExist(serr) {
				return nil
			}
			err = fmt.Errorf("%s is still there", dir)
		}
		var dirs []string // RemoveAll gives up on redirected folders, plain removal does not
		filepath.WalkDir(dir, func(p string, d os.DirEntry, werr error) error {
			if werr != nil {
				return nil
			}
			if d.IsDir() {
				dirs = append(dirs, p)
			} else {
				os.Remove(p)
			}
			return nil
		})
		for _, d := range slices.Backward(dirs) {
			os.Remove(d)
		}
		time.Sleep(400 * time.Millisecond)
	}
	return err
}

// lightenBrowsers undoes the dark pages. The browsers show no switch for them, so this must not be
// left to the user.
func lightenBrowsers(s Settings, quiet bool) {
	r := newStateReader()
	var open []Browser
	names := ""
	for _, b := range darkBrowsers {
		if b.waits(r, s, false) {
			open = append(open, b)
			names += "\n" + b.Name
		} else if !b.running() {
			r.apply(b, s, false)
		}
	}
	if len(open) > 0 && !quiet {
		messageBox(uiTitle, text(s.Lang, "uninstallOpen")+names, windows.MB_ICONINFORMATION)
	}
	for _, b := range open {
		if err := b.reopen(s, false); err != nil && !quiet {
			messageBox(uiTitle, strings.ReplaceAll(text(s.Lang, "reopenFail"), "{b}", b.short()), windows.MB_ICONWARNING)
		}
	}
}

func uninstall(quiet bool) {
	s := loadSettings()
	if !quiet && messageBox(uiTitle, text(s.Lang, "uninstallAsk"), windows.MB_YESNO|windows.MB_ICONQUESTION) != 6 {
		return
	}
	closeUI()
	stopEngine()
	removeHelper()
	if s.SavedTheme != nil { // the engine was not there to do it
		if n := loadSettings(); n.SavedTheme != nil {
			writeWinTheme(*n.SavedTheme)
		}
	}
	lightenBrowsers(s, quiet)
	setAutostart(false)
	registry.DeleteKey(registry.CURRENT_USER, uninstallKey)
	for _, f := range shortcutFiles() {
		os.Remove(f)
	}
	for _, d := range []string{dataDir(), webDataDir()} {
		if err := removeTree(d); err != nil {
			os.WriteFile(filepath.Join(os.TempDir(), "LightKiller-uninstall.log"), []byte(err.Error()), 0o600)
		}
	}
	if isInstalled() { // a running program cannot delete itself, so a short command does it afterwards
		cmd := exec.Command("cmd")
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW,
			CmdLine: fmt.Sprintf(`cmd /c ping -n 3 127.0.0.1 >nul & del "%[1]s" "%[1]s.old" & rmdir "%[2]s"`, installedExe(), installDir())}
		cmd.Dir = os.TempDir()
		cmd.Start()
	}
}
