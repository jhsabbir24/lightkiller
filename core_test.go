package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestReadableInEveryTheme(t *testing.T) {
	white, black, grey := RGB{1, 1, 1}, RGB{0, 0, 0}, RGB{0.4, 0.4, 0.4}
	for name := range themes {
		for _, warm := range []int{0, 15, 60, 100} {
			for _, light := range []int{50, 80, 100} {
				s := defaultSettings()
				s.Mode = "auto"
				s.Theme, s.Warmth, s.Brightness = name, warm, light
				type pair struct {
					look   Look
					fg, bg RGB
					min    float64
				}
				for _, p := range []pair{
					{LookDark, white, hex(0x121212), 6}, {LookInvert, black, white, 6}, {LookSoft, black, white, 5.5},
					{LookInvert, grey, white, 2.6}, {LookSoft, grey, white, 2.6},
				} {
					m := colourMatrix(s, p.look)
					if light < 100 {
						p.min *= 0.65
					}
					if r := contrastRatio(m.apply(p.fg), m.apply(p.bg)); r < p.min {
						t.Errorf("%s look=%d warm=%d light=%d fg=%v contrast %.1f < %.1f", name, p.look, warm, light, p.fg, r, p.min)
					}
				}
			}
		}
	}
}

func TestInvertKeepsHue(t *testing.T) {
	s := defaultSettings()
	s.Mode = "auto"
	r := colourMatrix(s, LookInvert).apply(RGB{0.8, 0.1, 0.1})
	if !(r[0] > r[1] && r[0] > r[2]) {
		t.Errorf("red became %v", r)
	}
	w := colourMatrix(s, LookInvert).apply(RGB{1, 1, 1})
	if d := w[0] - themes["charcoal"].Bg[0]; d > .01 || d < -.01 {
		t.Errorf("white should become the theme background, got %v", w)
	}
}

func TestChooseLook(t *testing.T) {
	s := defaultSettings()
	s.Mode = "auto"
	s.Rules["word.exe"] = "soft"
	for _, c := range []struct {
		name string
		sc   Scene
		want Look
	}{
		{"light notepad, maximized", Scene{Exe: "notepad.exe", Window: .95, Rest: .9, Cover: 1}, LookInvert},
		{"dark editor", Scene{Exe: "Code.exe", Window: .15, Rest: .2, Cover: 1}, LookDark},
		{"light chrome keeps photos natural", Scene{Exe: "Chrome.exe", Window: .9, Rest: .9, Cover: 1}, LookSoft},
		{"dark chrome", Scene{Exe: "chrome.exe", Window: .1, BrowserDark: true, Cover: 1}, LookDark},
		{"bright photo in dark chrome", Scene{Exe: "chrome.exe", Window: .7, BrowserDark: true, Cover: 1}, LookDark},
		{"small dark window over white", Scene{Exe: "code.exe", Window: .1, Rest: .8, Cover: .2}, LookSoft},
		{"small light window over dark", Scene{Exe: "notepad.exe", Window: .9, Rest: .2, Cover: .2}, LookSoft},
		{"light window beside a dark monitor", Scene{Exe: "notepad.exe", Window: .95, Rest: .1, Cover: .48}, LookSoft},
		{"two light monitors", Scene{Exe: "notepad.exe", Window: .95, Rest: .9, Cover: .48}, LookInvert},
		{"dark window beside a light monitor", Scene{Exe: "code.exe", Window: .1, Rest: .9, Cover: .48}, LookSoft},
		{"fullscreen video", Scene{Exe: "chrome.exe", Fullscreen: true, Window: .3, Cover: 1}, LookOff},
		{"own rule wins", Scene{Exe: "WORD.EXE", Window: .9, Rest: .9, Cover: 1}, LookSoft},
		{"vlc", Scene{Exe: "vlc.exe", Window: .8, Rest: .8, Cover: 1}, LookSoft},
	} {
		if got := chooseLook(s, c.sc); got != c.want {
			t.Errorf("%s: got %d want %d", c.name, got, c.want)
		}
	}
}

func TestDeciderIsSteady(t *testing.T) {
	var d Decider
	if d.decide(1, "", LookInvert) != LookInvert {
		t.Fatal("first look must be immediate")
	}
	for i, want := range []Look{LookInvert, LookInvert, LookDark} {
		if got := d.decide(1, "", LookDark); got != want {
			t.Errorf("sample %d: %d", i, got)
		}
	}
	d.decide(1, "", LookInvert)
	d.decide(1, "", LookDark)
	d.decide(1, "", LookInvert)
	d.decide(1, "", LookInvert)
	if d.current != LookDark {
		t.Error("a short change must not count")
	}
	if d.decide(2, "", LookSoft) != LookSoft {
		t.Error("another window must switch at once")
	}
}

