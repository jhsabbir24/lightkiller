package main

import (
	"encoding/json"
	"math"
	"slices"
	"strings"
	"time"
)

// ---------- Settings ----------

type Settings struct {
	On            bool              `json:"on"`
	Mode          string            `json:"mode"` // normal: Windows and browsers use their own dark mode, auto: screen filter reverses white windows, soft: only dimmed
	Theme         string            `json:"theme"`
	Brightness    int               `json:"brightness"` // 50..100
	Warmth        int               `json:"warmth"`     // 0..100
	Contrast      int               `json:"contrast"`   // 80..120
	Gray          bool              `json:"gray"`
	Schedule      string            `json:"schedule"` // always, sun, hours
	From          string            `json:"from"`
	To            string            `json:"to"`
	City          string            `json:"city"`
	WinTheme      bool              `json:"winTheme"`
	FullscreenOff bool              `json:"fullscreenOff"`
	Break         bool              `json:"break"`
	BreakMin      int               `json:"breakMin"`
	Autostart     bool              `json:"autostart"`
	Lang          string            `json:"lang"`
	Rules         map[string]string `json:"rules"` // exe name -> dark, soft, off, invert

	Favorites []string `json:"favorites"` // the browser profiles that go dark, such as "chrome/Profile 2"
	Light     []string `json:"light"`     // browsers and favorites switched to light for now

	SavedTheme   *SavedTheme `json:"savedTheme,omitempty"`   // Windows theme before the app changed it
	BrowserFlags []string    `json:"browserFlags,omitempty"` // browsers whose dark flag version 1.0 turned on
}

type SavedTheme struct {
	Apps   uint32 `json:"apps"`
	System uint32 `json:"system"`
}

func defaultSettings() Settings {
	return Settings{
		On: true, Mode: "normal", Theme: "charcoal", Brightness: 100, Warmth: 0, Contrast: 100,
		Schedule: "always", From: "18:00", To: "07:00", City: "dhaka",
		WinTheme: true, FullscreenOff: true, BreakMin: 20, Autostart: true, Lang: "en",
		Rules: map[string]string{}, Favorites: []string{}, Light: []string{},
	}
}

// pagesOn tells whether browser pages should be dark. A pause does not count: changing the pages
// means reopening the browser, which is not worth it for half an hour.
func (s Settings) pagesOn(now time.Time) bool { return s.On && s.scheduledOn(now) }

// darkIn tells whether a browser profile follows the main switch. In Chrome only favorites do.
func (s Settings) darkIn(browser, profile string) bool {
	p := place(browser, profile)
	if !hasProfiles(browser) {
		return !slices.Contains(s.Light, browser)
	}
	return !slices.Contains(s.Light, browser) && !slices.Contains(s.Light, p) && (profile == "" || slices.Contains(s.Favorites, p))
}

func (s *Settings) setFavorite(place string, on bool) {
	s.setDarkIn(place, true)
	s.Favorites = slices.DeleteFunc(slices.Clone(s.Favorites), func(x string) bool { return x == place })
	if on {
		s.Favorites = append(s.Favorites, place)
	}
}

func (s *Settings) setDarkIn(place string, dark bool) {
	s.Light = slices.DeleteFunc(slices.Clone(s.Light), func(x string) bool { return x == place })
	if !dark {
		s.Light = append(s.Light, place)
	}
}

func clampInt(v, lo, hi int) int { return max(lo, min(hi, v)) }

func oneOf(v, fallback string, options ...string) string {
	for _, o := range options {
		if v == o {
			return v
		}
	}
	return fallback
}

func (s *Settings) normalize() {
	d := defaultSettings()
	s.Mode = oneOf(s.Mode, d.Mode, "normal", "auto", "soft")
	if _, ok := themes[s.Theme]; !ok {
		s.Theme = d.Theme
	}
	s.Brightness = clampInt(s.Brightness, 50, 100)
	s.Warmth = clampInt(s.Warmth, 0, 100)
	s.Contrast = clampInt(s.Contrast, 80, 120)
	s.Schedule = oneOf(s.Schedule, d.Schedule, "always", "sun", "hours")
	if _, ok := parseClock(s.From); !ok {
		s.From = d.From
	}
	if _, ok := parseClock(s.To); !ok {
		s.To = d.To
	}
	if _, ok := cities[s.City]; !ok {
		s.City = d.City
	}
	s.BreakMin = clampInt(s.BreakMin, 5, 120)
	s.Lang = oneOf(s.Lang, d.Lang, "bn", "en")
	rules := map[string]string{}
	for exe, r := range s.Rules {
		if r = oneOf(r, "", "dark", "soft", "off", "invert"); r != "" && exe != "" {
			rules[strings.ToLower(exe)] = r
		}
	}
	s.Rules = rules
	if s.Favorites == nil {
		s.Favorites = []string{}
	}
	if s.Light == nil {
		s.Light = []string{}
	}
}

