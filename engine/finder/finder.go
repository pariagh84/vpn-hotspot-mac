// Package finder looks for Telegram proxies that people share in public, tries
// each of them, and puts the ones that work in order of speed.
package finder

import (
	"bufio"
	"cmp"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"macvpn/gateway"
	"macvpn/mtproto"
	"macvpn/tgproxy"
)

// Found is a proxy and where it was seen.
type Found struct {
	tgproxy.Proxy
	From string `json:"from"`
}

// lists are kept up to date by their owners. Forks that only copy are left out.
var lists = []string{
	"SoliSpirit/mtproto/master/all_proxies.txt",
	"Argh94/telegram-proxy-scraper/main/proxy.txt",
	"kort0881/telegram-proxy-collector/main/proxy_all.txt",
	"kort0881/telegram-proxy-collector/main/socks5.txt",
	"hookzof/socks5_list/master/proxy.txt",
}

// channels are where the search on Telegram starts. It goes on to the channels
// they mention.
var channels = []string{"ProxyMTProto", "iRoProxy", "TelMTProto", "proxyme", "MTProxyT", "ProxyHagh"}

const (
	maxChannels = 30
	maxEach     = 1200 // from one source, picked at random
	maxBody     = 4 << 20
)

// Progress tells about one place that was searched.
type Progress struct {
	Place string
	Count int
	Err   error
}

// Search looks everywhere at once and returns each proxy once.
func Search(ctx context.Context, client *http.Client, on func(Progress)) []Found {
	s := &search{ctx: ctx, client: client, on: on, seen: map[string]bool{}, visited: map[string]bool{}, sem: make(chan struct{}, 8)}
	for _, l := range lists {
		s.file(l)
	}
	for _, c := range channels {
		s.channel(c, 2)
	}
	s.github()
	s.wg.Wait()
	return s.all
}

type search struct {
	ctx    context.Context
	client *http.Client
	on     func(Progress)
	wg     sync.WaitGroup
	sem    chan struct{}

	mu      sync.Mutex
	seen    map[string]bool
	visited map[string]bool
	chans   int
	all     []Found
}

func (s *search) run(f func()) {
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		select {
		case s.sem <- struct{}{}:
			defer func() { <-s.sem }()
			f()
		case <-s.ctx.Done():
		}
	}()
}

func (s *search) first(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.visited[key] {
		return false
	}
	s.visited[key] = true
	return true
}

func (s *search) get(u string) (string, error) {
	ctx, cancel := context.WithTimeout(s.ctx, 25*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	res, err := s.client.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("http %d", res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, maxBody))
	return string(b), err
}

func (s *search) add(place, text string) int {
	found := tgproxy.Find(text)
	if len(found) > maxEach {
		rand.Shuffle(len(found), func(i, j int) { found[i], found[j] = found[j], found[i] })
		found = found[:maxEach]
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, p := range found {
		if id := p.ID(); !s.seen[id] {
			s.seen[id] = true
			s.all = append(s.all, Found{p, place})
			n++
		}
	}
	return n
}

func (s *search) tell(p Progress) {
	if s.on != nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.on(p)
	}
}

// file reads owner/repo/branch/path from GitHub, or from a mirror where GitHub
// is blocked.
func (s *search) file(path string) {
	if !s.first("file " + strings.ToLower(path)) {
		return
	}
	s.run(func() {
		part := strings.SplitN(path, "/", 4)
		place := "GitHub: " + part[0] + "/" + part[1]
		text, err := s.get("https://raw.githubusercontent.com/" + path)
		if err != nil && s.ctx.Err() == nil {
			at := "@" + part[2]
			if part[2] == "HEAD" {
				at = ""
			}
			text, err = s.get("https://cdn.jsdelivr.net/gh/" + part[0] + "/" + part[1] + at + "/" + part[3])
		}
		n := 0
		if err == nil {
			n = s.add(place, text)
		}
		s.tell(Progress{place, n, err})
	})
}

var mention = regexp.MustCompile(`(?:t\.me/(?:s/)?|@)([A-Za-z][A-Za-z0-9_]{4,31})\b`)

