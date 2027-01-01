//go:build linux && !android

package fulltunnel

import (
	"fmt"
	"net"
	"os"
	"strings"
	"testing"
)

// system checks that names go into the tunnel, also when a program asks the
// computer's old name server itself, and that nothing stays behind.
func system(t *testing.T, tun *Tunnel, up bool) {
	before, _ := os.ReadFile("/proc/sys/net/ipv4/conf/" + tun.route.Iface + "/rp_filter")
	t.Log("rp_filter", strings.TrimSpace(string(before)), "servers", nameservers("/etc/resolv.conf"), DNS())
	if !up {
		if _, err := net.InterfaceByName("vpnapp0"); err == nil {
			t.Error("the tunnel stayed behind")
		}
		return
	}
	for _, s := range nameservers("/etc/resolv.conf") {
		if r, err := lookup(s.String()); tun.nets == nil && (err != nil || r.Iface != tun.device) {
			t.Errorf("%s is asked through %+v (%v)", s, r, err)
		}
	}
}

func TestNameservers(t *testing.T) {
	f := t.TempDir() + "/resolv.conf"
	_ = os.WriteFile(f, []byte("# x\nnameserver 127.0.0.53\nnameserver 192.168.1.1\n nameserver fe80::1%eth0\nsearch lan\n"), 0o600)
	if s := fmt.Sprint(nameservers(f)); s != "[192.168.1.1 fe80::1%eth0]" {
		t.Error(s)
	}
	for n, ok := range map[string]bool{"wlp2s0": true, "br-1a.2": true, "../x": false, "a b": false, "": false, "0123456789abcdef": false} {
		if validIface(n) != ok {
			t.Error(n)
		}
	}
}
