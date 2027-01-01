package front

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func port(t *testing.T) int {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func lan(t *testing.T) string {
	as := Addrs()
	if len(as) == 0 {
		t.Skip("no local network")
	}
	return as[0].IP
}

func client(t *testing.T, proxy string) *http.Client {
	u, err := url.Parse(proxy)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Client{Timeout: 4 * time.Second, Transport: &http.Transport{Proxy: http.ProxyURL(u), DisableKeepAlives: true}}
}

// A phone goes through the Mac's tunnel with the password, and nowhere without.
func TestShare(t *testing.T) {
	ip := lan(t)
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "site "+r.Host) }))
	defer web.Close()
	// The "tunnel": a SOCKS proxy that sends every connection to the test site, so
	// an answer for an outside name proves the traffic went through it.
	up := port(t)
	tunnel := redirector(t, up, web.Listener.Addr().String())
	defer tunnel.Close()

	s := Share{IP: ip, HTTPPort: port(t), SSPort: port(t), User: "iphone", Password: "secret123"}
	local := port(t)
	f, err := Start(Config{LocalSocks: local, LocalHTTP: port(t), Upstream: Upstream{SocksPort: up}, Share: &s})
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	get := func(c *http.Client, u string) string {
		res, err := c.Get(u)
		if err != nil {
			return "error"
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return fmt.Sprintf("%d %s", res.StatusCode, b)
	}
	httpProxy := fmt.Sprintf("@%s:%d", ip, s.HTTPPort)
	if got := get(client(t, "http://iphone:secret123"+httpProxy), "http://blocked.example/"); got != "200 site blocked.example" {
		t.Errorf("phone by HTTP: %q", got)
	}
	for _, auth := range []string{"", "iphone:wrong"} {
		if got := get(client(t, "http://"+auth+httpProxy), "http://blocked.example/"); strings.Contains(got, "site") {
			t.Errorf("auth %q got in: %q", auth, got)
		}
	}
	for _, target := range []string{web.URL, "http://localhost/", "http://192.168.1.1/", "http://" + ip + "/"} {
		if got := get(client(t, "http://iphone:secret123"+httpProxy), target); strings.Contains(got, "site") {
			t.Errorf("phone reached %s: %q", target, got)
		}
	}
	if got := get(client(t, fmt.Sprintf("socks5://127.0.0.1:%d", local)), "http://blocked.example/"); got != "200 site blocked.example" {
		t.Errorf("this Mac: %q", got)
	}
	if got := get(shadow(t, s), "http://blocked.example/"); got != "200 site blocked.example" {
		t.Errorf("phone by app: %q", got)
	}
	bad := s
	bad.Password = "wrong-password"
	if got := get(shadow(t, bad), "http://blocked.example/"); got != "error" {
		t.Errorf("phone by app with a wrong password: %q", got)
	}
	if u, d := f.Traffic(); u == 0 || d == 0 {
		t.Errorf("traffic %d %d", u, d)
	}
	for _, p := range []int{local, s.HTTPPort, s.SSPort} {
		host := ip
		if p == local {
			host = "127.0.0.1"
			if c, err := net.DialTimeout("tcp", fmt.Sprintf("%s:%d", ip, p), time.Second); err == nil {
				c.Close()
				t.Error("the local proxy is open to the network")
			}
		}
		f.Close()
		if c, err := net.DialTimeout("tcp", fmt.Sprintf("%s:%d", host, p), time.Second); err == nil {
			c.Close()
			t.Errorf("port %d still open after Close", p)
		}
	}
}

// redirector is a SOCKS inbound whose every connection ends at target.
func redirector(t *testing.T, p int, target string) *Front {
	out := fmt.Sprintf(`{"protocol":"freedom","settings":{"redirect":%q}}`, target)
	f, err := Start(Config{LocalSocks: p, Upstream: Upstream{Outbound: []byte(out)}})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// shadow is an HTTP client that connects the way Outline or Shadowrocket does.
func shadow(t *testing.T, s Share) *http.Client {
	out := fmt.Sprintf(`{"protocol":"shadowsocks","settings":{"servers":[{"address":%q,"port":%d,"method":%q,"password":%q}]}}`, s.IP, s.SSPort, SSMethod, s.Password)
	p := port(t)
	f, err := Start(Config{LocalSocks: p, Upstream: Upstream{Outbound: []byte(out)}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	return client(t, fmt.Sprintf("socks5://127.0.0.1:%d", p))
}

func TestProbe(t *testing.T) {
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "ip=1.2.3.4\nloc=DE\n") }))
	defer web.Close()
	old := ProbeURL
	defer func() { ProbeURL = old }()
	ProbeURL = web.URL
	f, err := Start(Config{LocalSocks: port(t)})
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if c, _, err := f.Probe(context.Background()); err != nil || c != "DE" {
		t.Errorf("%q %v", c, err)
	}
}

func TestRefusesUnsafeSharing(t *testing.T) {
	for _, s := range []Share{{IP: "0.0.0.0", User: "a", Password: "12345678"}, {IP: "", User: "a", Password: "12345678"}, {IP: "10.0.0.2", User: "a", Password: "short"}, {IP: "10.0.0.2", Password: "12345678"}} {
		if _, err := build(Config{Share: &s}); err == nil {
			t.Errorf("accepted %+v", s)
		}
	}
}

func TestShareDetails(t *testing.T) {
	dir := t.TempDir()
	a, err := LoadShare(dir)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := LoadShare(dir); a != b {
		t.Error("the password changed between launches")
	}
	if c, _ := NewShare(dir); c.Password == a.Password {
		t.Error("the password did not change")
	}
	a.IP = "172.20.10.3"
	if l := a.Link("My Mac"); !strings.HasPrefix(l, "ss://") || !strings.HasSuffix(l, "@172.20.10.3:8388#My%20Mac") {
		t.Error(l)
	}
}

func TestParse(t *testing.T) {
	if !parseRoute("   route to: 1.1.1.1\n  interface: utun11\n") || parseRoute("  interface: en0\n") {
		t.Error("route")
	}
	p := "<dictionary> {\n  SOCKSEnable : 1\n  SOCKSPort : 10808\n  SOCKSProxy : 127.0.0.1\n}"
	if parseProxy(p) != 10808 || parseProxy(strings.Replace(p, "127.0.0.1", "10.0.0.9", 1)) != 0 || parseProxy(strings.Replace(p, "Enable : 1", "Enable : 0", 1)) != 0 {
		t.Error("proxy")
	}
}
