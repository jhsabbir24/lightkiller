package main

import (
	"fmt"
	"os"
	"path/filepath"
)

// listForSupport prints what the app can see of each browser, without names, addresses or contents.
func listForSupport() {
	for _, b := range darkBrowsers {
		if _, err := os.Stat(b.stateFile()); err != nil {
			fmt.Printf("%s: not found\n", b.ID)
			continue
		}
		profiles := (stateReader{}).read(b).profiles
		folders, named, mail, added, stores, readable := 0, 0, 0, 0, 0, 0
		for _, p := range profiles {
			if _, err := os.Stat(b.profileDir(p.Dir)); err == nil {
				folders++
			}
			if p.Name != p.Dir {
				named++
			}
			if p.Email != "" {
				mail++
			}
			if p.Added {
				added++
			}
			logs, _ := filepath.Glob(filepath.Join(b.profileDir(p.Dir), "Local Extension Settings", "*", "*.log"))
			stores += len(logs)
			for _, f := range logs { // can files be opened while the browser uses them?
				if h, err := os.Open(f); err == nil {
					readable++
					h.Close()
				}
			}
		}
		fmt.Printf("%s: running=%t ownDark=%t profiles=%d folders=%d named=%d withEmail=%d helperAdded=%d extensionStores=%d readable=%d\n",
			b.ID, isRunning(b.Exe), forceDarkOn(b.stateFile()), len(profiles), folders, named, mail, added, stores, readable)
	}
}
