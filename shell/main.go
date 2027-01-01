// Command shell is the window of the apps on Windows and Linux. It shows the
// shared page, runs vpn-engine and passes messages between the two.
package main

import (
	"bufio"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

//go:embed assets/page.html
var page string

//go:embed assets/icon.png
var iconPNG []byte

//go:embed assets/icon.ico
var iconICO []byte

// App is set when the program is built: -X main.App=kabootar
var App = "kabootar"

type app struct {
	name    string
	port    int
	psiphon bool
	more    []string
	files   []string // endings of the files it opens
}

var apps = map[string]app{
	"shir":     {name: "Shir o Khorshid", port: 20810, psiphon: true},
	"azadi":    {name: "AzadiTunnel", port: 20820, psiphon: true},
	"sni":      {name: "SNI Spoofer", port: 20830, more: []string{"-spoofer", "sni-spoof-rs" + exe}},
	"payload":  {name: "Payload Tunnel", port: 20840, files: []string{"ehi", "hat", "ha"}},
	"hotspot":  {name: "VPN Hotspot", port: 20850, more: []string{"-share-other"}},
	"kabootar": {name: "Kabootar", port: 20860, psiphon: true, more: []string{"-seed", "proxies.txt"}},
}

// window is what each system provides. Every method may be called from any goroutine.
type window interface {
	Eval(js string)
	Show()
	Hide()
	Quit()
	Copy(text string)
	Paste() string
	Open(kinds []string) []string
	Save(name string) string
}

type shell struct {
	app
	dir, home string
	win       window
	tray      *tray

	mu      sync.Mutex
	store   map[string]string
	engine  *exec.Cmd
	input   io.WriteCloser
	done    chan struct{}
	state   string
	sharing bool
	leaving bool
	ready   bool
	waiting []string // files to open once the page is there
}

func main() {
	runtime.LockOSThread() // windows belong to the first thread
	s := &shell{app: apps[App], state: "off", store: map[string]string{}}
	self, err := os.Executable()
	if err == nil {
		self, err = filepath.EvalSymlinks(self)
	}
	base, err2 := os.UserConfigDir()
	if err != nil || err2 != nil {
		fail(s.name, "The settings folder of this user could not be found.")
	}
	s.home, s.dir = filepath.Dir(self), filepath.Join(base, s.name)
	if d := os.Getenv("VPNAPP_DIR"); d != "" { // for tests
		s.dir = d
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		fail(s.name, "The settings folder could not be made: "+err.Error())
	}
	l, first := s.single(os.Args[1:])
	if !first {
		return
	}
	if l != nil {
		defer l.Close()
	}
	s.load()
	html := strings.Replace(page, "<!--shell-->", s.intro(), 1)
	s.win, err = newWindow(s.name, html, s.message, s.close)
	if err != nil {
		fail(s.name, err.Error())
	}
	s.tray = newTray(s)
	s.open(os.Args[1:])
	runWindow() // until Quit
	s.stopEngine()
	s.tray.remove()
}

// intro tells the page where it runs and what was saved.
func (s *shell) intro() string {
	b, _ := json.Marshal(s.store) // escapes < and >, so it cannot end the script
	return "<script>window.PLATFORM=" + quote(runtime.GOOS) + ";window.STORE=" + string(b) + "</script>"
}

func quote(v any) string { b, _ := json.Marshal(v); return string(b) }

// single makes sure the app runs once. A second start only brings the window up.
func (s *shell) single(args []string) (net.Listener, bool) {
	at := filepath.Join(s.dir, "window.sock")
	if c, err := net.DialTimeout("unix", at, time.Second); err == nil {
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(3 * time.Second))
		allowFront()
		_ = json.NewEncoder(c).Encode(args)
		_, _ = c.Read(make([]byte, 1))
		return nil, false
	}
	_ = os.Remove(at)
	l, err := net.Listen("unix", at)
	if err != nil {
		return nil, true // an odd folder; the app still works
	}
	_ = os.Chmod(at, 0o600)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			var args []string
			_ = c.SetDeadline(time.Now().Add(3 * time.Second))
			if json.NewDecoder(io.LimitReader(c, 1<<16)).Decode(&args) == nil {
				s.win.Show()
				s.open(args)
			}
			_, _ = c.Write([]byte{1})
			c.Close()
		}
	}()
	return l, true
}

// open takes files that were given to the app.
func (s *shell) open(args []string) {
	for _, a := range args {
		if !s.opens(a) {
			continue
		}
		s.mu.Lock()
		if !s.ready {
			s.waiting = append(s.waiting, a)
			s.mu.Unlock()
			continue
		}
		s.mu.Unlock()
		if f := s.keep(a); f != nil {
			s.win.Eval("openedFile(" + quote(f) + ")")
		}
	}
}

func (s *shell) opens(path string) bool {
	for _, e := range s.files {
		if strings.EqualFold(filepath.Ext(path), "."+e) {
			return true
		}
	}
	return false
}

// keep makes a private copy of a file, so that it stays when the original goes.
func (s *shell) keep(path string) map[string]string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 4<<20))
	dir := filepath.Join(s.dir, "files")
	if err != nil || os.MkdirAll(dir, 0o700) != nil {
		return nil
	}
	id := make([]byte, 12)
	_, _ = rand.Read(id)
	to := filepath.Join(dir, hex.EncodeToString(id)+strings.ToLower(filepath.Ext(path)))
	if os.WriteFile(to, b, 0o600) != nil {
		return nil
	}
	return map[string]string{"path": to, "name": filepath.Base(path)}
}

