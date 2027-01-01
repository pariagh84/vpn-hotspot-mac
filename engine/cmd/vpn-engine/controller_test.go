package main

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"

	"macvpn/front"
	"macvpn/fulltunnel"
	"macvpn/inject"
)

type fakeProxy struct {
	mu   sync.Mutex
	on   bool
	sets int
}

func (p *fakeProxy) Enable(int, int) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.on = true
	p.sets++
	return nil
}
func (p *fakeProxy) Restore() error { p.mu.Lock(); defer p.mu.Unlock(); p.on = false; return nil }
func (p *fakeProxy) get() (bool, int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.on, p.sets
}

// fakeMac stands in for the helper that needs a password.
type fakeMac struct {
	mu    sync.Mutex
	up    bool
	ups   int
	port  int
	fail  error
	check error
	gone  chan struct{}
}

func (m *fakeMac) Route() (fulltunnel.Route, error) { return fulltunnel.Route{Iface: "lo0"}, nil }
func (m *fakeMac) Up(_ context.Context, port int, _ fulltunnel.Route, _ []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ups++
	m.port = port
	m.up = m.fail == nil
	return m.fail
}
func (m *fakeMac) Check(context.Context) error         { return m.check }
func (m *fakeMac) Gone() <-chan struct{}               { return m.gone }
func (m *fakeMac) Down() error                         { m.mu.Lock(); defer m.mu.Unlock(); m.up = false; return nil }
func (m *fakeMac) Spoof(context.Context, []byte) error { return nil }
func (m *fakeMac) Unspoof()                            {}
func (m *fakeMac) Close()                              { _ = m.Down() }
func (m *fakeMac) get() (bool, int)                    { m.mu.Lock(); defer m.mu.Unlock(); return m.up, m.ups }

type rig struct {
	*Controller
	mac    *fakeMac
	t      *testing.T
	proxy  *fakeProxy
	events chan Event
	mu     sync.Mutex
	drop   chan struct{} // closing it breaks the current tunnel
	fail   error
	dials  int
}

// freePair finds two free ports side by side. It stays below the numbers that
// systems hand out by themselves, which other tests could get in the meantime.
func freePair() int {
	for {
		p := 22000 + 2*rand.IntN(5000)
		a, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p))
		if err != nil {
			continue
		}
		b, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p+1))
		a.Close()
		if err == nil {
			b.Close()
			return p
		}
	}
}

func newRig(t *testing.T, o Options) *rig {
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "loc=DE\n") }))
	front.ProbeURL = web.URL
	r := &rig{t: t, proxy: &fakeProxy{on: true}, events: make(chan Event, 500)}
	o.Dir = t.TempDir()
	o.BasePort = freePair()
	r.Controller = newController(o, func(e Event) { r.events <- e }, r.proxy, func(context.Context, Command) (*tunnel, error) {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.dials++
		if r.fail != nil {
			return nil, r.fail
		}
		r.drop = make(chan struct{})
		return &tunnel{done: r.drop, close: func() {}}, nil // goes straight out
	})
	r.mac = &fakeMac{gone: make(chan struct{})}
	r.full = r.mac
	t.Cleanup(func() { r.Shutdown(); web.Close() })
	return r
}

func (r *rig) set(f func()) { r.mu.Lock(); defer r.mu.Unlock(); f() }

func (r *rig) wait(what string, ok func(Event) bool) Event {
	r.t.Helper()
	timeout, why, last := time.After(12*time.Second), "", ""
	for {
		select {
		case e := <-r.events:
			if e.Share != nil {
				why = e.Share.Why
			}
			if e.Event == "state" {
				last = e.State + " " + e.Detail
			}
			if ok(e) {
				return e
			}
		case <-timeout:
			r.t.Fatalf("no %s. Sharing says %q, the connection says %q", what, why, last)
		}
	}
}
func state(s string) func(Event) bool {
	return func(e Event) bool { return e.Event == "state" && e.State == s }
}
func sharing(run bool) func(Event) bool {
	return func(e Event) bool { return e.Event == "share" && e.Share.Running == run }
}

