package main

import (
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"testing"

	"macvpn/psiphon"
	"macvpn/spoof"
)

// network answers like a CDN, except that some addresses are dead and some site
// names are cut off.
func network(t *testing.T, dead, cut string) func(context.Context, string, string) (net.Conn, error) {
	return func(_ context.Context, _, addr string) (net.Conn, error) {
		if dead != "" && strings.HasPrefix(addr, dead) {
			return nil, errors.New("no route")
		}
		a, b := net.Pipe()
		go func() {
			defer b.Close()
			buf := make([]byte, 4096)
			n, _ := b.Read(buf)
			if cut != "" && strings.Contains(string(buf[:n]), cut) {
				return
			}
			_, _ = b.Write([]byte{0x16, 3, 3, 0, 1, 0})
			_, _ = io.Copy(io.Discard, b)
		}()
		return a, nil
	}
}

func TestEdgeAndSiteTests(t *testing.T) {
	c := &Controller{}
	run := func(cmd Command, dead, cut string) (last TestStatus) {
		c.test(t.Context(), cmd, network(t, dead, cut), func(s TestStatus) { last = s })
		return
	}
	s := run(Command{Cmd: "testEdges", Options: &psiphon.Choice{Edges: "104.64.1.1 104.64.1.2 104.17.0.0/16"}}, "104.64.1.2", "")
	if s.Running || s.Total != s.Done || s.Total < 8 || s.OK != s.Done-1 || s.Results[len(s.Results)-1].Name != "104.64.1.2" {
		t.Errorf("%+v", s)
	}
	if s := run(Command{Cmd: "testEdges", Options: &psiphon.Choice{Edges: "nothing"}}, "", ""); s.Error == "" {
		t.Errorf("%+v", s)
	}
	if s := run(Command{Cmd: "findSites"}, "", ""); s.OK < enoughSites || s.Done > s.Total/2 || len(s.Results) != s.OK {
		t.Errorf("%+v", s)
	}
	for site, ok := range map[string]bool{"www.blocked.example.com": false, "www.allowed.example.com": true} {
		if s := run(Command{Cmd: "testSite", Spoof: &spoof.Config{SNI: site}}, "", "blocked"); len(s.Results) != 1 || s.Results[0].OK != ok {
			t.Errorf("%s: %+v", site, s)
		}
	}
	if s := run(Command{Cmd: "findSites", Spoof: &spoof.Config{Link: "nonsense"}}, "", ""); s.Error == "" {
		t.Errorf("%+v", s)
	}
}
