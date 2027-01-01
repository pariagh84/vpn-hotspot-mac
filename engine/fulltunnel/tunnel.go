// Package fulltunnel sends all of the Mac's traffic into a local SOCKS port, so
// that apps which ignore the system proxy are covered too.
//
// macOS lets only an administrator add a network interface, so a helper (this
// same program, started again through macOS's password prompt) does that part.
// The helper connects back over a private socket and undoes everything as soon
// as that socket closes, which also happens when the app crashes.
package fulltunnel

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

// Arg is the first argument of the helper: a program that uses this package
// calls Helper when it is started with it.
const Arg = "full-tunnel-helper"

// ErrCancelled means that the password was not entered.
var ErrCancelled = errors.New("the Mac's password was not entered. It is needed to cover every app")

// Route is the way out of this Mac.
type Route struct {
	Iface   string `json:"iface"`
	Gateway string `json:"gateway,omitempty"`
}

type request struct {
	ID    int      `json:"id"`
	Cmd   string   `json:"cmd"` // up, down, spoof, unspoof
	Port  int      `json:"port,omitempty"`
	Route Route    `json:"route"`
	Hosts []string `json:"hosts,omitempty"` // addresses that stay outside
	Nets  []string `json:"nets,omitempty"`  // only these instead of everything, for tests
	Match string   `json:"match,omitempty"` // and only names under this domain
	Conf  []byte   `json:"conf,omitempty"`
}

type reply struct {
	ID     int    `json:"id"`
	Error  string `json:"error,omitempty"`
	Device string `json:"device,omitempty"`
}

// Tunnel is the app's side. The zero value of the unexported fields is ready.
type Tunnel struct {
	Program string // the program that calls Helper; "" means this one
	Spoofer string // the SNI spoofing helper, if the app has one
	Dir     string // private folder for the socket
	Prompt  string // shown above the password field

	nets  []string // tests only
	match string

	mu     sync.Mutex
	conn   *net.UnixConn
	in     *json.Decoder
	gone   chan struct{}
	id     int
	device string
	route  Route
}

// launch is replaced in tests, which cannot enter a password.
var launch = func(ctx context.Context, program, socket, spoofer, prompt string) *exec.Cmd {
	sh := quote(program) + " " + Arg + " " + quote(socket) + " " + quote(spoofer)
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	return exec.CommandContext(ctx, "/usr/bin/osascript", "-e",
		`do shell script "`+r.Replace(sh)+`" with prompt "`+r.Replace(prompt)+`" with administrator privileges`)
}

var helperUser uint32 = 0 // whom to expect on the other end