// merge applies a partial JSON object on top of the current settings.
func (s Settings) merge(patch []byte) (Settings, error) {
	rules := map[string]string{}
	for k, v := range s.Rules {
		rules[k] = v
	}
	s.Rules = rules
	if err := json.Unmarshal(patch, &s); err != nil {
		return s, err
	}
	s.normalize()
	return s, nil
}

// ---------- Themes and colour ----------

type RGB [3]float64

func hex(v uint32) RGB {
	return RGB{float64(v>>16&255) / 255, float64(v>>8&255) / 255, float64(v&255) / 255}
}

type Theme struct{ Bg, Fg, Paper RGB }

var themes = map[string]Theme{
	"charcoal": {hex(0x26282c), hex(0xd8d3c9), hex(0xb9b4aa)},
	"coffee":   {hex(0x2a2420), hex(0xe0d2bf), hex(0xc0ae98)},
	"navy":     {hex(0x1c2430), hex(0xcdd6e0), hex(0xa9b4c0)},
	"forest":   {hex(0x1f2823), hex(0xcfd8c8), hex(0xa8b5a5)},
	"plum":     {hex(0x2a2330), hex(0xdbd0dc), hex(0xb5a8b8)},
	"midnight": {hex(0x141517), hex(0xc4bfb5), hex(0xaca79c)},
}

var themeOrder = []string{"charcoal", "coffee", "navy", "forest", "plum", "midnight"}

type Look int

const (
	LookOff    Look = iota // untouched colours
	LookDark               // already dark content, brought into the theme
	LookSoft               // natural colours with white calmed down
	LookInvert             // light content turned dark, hues kept
)

// Matrix is a 5x5 colour matrix for row vectors [r g b a 1].
type Matrix [25]float32

var identity = Matrix{0: 1, 6: 1, 12: 1, 18: 1, 24: 1}

var lumaWeights = RGB{0.299, 0.587, 0.114}

func colourMatrix(s Settings, look Look) Matrix {
	if look == LookOff {
		return identity
	}
	t := themes[s.Theme]
	if s.Mode == "normal" { // neutral, and nothing changes until a slider is moved
		t = Theme{hex(0x1e1e1e), hex(0xe6e6e6), hex(0xc4c4c4)}
		if look == LookDark {
			t = Theme{RGB{}, RGB{1, 1, 1}, RGB{}}
		}
	}
	lo, hi := t.Bg, t.Fg
	if look == LookSoft {
		hi = t.Paper
		for i := range lo {
			lo[i] *= 0.3
		}
	}
	// Tint: warmth removes blue first, then a little green.
	w := float64(s.Warmth) / 100
	tint := RGB{1, 1 - 0.13*w, 1 - 0.42*w}
	contrast := float64(s.Contrast) / 100
	light := 1 - 0.6*(1-float64(s.Brightness)/100) // never dim so far that text is lost

	// m[out][in], c[out]
	var m [3][3]float64
	var c RGB
	for o := 0; o < 3; o++ {
		for i := 0; i < 3; i++ {
			v := 0.0
			if !s.Gray && i == o {
				v = 1
			}
			if s.Gray {
				v = lumaWeights[i]
			}
			if look == LookInvert { // x -> x + 1 - 2*luma flips lightness and keeps the hue
				v -= 2 * lumaWeights[i]
			}
			m[o][i] = v
		}
		if look == LookInvert {
			c[o] = 1
		}
		// Dimming takes the background down faster than the text, so words stay readable.
		h, l := hi[o]*light*tint[o], lo[o]*math.Pow(light, 2.6)*tint[o]
		span := (h - l) * contrast
		base := (h+l)/2 - span/2
		for i := range m[o] {
			m[o][i] *= span
		}
		c[o] = base + c[o]*span
	}
	out := Matrix{18: 1, 24: 1}
	for o := 0; o < 3; o++ {
		for i := 0; i < 3; i++ {
			out[i*5+o] = float32(m[o][i])
		}
		out[20+o] = float32(c[o])
	}
	return out
}

func (m Matrix) apply(p RGB) RGB {
	var r RGB
	for o := range r {
		v := float64(m[20+o])
		for i := range p {
			v += p[i] * float64(m[i*5+o])
		}
		r[o] = math.Max(0, math.Min(1, v))
	}
	return r
}