// message takes one line from the page.
func (s *shell) message(text string) {
	var m struct {
		App, Text, Key, Value, URL, Name, Path string
		Kinds                                  []string
		ID                                     int
	}
	if json.Unmarshal([]byte(text), &m) != nil {
		return
	}
	answer := func(v any) { s.win.Eval(fmt.Sprintf("fromShell({id:%d,value:%s})", m.ID, quote(v))) }
	switch m.App {
	case "":
		s.send(text)
	case "ready":
		s.startEngine()
		s.mu.Lock()
		s.ready = true
		files := s.waiting
		s.waiting = nil
		s.mu.Unlock()
		s.open(files)
	case "copy":
		s.win.Copy(m.Text)
	case "paste":
		go func() { answer(s.win.Paste()) }()
	case "store":
		s.mu.Lock()
		s.store[m.Key] = m.Value
		s.save()
		s.mu.Unlock()
	case "open":
		if u, err := url.Parse(m.URL); err == nil && (u.Scheme == "tg" || u.Scheme == "https") {
			go func() {
				if openURL(u.String()) != nil {
					s.win.Eval(`toast("No app on this computer opens this link. Is Telegram installed?")`)
				}
			}()
		}
	case "openFile":
		go func() {
			got := []any{}
			for _, p := range s.win.Open(s.files) {
				if s.opens(p) {
					if f := s.keep(p); f != nil {
						got = append(got, f)
					}
				}
			}
			answer(got)
		}()
	case "save":
		go func() {
			to := s.win.Save(filepath.Base(m.Name))
			if to == "" {
				answer("")
			} else if err := os.WriteFile(to, []byte(m.Text), 0o600); err != nil {
				answer("The file could not be saved there")
			} else {
				answer("Saved as " + filepath.Base(to))
			}
		}()
	case "forget":
		if filepath.Dir(m.Path) == filepath.Join(s.dir, "files") {
			_ = os.Remove(m.Path)
		}
	}
}

func (s *shell) storeFile() string { return filepath.Join(s.dir, "page.json") }

func (s *shell) load() {
	if b, err := os.ReadFile(s.storeFile()); err == nil {
		if b, err = unprotect(b); err == nil {
			_ = json.Unmarshal(b, &s.store)
		}
	}
	if s.store == nil {
		s.store = map[string]string{}
	}
}

// save writes the settings whole or not at all. The caller holds the lock.
func (s *shell) save() {
	b, _ := json.Marshal(s.store)
	b, err := protect(b)
	tmp := s.storeFile() + ".new"
	if err == nil && os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, s.storeFile())
	}
}

func (s *shell) startEngine() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine != nil || s.leaving {
		return
	}
	at := func(n string) string { return filepath.Join(s.home, n) }
	args := []string{"-name", s.name, "-dir", s.dir, "-port", fmt.Sprint(s.port)}
	if s.psiphon {
		args = append(args, "-psiphon", at("psiphon-core"+exe), "-psiphon-config", at("psiphon-config.json"), "-psiphon-servers", at("servers.txt"))
	}
	for _, a := range s.more {
		if !strings.HasPrefix(a, "-") {
			a = at(a)
		}
		args = append(args, a)
	}
	if os.Getenv("VPNAPP_TEST") != "" {
		args = append(args, "-keep-system-proxy")
	}
	c := exec.Command(at("vpn-engine"+exe), args...)
	hide(c)
	in, err := c.StdinPipe()
	out, err2 := c.StdoutPipe()
	if err == nil && err2 == nil {
		err = c.Start()
	}
	if err != nil || err2 != nil {
		s.win.Eval(`fromEngine({event:"state",state:"failed",detail:"The app is damaged. Install it again."})`)
		return
	}
	s.engine, s.input, s.done = c, in, make(chan struct{})
	go s.read(c, out, s.done)
}

func (s *shell) read(c *exec.Cmd, out io.Reader, done chan struct{}) {
	defer close(done)
	r := bufio.NewReader(out)
	for {
		line, err := r.ReadString('\n')
		if line = strings.TrimSpace(line); line != "" {
			s.note(line)
			s.win.Eval("fromEngine(" + line + ")")
		}
		if err != nil {
			break
		}
	}
	_ = c.Wait()
	s.mu.Lock()
	if s.engine == c {
		s.engine, s.input = nil, nil
	}
	lost := !s.leaving && (s.state == "connected" || s.state == "connecting")
	s.state, s.sharing = "off", false
	s.mu.Unlock()
	if lost {
		s.win.Eval(`fromEngine({event:"state",state:"failed",detail:"The connection stopped unexpectedly. Try again."})`)
	}
}

// note remembers what the tray shows.
func (s *shell) note(line string) {
	var e struct {
		Event, State string
		Share        struct{ On bool }
	}
	if json.Unmarshal([]byte(line), &e) != nil || (e.Event != "state" && e.Event != "share") {
		return
	}
	s.mu.Lock()
	if e.Event == "state" {
		s.state = e.State
	} else {
		s.sharing = e.Share.On
	}
	state := s.state
	s.mu.Unlock()
	s.tray.show(state)
}

func (s *shell) send(text string) {
	s.startEngine()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.input != nil {
		_, _ = io.WriteString(s.input, text+"\n")
	}
}

// close answers the window's close button: a live connection goes on without it.
func (s *shell) close() {
	s.mu.Lock()
	busy := s.sharing || s.state == "connected" || s.state == "connecting"
	s.mu.Unlock()
	if busy {
		s.win.Hide()
	} else {
		s.win.Quit()
	}
}

// stopEngine waits until the engine has put the computer's settings back.
func (s *shell) stopEngine() {
	s.mu.Lock()
	s.leaving = true
	c, in, done := s.engine, s.input, s.done
	s.mu.Unlock()
	if c == nil {
		return
	}
	in.Close()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		_ = c.Process.Kill()
	}
}