func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// start brings up the helper, unless it already runs. t.mu is held.
func (t *Tunnel) start(ctx context.Context) error {
	if t.conn != nil {
		select {
		case <-t.gone:
			t.conn.Close()
			t.conn, t.device = nil, ""
		default:
			return nil
		}
	}
	program := t.Program
	if program == "" {
		var err error
		if program, err = os.Executable(); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(t.Dir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(t.Dir, "helper.sock")
	_ = os.Remove(path)
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return err
	}
	defer l.Close()
	_ = os.Chmod(path, 0o600)

	pctx, stop := context.WithCancel(context.Background())
	cmd := launch(pctx, program, path, t.Spoofer, t.Prompt)
	var out strings.Builder
	cmd.Stderr = &out
	if err := cmd.Start(); err != nil {
		stop()
		return err
	}
	gone := make(chan struct{})
	go func() { _ = cmd.Wait(); stop(); close(gone) }()

	type accepted struct {
		c   *net.UnixConn
		err error
	}
	got := make(chan accepted, 1)
	go func() {
		for {
			c, err := l.AcceptUnix()
			if err == nil && !fromUser(c, helperUser) {
				c.Close()
				continue
			}
			got <- accepted{c, err}
			return
		}
	}()
	select {
	case a := <-got:
		if a.err != nil {
			stop()
			return a.err
		}
		t.conn, t.in, t.gone = a.c, json.NewDecoder(bufio.NewReader(a.c)), gone
		return nil
	case <-ctx.Done():
		stop() // also closes the password prompt
		return ctx.Err()
	case <-gone:
		if strings.Contains(out.String(), "-128") {
			return ErrCancelled
		}
		return fmt.Errorf("the helper did not start: %s", strings.TrimSpace(out.String()))
	}
}

// fromUser reports whether the other end of c runs as the given user.
func fromUser(c *net.UnixConn, uid uint32) bool {
	raw, err := c.SyscallConn()
	if err != nil {
		return false
	}
	ok := false
	_ = raw.Control(func(fd uintptr) {
		cred, err := unix.GetsockoptXucred(int(fd), unix.SOL_LOCAL, unix.LOCAL_PEERCRED)
		ok = err == nil && cred.Uid == uid
	})
	return ok
}

// call sends r and waits for its answer. t.mu is held.
func (t *Tunnel) call(r request) (reply, error) {
	t.id++
	r.ID = t.id
	_ = t.conn.SetDeadline(time.Now().Add(20 * time.Second))
	defer t.conn.SetDeadline(time.Time{})
	if err := json.NewEncoder(t.conn).Encode(r); err != nil {
		return reply{}, errHelper
	}
	var a reply
	if err := t.in.Decode(&a); err != nil || a.ID != r.ID {
		t.conn.Close() // the helper undoes everything now
		return reply{}, errHelper
	}
	if a.Error != "" {
		return a, errors.New(a.Error)
	}
	return a, nil
}

var errHelper = errors.New("the helper that covers every app stopped")

// Route says how connections to the VPN server leave this Mac. They have to be
// made with Control, or they would end up in the tunnel themselves.
func (t *Tunnel) Route() (Route, error) {
	t.mu.Lock()
	device, old := t.device, t.route
	t.mu.Unlock()
	if device == "" {
		return lookup("1.1.1.1")
	}
	// The tunnel is up, so ask for the route below it.
	if strings.HasPrefix(old.Iface, "utun") {
		if i, err := net.InterfaceByName(old.Iface); err == nil && i.Flags&net.FlagUp != 0 {
			return old, nil
		}
	}
	return lookup("default")
}

// Up covers the whole Mac with the SOCKS proxy on port. hosts stay outside. It
// asks for the password the first time.
func (t *Tunnel) Up(ctx context.Context, port int, r Route, hosts []string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.start(ctx); err != nil {
		return err
	}
	a, err := t.call(request{Cmd: "up", Port: port, Route: r, Hosts: hosts, Nets: t.nets, Match: t.match})
	if err != nil {
		t.device = ""
		return err
	}
	t.device, t.route = a.Device, r
	return nil
}

// CheckURL is loaded by Check. A var so tests can replace it.
var CheckURL = "https://www.cloudflare.com/cdn-cgi/trace"

// Check makes sure that an ordinary connection, one that knows nothing about a
// proxy, really goes through the tunnel and loads a page.
func (t *Tunnel) Check(ctx context.Context) error {
	if err := t.Covers(); err != nil {
		return err
	}
	var err error
	for try := 0; try < 3; try++ {
		if err = load(ctx, CheckURL); err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
	return errors.New("the whole Mac goes through the tunnel now, but pages do not load")
}

// Covers makes sure that macOS sends ordinary traffic into the tunnel.
func (t *Tunnel) Covers() error {
	t.mu.Lock()
	device := t.device
	t.mu.Unlock()
	r, err := lookup("1.1.1.1")
	if err != nil || device == "" || r.Iface != device {
		return errors.New("this Mac did not send its traffic into the tunnel. Another VPN may be in the way")
	}
	return nil
}

func load(ctx context.Context, url string) error {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	tr := &http.Transport{DisableKeepAlives: true} // no Proxy: the point of it
	res, err := (&http.Client{Transport: tr}).Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	_, err = io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
	return err
}

// Down gives the Mac its own route back. The helper stays, so that the next Up
// needs no password.
func (t *Tunnel) Down() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.conn == nil || t.device == "" {
		return nil
	}
	t.device = ""
	_, err := t.call(request{Cmd: "down"})
	return err
}

// Spoof runs the SNI spoofing helper with conf. It ends with Unspoof or Close.
func (t *Tunnel) Spoof(ctx context.Context, conf []byte) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.start(ctx); err != nil {
		return err
	}
	_, err := t.call(request{Cmd: "spoof", Conf: conf})
	return err
}

// Unspoof stops what Spoof started.
func (t *Tunnel) Unspoof() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.conn != nil {
		_, _ = t.call(request{Cmd: "unspoof"})
	}
}

// Gone is closed when the helper has ended; nil while none was started.
func (t *Tunnel) Gone() <-chan struct{} {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.gone
}

// Close ends the helper, which puts everything back, and waits for it.
func (t *Tunnel) Close() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.conn == nil {
		return
	}
	t.conn.Close()
	select {
	case <-t.gone:
	case <-time.After(5 * time.Second):
	}
	t.conn, t.device = nil, ""
}

// lookup asks macOS which way a packet for dest would go.
func lookup(dest string) (Route, error) {
	out, err := exec.Command("/sbin/route", "-n", "get", dest).Output()
	if err != nil {
		return Route{}, errors.New("this Mac is not connected to a network")
	}
	r := parseRoute(string(out))
	if r.Iface == "" {
		return Route{}, errors.New("this Mac is not connected to a network")
	}
	return r, nil
}

func parseRoute(out string) Route {
	var r Route
	for _, line := range strings.Split(out, "\n") {
		k, v, _ := strings.Cut(strings.TrimSpace(line), ":")
		switch v = strings.TrimSpace(v); k {
		case "interface":
			r.Iface = v
		case "gateway":
			if net.ParseIP(v) != nil {
				r.Gateway = v
			}
		}
	}
	return r
}

func itoa(n int) string { return strconv.Itoa(n) }
