package fulltunnel

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"
)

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

// system looks for the DNS entry, which has to be gone afterwards.
func system(t *testing.T, _ *Tunnel, up bool) {
	if up {
		out, _ := exec.Command("/usr/sbin/scutil", "--dns").Output()
		if !strings.Contains(string(out), "1.1.1.1") {
			t.Error("macOS does not use the DNS entry")
		}
		return
	}
	out, _ := exec.Command("/bin/sh", "-c", "echo list | scutil | grep utun2").Output()
	if strings.Contains(string(out), "/DNS") {
		t.Errorf("left behind: %s", out)
	}
}
