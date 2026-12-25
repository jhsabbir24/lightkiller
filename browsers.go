package main

import (
	"bytes"
	"cmp"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Version 1.0 switched on the browsers' own "Auto Dark Mode for Web Contents" setting, stored for
// all profiles in one file. It leaves dark logos unreadable and needs a restart, so the helper
// extension took over and this code only puts the setting back.
const (
	darkFlag    = "enable-force-dark"
	extensionID = "pjnhknolbliinhpkenkngdngbcenncba" // follows from "key" in extension/manifest.json
)

type Browser struct {
	ID, Name, Exe, Dir, Key string
}

var darkBrowsers = []Browser{
	{"chrome", "Google Chrome", "chrome.exe", `Google/Chrome/User Data`, `Software\Google\Chrome`},
	{"edge", "Microsoft Edge", "msedge.exe", `Microsoft/Edge/User Data`, `Software\Microsoft\Edge`},
	{"brave", "Brave", "brave.exe", `BraveSoftware/Brave-Browser/User Data`, `Software\BraveSoftware\Brave-Browser`},
	{"vivaldi", "Vivaldi", "vivaldi.exe", `Vivaldi/User Data`, `Software\Vivaldi`},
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

// ---------- Profiles ----------

// Only Chrome has a list of favorite profiles. The others are dark or light as a whole.
func hasProfiles(browser string) bool { return browser == "chrome" }

type Profile struct {
	Dir   string // folder name, such as "Default" or "Profile 2"
	Name  string
	Email string
	Added bool // has the helper extension
}

// place names a browser or one of its profiles in the settings: "chrome" or "chrome/Profile 2".
func place(browser, profile string) string {
	if profile == "" {
		return browser
	}
	return browser + "/" + profile
}

func (b Browser) profileDir(profile string) string {
	return filepath.Join(filepath.Dir(b.stateFile()), profile)
}

// helperStore is where the browser keeps the extension's own settings. It exists only in
// profiles that have the extension.
func (b Browser) helperStore(profile string) string {
	return filepath.Join(b.profileDir(profile), "Local Extension Settings", extensionID)
}

type cachedState struct {
	at       time.Time
	size     int64
	dark     bool
	profiles []Profile
}

// stateReader reads a browser's state file again only when it has changed.
type stateReader map[string]cachedState

func (r stateReader) read(b Browser) cachedState {
	file := b.stateFile()
	info, err := os.Stat(file)
	if err != nil {
		delete(r, b.ID)
		return cachedState{}
	}
	c := r[b.ID]
	if !c.at.Equal(info.ModTime()) || c.size != info.Size() {
		c = cachedState{info.ModTime(), info.Size(), forceDarkOn(file), readProfiles(file)}
		r[b.ID] = c
	}
	out := c
	out.profiles = slices.Clone(c.profiles)
	for i := range out.profiles {
		_, err := os.Stat(b.helperStore(out.profiles[i].Dir))
		out.profiles[i].Added = err == nil
	}
	return out
}

func readProfiles(file string) []Profile {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	var state struct {
		Profile struct {
			Cache map[string]struct {
				Name  string `json:"name"`
				Email string `json:"user_name"`
			} `json:"info_cache"`
			Order []string `json:"profiles_order"`
		} `json:"profile"`
	}
	if json.Unmarshal(data, &state) != nil {
		return nil
	}
	out := []Profile{}
	for dir, p := range state.Profile.Cache {
		if !filepath.IsLocal(dir) || strings.ContainsAny(dir, `/\`) {
			continue
		}
		out = append(out, Profile{Dir: dir, Name: cmp.Or(p.Name, dir), Email: p.Email})
	}
	order := state.Profile.Order
	slices.SortFunc(out, func(a, b Profile) int {
		x, y := slices.Index(order, a.Dir), slices.Index(order, b.Dir)
		if x < 0 {
			x = len(order) // the ones without a position come last
		}
		if y < 0 {
			y = len(order)
		}
		return cmp.Or(cmp.Compare(x, y), strings.Compare(a.Name, b.Name))
	})
	return out
}

// findProfile tells which profile an extension runs in. An extension cannot see that itself, so it
// stores a random mark and this looks for the folder that holds it.
func (b Browser) findProfile(profiles []Profile, mark string) string {
	if len(mark) < 16 {
		return ""
	}
	for _, p := range profiles {
		found := false
		filepath.WalkDir(b.helperStore(p.Dir), func(f string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !slices.Contains([]string{".log", ".ldb"}, filepath.Ext(f)) {
				return nil
			}
			if data, err := os.ReadFile(f); err == nil && bytes.Contains(data, []byte(mark)) {
				found = true
				return filepath.SkipAll
			}
			return nil
		})
		if found {
			return p.Dir
		}
	}
	return ""
}
