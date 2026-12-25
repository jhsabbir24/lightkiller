package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// Chromium browsers can darken every page themselves and leave photos alone. The switch is
// their own "Auto Dark Mode for Web Contents" setting, stored for all profiles in one file.
const darkFlag = "enable-force-dark"

type Browser struct {
	ID, Name, Exe, Dir string
}

var darkBrowsers = []Browser{
	{"chrome", "Google Chrome", "chrome.exe", `Google/Chrome/User Data`},
	{"edge", "Microsoft Edge", "msedge.exe", `Microsoft/Edge/User Data`},
	{"brave", "Brave", "brave.exe", `BraveSoftware/Brave-Browser/User Data`},
	{"vivaldi", "Vivaldi", "vivaldi.exe", `Vivaldi/User Data`},
}

func (b Browser) stateFile() string {
	return filepath.Join(os.Getenv("LOCALAPPDATA"), filepath.FromSlash(b.Dir), "Local State")
}

func readFlags(file string) (root, browser map[string]json.RawMessage, flags []string, err error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return
	}
	if err = json.Unmarshal(data, &root); err != nil {
		return
	}
	browser = map[string]json.RawMessage{}
	if raw, ok := root["browser"]; ok {
		if err = json.Unmarshal(raw, &browser); err != nil {
			return
		}
	}
	if raw, ok := browser["enabled_labs_experiments"]; ok {
		err = json.Unmarshal(raw, &flags)
	}
	return
}

func isDarkFlag(f string) bool {
	return strings.HasPrefix(f, darkFlag+"@") && f != darkFlag+"@0" && f != darkFlag+"@8"
}

func forceDarkOn(file string) bool {
	_, _, flags, err := readFlags(file)
	if err != nil {
		return false
	}
	for _, f := range flags {
		if isDarkFlag(f) {
			return true
		}
	}
	return false
}

// setForceDark must only run while the browser is closed: it rewrites the file on exit.
func setForceDark(file string, on bool) error {
	root, browser, flags, err := readFlags(file)
	if err != nil {
		return err
	}
	keep := []string{}
	for _, f := range flags {
		if !strings.HasPrefix(f, darkFlag+"@") {
			keep = append(keep, f)
		}
	}
	if on {
		keep = append(keep, darkFlag+"@1")
	}
	if browser["enabled_labs_experiments"], err = json.Marshal(keep); err != nil {
		return err
	}
	if root["browser"], err = json.Marshal(browser); err != nil {
		return err
	}
	data, err := json.Marshal(root)
	if err != nil {
		return err
	}
	old, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	if err := os.WriteFile(file+".lightkiller-backup", old, 0o600); err != nil {
		return err
	}
	return writeAtomic(file, data)
}

func writeAtomic(file string, data []byte) error {
	tmp := file + ".tmp-lightkiller"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, file); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