func TestConnectDropReconnectDisconnect(t *testing.T) {
	r := newRig(t, Options{})
	if on, _ := r.proxy.get(); on {
		t.Error("proxy left by a crash was not undone at launch")
	}
	r.Do(Command{Cmd: "connect"})
	if e := r.wait("country", func(e Event) bool { return e.Event == "country" }); e.Country != "DE" {
		t.Errorf("%+v", e)
	}
	r.wait("connection", state(Connected))
	if on, n := r.proxy.get(); !on || n != 1 {
		t.Errorf("proxy on=%v sets=%d", on, n)
	}
	r.set(func() { close(r.drop) })
	r.wait("reconnect", state(Connecting))
	if on, _ := r.proxy.get(); !on {
		t.Error("the Mac went unprotected while reconnecting")
	}
	r.wait("second connection", state(Connected))
	if _, n := r.proxy.get(); n != 1 {
		t.Errorf("the proxy was set %d times, which would lose the user's own settings", n)
	}
	r.Do(Command{Cmd: "disconnect"})
	r.wait("end", state(Off))
	if on, _ := r.proxy.get(); on {
		t.Error("proxy still set after disconnecting")
	}
	c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", r.o.BasePort), time.Second)
	if err == nil {
		c.Close()
		t.Error("the local proxy still listens")
	}
}

func TestFailures(t *testing.T) {
	r := newRig(t, Options{})
	r.set(func() { r.fail = errFinal{inject.ErrLogin} })
	r.Do(Command{Cmd: "connect"})
	if e := r.wait("failure", state(Failed)); e.Detail != "wrong user name or password" || r.dials != 1 {
		t.Errorf("%+v after %d tries", e, r.dials)
	}
	r.set(func() { r.fail = errors.New("no server answered"); r.dials = 0 })
	r.Do(Command{Cmd: "connect"})
	r.wait("failure", state(Failed))
	if r.dials != 3 {
		t.Errorf("%d tries", r.dials)
	}
	if _, n := r.proxy.get(); n != 0 {
		t.Error("the proxy was set without a connection")
	}
}

func TestSharingFollowsTheTunnel(t *testing.T) {
	if len(front.Addrs()) == 0 {
		t.Skip("no local network")
	}
	r := newRig(t, Options{})
	r.Do(Command{Cmd: "share", On: true})
	e := r.wait("explanation", sharing(false))
	if !e.Share.On || e.Share.Why == "" {
		t.Errorf("%+v", e.Share)
	}
	r.Do(Command{Cmd: "connect"})
	e = r.wait("sharing", sharing(true))
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	defer web.Close()
	s := *e.Share
	u := &url.URL{Scheme: "http", User: url.UserPassword(s.User, s.Password), Host: fmt.Sprintf("%s:%d", s.IP, s.HTTPPort)}
	hc := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{Proxy: http.ProxyURL(u), DisableKeepAlives: true}}
	if _, err := hc.Get(web.URL); err != nil { // refused politely: it is on this Mac
		t.Logf("blocked: %v", err)
	}
	open := func() bool {
		c, err := net.DialTimeout("tcp", u.Host, time.Second)
		if err == nil {
			c.Close()
		}
		return err == nil
	}
	if !open() {
		t.Error("not listening for phones")
	}
	r.set(func() { r.fail = errors.New("gone"); close(r.drop) })
	r.wait("pause", sharing(false))
	if open() {
		t.Error("phones could go out unprotected after the tunnel dropped")
	}
	r.set(func() { r.fail = nil })
	e = r.wait("sharing again", sharing(true))
	if e.Share.Password != s.Password {
		t.Error("the password changed, so phones would have to be set up again")
	}
	r.Do(Command{Cmd: "newPassword"})
	if e = r.wait("new password", sharing(true)); e.Share.Password == s.Password {
		t.Error("the password did not change")
	}
	r.Do(Command{Cmd: "share"})
	r.wait("end of sharing", sharing(false))
	if open() {
		t.Error("still listening after sharing was turned off")
	}
}

