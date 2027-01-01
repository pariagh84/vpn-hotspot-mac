package main

import (
	"cmp"
	"context"
	"errors"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"macvpn/convert"
	"macvpn/finder"
	"macvpn/front"
	"macvpn/gateway"
	"macvpn/mtproto"
	"macvpn/tgproxy"
)

// ProxyInfo is a proxy as the app shows it.
type ProxyInfo struct {
	Link    string `json:"link"`
	Web     string `json:"web"`
	Kind    string `json:"kind"`
	Host    string `json:"host"`
	Port    int    `json:"port"`
	Looks   string `json:"looks,omitempty"` // the site it pretends to be
	From    string `json:"from,omitempty"`
	OK      bool   `json:"ok"`
	Ping    int64  `json:"ping,omitempty"`
	Took    int64  `json:"took,omitempty"`
	Country string `json:"country,omitempty"`
	Why     string `json:"why,omitempty"`
}

func info(r finder.Result) ProxyInfo {
	return ProxyInfo{Link: r.Link(), Web: r.WebLink(), Kind: r.Kind, Host: r.Host, Port: r.Port, Looks: r.Masked(), From: r.From,
		OK: r.OK, Ping: r.Ping.Milliseconds(), Took: r.Took.Milliseconds(), Country: r.Country, Why: r.Why}
}

// ProxyStatus tells how far a search has come.
type ProxyStatus struct {
	Running bool        `json:"running"`
	Step    string      `json:"step,omitempty"`
	Places  int         `json:"places"` // searched so far
	Found   int         `json:"found"`
	Done    int         `json:"done"`
	OK      int         `json:"ok"`
	Results []ProxyInfo `json:"results,omitempty"` // best first; while it runs only the working ones
	Error   string      `json:"error,omitempty"`
}

// Exported answers "export".
type Exported struct {
	Format string `json:"format"`
	File   string `json:"file"`
	Text   string `json:"text"`
	Via    bool   `json:"via"` // leads to this device instead of to the proxy
	Error  string `json:"error,omitempty"`
}

const (
	enoughMTProto = 40
	enoughSOCKS5  = 12
	maxTested     = 1500
)

// Replaced in tests.
var (
	search    = finder.Search
	testProxy = finder.Test
)

// findProxies searches the public places, then tests what it found until there
// are enough that work. known are tested first.
func (c *Controller) findProxies(ctx context.Context, known string, cl *http.Client, dial mtproto.Dialer, tell func(ProxyStatus)) {
	st := ProxyStatus{Running: true, Step: "Searching Telegram channels and GitHub"}
	tell(st)
	mine := []finder.Found{}
	for _, p := range tgproxy.Find(known) {
		mine = append(mine, finder.Found{Proxy: p, From: "Your list"})
	}
	sctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	all := search(sctx, cl, func(p finder.Progress) {
		if p.Err == nil {
			st.Places++
			st.Found += p.Count
			tell(st)
		}
	})
	cancel()
	// What other runs found still helps where these places are blocked.
	cache := filepath.Join(c.o.Dir, "proxies.txt")
	if len(all) > 0 {
		c.keep(cache, all)
	} else if ctx.Err() == nil {
		for _, f := range []string{cache, c.o.Seed} {
			b, _ := os.ReadFile(f)
			for _, p := range tgproxy.Find(string(b)) {
				all = append(all, finder.Found{Proxy: p, From: "Saved list"})
			}
		}
	}
	if len(all)+len(mine) == 0 {
		st.Running, st.Error = false, "No list could be loaded. Check your connection and try again."
		tell(st)
		return
	}
	c.scan(ctx, order(mine, all), true, dial, st, tell)
}

// order puts the user's own first, then what channels posted, because that is
// newer than what lists collect. One SOCKS5 proxy comes after three others.
func order(mine, all []finder.Found) []finder.Found {
	rand.Shuffle(len(all), func(i, j int) { all[i], all[j] = all[j], all[i] })
	slices.SortStableFunc(all, func(a, b finder.Found) int {
		rank := func(f finder.Found) int {
			if strings.HasPrefix(f.From, "Telegram") {
				return 0
			}
			return 1
		}
		return cmp.Compare(rank(a), rank(b))
	})
	var mt, so []finder.Found
	for _, f := range all {
		if f.Kind == tgproxy.MTProto {
			mt = append(mt, f)
		} else {
			so = append(so, f)
		}
	}
	out := mine
	seen := map[string]bool{}
	for _, f := range mine {
		seen[f.ID()] = true
	}
	add := func(l *[]finder.Found) {
		if len(*l) > 0 {
			if f := (*l)[0]; !seen[f.ID()] {
				seen[f.ID()] = true
				out = append(out, f)
			}
			*l = (*l)[1:]
		}
	}
	for len(mt)+len(so) > 0 && len(out) < maxTested {
		add(&mt)
		add(&mt)
		add(&mt)
		add(&so)
	}
	return out
}

