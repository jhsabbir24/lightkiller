package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"time"

	"golang.org/x/sys/windows"
)

func main() {
	call("SetProcessDpiAwarenessContext", ^uintptr(3)) // sharp on every monitor
	arg := ""
	if len(os.Args) > 1 {
		arg = os.Args[1]
	}
	switch arg {
	case "--engine":
		runEngine()
	case "--settings":
		runUI()
	case "--uninstall":
		uninstall(len(os.Args) > 2 && os.Args[2] == "--quiet")
	case "--install":
		if install() != nil {
			os.Exit(1)
		}
	case "--send": // for scripts: LightKiller.exe --send {"cmd":"pause","min":30}
		var r request
		if len(os.Args) < 3 || json.Unmarshal([]byte(os.Args[2]), &r) != nil || !sendEngine(r) {
			os.Exit(1)
		}
	case "--status":
		st := engineStatus()
		fmt.Printf("alive=%t active=%t paused=%t failed=%t look=%d\n", st != 0, st&1 != 0, st&2 != 0, st&4 != 0, st>>4&7)
	case "--check":
		os.Exit(selfCheck())
	case "--portable":
		start()
	default:
		if isInstalled() {
			start()
			return
		}
		lang := loadSettings().Lang
		if messageBox(uiTitle, text(lang, "installAsk"), windows.MB_YESNO|windows.MB_ICONQUESTION) != 6 {
			return
		}
		if err := install(); err != nil {
			messageBox(uiTitle, text(lang, "installFail")+err.Error(), windows.MB_ICONERROR)
		}
	}
}

// start makes sure the engine runs, then shows the settings window.
func start() {
	if findEngine() == 0 {
		if p, err := os.Executable(); err == nil {
			exec.Command(p, "--engine").Start()
		}
		for i := 0; i < 40 && findEngine() == 0; i++ {
			time.Sleep(50 * time.Millisecond)
		}
	}
	runUI()
}
