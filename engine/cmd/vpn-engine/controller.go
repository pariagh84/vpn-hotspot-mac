package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"macvpn/configfile"
	"macvpn/convert"
	"macvpn/front"
	"macvpn/fulltunnel"
	"macvpn/inject"
	"macvpn/probe"
	"macvpn/psiphon"
	"macvpn/spoof"
	"macvpn/sysproxy"
)

// Options are fixed when the engine starts.
type Options struct {
	Dir, Core, PsiphonConfig, Servers, Spoofer, Name, Seed string
	BasePort                                               int
	KeepProxy                                              bool
	ShareOther                                             bool // share whatever VPN this Mac is using
}

// Event is one line to the app. Event names which fields matter.
type Event struct {
	Event   string       `json:"event"` // state, country, regions, traffic, share, file, progress, test, check, proxies, read, using, formats, exported, notice
	State   string       `json:"state,omitempty"`
	Detail  string       `json:"detail,omitempty"`
	Country string       `json:"country,omitempty"`
	Ms      int64        `json:"ms,omitempty"`
	Regions []string     `json:"regions,omitempty"`
	Up      int64        `json:"up,omitempty"`
	Down    int64        `json:"down,omitempty"`
	Share   *ShareStatus `json:"share,omitempty"`
	File    *FileStatus  `json:"file,omitempty"`
	Test    *TestStatus  `json:"test,omitempty"`
	Check   *probe.Check `json:"check,omitempty"`

	Proxies  *ProxyStatus     `json:"proxies,omitempty"`
	Read     *[]ProxyInfo     `json:"read,omitempty"`
	Formats  []convert.Format `json:"formats,omitempty"`
	Exported *Exported        `json:"exported,omitempty"`
	QR       *QR              `json:"qr,omitempty"`
}

// ShareStatus tells the app what to show about sharing.
type ShareStatus struct {
	On      bool   `json:"on"`      // the user wants it
	Running bool   `json:"running"` // phones can connect now
	Why     string `json:"why,omitempty"`
	Link    string `json:"link,omitempty"`
	IPhone  bool   `json:"iphone"`
	Hosting bool   `json:"hosting"`
	front.Share
}

// FileStatus answers "inspect". It never holds a server's address or password.
type FileStatus struct {
	Path  string `json:"path"`
	Error string `json:"error,omitempty"`
	configfile.Info
}

// States of a connection.
const (
	Off        = "off"
	Connecting = "connecting"
	Connected  = "connected"
	Failed     = "failed"
)

// session is one wish to be connected, from the press of the button to the next.
type session struct {
	cmd    Command
	cancel context.CancelFunc
	ended  chan struct{}
}

// systemProxy is the Mac's proxy setting.
type systemProxy interface {
	Enable(socks, http int) error
	Restore() error
}

// wholeMac sends the traffic of every app into a local port.
type wholeMac interface {
	Route() (fulltunnel.Route, error)
	Up(ctx context.Context, port int, r fulltunnel.Route, outside []string) error
	Check(context.Context) error
	Gone() <-chan struct{}
	Down() error
	Spoof(ctx context.Context, conf []byte) error
	Unspoof()
	Close()
}

// Controller carries out commands.
type Controller struct {
	o     Options
	emit  func(Event)
	proxy systemProxy
	full  wholeMac
	dial  func(context.Context, Command) (*tunnel, error)

	shareMu sync.Mutex // one updateShare at a time; taken before mu
	mu      sync.Mutex
	sess    *session
	up      bool
	main    *front.Front
	shareOn bool
	shared  *front.Front
	shareAt front.Share // what shared listens on
	shareTo int         // and the port it feeds
	last    ShareStatus
	name    string
	endTest func() // stops the test that runs now

	stop chan struct{}
	wg   sync.WaitGroup
}

// New returns an idle controller and undoes whatever a crash left behind.
func New(o Options, emit func(Event)) *Controller {
	return newController(o, emit, sysproxy.New(o.Dir), nil)
}