func TestSchedule(t *testing.T) {
	bd := time.FixedZone("BD", 6*3600)
	at := func(h, m int) time.Time { return time.Date(2026, 12, 25, h, m, 0, 0, bd) }
	rise, set, ok := sunTimes(at(12, 0), 23.81, 90.41)
	if !ok || rise < 6*60+34 || rise > 6*60+44 || set < 17*60+13 || set > 17*60+24 { // Dhaka: about 6:38 and 17:18
		t.Errorf("Dhaka sun %d:%02d %d:%02d", rise/60, rise%60, set/60, set%60)
	}
	s := defaultSettings()
	s.Schedule = "sun"
	if s.scheduledOn(at(12, 0)) || !s.scheduledOn(at(20, 0)) || !s.scheduledOn(at(3, 0)) {
		t.Error("sun schedule")
	}
	s.Schedule = "hours"
	if s.scheduledOn(at(17, 59)) || !s.scheduledOn(at(18, 0)) || !s.scheduledOn(at(6, 59)) || s.scheduledOn(at(7, 0)) {
		t.Error("hours schedule")
	}
}

func TestMergeKeepsAndCleans(t *testing.T) {
	s := defaultSettings()
	s.Rules["a.exe"] = "off"
	n, err := s.merge([]byte(`{"brightness":5,"theme":"nope","from":"99:99","rules":{"a.exe":"auto","B.exe":"soft"}}`))
	if err != nil || n.Brightness != 50 || n.Theme != "charcoal" || n.From != "18:00" || len(n.Rules) != 1 || n.Rules["b.exe"] != "soft" {
		t.Errorf("%+v %v", n, err)
	}
	if s.Rules["a.exe"] != "off" {
		t.Error("merge changed the original")
	}
}

func TestForceDarkFile(t *testing.T) {
	f := filepath.Join(t.TempDir(), "Local State")
	os.WriteFile(f, []byte(`{"big":12345678901234567890,"browser":{"x":1,"enabled_labs_experiments":["other@1","enable-force-dark@0"]}}`), 0o600)
	if forceDarkOn(f) {
		t.Error("default is off")
	}
	if err := setForceDark(f, true); err != nil || !forceDarkOn(f) {
		t.Error("on", err)
	}
	if err := setForceDark(f, false); err != nil || forceDarkOn(f) {
		t.Error("off", err)
	}
	b, _ := os.ReadFile(f)
	if string(b) != `{"big":12345678901234567890,"browser":{"enabled_labs_experiments":["other@1"],"x":1}}` {
		t.Errorf("file changed: %s", b)
	}
	if setForceDark(f+"missing", true) == nil {
		t.Error("missing file must fail")
	}
}

func TestUndoReadsOriginalBrightness(t *testing.T) {
	for name := range themes {
		for _, gray := range []bool{false, true} {
			for look := LookOff; look <= LookInvert; look++ {
				s := defaultSettings()
				s.Mode = "auto"
				s.Theme, s.Gray, s.Warmth, s.Brightness = name, gray, 60, 70
				m := colourMatrix(s, look)
				for _, p := range []RGB{{1, 1, 1}, {0, 0, 0}, {.6, .5, .4}} {
					want := p[0]*lumaWeights[0] + p[1]*lumaWeights[1] + p[2]*lumaWeights[2]
					if got := m.undo(m.apply(p)); got-want > .02 || want-got > .02 {
						t.Errorf("%s gray=%t look=%d %v: %.3f, want %.3f", name, gray, look, p, got, want)
					}
				}
			}
		}
	}
}

func TestNormalModeTouchesNothing(t *testing.T) {
	s := defaultSettings()
	for _, sc := range []Scene{{Exe: "chrome.exe", Window: .9, Cover: 1}, {Exe: "notepad.exe", Window: .9, Rest: .9}, {Exe: "code.exe", Window: .1}} {
		if m := colourMatrix(s, chooseLook(s, sc)); m != identity {
			t.Errorf("%s: %v", sc.Exe, m)
		}
	}
	s.Warmth, s.Brightness = 100, 50
	m := colourMatrix(s, LookDark)
	if r := contrastRatio(m.apply(RGB{.9, .9, .9}), m.apply(hex(0x121212))); r < 5 {
		t.Errorf("dimmed text contrast %.1f", r)
	}
	s = defaultSettings()
	s.Rules["notepad.exe"] = "invert"
	m = colourMatrix(s, chooseLook(s, Scene{Exe: "notepad.exe"}))
	if r := contrastRatio(m.apply(RGB{0, 0, 0}), m.apply(RGB{1, 1, 1})); r < 12 {
		t.Errorf("reversed text contrast %.1f", r)
	}
}

