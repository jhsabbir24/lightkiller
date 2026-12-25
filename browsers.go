package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Chromium browsers keep a "force dark" preference in every profile, although they show no switch
// for it. It is read when a profile opens and written back when the browser closes, so it can only
// be changed from outside while the browser is closed.
//
// Version 1.0 used the experiment "Auto Dark Mode for Web Contents" instead, which covers all
// profiles at once. That one is only ever switched off now.
const darkFlag = "enable-force-dark"

type Browser struct {
	ID, Name, Exe, Dir, Key string
}

var darkBrowsers = []Browser{
	{"chrome", "Google Chrome", "chrome.exe", `Google/Chrome/User Data`, `Software\Google\Chrome`},
	{"edge", "Microsoft Edge", "msedge.exe", `Microsoft/Edge/User Data`, `Software\Microsoft\Edge`},
	{"brave", "Brave", "brave.exe", `BraveSoftware/Brave-Browser/User Data`, `Software\BraveSoftware\Brave-Browser`},
	{"vivaldi", "Vivaldi", "vivaldi.exe", `Vivaldi/User Data`, `Software\Vivaldi`},
}

func (b Browser) short() string {
	return strings.TrimPrefix(strings.TrimPrefix(b.Name, "Google "), "Microsoft ")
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
	Dark  bool // its pages are dark, or will be when it opens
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

func (b Browser) prefsFile(profile string) string {
	return filepath.Join(b.profileDir(profile), "Preferences")
}

// darkPath is where the preference sits in a profile's Preferences file.
var darkPath = []string{"webkit", "webprefs", "force_dark_mode_enabled"}

func pagesDark(file string) bool {
	data, err := os.ReadFile(file)
	if err != nil {
		return false
	}
	var prefs struct {
		Webkit struct {
			Webprefs struct {
				Dark bool `json:"force_dark_mode_enabled"`
			} `json:"webprefs"`
		} `json:"webkit"`
	}
	return json.Unmarshal(data, &prefs) == nil && prefs.Webkit.Webprefs.Dark
}

// setPagesDark must only run while the browser is closed.
func setPagesDark(file string, on bool) error {
	if on {
		return editJSON(file, darkPath, true)
	}
	return editJSON(file, darkPath, nil)
}

// editJSON sets one value, or removes it for nil, and leaves the rest of the file as it is.
func editJSON(file string, path []string, value any) error {
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	if data, err = withValue(data, path, value); err != nil {
		return err
	}
	return writeAtomic(file, data)
}

func withValue(data json.RawMessage, path []string, value any) (json.RawMessage, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	if m == nil {
		return nil, errors.New("not a settings file")
	}
	key := path[0]
	if len(path) == 1 {
		if value == nil {
			delete(m, key)
			return json.Marshal(m)
		}
		raw, err := json.Marshal(value)
		if err != nil {
			return nil, err
		}
		m[key] = raw
		return json.Marshal(m)
	}
	inner, ok := m[key]
	if !ok {
		if value == nil {
			return data, nil
		}
		inner = json.RawMessage("{}")
	}
	inner, err := withValue(inner, path[1:], value)
	if err != nil {
		return nil, err
	}
	m[key] = inner
	return json.Marshal(m)
}

type cachedState struct {
	at       time.Time
	size     int64
	flag     bool // the experiment that version 1.0 used is on
	profiles []Profile
}

type cachedPrefs struct {
	at   time.Time
	size int64
	dark bool
}

// stateReader reads a browser's files again only when they have changed.
type stateReader struct {
	states map[string]cachedState
	prefs  map[string]cachedPrefs
	failed map[string]string // the last error of each browser, to log it once
}

func newStateReader() stateReader {
	return stateReader{map[string]cachedState{}, map[string]cachedPrefs{}, map[string]string{}}
}

func (r stateReader) read(b Browser) cachedState {
	file := b.stateFile()
	info, err := os.Stat(file)
	if err != nil {
		delete(r.states, b.ID)
		return cachedState{}
	}
	c := r.states[b.ID]
	if !c.at.Equal(info.ModTime()) || c.size != info.Size() {
		c = cachedState{info.ModTime(), info.Size(), forceDarkOn(file), readProfiles(file)}
		r.states[b.ID] = c
	}
	out := c
	out.profiles = []Profile{}
	for _, p := range c.profiles {
		file := b.prefsFile(p.Dir)
		info, err := os.Stat(file)
		if err != nil {
			continue // listed but never opened
		}
		d := r.prefs[file]
		if !d.at.Equal(info.ModTime()) || d.size != info.Size() {
			d = cachedPrefs{info.ModTime(), info.Size(), pagesDark(file)}
			r.prefs[file] = d
		}
		p.Dark = d.dark
		out.profiles = append(out.profiles, p)
	}
	return out
}

// todo lists what has to change in a browser's files. The experiment is left alone while the app
// has nothing to say about a browser that it did not switch on itself.
func (c cachedState) todo(b Browser, s Settings, on bool) (profiles []Profile, flag bool) {
	managed := slices.Contains(s.BrowserFlags, b.ID) || !hasProfiles(b.ID)
	for _, p := range c.profiles {
		want := on && s.darkIn(b.ID, p.Dir)
		managed = managed || want
		if p.Dark != want {
			p.Dark = want
			profiles = append(profiles, p)
		}
	}
	return profiles, c.flag && managed
}

// apply writes those changes. It must only run while the browser is closed.
func (r stateReader) apply(b Browser, s Settings, on bool) (changed int, err error) {
	profiles, flag := r.read(b).todo(b, s, on)
	for _, p := range profiles {
		if e := setPagesDark(b.prefsFile(p.Dir), p.Dark); e != nil {
			err = e
			continue
		}
		changed++
	}
	if flag {
		if e := setForceDark(b.stateFile(), false); e != nil {
			return changed, e
		}
		changed++
	}
	return changed, err
}

// openProfiles lists the profiles that had a window when the browser last wrote its state.
func openProfiles(file string) []string {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	var state struct {
		Profile struct {
			Open []string `json:"last_active_profiles"`
		} `json:"profile"`
	}
	json.Unmarshal(data, &state)
	return state.Profile.Open
}

// expectRestart makes the browser bring back all windows of all these profiles at its next start,
// the way it does after it updates itself.
func expectRestart(file string, open []string) error {
	if err := editJSON(file, []string{"was", "restarted"}, true); err != nil {
		return err
	}
	if len(open) == 0 || len(openProfiles(file)) >= len(open) {
		return nil
	}
	return editJSON(file, []string{"profile", "last_active_profiles"}, open)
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
