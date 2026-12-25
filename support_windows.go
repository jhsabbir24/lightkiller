package main

import "fmt"

// listForSupport prints what the app can see of each browser, without names, addresses or contents.
func listForSupport() {
	for _, b := range darkBrowsers {
		st := newStateReader().read(b)
		if len(st.profiles) == 0 {
			fmt.Printf("%s: not found\n", b.ID)
			continue
		}
		dark := 0
		for _, p := range st.profiles {
			if p.Dark {
				dark++
			}
		}
		pid := b.process()
		fmt.Printf("%s: running=%t process=%t windows=%d oldFlag=%t profiles=%d open=%d dark=%d\n",
			b.ID, b.running(), pid != 0, len(windowsOf(pid)), st.flag, len(st.profiles), len(openProfiles(b.stateFile())), dark)
	}
}
