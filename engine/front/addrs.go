//go:build !android

package front

import (
	"net"
	"runtime"
	"strings"

	"macvpn/fulltunnel"
)

// hotspotNet is the range every iPhone uses for Personal Hotspot.
var hotspotNet = net.IPNet{IP: net.IPv4(172, 20, 10, 0).To4(), Mask: net.CIDRMask(28, 32)}

// Addrs lists usable addresses, best first. VPN interfaces are left out.
func Addrs() []Addr {
	var out []Addr
	ifs, _ := net.Interfaces()
	main := ""
	if r, err := fulltunnel.WayOut(); err == nil {
		main = r.Iface
	}
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&(net.FlagLoopback|net.FlagPointToPoint) != 0 || inside(i.Name) {
			continue
		}
		as, _ := i.Addrs()
		for _, a := range as {
			n, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip := n.IP.To4()
			if ip == nil || !ip.IsPrivate() {
				continue
			}
			e := Addr{IP: ip.String(), Iface: i.Name, IPhone: hotspotNet.Contains(ip), Hosting: hosting(i.Name, ip.String())}
			if e.Hosting || e.IPhone || i.Name == main {
				out = append([]Addr{e}, out...)
			} else {
				out = append(out, e)
			}
		}
	}
	return out
}

// hosting reports whether this computer makes the hotspot itself. Windows and
// Linux always use these addresses for it.
func hosting(iface, ip string) bool {
	return strings.HasPrefix(iface, "bridge") || ip == "192.168.137.1" || ip == "10.42.0.1"
}

// inside reports whether an interface leads nowhere a phone could be.
func inside(iface string) bool {
	for _, p := range []string{"docker", "br-", "veth", "virbr", "vEthernet", "vmnet", "vboxnet", "VMware", "VirtualBox"} {
		if strings.HasPrefix(iface, p) {
			return true
		}
	}
	return runtime.GOOS != "darwin" && fulltunnel.IsVPN(iface)
}