func newController(o Options, emit func(Event), p systemProxy, dial func(context.Context, Command) (*tunnel, error)) *Controller {
	c := &Controller{o: o, emit: emit, proxy: p, dial: dial, stop: make(chan struct{}), name: "Mac"}
	if dial == nil {
		c.dial = c.open
	}
	askForTunnel(emit)
	c.full = &fulltunnel.Tunnel{Dir: o.Dir, Spoofer: o.Spoofer,
		Prompt: o.Name + " needs your Mac's password to cover every app. It is asked once, until you quit."}
	if !o.KeepProxy {
		if err := c.proxy.Restore(); err != nil {
			emit(Event{Event: "notice", Detail: "Could not put back your proxy settings: " + err.Error()})
		}
	}
	emit(Event{Event: "state", State: Off})
	c.wg.Add(1)
	go c.watch()
	return c
}

// Do carries out one command. Commands arrive one at a time.
func (c *Controller) Do(cmd Command) {
	switch cmd.Cmd {
	case "connect":
		c.end()
		ctx, cancel := context.WithCancel(context.Background())
		s := &session{cmd: cmd, cancel: cancel, ended: make(chan struct{})}
		c.mu.Lock()
		c.sess = s
		c.mu.Unlock()
		go func() { defer close(s.ended); c.run(ctx, cmd) }()
	case "disconnect":
		c.end()
		c.state(Off, "")
	case "share":
		c.mu.Lock()
		c.shareOn = cmd.On
		if cmd.Name != "" {
			c.name = cmd.Name
		}
		c.mu.Unlock()
		c.updateShare()
	case "inspect":
		st := FileStatus{Path: cmd.Path}
		if f, err := configfile.Load(cmd.Path); err != nil {
			st.Error = err.Error()
		} else {
			st.Info = f.Info
		}
		c.emit(Event{Event: "file", File: &st})
	case "testEdges", "findSites", "testSite", "check", "findProxies", "testProxies":
		c.stopTest()
		c.startTest(cmd)
	case "readProxies":
		c.readProxies(cmd.Text)
	case "formats":
		c.emit(Event{Event: "formats", Formats: convert.Formats})
	case "export":
		c.export(cmd)
	case "qr":
		c.emit(Event{Event: "qr", Detail: cmd.Text, QR: drawQR(cmd.Text)})
	case "stopTest":
		c.stopTest()
	case "network": // only Android sends it
		setNetwork(cmd)
		c.updateShare()
	case "newPassword":
		if _, err := front.NewShare(c.o.Dir); err != nil {
			c.emit(Event{Event: "notice", Detail: err.Error()})
		}
		c.updateShare()
	}
}

// Shutdown ends everything and puts the Mac's settings back.
func (c *Controller) Shutdown() {
	close(c.stop)
	c.stopTest()
	c.wg.Wait()
	c.end()
	c.mu.Lock()
	c.shared.Close()
	c.shared = nil
	c.mu.Unlock()
	c.full.Close()
}

func (c *Controller) end() {
	c.mu.Lock()
	s := c.sess
	c.sess = nil
	c.mu.Unlock()
	if s != nil {
		s.cancel()
		<-s.ended
	}
}

func (c *Controller) state(s, detail string) {
	c.mu.Lock()
	c.up = s == Connected
	c.mu.Unlock()
	c.emit(Event{Event: "state", State: s, Detail: detail})
	c.updateShare()
}

// tunnel is a live connection made by one of the modes.
type tunnel struct {
	up      front.Upstream
	done    <-chan struct{}
	close   func()
	outside []string // addresses that must not go through the tunnel
}

// errFinal marks a problem that trying again cannot fix.
type errFinal struct{ error }

// run keeps the connection up until ctx ends. The system proxy stays set while
// it reconnects, so that nothing slips out unprotected in between.
func (c *Controller) run(ctx context.Context, cmd Command) {
	proxySet, covered := false, false
	defer func() {
		if covered {
			if err := c.full.Down(); err != nil {
				c.emit(Event{Event: "notice", Detail: err.Error()})
			}
		}
		if proxySet {
			if err := c.proxy.Restore(); err != nil {
				c.emit(Event{Event: "notice", Detail: "Could not put back your proxy settings: " + err.Error()})
			}
		}
	}()
	connectedBefore := false
	for try := 0; ; try++ {
		msg := ""
		if connectedBefore {
			msg = "Reconnecting"
		}
		c.state(Connecting, msg)
		var t *tunnel
		var err error
		if cmd.Full {
			cmd.way, err = c.full.Route()
		}
		if err == nil {
			t, err = c.dial(ctx, cmd)
		}
		if err == nil {
			err = c.serve(ctx, cmd, t, &proxySet, &covered, func() { try = 0; connectedBefore = true })
			t.close()
		}
		if ctx.Err() != nil {
			return
		}
		var final errFinal
		if errors.As(err, &final) || (!connectedBefore && try >= 2) {
			c.state(Failed, err.Error())
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(min(time.Duration(1<<min(try, 5))*time.Second, 20*time.Second)):
		}
	}
}

