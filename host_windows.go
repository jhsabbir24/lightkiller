package main

import (
	"embed"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// The helper extension darkens pages inside a browser. The browser starts this program as its
// "native messaging host" and the two talk over stdin and stdout, so one switch covers everything.

//go:embed all:extension
var extensionFiles embed.FS

const (
	hostName = "com.lightkiller.host"
	hostStop = `Local\LightKillerHostStop`
)

func extensionDir() string         { return filepath.Join(installDir(), "Browser helper") }
func hostFile() string             { return filepath.Join(installDir(), "browser-host.json") }
func helperMutex(id string) string { return `Local\LightKillerIn-` + id }

func isHostCall(arg string) bool { return strings.HasPrefix(arg, "chrome-extension://") }

// helperRunning tells whether the browser has the extension connected right now.
func helperRunning(id string) bool {
	h, err := windows.OpenMutex(windows.SYNCHRONIZE, false, utf16(helperMutex(id)))
	if err != nil {
		return false
	}
	windows.CloseHandle(h)
	return true
}

type hostState struct {
	Version string `json:"version"`
	On      bool   `json:"on"`      // dark in this profile
	Main    bool   `json:"main"`    // the main switch
	Profile string `json:"profile"` // its name, empty while unknown
	Own     bool   `json:"own"`     // this profile and its browser are set to follow the main switch
	BuiltIn bool   `json:"builtIn"` // the browser's own dark flag is still on
}

type hostRequest struct {
	Browser string `json:"browser"`
	Mark    string `json:"mark"`
	On      *bool  `json:"on"`
	Here    *bool  `json:"here"` // dark in this profile only
	Open    bool   `json:"open"`
}

func readHost(r io.Reader) (q hostRequest, err error) {
	var n uint32
	if err = binary.Read(r, binary.LittleEndian, &n); err != nil {
		return
	}
	if n > 1<<16 {
		return q, io.ErrUnexpectedEOF
	}
	b := make([]byte, n)
	if _, err = io.ReadFull(r, b); err == nil {
		err = json.Unmarshal(b, &q)
	}
	return
}

func writeHost(w io.Writer, s hostState) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	_, err = w.Write(append(binary.LittleEndian.AppendUint32(nil, uint32(len(b))), b...))
	return err
}

