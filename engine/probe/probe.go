// Package probe finds out which CDN addresses and which site names get through
// on the network this computer is on now.
package probe

import (
	"context"
	"crypto/tls"
	_ "embed"
	"errors"
	"io"
	"net"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Dialer opens connections outside any tunnel of ours.
type Dialer func(ctx context.Context, network, addr string) (net.Conn, error)

// Result is one tested address or site.
type Result struct {
	Name string `json:"name"`
	OK   bool   `json:"ok"`
	Ping int64  `json:"ping,omitempty"` // ms until the server picked up; 0 if it never did
	Took int64  `json:"took,omitempty"` // ms until it had answered the greeting
	Why  string `json:"why,omitempty"`
}

var split = regexp.MustCompile(`[^0-9a-zA-Z./:_-]+`)

// Edges picks the IPv4 addresses and ranges out of any text, such as a whole
// message from a channel. Each is given once. An address may carry a port,
// which is dropped, because CDN fronting always uses 443.
func Edges(text string) []string {
	var out []string
	seen := map[string]bool{}
	for _, s := range split.Split(latin(text), -1) {
		s = strings.Trim(s, ".,:-_/")
		if h, p, ok := strings.Cut(s, ":"); ok {
			if _, err := strconv.ParseUint(p, 10, 16); err != nil {
				continue
			}
			s = h
		}
		if p, err := netip.ParsePrefix(s); err == nil {
			if !p.Addr().Is4() || !public(p.Addr()) || p.Bits() < 8 {
				continue
			}
			s = p.Masked().String()
		} else if ip, err := netip.ParseAddr(s); err != nil || !ip.Is4() || !public(ip) {
			continue
		}
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func public(ip netip.Addr) bool { return ip.IsGlobalUnicast() && !ip.IsPrivate() }

// latin turns Persian and Arabic digits into 0-9.
func latin(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= '۰' && r <= '۹':
			return r - '۰' + '0'
		case r >= '٠' && r <= '٩':
			return r - '٠' + '0'
		}
		return r
	}, s)
}

var host = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z][a-z0-9-]{0,61}[a-z0-9]$`)

// Names picks the host names out of a text.
func Names(text string) []string {
	var out []string
	seen := map[string]bool{}
	for _, s := range split.Split(strings.ToLower(text), -1) {
		s = strings.Trim(s, ".:-_/")
		if len(s) <= 219 && host.MatchString(s) && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

//go:embed sites.txt
var sites string

// Sites lists names that censors often allow, from sni-spoofing-rust.
func Sites() []string {
	var out []string
	for _, l := range strings.Split(sites, "\n") {
		if l = strings.TrimSpace(l); l != "" && l[0] != '#' {
			out = append(out, l)
		}
	}
	return out
}

// Edge tests one CDN address. sni may be empty, which sends no site name.
func Edge(ctx context.Context, dial Dialer, ip, sni string, limit time.Duration) Result {
	r := greet(ctx, dial, net.JoinHostPort(ip, "443"), sni, limit)
	r.Name = ip
	return r
}

// Site tests whether the filter lets a greeting with the given name through to
// a CDN address. Whatever the CDN itself thinks of the name does not matter.
func Site(ctx context.Context, dial Dialer, target, name string, limit time.Duration) Result {
	r := greet(ctx, dial, target, name, limit)
	r.Name = name
	return r
}

func greet(ctx context.Context, dial Dialer, addr, sni string, limit time.Duration) (r Result) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	start := time.Now()
	c, err := dial(ctx, "tcp", addr)
	if err != nil {
		r.Why = "does not answer"
		return r
	}
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	r.Ping = max(1, time.Since(start).Milliseconds())
	seen := &first{Conn: c}
	// Only the greeting matters here. Nothing is sent over this connection, and
	// the tunnel checks certificates by itself.
	err = tls.Client(seen, &tls.Config{ServerName: sni, InsecureSkipVerify: true}).HandshakeContext(ctx)
	r.Took = max(1, time.Since(start).Milliseconds())
	var alert tls.AlertError
	var op *net.OpError
	switch {
	case err == nil:
		r.OK = true
	case seen.kind == 0x16:
		r.OK = true // it greeted back, which is all that a filter could have stopped
	case errors.As(err, &alert), seen.kind == 0x15:
		r.Why = "refuses this greeting"
	case ctx.Err() != nil:
		r.Why = "blocked or too slow"
	case errors.Is(err, io.EOF), errors.As(err, &op):
		r.Why = "blocked"
	default:
		r.Why = "gives a wrong answer"
	}
	return r
}

// first remembers the first byte received: 0x16 is a greeting, 0x15 an alert.
type first struct {
	net.Conn
	kind byte
}

func (f *first) Read(b []byte) (int, error) {
	n, err := f.Conn.Read(b)
	if f.kind == 0 && n > 0 {
		f.kind = b[0]
	}
	return n, err
}

// Each runs test on every name, parallel at a time, and reports results as they
// come, one at a time.
func Each(ctx context.Context, names []string, parallel int, test func(string) Result, on func(Result)) {
	next := make(chan string)
	var wg sync.WaitGroup
	var mu sync.Mutex
	for range min(parallel, len(names)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := range next {
				r := test(n)
				if ctx.Err() != nil {
					continue
				}
				mu.Lock()
				on(r)
				mu.Unlock()
			}
		}()
	}
	defer wg.Wait()
	defer close(next)
	for _, n := range names {
		select {
		case next <- n:
		case <-ctx.Done():
			return
		}
	}
}