// serve puts the local proxies in front of t and returns when t ends.
func (c *Controller) serve(ctx context.Context, cmd Command, t *tunnel, proxySet, covered *bool, onUp func()) error {
	socks, http := c.o.BasePort, c.o.BasePort+1
	t.up.Way = cmd.way
	f, err := front.Start(front.Config{LocalSocks: socks, LocalHTTP: http, Upstream: t.up})
	if err != nil {
		return errFinal{fmt.Errorf("another app is using port %d or %d. Close it and try again", socks, http)}
	}
	defer f.Close()
	// "Connected" has to mean that pages load, so load one first.
	var country string
	var took time.Duration
	for i := 0; ; i++ {
		pctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		country, took, err = f.Probe(pctx)
		cancel()
		if err == nil || i == 1 || ctx.Err() != nil {
			break
		}
	}
	if err != nil {
		return errors.New("the server answered, but pages do not load through it")
	}
	var gone <-chan struct{}
	if cmd.Full {
		c.state(Connecting, "Covering every app")
		if err := c.full.Up(ctx, socks, cmd.way, t.outside); err != nil {
			return errFinal{err} // trying again would ask for the password again
		}
		*covered = true
		if err := c.full.Check(ctx); err != nil {
			return errFinal{err}
		}
		gone = c.full.Gone()
	} else if !c.o.KeepProxy && !*proxySet {
		if err := c.proxy.Enable(socks, http); err != nil {
			return errFinal{fmt.Errorf("could not set the Mac's proxy: %w", err)}
		}
		*proxySet = true
	}
	c.mu.Lock()
	c.main = f
	c.mu.Unlock()
	defer func() { c.mu.Lock(); c.main = nil; c.mu.Unlock() }()
	onUp()
	c.emit(Event{Event: "country", Country: country, Ms: took.Milliseconds()})
	c.state(Connected, "")
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.done:
		return errors.New("the connection was lost")
	case <-gone:
		return errFinal{errors.New("the helper that covers every app stopped. Connect again")}
	}
}

func (c *Controller) open(ctx context.Context, cmd Command) (*tunnel, error) {
	switch cmd.Mode {
	case "psiphon":
		return c.openPsiphon(ctx, cmd.Region, cmd.Options, cmd.way)
	case "inject":
		if cmd.Inject == nil {
			return nil, errFinal{errors.New("enter the server details")}
		}
		return c.openInject(ctx, *cmd.Inject, cmd.way)
	case "spoof":
		return c.openSpoof(ctx, cmd.Spoof)
	case "telegram":
		return c.openTelegram(ctx, cmd)
	case "file":
		return c.openFile(ctx, cmd.Path, cmd.way)
	}
	return nil, errFinal{fmt.Errorf("unknown mode %q", cmd.Mode)}
}

func (c *Controller) openInject(ctx context.Context, s inject.Config, way fulltunnel.Route) (*tunnel, error) {
	if way.Iface != "" {
		s.Dial = way.Dial
	}
	if err := s.Validate(); err != nil {
		return nil, errFinal{err}
	}
	t, err := inject.Start(ctx, s, func(k string) error { return c.checkKey(s, k) })
	if errors.Is(err, inject.ErrLogin) {
		return nil, errFinal{err}
	}
	if err != nil {
		return nil, err
	}
	return &tunnel{up: front.Upstream{SocksPort: t.Port}, done: t.Done(), close: t.Close}, nil
}

// openFile connects with a file from another app. Problems are told without the
// server's address, which the sender chose to hide.
func (c *Controller) openFile(ctx context.Context, path string, way fulltunnel.Route) (*tunnel, error) {
	f, err := configfile.Load(path)
	if err != nil {
		return nil, errFinal{err}
	}
	if f.Outbound != nil {
		return &tunnel{up: front.Upstream{Outbound: f.Outbound}, close: func() {}}, nil
	}
	t, err := c.openInject(ctx, *f.Inject, way)
	if errors.Is(err, inject.ErrLogin) {
		return nil, errFinal{errors.New("the server refused the login in this file. Ask the sender for a newer one")}
	}
	if err != nil {
		msg, _, _ := strings.Cut(err.Error(), ": ")
		var final errFinal
		if errors.As(err, &final) {
			return nil, errFinal{errors.New(msg)}
		}
		return nil, errors.New(msg)
	}
	return t, nil
}

