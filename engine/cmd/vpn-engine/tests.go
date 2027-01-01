package main

import (
	"cmp"
	"context"
	"fmt"
	"math/rand/v2"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"macvpn/fulltunnel"
	"macvpn/mtproto"
	"macvpn/probe"
	"macvpn/spoof"
)

// TestStatus tells how far a test has come. Results are sorted, best first.
type TestStatus struct {
	Kind    string         `json:"kind"` // edges or sites
	Running bool           `json:"running"`
	Total   int            `json:"total"`
	Done    int            `json:"done"`
	OK      int            `json:"ok"`
	Results []probe.Result `json:"results,omitempty"` // only the working ones while it runs
	Error   string         `json:"error,omitempty"`
}

const (
	maxEdges    = 512
	enoughSites = 24
	// A Cloudflare address, for finding sites before a server is entered.
	anyTarget = "104.18.4.130:443"
)

// outer dials outside our own tunnel, so that a test says something about the
// network and not about the tunnel.
func outer(way fulltunnel.Route) probe.Dialer {
	if way.Iface != "" {
		return way.Dial
	}
	return (&net.Dialer{}).DialContext
}

// client uses the connection that the user has now: our tunnel, another VPN that
// works as a proxy, or whatever the system does.
func (c *Controller) client() *http.Client {
	c.mu.Lock()
	f := c.main
	c.mu.Unlock()
	if f != nil {
		return f.Client()
	}
	tr := &http.Transport{}
	if _, socks := systemRoute(); socks != 0 {
		tr.Proxy = http.ProxyURL(&url.URL{Scheme: "socks5h", Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(socks))})
	}
	return &http.Client{Transport: tr}
}

func (c *Controller) stopTest() {
	c.mu.Lock()
	end := c.endTest
	c.endTest = nil
	c.mu.Unlock()
	if end != nil {
		end()
	}
}

func (c *Controller) startTest(cmd Command) {
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan struct{})
	c.mu.Lock()
	c.endTest = func() { cancel(); <-ended }
	c.mu.Unlock()
	go func() {
		defer close(ended)
		defer cancel()
		if cmd.Cmd == "check" {
			cl := c.client()
			defer cl.CloseIdleConnections()
			probe.Run(ctx, cl, func(s probe.Check) { c.emit(Event{Event: "check", Check: &s}) })
			return
		}
		way, _ := c.full.Route()
		if strings.HasSuffix(cmd.Cmd, "Proxies") {
			c.telegramTest(ctx, cmd, mtproto.Dialer(outer(way)))
			return
		}
		c.test(ctx, cmd, outer(way), func(s TestStatus) { c.emit(Event{Event: "test", Test: &s}) })
	}()
}

func (c *Controller) test(ctx context.Context, cmd Command, dial probe.Dialer, tell func(TestStatus)) {
	st := TestStatus{Kind: "sites", Running: true}
	var names []string
	var one func(string) probe.Result
	parallel, enough := 24, 0
	switch cmd.Cmd {
	case "testEdges":
		st.Kind = "edges"
		sni := ""
		if cmd.Options != nil {
			if l := probe.Names(cmd.Options.SNI); len(l) > 0 {
				sni = l[0]
			}
			names = addresses(probe.Edges(cmd.Options.Edges))
		}
		if len(names) == 0 {
			st.Running, st.Error = false, "There is no address in this text yet."
			tell(st)
			return
		}
		one = func(ip string) probe.Result { return probe.Edge(ctx, dial, ip, sni, 5*time.Second) }
	default:
		target := anyTarget
		if cmd.Spoof != nil && cmd.Spoof.Link != "" {
			s := *cmd.Spoof
			s.SNI = "www.example.com" // only the address is needed
			plan, err := spoof.Prepare(ctx, s, 1)
			if err != nil {
				st.Running, st.Error = false, sentence(err.Error())
				tell(st)
				return
			}
			target = plan.Target
		}
		if cmd.Cmd == "testSite" {
			if cmd.Spoof != nil {
				names = probe.Names(cmd.Spoof.SNI)
			}
			if len(names) == 0 {
				st.Running, st.Error = false, "Enter a site such as www.example.com."
				tell(st)
				return
			}
		} else {
			names, enough = probe.Sites(), enoughSites
			rand.Shuffle(len(names), func(i, j int) { names[i], names[j] = names[j], names[i] })
		}
		one = func(n string) probe.Result { return probe.Site(ctx, dial, target, n, 5*time.Second) }
	}
	st.Total = len(names)
	tell(st)
	tctx, stop := context.WithCancel(ctx)
	defer stop()
	var all []probe.Result
	last := time.Now()
	probe.Each(tctx, names, parallel, one, func(r probe.Result) {
		all = append(all, r)
		st.Done++
		if r.OK {
			st.OK++
		}
		if enough > 0 && st.OK >= enough {
			stop()
		}
		if time.Since(last) > 200*time.Millisecond {
			last = time.Now()
			st.Results = best(all, true)
			tell(st)
		}
	})
	st.Running = false
	st.Results = best(all, st.Kind == "sites" && cmd.Cmd != "testSite")
	tell(st)
}

