package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"macvpn/finder"
	"macvpn/fulltunnel"
	"macvpn/mtproto"
	"macvpn/psiphon"
	"macvpn/tgproxy"
)

func mt(host string) string {
	return "tg://proxy?server=" + host + "&port=443&secret=dd000102030405060708090a0b0c0d0e0f"
}

// marked makes only hosts that start with "good" and are not in off work.
func marked(t *testing.T, off *sync.Map) {
	oldT, oldS, oldW, old2 := testProxy, search, watchEvery, second
	t.Cleanup(func() { testProxy, search, watchEvery, second = oldT, oldS, oldW, old2 })
	testProxy = func(_ context.Context, _ mtproto.Dialer, f finder.Found) finder.Result {
		_, dead := off.Load(f.Host)
		return finder.Result{Found: f, OK: strings.HasPrefix(f.Host, "good") && !dead, Took: time.Duration(f.Port) * time.Millisecond}
	}
}

func TestFindProxies(t *testing.T) {
	var off sync.Map
	marked(t, &off)
	search = func(_ context.Context, _ *http.Client, on func(finder.Progress)) (out []finder.Found) {
		for i := range 300 {
			name := "bad"
			if i%2 == 0 {
				name = "good"
			}
			out = append(out, finder.Found{Proxy: tgproxy.Find(mt(fmt.Sprintf("%s%d.example.com", name, i)))[0], From: "GitHub: x"})
		}
		on(finder.Progress{Place: "x", Count: 300})
		return
	}
	c := &Controller{o: Options{Dir: t.TempDir()}}
	var last ProxyStatus
	tell := func(s ProxyStatus) { last = s }
	c.findProxies(t.Context(), mt("good.mine.example.com"), nil, nil, tell)
	if last.Running || last.OK < enoughMTProto || last.Done > 200 || last.Places != 1 || len(last.Results) != last.OK {
		t.Errorf("%+v", last)
	}
	mine := false
	for _, r := range last.Results {
		mine = mine || r.Host == "good.mine.example.com"
	}
	if !mine {
		t.Error("the user's own proxy was not tested")
	}
	// Everything is blocked now, so the saved list has to help.
	search = func(context.Context, *http.Client, func(finder.Progress)) []finder.Found { return nil }
	if c.findProxies(t.Context(), "", nil, nil, tell); last.OK < enoughMTProto {
		t.Errorf("%+v", last)
	}
	c = &Controller{o: Options{Dir: t.TempDir()}}
	if c.findProxies(t.Context(), "", nil, nil, tell); last.Error == "" || last.Running {
		t.Errorf("%+v", last)
	}
}

func TestOpenTelegram(t *testing.T) {
	var off sync.Map
	marked(t, &off)
	watchEvery = 20 * time.Millisecond
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	defer l.Close()
	end, closed := make(chan struct{}), false
	opened := 0
	second = func(*Controller, context.Context, string, *psiphon.Choice, fulltunnel.Route) (*tunnel, error) {
		opened++
		tn := &tunnel{done: end, close: func() { closed = true }}
		tn.up.SocksPort = l.Addr().(*net.TCPAddr).Port
		return tn, nil
	}
	events := make(chan Event, 100)
	c := &Controller{o: Options{Dir: t.TempDir()}, emit: func(e Event) { events <- e }}
	using := func(host string) {
		t.Helper()
		for {
			select {
			case e := <-events:
				if e.Event == "using" {
					if !strings.Contains(e.Detail, host) {
						t.Errorf("uses %s, not %s", e.Detail, host)
					}
					return
				}
			case <-time.After(3 * time.Second):
				t.Fatal("no change to " + host)
			}
		}
	}
	tn, err := c.openTelegram(t.Context(), Command{Text: mt("bad.example.com") + "\n" + mt("good1.example.com") + "\n" + mt("good2.example.com")})
	if err != nil || opened != 1 {
		t.Fatal(err, opened)
	}
	using("good1")
	off.Store("good1.example.com", true)
	using("good2")
	close(end)
	select {
	case <-tn.done:
	case <-time.After(time.Second):
		t.Error("the end of the second tunnel was not noticed")
	}
	if tn.close(); !closed {
		t.Error("the second tunnel stayed open")
	}
	tn, err = c.openTelegram(t.Context(), Command{Text: "tg://socks?server=good3.example.com&port=1080"})
	if err != nil || opened != 1 {
		t.Fatal("SOCKS5 needs no second tunnel", err, opened)
	}
	off.Store("good3.example.com", true)
	select {
	case <-tn.done:
	case <-time.After(3 * time.Second):
		t.Error("a dead SOCKS5 proxy was not noticed")
	}
	tn.close()
	for _, text := range []string{"", mt("bad.example.com")} {
		if _, err := c.openTelegram(t.Context(), Command{Text: text}); err == nil {
			t.Error("connected with", text)
		}
	}
}

func TestExport(t *testing.T) {
	var got Exported
	c := &Controller{o: Options{Name: "Kabootar"}, emit: func(e Event) {
		if e.Exported != nil {
			got = *e.Exported
		}
	}}
	socks := "tg://socks?server=s.example.com&port=1080"
	if c.export(Command{Format: "clash", Text: socks}); got.Error != "" || got.Via || !strings.Contains(got.Text, "s.example.com") {
		t.Errorf("%+v", got)
	}
	if c.export(Command{Format: "clash", Text: mt("a.example.com")}); got.Error != "share" {
		t.Errorf("%+v", got)
	}
	c.last.Running, c.last.Share.IP, c.last.Share.SSPort, c.last.Share.Password = true, "172.20.10.2", 8388, "pw123456"
	if c.export(Command{Format: "singbox", Text: mt("a.example.com") + "\n" + socks}); got.Error != "" || !got.Via || !strings.Contains(got.Text, "172.20.10.2") || !strings.Contains(got.Text, "s.example.com") {
		t.Errorf("%+v", got)
	}
	if c.export(Command{Format: "telegram", Text: mt("a.example.com")}); !strings.HasPrefix(got.Text, "https://t.me/proxy?server=a.example.com") {
		t.Errorf("%+v", got)
	}
	if c.export(Command{Format: "x"}); got.Error == "" {
		t.Error("unknown format")
	}
}

// TestLiveSearch uses the network: LIVE=1 go test -run LiveSearch
func TestLiveSearch(t *testing.T) {
	if os.Getenv("LIVE") == "" {
		t.Skip()
	}
	c := &Controller{o: Options{Dir: t.TempDir()}}
	start := time.Now()
	c.findProxies(t.Context(), "", http.DefaultClient, (&net.Dialer{}).DialContext, func(s ProxyStatus) {
		if !s.Running {
			r := s.Results
			s.Results = nil
			b, _ := json.Marshal(s)
			t.Logf("%.1fs %s", time.Since(start).Seconds(), b)
			for _, p := range r[:min(5, len(r))] {
				t.Log(p.Kind, p.Port, p.Ping, p.Took, p.From)
			}
		}
	})
}