func (c *Controller) openPsiphon(ctx context.Context, region string, o *psiphon.Choice, way fulltunnel.Route) (*tunnel, error) {
	var edges []string
	if o != nil && o.UsesCDN() {
		edges = c.liveEdges(ctx, probe.Edges(o.Edges), way)
	}
	if o == nil || !o.TwoSteps() {
		return c.startPsiphon(ctx, region, o, edges, false, way, 5*time.Minute)
	}
	c.emit(Event{Event: "progress", Detail: "Trying Shir o Khorshid relays"})
	t, err := c.startPsiphon(ctx, region, o, edges, false, way, 2*time.Minute)
	if err == nil || ctx.Err() != nil {
		return t, err
	}
	c.emit(Event{Event: "progress", Detail: "Trying public relays"})
	return c.startPsiphon(ctx, region, o, edges, true, way, 5*time.Minute)
}

func (c *Controller) startPsiphon(ctx context.Context, region string, o *psiphon.Choice, edges []string, public bool, way fulltunnel.Route, limit time.Duration) (*tunnel, error) {
	port, err := freePort()
	if err != nil {
		return nil, err
	}
	var dns []string
	if way.Iface != "" {
		dns = fulltunnel.DNS()
	}
	up, down := make(chan struct{}), make(chan struct{})
	connected, lost := false, false
	problem := make(chan string, 1)
	p, err := psiphon.Start(psiphon.Options{Core: c.o.Core, Config: c.o.PsiphonConfig, Servers: c.o.Servers,
		Dir: filepath.Join(c.o.Dir, "psiphon"), Region: region, Port: port, Iface: way.Iface, DNS: dns,
		Choice: o, Edges: edges, Public: public}, func(e psiphon.Event) {
		switch {
		case e.Regions != nil:
			c.emit(Event{Event: "regions", Regions: e.Regions})
		case e.Found:
			c.emit(Event{Event: "progress", Detail: "Found a CDN address that works"})
		case e.Tried > 1 && !connected:
			c.emit(Event{Event: "progress", Detail: fmt.Sprintf("%d CDN addresses tried", e.Tried)})
		case e.Tried > 0:
		case e.Problem != "":
			select {
			case problem <- e.Problem:
			default:
			}
		case e.Connected && !connected:
			connected = true
			close(up)
		case !e.Connected && connected && !lost:
			lost = true
			close(down)
		}
	})
	if err != nil {
		return nil, errFinal{err}
	}
	select {
	case <-up:
	case <-ctx.Done():
		p.Close()
		return nil, ctx.Err()
	case <-p.Done():
		select {
		case m := <-problem:
			return nil, errors.New(m)
		default:
			return nil, errors.New("the tunnel stopped")
		}
	case <-time.After(limit):
		p.Close()
		if o != nil && o.Protocol != "" && o.Protocol != "auto" {
			return nil, errFinal{errors.New("no server answered this way. Choose another protocol under More options")}
		}
		return nil, errors.New("no server answered")
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		select {
		case <-down:
		case <-p.Done():
		}
	}()
	return &tunnel{up: front.Upstream{SocksPort: port}, done: done, close: p.Close}, nil
}

func (c *Controller) openSpoof(ctx context.Context, s *spoof.Config) (*tunnel, error) {
	if s == nil {
		return nil, errFinal{errors.New("enter the server details")}
	}
	port, err := freePort()
	if err != nil {
		return nil, err
	}
	plan, err := spoof.Prepare(ctx, *s, port)
	if err != nil {
		return nil, errFinal{err}
	}
	if err := c.full.Spoof(ctx, plan.Helper); err != nil {
		return nil, errFinal{err} // trying again would ask for the password again
	}
	listening := func() bool {
		conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), time.Second)
		if err == nil {
			conn.Close()
		}
		return err == nil
	}
	for i := 0; !listening(); i++ {
		if i == 30 || ctx.Err() != nil {
			c.full.Unspoof()
			return nil, errors.New("the decoy helper did not start")
		}
		time.Sleep(200 * time.Millisecond)
	}
	sctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		for sctx.Err() == nil && listening() {
			select {
			case <-sctx.Done():
			case <-time.After(5 * time.Second):
			}
		}
	}()
	return &tunnel{up: front.Upstream{Outbound: plan.Outbound}, done: done, outside: []string{plan.Server},
		close: func() { stop(); c.full.Unspoof() }}, nil
}