// channel reads the public page of a Telegram channel, then follows the
// channels it mentions.
func (s *search) channel(name string, depth int) {
	s.mu.Lock()
	full := s.chans >= maxChannels
	if !full && !s.visited["@"+strings.ToLower(name)] {
		s.chans++
	}
	s.mu.Unlock()
	if full || !s.first("@"+strings.ToLower(name)) {
		return
	}
	s.run(func() {
		text, err := s.get("https://t.me/s/" + name)
		if err != nil {
			s.tell(Progress{"Telegram: @" + name, 0, err})
			return
		}
		n := s.add("Telegram: @"+name, text)
		s.tell(Progress{"Telegram: @" + name, n, nil})
		if depth == 0 || n < 3 {
			return
		}
		next := 0
		for _, m := range mention.FindAllStringSubmatch(text, -1) {
			l := strings.ToLower(m[1])
			if next < 8 && (strings.Contains(l, "prox") || strings.Contains(l, "mtp")) && !strings.HasSuffix(l, "bot") {
				next++
				s.channel(m[1], depth-1)
			}
		}
	})
}

var listFile = regexp.MustCompile(`(?i)(prox|mtproto|socks5)[^/]*\.(txt|json|md)$`)

// github asks GitHub for lists that were changed in the last days.
func (s *search) github() {
	s.run(func() {
		q := url.Values{"q": {"telegram proxy mtproto pushed:>" + time.Now().AddDate(0, 0, -3).Format("2006-01-02")}, "sort": {"stars"}, "per_page": {"10"}}
		text, err := s.get("https://api.github.com/search/repositories?" + q.Encode())
		var r struct {
			Items []struct {
				Name string `json:"full_name"`
			} `json:"items"`
		}
		if err == nil {
			err = json.Unmarshal([]byte(text), &r)
		}
		s.tell(Progress{"GitHub search", 0, err})
		for _, repo := range r.Items {
			s.run(func() {
				text, err := s.get("https://api.github.com/repos/" + repo.Name + "/git/trees/HEAD?recursive=1")
				if err != nil {
					return
				}
				var t struct {
					Tree []struct {
						Path string `json:"path"`
						Type string `json:"type"`
						Size int    `json:"size"`
					} `json:"tree"`
				}
				if json.Unmarshal([]byte(text), &t) != nil {
					return
				}
				n := 0
				for _, f := range t.Tree {
					if n < 2 && f.Type == "blob" && f.Size > 300 && f.Size < maxBody && listFile.MatchString(f.Path) && !strings.Contains(strings.ToLower(f.Path), "history") {
						n++
						known := slices.ContainsFunc(lists, func(l string) bool { return strings.HasPrefix(l, repo.Name+"/") })
						if !known {
							s.file(repo.Name + "/HEAD/" + (&url.URL{Path: f.Path}).EscapedPath())
						}
					}
				}
			})
		}
	})
}

// Result is what a test of one proxy gave.
type Result struct {
	Found
	OK      bool          `json:"ok"`
	Ping    time.Duration `json:"ping"`    // until the server picked up
	Took    time.Duration `json:"took"`    // one question and its answer, through the proxy
	Country string        `json:"country"` // where SOCKS5 traffic comes out
	Why     string        `json:"why,omitempty"`
}

// Better puts proxies that work first, and the fastest of them on top.
func Better(a, b Result) int {
	if a.OK != b.OK {
		if a.OK {
			return -1
		}
		return 1
	}
	return cmp.Compare(a.Took, b.Took)
}

const traceHost = "www.cloudflare.com"

// Test finds out whether p really connects. A server that only picks up does not
// pass: an MTProto proxy has to bring an answer from Telegram, and a SOCKS5
// proxy has to load a web page without touching its encryption.
func Test(ctx context.Context, dial mtproto.Dialer, f Found) Result {
	r := Result{Found: f}
	ctx, cancel := context.WithTimeout(ctx, 9*time.Second)
	defer cancel()
	timed := func(ctx context.Context, network, addr string) (net.Conn, error) {
		start := time.Now()
		dctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		c, err := dial(dctx, network, addr)
		if err == nil {
			r.Ping = time.Since(start)
		}
		return c, err
	}
	var err error
	if f.Kind == tgproxy.MTProto {
		r.Took, _, err = mtproto.Check(ctx, timed, f.Proxy)
	} else {
		r.Took, r.Country, err = page(ctx, gateway.Through(timed, f.Addr(), f.User, f.Pass))
	}
	r.OK = err == nil
	if err != nil {
		r.Why = why(err, r.Ping > 0)
	}
	return r
}