// undo estimates the original brightness of an area from its average colour on screen,
// because Windows screen readings can include the colours this app adds.
func (m Matrix) undo(p RGB) float64 {
	var a [3][4]float64
	for o := 0; o < 3; o++ {
		for i := 0; i < 3; i++ {
			a[o][i] = float64(m[i*5+o])
		}
		a[o][3] = p[o] - float64(m[20+o])
	}
	det := func(x, y, z int) float64 {
		return a[0][x]*(a[1][y]*a[2][z]-a[1][z]*a[2][y]) - a[0][y]*(a[1][x]*a[2][z]-a[1][z]*a[2][x]) + a[0][z]*(a[1][x]*a[2][y]-a[1][y]*a[2][x])
	}
	luma := 0.0
	if d := det(0, 1, 2); math.Abs(d) > 1e-4 {
		luma = lumaWeights[0]*det(3, 1, 2)/d + lumaWeights[1]*det(0, 3, 2)/d + lumaWeights[2]*det(0, 1, 3)/d
	} else { // greyscale: every channel already holds the brightness
		gain, rest := 0.0, 0.0
		for o := range a {
			gain += a[o][0] + a[o][1] + a[o][2]
			rest += a[o][3]
		}
		if math.Abs(gain) < 1e-4 {
			return 0
		}
		luma = rest / gain
	}
	return math.Max(0, math.Min(1, luma))
}

func lerp(a, b Matrix, t float32) Matrix {
	for i := range a {
		a[i] += (b[i] - a[i]) * t
	}
	return a
}