func TestStats(t *testing.T) {
	var s Stats
	day := time.Date(2026, 12, 25, 23, 59, 0, 0, time.UTC)
	s.today(day).Dark += 60
	s.today(day).Dark += 60
	s.today(day.AddDate(0, 0, 2)).Light = 5
	w := s.week(day.AddDate(0, 0, 2))
	if len(w) != 7 || w[4].Dark != 120 || w[5].Dark != 0 || w[5].Day != "2026-12-26" || w[6].Light != 5 {
		t.Errorf("%+v", w)
	}
	for i := 0; i < 100; i++ {
		s.today(day.AddDate(0, 0, 3+i))
	}
	if len(s) != keepDays {
		t.Errorf("kept %d days", len(s))
	}
}

func TestProfiles(t *testing.T) {
	root := t.TempDir()
	t.Setenv("LOCALAPPDATA", root)
	b := darkBrowsers[0]
	prefs := `{"a":{"big":12345678901234567890},"webkit":{"webprefs":{"force_dark_mode_enabled":true,"x":1}}}`
	for dir, text := range map[string]string{"Profile 2": prefs, "Default": `{"b":"<é>"}`, "Profile 9": `{"webkit":{}}`} {
		os.MkdirAll(b.profileDir(dir), 0o755)
		os.WriteFile(b.prefsFile(dir), []byte(text), 0o600)
	}
	os.WriteFile(b.stateFile(), []byte(`{"browser":{"enabled_labs_experiments":["enable-force-dark@1"]},"profile":{"last_active_profiles":["Default"],"info_cache":{"Profile 2":{"name":"Work","user_name":"w@x.y"},"Default":{"name":"Me"},"../bad":{"name":"no"},"Never opened":{"name":"no"},"Profile 9":{"name":""}},"profiles_order":["Profile 2","Default"]}}`), 0o600)
	r := newStateReader()
	got := r.read(b).profiles
	want := []Profile{{"Profile 2", "Work", "w@x.y", true}, {"Default", "Me", "", false}, {"Profile 9", "Profile 9", "", false}}
	if !slices.Equal(got, want) {
		t.Fatalf("%+v", got)
	}

	s := defaultSettings()
	if todo, flag := r.read(b).todo(b, s, false); len(todo) != 1 || flag {
		t.Error("an experiment that the user switched on stays", todo, flag)
	}
	s.setFavorite("chrome/Default", true)
	if n, err := r.apply(b, s, true); n != 3 || err != nil {
		t.Error("apply", n, err)
	}
	st := r.read(b)
	if st.flag || st.profiles[0].Dark || !st.profiles[1].Dark || st.profiles[2].Dark {
		t.Errorf("%+v", st)
	}
	if n, _ := r.apply(b, s, true); n != 0 {
		t.Error("nothing left to do", n)
	}
	r.apply(b, s, false)
	if r.read(b).profiles[1].Dark {
		t.Error("switched off")
	}
	if data, _ := os.ReadFile(b.prefsFile("Profile 2")); string(data) != `{"a":{"big":12345678901234567890},"webkit":{"webprefs":{"x":1}}}` {
		t.Errorf("file changed: %s", data)
	}
	if err := expectRestart(b.stateFile(), []string{"Default", "Profile 2"}); err != nil || len(openProfiles(b.stateFile())) != 2 {
		t.Error("restart", err)
	}
	os.WriteFile(b.prefsFile("Default"), []byte(`null`), 0o600)
	if n, err := r.apply(b, s, true); n != 0 || err == nil {
		t.Error("a broken file must be left alone")
	}

	s = defaultSettings()
	if s.darkIn("chrome", "Profile 2") {
		t.Error("only favorites go dark")
	}
	s.setFavorite("chrome/Profile 2", true)
	s.setFavorite("chrome/Default", true)
	s.setDarkIn("chrome/Profile 2", false)
	s.setDarkIn("chrome/Profile 2", false)
	if s.darkIn("chrome", "Profile 2") || !s.darkIn("chrome", "Default") || len(s.Light) != 1 {
		t.Error("one profile", s.Light)
	}
	s.setDarkIn("chrome", false)
	s.setDarkIn("chrome/Profile 2", true)
	if s.darkIn("chrome", "Default") || s.darkIn("chrome", "Profile 2") {
		t.Error("whole browser", s.Light)
	}
	s.setDarkIn("chrome", true)
	s.setFavorite("chrome/Default", false)
	if s.darkIn("chrome", "Default") || !s.darkIn("chrome", "Profile 2") {
		t.Error("favorite removed", s.Favorites)
	}
	if s.setDarkIn("edge", true); !s.darkIn("edge", "") {
		t.Error("edge has no favorites")
	}
	if s.setDarkIn("edge", false); s.darkIn("edge", "") || !s.darkIn("chrome", "Profile 2") {
		t.Error("edge alone")
	}
}