func why(err error, reached bool) string {
	var cert *tls.CertificateVerificationError
	switch {
	case errors.As(err, &cert):
		return "It tampers with secure pages"
	case !reached:
		return "The server does not answer"
	case errors.Is(err, context.DeadlineExceeded):
		return "Too slow"
	}
	return "The server answers, but does not pass anything on"
}

func page(ctx context.Context, dial mtproto.Dialer) (time.Duration, string, error) {
	c, err := dial(ctx, "tcp", traceHost+":443")
	if err != nil {
		return 0, "", err
	}
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	t := tls.Client(c, &tls.Config{ServerName: traceHost})
	if err := t.HandshakeContext(ctx); err != nil {
		return 0, "", err
	}
	start := time.Now()
	if _, err := io.WriteString(t, "GET /cdn-cgi/trace HTTP/1.1\r\nHost: "+traceHost+"\r\nConnection: close\r\n\r\n"); err != nil {
		return 0, "", err
	}
	res, err := http.ReadResponse(bufio.NewReader(t), nil)
	if err != nil {
		return 0, "", err
	}
	took := time.Since(start)
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	if err != nil {
		return 0, "", err
	}
	for _, l := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(l, "loc="); ok {
			return took, strings.TrimSpace(v), nil
		}
	}
	return 0, "", errors.New("wrong answer")
}

// Scan tests the whole list, parallel at a time, and tells about each result.
// The best ones are then tried twice more, so that one lucky answer does not win.
func Scan(ctx context.Context, dial mtproto.Dialer, list []Found, parallel int, on func(Result)) []Result {
	return ScanWith(ctx, func(ctx context.Context, f Found) Result { return Test(ctx, dial, f) }, list, parallel, on, nil)
}

// ScanWith is Scan with a test of its own. enough ends the first round early; it
// is asked after each result.
func ScanWith(ctx context.Context, test func(context.Context, Found) Result, list []Found, parallel int, on func(Result), enough func() bool) []Result {
	first, stop := context.WithCancel(ctx)
	defer stop()
	out := each(first, list, parallel, func(f Found) Result { return test(first, f) }, func(r Result) {
		if on != nil {
			on(r)
		}
		if enough != nil && enough() {
			stop()
		}
	})
	slices.SortStableFunc(out, Better)
	top := 0
	for top < len(out) && top < 16 && out[top].OK {
		top++
	}
	again := each(ctx, out[:top], 4, func(r Result) Result {
		took := []time.Duration{r.Took}
		for range 2 {
			n := test(ctx, r.Found)
			if !n.OK {
				if ctx.Err() == nil {
					r.OK, r.Why = false, "It works only now and then"
				}
				return r
			}
			took = append(took, n.Took)
		}
		slices.Sort(took)
		r.Took = took[1]
		return r
	}, on)
	if len(again) == top { // all of them, unless the scan was stopped
		copy(out, again)
	}
	slices.SortStableFunc(out, Better)
	return out
}

func each[A any](ctx context.Context, list []A, parallel int, f func(A) Result, on func(Result)) []Result {
	var mu sync.Mutex
	var wg sync.WaitGroup
	var out []Result
	next := make(chan A)
	for range min(parallel, len(list)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for a := range next {
				r := f(a)
				if ctx.Err() != nil && !r.OK {
					continue // stopped, which says nothing about the proxy
				}
				mu.Lock()
				out = append(out, r)
				if on != nil {
					on(r)
				}
				mu.Unlock()
			}
		}()
	}
feed:
	for _, a := range list {
		select {
		case next <- a:
		case <-ctx.Done():
			break feed
		}
	}
	close(next)
	wg.Wait()
	return out
}