func luminance(c RGB) float64 {
	f := func(v float64) float64 {
		if v <= 0.03928 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*f(c[0]) + 0.7152*f(c[1]) + 0.0722*f(c[2])
}

func contrastRatio(a, b RGB) float64 {
	x, y := luminance(a), luminance(b)
	return (math.Max(x, y) + 0.05) / (math.Min(x, y) + 0.05)
}

// ---------- Which look fits what is on screen ----------

type Scene struct {
	Exe         string
	Fullscreen  bool
	BrowserDark bool    // the browser recolours pages itself
	Window      float64 // average brightness of the active window, 0..1
	Rest        float64 // average brightness of everything around it, on all monitors
	Cover       float64 // part of the whole desktop the active window covers
}

const lightLine = 0.5

var browserExes = map[string]bool{
	"chrome.exe": true, "msedge.exe": true, "brave.exe": true, "vivaldi.exe": true,
	"opera.exe": true, "firefox.exe": true, "arc.exe": true, "zen.exe": true,
}

// Photos and videos must never look like negatives in these.
var pictureExes = map[string]bool{
	"vlc.exe": true, "mpv.exe": true, "potplayermini64.exe": true, "wmplayer.exe": true, "obs64.exe": true,
	"photoshop.exe": true, "illustrator.exe": true, "adobe premiere pro.exe": true, "afterfx.exe": true,
	"lightroom.exe": true, "photos.exe": true, "mspaint.exe": true, "gimp.exe": true, "figma.exe": true,
	"blender.exe": true, "capcut.exe": true, "hd-player.exe": true, "whatsapp.exe": true, "whatsapp.root.exe": true,
}

func chooseLook(s Settings, sc Scene) Look {
	rule := s.Rules[strings.ToLower(sc.Exe)]
	switch rule {
	case "off":
		return LookOff
	case "soft":
		return LookSoft
	case "dark":
		return LookDark
	case "invert":
		return LookInvert
	}
	if sc.Fullscreen && s.FullscreenOff {
		return LookOff
	}
	switch s.Mode {
	case "soft":
		return LookSoft
	case "normal":
		return LookDark
	}
	winLight, restLight := sc.Window > lightLine, sc.Rest > lightLine
	if sc.Cover >= 0.85 {
		restLight = winLight
	}
	exe := strings.ToLower(sc.Exe)
	switch {
	case !winLight && !restLight:
		return LookDark
	case browserExes[exe] && sc.BrowserDark && (!restLight || sc.Cover >= 0.85):
		return LookDark // a bright photo on a dark page
	case browserExes[exe] || pictureExes[exe]:
		return LookSoft
	case winLight && restLight:
		return LookInvert
	}
	return LookSoft // light and dark side by side: reversing would only move the glare
}

// Decider keeps one window from flickering between looks.
type Decider struct {
	window  uintptr
	current Look
	next    Look
	seen    int
	key     string
}

const steadySamples = 3

func (d *Decider) decide(window uintptr, settingsKey string, want Look) Look {
	if window != d.window || settingsKey != d.key {
		*d = Decider{window: window, current: want, next: want, key: settingsKey}
		return want
	}
	if want == d.current {
		d.seen = 0
		return want
	}
	if want != d.next {
		d.next, d.seen = want, 0
	}
	if d.seen++; d.seen >= steadySamples {
		d.current, d.seen = want, 0
	}
	return d.current
}

// ---------- Schedule ----------

func parseClock(v string) (int, bool) {
	t, err := time.Parse("15:04", v)
	return t.Hour()*60 + t.Minute(), err == nil
}

func inNight(now, from, to int) bool {
	if from == to {
		return true
	}
	if from < to {
		return now >= from && now < to
	}
	return now >= from || now < to
}

func (s Settings) scheduledOn(now time.Time) bool {
	minute := now.Hour()*60 + now.Minute()
	switch s.Schedule {
	case "hours":
		from, _ := parseClock(s.From)
		to, _ := parseClock(s.To)
		return inNight(minute, from, to)
	case "sun":
		c := cities[s.City]
		rise, set, ok := sunTimes(now, c.Lat, c.Lon)
		if !ok { // polar day or night
			return !(rise < set)
		}
		return inNight(minute, set, rise)
	}
	return true
}

type City struct{ Lat, Lon float64 }

var cities = map[string]City{
	"dhaka": {23.81, 90.41}, "chattogram": {22.36, 91.78}, "khulna": {22.85, 89.54}, "rajshahi": {24.37, 88.60},
	"sylhet": {24.89, 91.87}, "barishal": {22.70, 90.35}, "rangpur": {25.74, 89.25}, "mymensingh": {24.75, 90.41},
	"cumilla": {23.46, 91.18}, "kolkata": {22.57, 88.36}, "delhi": {28.61, 77.21}, "mumbai": {19.08, 72.88},
	"karachi": {24.86, 67.00}, "dubai": {25.20, 55.27}, "riyadh": {24.71, 46.68}, "doha": {25.29, 51.53},
	"kualalumpur": {3.14, 101.69}, "singapore": {1.35, 103.82}, "london": {51.51, -0.13}, "berlin": {52.52, 13.41},
	"newyork": {40.71, -74.01}, "toronto": {43.65, -79.38}, "losangeles": {34.05, -118.24}, "sydney": {-33.87, 151.21},
	"tokyo": {35.68, 139.69},
}

// sunTimes gives sunrise and sunset in local clock minutes (NOAA approximation, a few minutes of error).
func sunTimes(day time.Time, lat, lon float64) (rise, set int, ok bool) {
	rad := math.Pi / 180
	g := 2 * math.Pi / 365 * (float64(day.YearDay()) - 1)
	eq := 229.18 * (0.000075 + 0.001868*math.Cos(g) - 0.032077*math.Sin(g) - 0.014615*math.Cos(2*g) - 0.040849*math.Sin(2*g))
	dec := 0.006918 - 0.399912*math.Cos(g) + 0.070257*math.Sin(g) - 0.006758*math.Cos(2*g) + 0.000907*math.Sin(2*g)
	x := math.Cos(90.833*rad)/(math.Cos(lat*rad)*math.Cos(dec)) - math.Tan(lat*rad)*math.Tan(dec)
	if x > 1 {
		return 1, 0, false // never rises
	}
	if x < -1 {
		return 0, 1, false // never sets
	}
	ha := math.Acos(x) / rad
	_, offset := day.Zone()
	local := func(utc float64) int {
		return ((int(math.Round(utc))+offset/60)%1440 + 1440) % 1440
	}
	return local(720 - 4*(lon+ha) - eq), local(720 - 4*(lon-ha) - eq), true
}

// ---------- Daily record, kept on this PC only ----------

type DayStat struct {
	Day    string `json:"day"`    // 2026-12-25
	Dark   int    `json:"dark"`   // seconds in use with dark mode on
	Light  int    `json:"light"`  // seconds in use without it
	Breaks int    `json:"breaks"` // break reminders shown
}

type Stats []DayStat

const keepDays = 60

func (s *Stats) today(now time.Time) *DayStat {
	day := now.Format("2006-01-02")
	if n := len(*s); n == 0 || (*s)[n-1].Day != day {
		*s = append(*s, DayStat{Day: day})
		if len(*s) > keepDays {
			*s = (*s)[len(*s)-keepDays:]
		}
	}
	return &(*s)[len(*s)-1]
}

// week returns the last seven days, oldest first, with empty days filled in.
func (s Stats) week(now time.Time) []DayStat {
	out := make([]DayStat, 7)
	for i := range out {
		out[i].Day = now.AddDate(0, 0, i-6).Format("2006-01-02")
		for _, d := range s {
			if d.Day == out[i].Day {
				out[i] = d
			}
		}
	}
	return out
}
