//go:build !android

package fulltunnel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"
)

// The test program plays the helper too, without administrator rights unless
// TestReal asks for them.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == Arg {
		os.Exit(Helper(os.Args[2:]))
	}
	os.Exit(m.Run())
}

// loop is the loopback interface.
var loop = func() string {
	is, _ := net.Interfaces()
	for _, i := range is {
		if i.Flags&net.FlagLoopback != 0 {
			return i.Name
		}
	}
	return ""
}()

func shortDir(t *testing.T) string { // socket paths are limited to 104 bytes
	d, err := os.MkdirTemp(short, "ft")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(d) })
	return d
}

// The pieces have to cover every public address, and each has to be smaller than
// what other VPN apps add.
func TestEverything(t *testing.T) {
	for _, s := range []string{"1.1.1.1", "8.8.8.8", "9.9.9.9", "17.0.0.1", "31.13.1.1", "50.1.1.1", "100.1.1.1", "142.250.1.1", "198.18.0.2", "223.255.255.255", "2606:4700::1111", "3fff::1"} {
		ip, ok := netip.MustParseAddr(s), false
		for _, n := range everything {
			ok = ok || netip.MustParsePrefix(n).Contains(ip)
		}
		if !ok {
			t.Error(s, "is not covered")
		}
	}
	for _, o := range []string{"0.0.0.0/1", "128.0.0.0/1", "1.0.0.0/8", "2.0.0.0/7", "4.0.0.0/6", "8.0.0.0/5", "16.0.0.0/4", "32.0.0.0/3", "64.0.0.0/2", "::/1", "2000::/3"} {
		for _, n := range everything {
			if a, b := netip.MustParsePrefix(o), netip.MustParsePrefix(n); b.Overlaps(a) && b.Bits() <= a.Bits() {
				t.Errorf("%s does not win over %s", n, o)
			}
		}
	}
}

func TestBind(t *testing.T) {
	old := resolver
	defer func() { resolver = old }()
	resolver = func(_ context.Context, h string) ([]netip.Addr, error) {
		if strings.HasPrefix(h, "bad") {
			return nil, errors.New("no")
		}
		return []netip.Addr{netip.MustParseAddr("2001:db8::1"), netip.MustParseAddr("192.0.2.7")}, nil
	}
	var cfg map[string]any
	if err := json.Unmarshal([]byte(`{"dns":{"servers":["1.1.1.1"],"hosts":{"a":"1.2.3.4"}},"outbounds":[
		{"tag":"p","protocol":"vless","settings":{"vnext":[{"address":"cdn.example.com","port":443,"users":[{"id":"11111111-1111-1111-1111-111111111111","encryption":"none"}]}]},"streamSettings":{"sockopt":{"dialerProxy":"f"},"network":"xhttp","xhttpSettings":{"extra":{"downloadSettings":{"address":"down.example.com","port":443}}}}},
		{"tag":"f","protocol":"freedom","settings":{"fragment":{"packets":"tlshello","length":"100-200","interval":"10-20"}}},
		{"tag":"bad","protocol":"trojan","settings":{"servers":[{"address":"bad.example.com","port":443,"password":"x"}]}},
		{"tag":"l","protocol":"socks","settings":{"servers":[{"address":"127.0.0.1","port":9}]}},
		{"tag":"b","protocol":"blackhole"}]}`), &cfg); err != nil {
		t.Fatal(err)
	}
	Route{Iface: loop}.Bind(context.Background(), cfg)
	hosts := cfg["dns"].(map[string]any)["hosts"].(map[string]any)
	if fmt.Sprint(hosts) != "map[a:1.2.3.4 full:cdn.example.com:[192.0.2.7 2001:db8::1] full:down.example.com:[192.0.2.7 2001:db8::1]]" {
		t.Error(hosts)
	}
	b, _ := json.Marshal(cfg["outbounds"])
	if n := strings.Count(string(b), `"interface":"`+loop+`"`); n != 4 { // p, its download, f, bad
		t.Errorf("%d bound: %s", n, b)
	}
	if !strings.Contains(string(b), `"dialerProxy":"f"`) {
		t.Error("the chain was lost")
	}
	b, _ = json.Marshal(cfg)
	inst, err := start(b)
	if err != nil {
		t.Fatal(err)
	}
	inst.Close()
}

// A socket tied to the loopback interface cannot reach the internet, which shows
// that Control does its work.
func TestControl(t *testing.T) {
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	defer l.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	c, err := Route{Iface: loop}.Dial(ctx, "tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	start := time.Now()
	if c, err := (Route{Iface: loop}).Dial(ctx, "tcp", "1.1.1.1:443"); err == nil {
		c.Close()
		t.Error("the connection ignored the interface")
	} else if time.Since(start) > 2*time.Second {
		t.Log("slow:", err)
	}
}

// TestReal needs the password, so it only runs when asked. REAL=some takes two
// addresses and one name into a tunnel; REAL=all covers the whole Mac briefly.
func TestReal(t *testing.T) {
	mode := os.Getenv("REAL")
	if mode == "" {
		t.Skip("needs the administrator password")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 9*time.Minute)
	defer cancel()
	tun := &Tunnel{Dir: shortDir(t), Prompt: "This tests the full tunnel of your VPN apps. It ends by itself within a minute."}
	defer tun.Close()
	way, err := tun.Route()
	if err != nil {
		t.Fatal(err)
	}
	before := way
	if mode == "some" {
		tun.nets, tun.match = []string{"1.1.1.1/32", "1.0.0.1/32", "2606:4700:4700::1111/128"}, "example.com"
	}
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	cfg := map[string]any{"log": map[string]any{"loglevel": "none"},
		"inbounds":  []any{map[string]any{"listen": "127.0.0.1", "port": port, "protocol": "socks", "settings": map[string]any{"udp": true}}},
		"outbounds": []any{map[string]any{"protocol": "freedom"}}}
	way.Bind(ctx, cfg)
	b, _ := json.Marshal(cfg)
	inst, err := start(b)
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close()
	if err := tun.Up(ctx, port, way, nil); err != nil {
		t.Fatal(err)
	}
	t.Log("device", tun.device, "way out", way)
	CheckURL = "https://1.0.0.1/cdn-cgi/trace"
	if err := tun.Check(ctx); err != nil {
		t.Error(err)
	}
	if ips, err := net.DefaultResolver.LookupHost(ctx, "www.example.com"); err != nil {
		t.Error("names:", err)
	} else {
		t.Log("names:", ips)
	}
	system(t, tun, true)
	if mode == "all" {
		res, err := http.Get("https://www.example.com/")
		if err != nil {
			t.Error(err)
		} else {
			res.Body.Close()
			t.Log("page:", res.Status)
		}
	}
	if err := tun.Down(); err != nil {
		t.Error(err)
	}
	if r, err := lookup("1.1.1.1"); err != nil || r != before {
		t.Errorf("the route is %+v now, was %+v (%v)", r, before, err)
	}
	if err := tun.Up(ctx, port, way, nil); err != nil { // no password this time
		t.Error(err)
	}
	tun.conn.Close() // as if the app crashed
	<-tun.Gone()
	if r, _ := lookup("1.1.1.1"); r != before {
		t.Errorf("after a crash the route is %+v, was %+v", r, before)
	}
	system(t, tun, false)
}
