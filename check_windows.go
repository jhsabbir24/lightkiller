package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

// selfCheck proves on this PC that Windows accepts the colours and that brightness readings
// are not changed by them. The report goes to check.txt in the app's data folder.
func selfCheck() int {
	runtime.LockOSThread()
	f, err := os.Create(filepath.Join(dataDir(), "check.txt"))
	if err != nil {
		return 2
	}
	defer f.Close()
	bad := 0
	report := func(ok bool, format string, a ...any) {
		mark := "ok   "
		if !ok {
			mark = "FAIL "
			bad = 1
		}
		fmt.Fprintf(f, mark+format+"\r\n", a...)
	}
	r, _, err := pMagInitialize.Call()
	report(r != 0, "MagInitialize: %v", err)
	screen := screenBounds()
	fmt.Fprintf(f, "     screen %+v\r\n", screen)
	t := time.Now()
	in, _, _, ok := averages(screen, screen)
	before := identity.undo(in)
	report(ok, "brightness %.3f in %v", before, time.Since(t))
	s := defaultSettings()
	s.Mode = "auto"
	setEffect(colourMatrix(s, LookSoft))
	w := probe()
	waitPainting(250 * time.Millisecond)
	included := readsIncludeColours(colourMatrix(s, LookSoft))
	call("DestroyWindow", w)
	fmt.Fprintf(f, "     readings include our colours: %t\r\n", included)
	for look := LookOff; look <= LookInvert; look++ {
		m := colourMatrix(s, look)
		set := setEffect(m)
		time.Sleep(150 * time.Millisecond)
		got, gok := getEffect()
		in, _, _, _ := averages(screen, screen)
		undo := identity
		if included {
			undo = m
		}
		now := undo.undo(in)
		report(set && gok && near(got, m), "look %d accepted", look)
		report(now-before < .06 && before-now < .06, "look %d original brightness found: %.3f", look, now)
	}
	report(setEffect(identity), "colours put back")
	return bad
}
