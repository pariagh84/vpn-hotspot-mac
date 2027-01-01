//go:build linux && !android

package fulltunnel

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"syscall"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"
)

const (
	cancelText = "your password was not entered. It is needed to cover every app"
	ownAddress = "10.254.210.2"
)

// launchHelper uses polkit, which shows the desktop's own password prompt.
func launchHelper(ctx context.Context, program, socket, spoofer, _ string) *exec.Cmd {
	if os.Getuid() == 0 {
		return exec.CommandContext(ctx, program, Arg, socket, spoofer)
	}
	return exec.CommandContext(ctx, "pkexec", "--disable-internal-agent", program, Arg, socket, spoofer)
}

// cancelled: pkexec ends with 126 when the prompt is dismissed.
func cancelled(c *exec.Cmd, _ string) bool {
	return c.ProcessState != nil && c.ProcessState.ExitCode() == 126
}

var helperUser uint32 // whom to expect on the other end; tests change it

// trusted reports whether the other end of c runs as administrator.
func trusted(c *net.UnixConn, _ string) bool {
	raw, err := c.SyscallConn()
	if err != nil {
		return false
	}
	ok := false
	_ = raw.Control(func(fd uintptr) {
		cred, err := unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
		ok = err == nil && cred.Uid == helperUser
	})
	return ok
}

