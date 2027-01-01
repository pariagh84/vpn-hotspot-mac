package finder

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"macvpn/tgproxy"
)

type web func(*http.Request) (int, string)

func (w web) RoundTrip(r *http.Request) (*http.Response, error) {
	code, body := w(r)
	if code == 0 {
		return nil, errors.New("blocked")
	}
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}, Request: r}, nil
}

func link(host string) string {
	return "https://t.me/proxy?server=" + host + "&port=443&secret=00112233445566778899aabbccddeeff\n"
}

func TestSearch(t *testing.T) {
	var pages atomic.Int32
	c := &http.Client{Transport: web(func(r *http.Request) (int, string) {
		u := r.URL.String()
		switch {
		case r.URL.Host == "raw.githubusercontent.com" && strings.Contains(u, "SoliSpirit"):
			return 0, ""
		case r.URL.Host == "cdn.jsdelivr.net" && strings.Contains(u, "SoliSpirit/mtproto@master/"):
			return 200, link("mirror.example.com")
		case strings.Contains(u, "/search/repositories"):
			return 200, `{"items":[{"full_name":"new/list"}]}`
		case strings.Contains(u, "/repos/new/list/git/trees"):
			return 200, `{"tree":[{"path":"my proxies.txt","type":"blob","size":999},{"path":"main.py","type":"blob","size":999}]}`
		case strings.HasSuffix(u, "/new/list/HEAD/my%20proxies.txt"):
			return 200, link("fresh.example.com") + link("mirror.example.com")
		case strings.HasSuffix(u, "/s/ProxyMTProto"):
			return 200, link("a.example.com") + link("b.example.com") + link("c.example.com") + "@SecondProxy t.me/news_channel @proxy_bot"
		case strings.HasSuffix(u, "/s/SecondProxy"):
			pages.Add(1)
			return 200, link("second.example.com")
		case strings.Contains(u, "news_channel"), strings.Contains(u, "proxy_bot"):
			t.Error("followed", u)
		}
		return 404, ""
	})}
	var hosts []string
	for _, f := range Search(t.Context(), c, func(Progress) {}) {
		hosts = append(hosts, strings.TrimSuffix(f.Host, ".example.com"))
	}
	slices.Sort(hosts)
	if got := strings.Join(hosts, " "); got != "a b c fresh mirror second" || pages.Load() != 1 {
		t.Errorf("found %q, pages %d", got, pages.Load())
	}
}

func TestScanStops(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	hang := func(ctx context.Context, _, _ string) (net.Conn, error) { <-ctx.Done(); return nil, ctx.Err() }
	time.AfterFunc(50*time.Millisecond, cancel)
	list := make([]Found, 500)
	for i := range list {
		list[i].Proxy = tgproxy.Proxy{Kind: tgproxy.MTProto, Host: "a.example.com", Port: i + 1, Secret: "00112233445566778899aabbccddeeff"}
	}
	start := time.Now()
	if r := Scan(ctx, hang, list, 20, nil); len(r) != 0 || time.Since(start) > 2*time.Second {
		t.Errorf("%d results after %s", len(r), time.Since(start))
	}
}

// TestLive searches the real places and tries a part of what it finds.
func TestLive(t *testing.T) {
	if os.Getenv("LIVE") == "" {
		t.Skip("set LIVE=1")
	}
	start := time.Now()
	places, failed := 0, 0
	all := Search(t.Context(), http.DefaultClient, func(p Progress) {
		places++
		if p.Err != nil {
			failed++
			t.Log(p.Place, p.Err)
		}
	})
	n := map[string]int{}
	for _, f := range all {
		n[f.Kind]++
	}
	t.Logf("%d places (%d failed), %v in %s", places, failed, n, time.Since(start).Round(time.Second))
	for _, kind := range []string{tgproxy.MTProto, tgproxy.SOCKS5} {
		var part []Found
		for _, f := range all {
			if f.Kind == kind && len(part) < 250 {
				part = append(part, f)
			}
		}
		start := time.Now()
		ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
		r := Scan(ctx, (&net.Dialer{}).DialContext, part, 48, nil)
		cancel()
		ok, whys := 0, map[string]int{}
		for _, x := range r {
			if x.OK {
				ok++
			} else {
				whys[x.Why]++
			}
		}
		t.Logf("%s: %d of %d work, in %s; %v", kind, ok, len(r), time.Since(start).Round(time.Second), whys)
		for _, x := range r[:min(3, len(r))] {
			t.Logf("  ping %dms, answer %dms, %s %v", x.Ping.Milliseconds(), x.Took.Milliseconds(), x.Country, x.OK)
		}
	}
}