func TestShareOtherVPN(t *testing.T) {
	if len(front.Addrs()) == 0 {
		t.Skip("no local network")
	}
	defer func(f func() (bool, int)) { systemRoute = f }(systemRoute)
	var mu sync.Mutex
	on := false
	systemRoute = func() (bool, int) { mu.Lock(); defer mu.Unlock(); return on, 0 }
	r := newRig(t, Options{ShareOther: true})
	r.Do(Command{Cmd: "share", On: true})
	r.wait("wait for a VPN", sharing(false))
	mu.Lock()
	on = true
	mu.Unlock()
	r.wait("sharing", sharing(true))
	mu.Lock()
	on = false
	mu.Unlock()
	r.wait("pause when the other VPN stops", sharing(false))
}

func TestServerIdentity(t *testing.T) {
	r := newRig(t, Options{})
	s := inject.Config{Host: "h", Port: 22}
	if err := r.checkKey(s, "A"); err != nil {
		t.Fatal(err)
	}
	if err := r.checkKey(s, "A"); err != nil {
		t.Error(err)
	}
	var final errFinal
	if err := r.checkKey(s, "B"); !errors.As(err, &final) {
		t.Errorf("a changed key was accepted: %v", err)
	}
}

func TestFileErrorsHideTheServer(t *testing.T) {
	var got []Event
	c := &Controller{o: Options{Dir: t.TempDir()}, emit: func(e Event) { got = append(got, e) }}
	c.Do(Command{Cmd: "inspect", Path: "/nowhere/a.ehi"})
	if len(got) != 1 || got[0].File == nil || got[0].File.Error == "" {
		t.Fatalf("%+v", got)
	}
	_, err := c.openFile(context.Background(), "/nowhere/a.ehi", fulltunnel.Route{})
	var final errFinal
	if !errors.As(err, &final) {
		t.Fatal(err)
	}
}

// With Full the tunnel covers the Mac instead of the system proxy, stays while
// reconnecting, and goes when the user disconnects.
func TestWholeMac(t *testing.T) {
	r := newRig(t, Options{})
	r.Do(Command{Cmd: "connect", Full: true})
	r.wait("connected", state(Connected))
	if up, _ := r.mac.get(); !up || r.mac.port != r.o.BasePort {
		t.Fatal("the Mac is not covered")
	}
	if on, sets := r.proxy.get(); on || sets != 0 {
		t.Error("the system proxy was set as well")
	}
	r.set(func() { close(r.drop) })
	r.wait("reconnecting", state(Connecting))
	if up, _ := r.mac.get(); !up {
		t.Error("traffic was let out while reconnecting")
	}
	r.wait("connected again", state(Connected))
	r.Do(Command{Cmd: "disconnect"})
	if up, _ := r.mac.get(); up {
		t.Error("still covered after disconnecting")
	}
}

func TestWholeMacProblems(t *testing.T) {
	r := newRig(t, Options{})
	for name, set := range map[string]func(){
		"no password": func() { r.mac.fail = fulltunnel.ErrCancelled },
		"not routed":  func() { r.mac.check = errors.New("no") },
	} {
		r.mac.fail, r.mac.check = nil, nil
		set()
		_, before := r.mac.get()
		r.Do(Command{Cmd: "connect", Full: true})
		r.wait(name, state(Failed))
		if up, n := r.mac.get(); up || n != before+1 {
			t.Errorf("%s: up %v, asked %d times", name, up, n-before)
		}
	}
	r.mac.fail, r.mac.check = nil, nil
	r.Do(Command{Cmd: "connect", Full: true})
	r.wait("connected", state(Connected))
	close(r.mac.gone)
	r.wait("helper gone", state(Failed))
}