// checkKey remembers each server's key the first time and refuses a different
// one later, which would mean that somebody else is answering.
func (c *Controller) checkKey(s inject.Config, key string) error {
	path := filepath.Join(c.o.Dir, "known-servers.json")
	known := map[string]string{}
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &known)
	}
	sum := sha256.Sum256([]byte(net.JoinHostPort(s.Host, strconv.Itoa(s.Port))))
	id := hex.EncodeToString(sum[:]) // some addresses come from files that hide them
	if old, ok := known[id]; ok && old != key {
		return errFinal{errors.New("the server's identity has changed, so the connection was stopped. If you expect this, remove the server and add it again")}
	}
	known[id] = key
	b, _ := json.Marshal(known)
	_ = os.MkdirAll(c.o.Dir, 0o700)
	return os.WriteFile(path, b, 0o600)
}

func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

// route finds where a phone's traffic should go: this app's tunnel, else another
// VPN on this Mac. Without either, sharing waits.
func (c *Controller) route() (front.Upstream, string) {
	if !c.o.ShareOther {
		if c.up {
			return front.Upstream{SocksPort: c.o.BasePort, UDP: true}, ""
		}
		return front.Upstream{}, "Connect first. Sharing starts by itself."
	}
	vpn, socks := systemRoute()
	switch {
	case socks != 0:
		return front.Upstream{SocksPort: socks, UDP: true}, ""
	case vpn:
		return front.Upstream{}, ""
	}
	return front.Upstream{}, "No VPN is on. Sharing starts when one connects."
}

// Replaced in tests.
var (
	systemRoute = front.SystemRoute
	addrs       = front.Addrs
)

// updateShare starts, moves or stops sharing to match the network, the tunnel
// and the user's wish.
func (c *Controller) updateShare() {
	c.shareMu.Lock() // also while telling the window, or it could hear the news in the wrong order
	defer c.shareMu.Unlock()
	c.mu.Lock()
	st := ShareStatus{On: c.shareOn}
	var up front.Upstream
	if c.shareOn {
		if as := addrs(); len(as) == 0 {
			st.Why = "This Mac is not on a network that a phone could join."
		} else if s, err := front.LoadShare(c.o.Dir); err != nil {
			st.Why = err.Error()
		} else {
			s.IP = as[0].IP
			st.Share, st.IPhone, st.Hosting = s, as[0].IPhone, as[0].Hosting
			st.Link = s.Link(c.name)
			up, st.Why = c.route()
		}
	}
	want := c.shareOn && st.Why == ""
	if c.shared != nil && (!want || st.Share != c.shareAt || up.SocksPort != c.shareTo) {
		c.shared.Close()
		c.shared = nil
	}
	if want && c.shared == nil {
		s := st.Share
		f, err := front.Start(front.Config{Upstream: up, Share: &s})
		if err != nil {
			if other, ok := front.MovePorts(c.o.Dir, s); ok {
				s, st.Share, st.Link = other, other, other.Link(c.name)
				f, err = front.Start(front.Config{Upstream: up, Share: &s})
			}
		}
		if err != nil {
			st.Why = "Another app is already sharing, or is using the same port."
		} else {
			c.shared, c.shareAt, c.shareTo = f, s, up.SocksPort
		}
	}
	st.Running = c.shared != nil
	changed := st != c.last
	c.last = st
	c.mu.Unlock()
	if changed {
		c.emit(Event{Event: "share", Share: &st})
	}
}

// watch reports traffic every second and follows network changes.
func (c *Controller) watch() {
	defer c.wg.Done()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	var lu, ld int64
	for n := 1; ; n++ {
		select {
		case <-c.stop:
			return
		case <-tick.C:
		}
		if n%4 == 0 {
			c.updateShare()
		}
		c.mu.Lock()
		f := c.main
		if f == nil {
			f = c.shared
		}
		var u, d int64
		if f != nil {
			u, d = f.Traffic()
		}
		c.mu.Unlock()
		if u != lu || d != ld {
			lu, ld = u, d
			c.emit(Event{Event: "traffic", Up: u, Down: d})
		}
	}
}