var ifaceName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._@:-]{0,14}$`)

func validIface(name string) bool {
	return ifaceName.MatchString(name) && !strings.Contains(name, "..")
}

// IsVPN reports whether an interface belongs to a VPN.
func IsVPN(iface string) bool {
	l, err := netlink.LinkByName(iface)
	if err != nil {
		return false
	}
	switch l.Type() {
	case "tun", "tuntap", "wireguard", "ppp", "ipip", "gre", "vti", "xfrm":
		return true
	}
	return strings.HasPrefix(iface, "ppp")
}

// Hide keeps a program from opening a window. Only Windows needs it.
func Hide(*exec.Cmd) {}

// bind ties a socket to an interface.
func bind(_ string, c syscall.RawConn, iface string) error {
	var serr error
	err := c.Control(func(fd uintptr) { serr = unix.BindToDevice(int(fd), iface) })
	if err == nil {
		err = serr
	}
	return err
}

// raise makes the interface and sends the traffic into it. Everything that hangs
// on the interface goes away with it.
func (d *device) raise() error {
	for n := 0; ; n++ {
		if n == 20 {
			return errors.New("this computer has no room for another tunnel")
		}
		d.name = "vpnapp" + itoa(n)
		if _, err := net.InterfaceByName(d.name); err != nil {
			break
		}
	}
	out, err := netlink.LinkByName(d.Route.Iface)
	if err != nil {
		return errors.New("this computer is not connected to a network")
	}
	inst, err := start(tunConfig(d.name, d.Port))
	if err != nil {
		return fmt.Errorf("the tunnel could not be set up: %w", err)
	}
	d.undo = append(d.undo, func() { _ = inst.Close() })
	link, err := netlink.LinkByName(d.name)
	if err != nil {
		return err
	}
	if err := netlink.AddrAdd(link, &netlink.Addr{IPNet: &net.IPNet{IP: net.ParseIP(ownAddress).To4(), Mask: net.CIDRMask(30, 32)}}); err != nil {
		return fmt.Errorf("Linux refused the tunnel's address: %w", err)
	}

	// Answers come in where the tunnel's route does not lead. The strict check of
	// where packets come from would drop them.
	for _, i := range []string{d.Route.Iface, d.name} {
		path := "/proc/sys/net/ipv4/conf/" + i + "/rp_filter"
		if old, err := os.ReadFile(path); err == nil && strings.TrimSpace(string(old)) != "2" && os.WriteFile(path, []byte("2"), 0) == nil {
			d.undo = append(d.undo, func() { _ = os.WriteFile(path, old, 0) })
		}
	}

	for _, h := range d.Hosts {
		r := &netlink.Route{LinkIndex: out.Attrs().Index, Dst: prefix(h + "/32"), Gw: net.ParseIP(d.Route.Gateway)}
		if r.Gw == nil {
			r.Scope = netlink.SCOPE_LINK
		}
		if err := netlink.RouteAdd(r); errors.Is(err, unix.EEXIST) {
			continue
		} else if err != nil {
			return fmt.Errorf("Linux refused a route: %w", err)
		}
		d.undo = append(d.undo, func() { _ = netlink.RouteDel(r) })
	}

	// The computer's own name servers are often on the local network, which stays
	// outside. Names go into the tunnel all the same.
	nets := d.networks()
	if d.Nets == nil {
		for _, s := range nameservers("/etc/resolv.conf") {
			if s.Is4() {
				nets = append(append([]string{}, nets...), s.String()+"/32")
			} else if !s.IsLinkLocalUnicast() {
				nets = append(append([]string{}, nets...), s.String()+"/128")
			}
		}
	}
	v6, _ := os.ReadFile("/proc/sys/net/ipv6/conf/" + d.name + "/disable_ipv6")
	for _, n := range nets {
		if strings.Contains(n, ":") && strings.TrimSpace(string(v6)) != "0" {
			continue // there is no IPv6 that could go around the tunnel
		}
		if err := netlink.RouteAdd(&netlink.Route{LinkIndex: link.Attrs().Index, Dst: prefix(n), Scope: netlink.SCOPE_LINK}); err != nil && !errors.Is(err, unix.EEXIST) {
			return fmt.Errorf("Linux refused a route: %w", err)
		}
	}
	if _, err := os.Stat("/run/systemd/resolve"); err == nil {
		domain := "~."
		if d.Match != "" {
			domain = "~" + d.Match
		}
		for _, a := range [][]string{{"dns", d.name, "1.1.1.1", "8.8.8.8"}, {"domain", d.name, domain}, {"default-route", d.name, "yes"}, {"flush-caches"}} {
			if out, err := exec.Command("resolvectl", a...).CombinedOutput(); err != nil && a[0] == "dns" {
				return fmt.Errorf("Linux did not accept the tunnel's DNS server: %s", strings.TrimSpace(string(out)))
			}
		}
		d.undo = append(d.undo, func() { _ = exec.Command("resolvectl", "flush-caches").Run() })
	}
	return nil
}

func prefix(s string) *net.IPNet { _, n, _ := net.ParseCIDR(s); return n }

// lookup asks Linux which way a packet for dest would go. "default" asks for the
// way below a tunnel.
func lookup(dest string) (Route, error) {
	none := errors.New("this computer is not connected to a network")
	var rs []netlink.Route
	var err error
	if dest != "default" {
		rs, err = netlink.RouteGet(net.ParseIP(dest))
	} else {
		rs, err = netlink.RouteList(nil, netlink.FAMILY_V4)
	}
	if err != nil {
		return Route{}, none
	}
	best, metric := Route{}, 0
	for _, r := range rs {
		if dest == "default" && r.Dst != nil && !(r.Dst.IP.IsUnspecified() && ones(r.Dst) == 0) {
			continue
		}
		index := r.LinkIndex
		gw := r.Gw
		if index == 0 && len(r.MultiPath) > 0 {
			index, gw = r.MultiPath[0].LinkIndex, r.MultiPath[0].Gw
		}
		l, err := netlink.LinkByIndex(index)
		if err != nil || best.Iface != "" && r.Priority >= metric {
			continue
		}
		best, metric = Route{Iface: l.Attrs().Name}, r.Priority
		if gw != nil {
			best.Gateway = gw.String()
		}
	}
	if best.Iface == "" {
		return Route{}, none
	}
	return best, nil
}

func ones(n *net.IPNet) int { o, _ := n.Mask.Size(); return o }

// DNS lists the servers this computer uses now, to be asked outside the tunnel.
func DNS() []string {
	var list []string
	for _, f := range []string{"/run/systemd/resolve/resolv.conf", "/etc/resolv.conf"} {
		for _, s := range nameservers(f) {
			if s.Zone() == "" && !s.IsLinkLocalUnicast() {
				list = append(list, s.String())
			}
		}
		if len(list) > 0 {
			break
		}
	}
	return list
}

func nameservers(path string) []netip.Addr {
	b, _ := os.ReadFile(path)
	var list []netip.Addr
	for _, l := range strings.Split(string(b), "\n") {
		if f := strings.Fields(l); len(f) > 1 && f[0] == "nameserver" {
			if ip, err := netip.ParseAddr(f[1]); err == nil && !ip.IsLoopback() {
				list = append(list, ip)
			}
		}
	}
	return list
}