func (c *Controller) keep(path string, all []finder.Found) {
	var b strings.Builder
	for i, f := range all {
		if i == 3000 {
			break
		}
		b.WriteString(f.Link() + "\n")
	}
	_ = os.MkdirAll(c.o.Dir, 0o700)
	_ = os.WriteFile(path, []byte(b.String()), 0o600)
}

// scan tests list. With enough set it stops when enough of them work.
func (c *Controller) scan(ctx context.Context, list []finder.Found, stop bool, dial mtproto.Dialer, st ProxyStatus, tell func(ProxyStatus)) {
	st.Running, st.Step = true, "Testing each proxy"
	st.Found = max(st.Found, len(list))
	tell(st)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var mt, so int
	best := map[string]finder.Result{}
	sorted := func(onlyGood bool) []ProxyInfo {
		l := make([]finder.Result, 0, len(best))
		for _, r := range best {
			if r.OK || !onlyGood {
				l = append(l, r)
			}
		}
		slices.SortFunc(l, func(a, b finder.Result) int {
			return cmp.Or(finder.Better(a, b), strings.Compare(a.ID(), b.ID()))
		})
		out := make([]ProxyInfo, len(l))
		for i, r := range l {
			out[i] = info(r)
		}
		return out
	}
	stopped, last := false, time.Time{}
	finder.ScanWith(ctx, func(ctx context.Context, f finder.Found) finder.Result { return testProxy(ctx, dial, f) }, list, 48, func(r finder.Result) {
		if _, again := best[r.ID()]; !again {
			st.Done++
			if r.OK && r.Kind == tgproxy.MTProto {
				mt++
			} else if r.OK {
				so++
			}
		} else {
			st.Step = "Checking the best ones again"
		}
		best[r.ID()] = r
		if stop && !stopped && (mt >= enoughMTProto || so >= enoughSOCKS5) {
			stopped = true
		}
		if time.Since(last) > 250*time.Millisecond {
			last = time.Now()
			st.Results = sorted(true)
			st.OK = len(st.Results)
			tell(st)
		}
	}, func() bool { return stopped })
	st.Running, st.Step = false, ""
	st.Results = sorted(stop)
	st.OK = 0
	for _, r := range st.Results {
		if r.OK {
			st.OK++
		}
	}
	if ctx.Err() == nil || st.OK > 0 {
		tell(st)
	}
}

// telegramTest runs the commands that are about proxies.
func (c *Controller) telegramTest(ctx context.Context, cmd Command, dial mtproto.Dialer) {
	tell := func(s ProxyStatus) { c.emit(Event{Event: "proxies", Proxies: &s}) }
	if cmd.Cmd == "findProxies" {
		cl := c.client()
		defer cl.CloseIdleConnections()
		c.findProxies(ctx, cmd.Text, cl, dial, tell)
		return
	}
	var list []finder.Found
	for _, p := range tgproxy.Find(cmd.Text) {
		list = append(list, finder.Found{Proxy: p})
	}
	if len(list) == 0 {
		tell(ProxyStatus{Error: "There is no Telegram proxy in this text."})
		return
	}
	c.scan(ctx, list, false, dial, ProxyStatus{}, tell)
}

// readProxies answers "readProxies" with the proxies in a text, untested.
func (c *Controller) readProxies(text string) {
	list := []ProxyInfo{}
	for _, p := range tgproxy.Find(text) {
		list = append(list, info(finder.Result{Found: finder.Found{Proxy: p}}))
	}
	c.emit(Event{Event: "read", Read: &list})
}

// export writes the proxies in cmd.Text in another app's format. MTProto cannot
// serve as a VPN by itself, so then the file leads to this device, which has to
// share its connection.
func (c *Controller) export(cmd Command) {
	out := Exported{Format: cmd.Format}
	list := tgproxy.Find(cmd.Text)
	i := slices.IndexFunc(convert.Formats, func(f convert.Format) bool { return f.ID == cmd.Format })
	var err error
	switch {
	case i < 0:
		err = errors.New("unknown format")
	case !convert.Formats[i].VPN:
		out.File = convert.Formats[i].File
		out.Text, err = convert.Telegram(cmd.Format, list)
	default:
		out.File = convert.Formats[i].File
		var servers []convert.Server
		for _, p := range list {
			if s, ok := convert.FromProxy(p); ok {
				servers = append(servers, s)
			} else {
				out.Via = true
			}
		}
		if out.Via {
			c.mu.Lock()
			st := c.last
			c.mu.Unlock()
			if st.Running {
				servers = append([]convert.Server{{Kind: "ss", Name: c.o.Name, Host: st.IP, Port: st.SSPort, Method: front.SSMethod, Pass: st.Password}}, servers...)
			} else if len(servers) == 0 {
				err = errors.New("share")
			}
		}
		if err == nil {
			out.Text, err = convert.VPN(cmd.Format, servers)
		}
	}
	if err != nil {
		out.Error = err.Error()
	}
	c.emit(Event{Event: "exported", Exported: &out})
}

