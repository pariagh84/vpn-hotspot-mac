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
	"os/exec"
	"path/filepath"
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

// plain makes launch start the helper without the password prompt.
func plain(t *testing.T) {
	old, user := launch, helperUser
	launch = func(ctx context.Context, program, socket, spoofer, _ string) *exec.Cmd {
		return exec.CommandContext(ctx, program, Arg, socket, spoofer)
	}
	helperUser = uint32(os.Getuid())
	t.Cleanup(func() { launch, helperUser = old, user })
}

func shortDir(t *testing.T) string { // socket paths are limited to 104 bytes
	d, err := os.MkdirTemp("/tmp", "ft")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(d) })
	return d
}

func TestHelperStopsWithApp(t *testing.T) {
	plain(t)
	dir := filepath.Join(shortDir(t), `it's "odd"`)
	_ = os.MkdirAll(dir, 0o700)
	prog, got := filepath.Join(dir, "spoofer"), filepath.Join(dir, "got")
	_ = os.WriteFile(prog, []byte("#!/bin/sh\necho $$ > \"$(dirname \"$0\")/got\"\ncat \"$1\" >> \"$(dirname \"$0\")/got\"\nexec sleep 30\n"), 0o755)
	tun := &Tunnel{Dir: dir, Spoofer: prog}
	if err := tun.Spoof(context.Background(), []byte(`{"a":1}`)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(500 * time.Millisecond)
	b, _ := os.ReadFile(got)
	pid, conf, _ := strings.Cut(strings.TrimSpace(string(b)), "\n")
	if conf != `{"a":1}` {
		t.Fatalf("the spoofer got %q", b)
	}
	tun.conn.Close() // as if the app died
	select {
	case <-tun.Gone():
	case <-time.After(4 * time.Second):
		t.Fatal("the helper still runs")
	}
	if exec.Command("/bin/kill", "-0", pid).Run() == nil {
		t.Error("the spoofer still runs")
	}
}

func TestErrorsReachTheApp(t *testing.T) {
	plain(t)
	tun := &Tunnel{Dir: shortDir(t)}
	defer tun.Close()
	if os.Getuid() != 0 {
		if err := tun.Up(context.Background(), 1080, Route{Iface: "en0"}, nil); err == nil {
			t.Error("covered the Mac without rights")
		}
	}
	for _, r := range []Route{{Iface: "en0; reboot"}, {Iface: "en0", Gateway: "x"}} {
		if err := tun.Up(context.Background(), 1080, r, nil); err == nil || !strings.Contains(err.Error(), "wrong") {
			t.Errorf("%+v: %v", r, err)
		}
	}
	if err := tun.Up(context.Background(), 1080, Route{Iface: "en0"}, []string{"1.2.3.4", "-x"}); err == nil || !strings.Contains(err.Error(), "wrong address") {
		t.Error(err)
	}
	if err := tun.Down(); err != nil {
		t.Error(err)
	}
}

func TestPrompt(t *testing.T) {
	c := launch(context.Background(), `/a b/it's`, "/s", "", `say "hi"`)
	s := c.Args[len(c.Args)-1]
	if !strings.Contains(s, `'/a b/it'\\''s' `+Arg+` '/s' ''" with prompt "say \"hi\"" with administrator`) {
		t.Error(s)
	}
	old := launch
	defer func() { launch = old }()
	launch = func(ctx context.Context, _, _, _, _ string) *exec.Cmd {
		return exec.CommandContext(ctx, "/bin/sh", "-c", "echo 'User cancelled. (-128)' >&2; exit 1")
	}
	if err := (&Tunnel{Dir: shortDir(t)}).Up(context.Background(), 1, Route{Iface: "en0"}, nil); !errors.Is(err, ErrCancelled) {
		t.Error(err)
	}
	launch = func(ctx context.Context, _, _, _, _ string) *exec.Cmd {
		return exec.CommandContext(ctx, "/bin/sleep", "30")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if err := (&Tunnel{Dir: shortDir(t)}).Up(ctx, 1, Route{Iface: "en0"}, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Error(err)
	}
}

func TestStrangerIsRefused(t *testing.T) {
	plain(t)
	helperUser = 99999
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := (&Tunnel{Dir: shortDir(t)}).Up(ctx, 1, Route{Iface: "en0"}, nil); err == nil || errors.Is(err, ErrCancelled) {
		t.Error("accepted a helper that is not the administrator:", err)
	}
}

func TestParse(t *testing.T) {
	r := parseRoute("   route to: 1.1.1.1\ndestination: 128.0.0.0\n    gateway: 198.18.0.1\n  interface: utun11\n      flags: <UP,GATEWAY>\n")
	if r != (Route{"utun11", "198.18.0.1"}) {
		t.Error(r)
	}
	if r := parseRoute("  gateway: link#12\n  interface: en0\n"); r != (Route{Iface: "en0"}) {
		t.Error(r)
	}
	d := parseDNS("resolver #1\n  nameserver[0] : 172.20.10.1\n  nameserver[1] : fe80::1%en0\n  nameserver[2] : 2001:db8::1\n\nresolver #2\n  nameserver[0] : 9.9.9.9\n")
	if fmt.Sprint(d) != "[172.20.10.1 2001:db8::1]" {
		t.Error(d)
	}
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
	Route{Iface: "lo0"}.Bind(context.Background(), cfg)
	hosts := cfg["dns"].(map[string]any)["hosts"].(map[string]any)
	if fmt.Sprint(hosts) != "map[a:1.2.3.4 full:cdn.example.com:[192.0.2.7 2001:db8::1] full:down.example.com:[192.0.2.7 2001:db8::1]]" {
		t.Error(hosts)
	}
	b, _ := json.Marshal(cfg["outbounds"])
	if n := strings.Count(string(b), `"interface":"lo0"`); n != 4 { // p, its download, f, bad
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
	c, err := Route{Iface: "lo0"}.Dial(ctx, "tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	start := time.Now()
	if c, err := (Route{Iface: "lo0"}).Dial(ctx, "tcp", "1.1.1.1:443"); err == nil {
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
	out, _ := exec.Command("/usr/sbin/scutil", "--dns").Output()
	if !strings.Contains(string(out), "1.1.1.1") {
		t.Error("macOS does not use the DNS entry")
	}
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
	out, _ = exec.Command("/bin/sh", "-c", "echo list | scutil | grep utun2").Output()
	if strings.Contains(string(out), "/DNS") {
		t.Errorf("left behind: %s", out)
	}
}