func best(all []probe.Result, working bool) []probe.Result {
	l := slices.Clone(all)
	if working {
		l = slices.DeleteFunc(l, func(r probe.Result) bool { return !r.OK })
	}
	slices.SortFunc(l, func(a, b probe.Result) int {
		if a.OK != b.OK {
			if a.OK {
				return -1
			}
			return 1
		}
		if (a.Ping > 0) != (b.Ping > 0) {
			return cmp.Compare(b.Ping, a.Ping)
		}
		return cmp.Or(cmp.Compare(a.Took, b.Took), strings.Compare(a.Name, b.Name))
	})
	return l
}

// addresses replaces each range by a few addresses in it, picked at random.
func addresses(edges []string) []string {
	var out []string
	for _, e := range edges {
		p, err := netip.ParsePrefix(e)
		if err != nil {
			out = append(out, e)
			continue
		}
		b := p.Addr().As4()
		base := uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
		size := uint32(1) << (32 - p.Bits())
		seen := map[uint32]bool{}
		for range min(size, 8) {
			n := rand.Uint32N(size)
			if !seen[n] {
				seen[n] = true
				v := base + n
				out = append(out, netip.AddrFrom4([4]byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)}).String())
			}
		}
	}
	return out[:min(len(out), maxEdges)]
}

// liveEdges leaves out the addresses that do not even pick up on this network,
// so that no time is lost with them. Ranges are kept as they are.
func (c *Controller) liveEdges(ctx context.Context, edges []string, way fulltunnel.Route) []string {
	var single, keep []string
	for _, e := range edges {
		if strings.Contains(e, "/") {
			keep = append(keep, e)
		} else {
			single = append(single, e)
		}
	}
	if len(single) == 0 {
		return keep
	}
	c.emit(Event{Event: "progress", Detail: fmt.Sprintf("Testing your %d CDN addresses", len(single))})
	single, rest := single[:min(len(single), maxEdges)], single[min(len(single), maxEdges):]
	dial, n := outer(way), 0
	probe.Each(ctx, single, 64, func(ip string) probe.Result {
		return probe.Edge(ctx, dial, ip, "", 3*time.Second)
	}, func(r probe.Result) {
		if r.Ping > 0 { // the site name may matter for the rest, and the core tries all
			keep = append(keep, r.Name)
			n++
		}
	})
	msg := fmt.Sprintf("%d of your %d CDN addresses answer", n, len(single))
	if n == 0 {
		msg = "None of your CDN addresses answer here, so the built-in ones are used"
	}
	c.emit(Event{Event: "progress", Detail: msg})
	return append(keep, rest...)
}

func sentence(s string) string { return strings.ToUpper(s[:1]) + s[1:] + "." }