func runHost() {
	stop, err := windows.CreateEvent(nil, 1, 0, utf16(hostStop))
	if stop == 0 {
		logLine("browser host: %v", err)
		return
	}
	requests := make(chan hostRequest)
	go func() {
		defer close(requests)
		for {
			q, err := readHost(os.Stdin)
			if err != nil {
				if err != io.EOF { // EOF is the browser closing
					logLine("browser link: %v", err)
					fmt.Fprintln(os.Stderr, "browser link:", err)
				}
				return
			}
			requests <- q
		}
	}()
	states := stateReader{}
	var br *Browser
	var last *hostState
	mark, profile, tries := "", Profile{}, 0
	began, seen, lost := time.Now(), false, 0
	for {
		select {
		case q, open := <-requests:
			if !open { // the browser closed
				return
			}
			if i := slices.IndexFunc(darkBrowsers, func(b Browser) bool { return b.ID == q.Browser }); i >= 0 && br == nil {
				br, mark = &darkBrowsers[i], q.Mark
				windows.CreateMutex(nil, false, utf16(helperMutex(br.ID))) // held until this process ends
				sendEngine(request{Cmd: "helper", Via: br.ID})
			}
			if q.On != nil {
				turnAll(*q.On)
			}
			if q.Here != nil && br != nil {
				if *q.Here {
					sendEngine(request{Cmd: "place", Place: br.ID, Dark: true, Via: "browser"})
					if profile.Dir != "" {
						sendEngine(request{Cmd: "favorite", Place: place(br.ID, profile.Dir), Dark: true, Via: "browser"})
					}
				}
				sendEngine(request{Cmd: "place", Place: place(br.ID, profile.Dir), Dark: *q.Here, Via: "browser"})
				if *q.Here && engineStatus()&1 == 0 {
					turnAll(true)
				}
			}
			if q.Open {
				start(false)
				openUI()
			}
		case <-time.After(300 * time.Millisecond):
		}
		if r, _ := windows.WaitForSingleObject(stop, 0); r == windows.WAIT_OBJECT_0 {
			return // the app is being updated or removed
		}
		if br == nil {
			continue
		}
		state := states.read(*br)
		if tries++; hasProfiles(br.ID) && profile.Dir == "" && (tries < 40 || tries%20 == 0 && tries < 2000) { // a new profile takes a while to be listed
			dir := br.findProfile(state.profiles, mark)
			if added := slices.DeleteFunc(slices.Clone(state.profiles), func(p Profile) bool { return !p.Added }); dir == "" && tries > 6 && len(added) == 1 {
				dir = added[0].Dir
			}
			if dir == "" && tries < 7 {
				continue // the browser may still be writing it
			}
			if dir != "" {
				windows.CreateMutex(nil, false, utf16(helperMutex(place(br.ID, dir))))
				for i := 0; i < 20 && !sendEngine(request{Cmd: "helper", Via: place(br.ID, dir)}); i++ {
					time.Sleep(500 * time.Millisecond) // the app may still be starting
				}
				profile.Dir = dir
			}
		}
		for _, p := range state.profiles {
			if p.Dir == profile.Dir {
				profile = p // it may have been renamed
			}
		}
		st := engineStatus()
		on := st&1 != 0
		s := loadSettings()
		if st != 0 {
			seen, lost = true, 0
		} else if lost++; seen && lost < 8 { // perhaps only an update
			continue
		} else if !seen && time.Since(began) < 2*time.Minute { // the PC just started, the app comes up in a moment
			on = s.On && s.scheduledOn(time.Now())
		}
		own := s.darkIn(br.ID, profile.Dir)
		now := hostState{version, on && own, on, profile.Name, own, state.dark}
		if last != nil && *last == now {
			continue
		}
		if writeHost(os.Stdout, now) != nil {
			return
		}
		last = &now
	}
}

// turnAll is the one switch: it also ends a pause or a schedule that is keeping things light.
func turnAll(on bool) {
	if !on {
		sendEngine(request{Set: json.RawMessage(`{"on":false}`), Via: "browser"})
		return
	}
	start(false)
	sendEngine(request{Cmd: "pause", Set: json.RawMessage(`{"on":true}`), Via: "browser"})
	if engineStatus()&1 == 0 {
		sendEngine(request{Set: json.RawMessage(`{"schedule":"always"}`), Via: "browser"})
	}
}

func installHost() error {
	err := fs.WalkDir(extensionFiles, "extension", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		to := filepath.Join(extensionDir(), filepath.FromSlash(strings.TrimPrefix(p, "extension")))
		if d.IsDir() {
			return os.MkdirAll(to, 0o755)
		}
		b, err := extensionFiles.ReadFile(p)
		if err != nil {
			return err
		}
		return writeAtomic(to, b)
	})
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(map[string]any{
		"name": hostName, "description": "LightKiller", "path": installedExe(), "type": "stdio",
		"allowed_origins": []string{"chrome-extension://" + extensionID + "/"},
	}, "", "  ")
	if err != nil {
		return err
	}
	if err := writeAtomic(hostFile(), b); err != nil {
		return err
	}
	for _, br := range darkBrowsers {
		k, _, err := registry.CreateKey(registry.CURRENT_USER, br.Key+`\NativeMessagingHosts\`+hostName, registry.SET_VALUE)
		if err != nil {
			return err
		}
		k.SetStringValue("", hostFile())
		k.Close()
	}
	return nil
}

func removeHost() {
	for _, br := range darkBrowsers {
		registry.DeleteKey(registry.CURRENT_USER, br.Key+`\NativeMessagingHosts\`+hostName)
	}
	os.Remove(hostFile())
	removeTree(extensionDir())
}

// stopHosts frees the program file, which the browsers keep in use.
func stopHosts() {
	h, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, utf16(hostStop))
	if err != nil {
		return
	}
	windows.SetEvent(h)
	time.Sleep(900 * time.Millisecond)
	windows.CloseHandle(h) // the last handle: the event starts fresh for the next host
}