// Replaced in tests.
var (
	watchEvery = 45 * time.Second
	second     = (*Controller).openPsiphon
)

// openTelegram makes one tunnel for the whole device out of a Telegram proxy. A
// SOCKS5 proxy carries everything. An MTProto proxy carries Telegram, and a
// second tunnel carries the rest. When the proxy stops working, one of the
// others in the list takes over.
func (c *Controller) openTelegram(ctx context.Context, cmd Command) (*tunnel, error) {
	list := tgproxy.Find(cmd.Text)
	if len(list) == 0 {
		return nil, errFinal{errors.New("choose a proxy first")}
	}
	dial := mtproto.Dialer(outer(cmd.way))
	c.emit(Event{Event: "progress", Detail: "Checking the proxy"})
	now := c.firstGood(ctx, dial, list, "")
	if now == nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errFinal{errors.New("none of your chosen proxies answers now. Search again or choose another one")}
	}
	gw, err := gateway.Start(0, dial)
	if err != nil {
		return nil, err
	}
	use := func(p tgproxy.Proxy) {
		if p.Kind == tgproxy.SOCKS5 {
			gw.UseProxy(nil)
			gw.UseOther(gateway.Through(dial, p.Addr(), p.User, p.Pass))
		} else {
			gw.UseProxy(&p)
		}
		c.emit(Event{Event: "using", Detail: p.Link()})
	}
	rest := &tunnel{close: func() {}}
	if now.Kind == tgproxy.MTProto {
		c.emit(Event{Event: "progress", Detail: "Telegram is ready. Opening the second tunnel for everything else"})
		if rest, err = second(c, ctx, cmd.Region, cmd.Options, cmd.way); err != nil {
			gw.Close()
			return nil, err
		}
		gw.UseOther(gateway.Through((&net.Dialer{}).DialContext, net.JoinHostPort("127.0.0.1", strconv.Itoa(rest.up.SocksPort)), "", ""))
	}
	use(*now)
	kind := now.Kind
	same := slices.DeleteFunc(slices.Clone(list), func(p tgproxy.Proxy) bool { return p.Kind != kind })
	wctx, stop := context.WithCancel(context.Background())
	done, ended := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(ended)
		cur, bad := *now, 0
		for {
			select {
			case <-wctx.Done():
				return
			case <-rest.done:
				close(done)
				return
			case <-time.After(watchEvery):
			}
			if testProxy(wctx, dial, finder.Found{Proxy: cur}).OK || wctx.Err() != nil {
				bad = 0
				continue
			}
			if bad++; bad < 2 { // one miss can be the network's fault
				continue
			}
			if n := c.firstGood(wctx, dial, same, cur.ID()); n != nil {
				cur, bad = *n, 0
				use(cur)
				c.emit(Event{Event: "notice", Detail: "That proxy stopped working, so a backup took over."})
			} else if kind == tgproxy.SOCKS5 && wctx.Err() == nil {
				close(done)
				return
			}
		}
	}()
	return &tunnel{up: front.Upstream{SocksPort: gw.Port()}, done: done, close: func() {
		stop()
		<-ended
		gw.Close()
		rest.close()
	}}, nil
}

// firstGood returns the first proxy of the list that works. They are tried a few
// at a time, and the order of the list decides among those that answer.
func (c *Controller) firstGood(ctx context.Context, dial mtproto.Dialer, list []tgproxy.Proxy, not string) *tgproxy.Proxy {
	list = slices.DeleteFunc(slices.Clone(list), func(p tgproxy.Proxy) bool { return p.ID() == not })
	for len(list) > 0 && ctx.Err() == nil {
		n := min(4, len(list))
		ok := make([]chan bool, n)
		for i, p := range list[:n] {
			ok[i] = make(chan bool, 1)
			go func() { ok[i] <- testProxy(ctx, dial, finder.Found{Proxy: p}).OK }()
		}
		for i := range ok {
			if <-ok[i] {
				return &list[i]
			}
		}
		list = list[n:]
	}
	return nil
}
