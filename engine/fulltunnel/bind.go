package fulltunnel

import (
	"context"
	"net"
	"net/netip"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Control binds a socket to r, so that it stays outside the tunnel. Use it as
// net.Dialer.Control. An empty Route changes nothing.
func (r Route) Control(network, address string, c syscall.RawConn) error {
	host, _, _ := net.SplitHostPort(address)
	if ip := net.ParseIP(host); r.Iface == "" || ip != nil && ip.IsLoopback() {
		return nil
	}
	i, err := net.InterfaceByName(r.Iface)
	if err != nil {
		return err
	}
	var serr error
	err = c.Control(func(fd uintptr) {
		if strings.HasSuffix(network, "6") {
			serr = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IPV6, syscall.IPV6_BOUND_IF, i.Index)
		} else {
			serr = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IP, syscall.IP_BOUND_IF, i.Index)
		}
	})
	if err == nil {
		err = serr
	}
	return err
}

// Servers' addresses, remembered because their names cannot be looked up again
// while a broken tunnel covers the Mac.
var (
	pinsMu sync.Mutex
	pins   = map[string][]netip.Addr{}
)

// resolver is replaced in tests.
var resolver = func(ctx context.Context, host string) ([]netip.Addr, error) {
	return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
}

// Resolve looks a server up, IPv4 first. Once known, an address is kept.
func Resolve(ctx context.Context, host string) ([]netip.Addr, error) {
	host = strings.Trim(host, "[]")
	if ip, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{ip}, nil
	}
	pinsMu.Lock()
	known := pins[host]
	pinsMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	if known != nil { // only a refresh, so do not wait long
		cancel()
		ctx, cancel = context.WithTimeout(context.Background(), 2*time.Second)
	}
	defer cancel()
	found, err := resolver(ctx, host)
	if err != nil || len(found) == 0 {
		if known != nil {
			return known, nil
		}
		return nil, err
	}
	var v4, v6 []netip.Addr
	for _, ip := range found {
		if ip = ip.Unmap(); ip.Is4() {
			v4 = append(v4, ip)
		} else {
			v6 = append(v6, ip)
		}
	}
	all := append(v4, v6...)
	pinsMu.Lock()
	pins[host] = all
	pinsMu.Unlock()
	return all, nil
}

// Dial connects to a server outside the tunnel.
func (r Route) Dial(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	ips, err := Resolve(ctx, host)
	if err != nil {
		return nil, err
	}
	d := net.Dialer{Timeout: 10 * time.Second, Control: r.Control}
	var c net.Conn
	for _, ip := range ips[:min(len(ips), 4)] {
		if c, err = d.DialContext(ctx, network, net.JoinHostPort(ip.String(), port)); err == nil {
			return c, nil
		}
	}
	return nil, err
}

// DNS lists the servers this Mac uses now, to be asked outside the tunnel.
func DNS() []string {
	out, _ := exec.Command("/usr/sbin/scutil", "--dns").Output()
	return parseDNS(string(out))
}

func parseDNS(out string) []string {
	var list []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "resolver #2" {
			break
		}
		if k, v, ok := strings.Cut(line, ":"); ok && strings.HasPrefix(k, "nameserver") {
			if ip, err := netip.ParseAddr(strings.TrimSpace(v)); err == nil && ip.Zone() == "" && !ip.IsLoopback() {
				list = append(list, ip.String())
			}
		}
	}
	return list
}

// Bind changes an Xray config so that its connections to servers stay outside
// the tunnel: every outbound is tied to r, and the servers' names are looked up
// now and written into the config.
func (r Route) Bind(ctx context.Context, cfg map[string]any) {
	hosts := map[string]any{}
	obs, _ := cfg["outbounds"].([]any)
	for _, o := range obs {
		ob, _ := o.(map[string]any)
		switch ob["protocol"] {
		case nil, "blackhole", "dns", "loopback":
			continue
		}
		local := false
		names := addresses(ob["settings"], nil)
		for _, n := range names {
			if ip, err := netip.ParseAddr(strings.Trim(n, "[]")); err == nil {
				local = local || ip.IsLoopback()
			}
		}
		if local {
			continue
		}
		ss := child(ob, "streamSettings")
		r.sockopt(ss)
		for _, k := range []string{"xhttpSettings", "splithttpSettings"} {
			x, _ := ss[k].(map[string]any)
			extra, _ := x["extra"].(map[string]any)
			for _, m := range []map[string]any{x, extra} {
				if d, ok := m["downloadSettings"].(map[string]any); ok {
					r.sockopt(d)
					names = addresses(d, names)
				}
			}
		}
		for _, n := range names {
			if _, done := hosts["full:"+n]; done {
				continue
			}
			if _, err := netip.ParseAddr(strings.Trim(n, "[]")); err == nil {
				continue
			}
			ips, err := Resolve(ctx, n)
			if err != nil {
				continue // Xray tries again by itself
			}
			var l []any
			for _, ip := range ips {
				l = append(l, ip.String())
			}
			hosts["full:"+n] = l
		}
	}
	if len(hosts) == 0 {
		return
	}
	all := child(child(cfg, "dns"), "hosts")
	for k, v := range hosts {
		all[k] = v
	}
}

func (r Route) sockopt(ss map[string]any) {
	so := child(ss, "sockopt")
	so["interface"] = r.Iface
	if s, _ := so["domainStrategy"].(string); s == "" || strings.EqualFold(s, "AsIs") {
		so["domainStrategy"] = "UseIPv4v6"
	}
}

func child(m map[string]any, k string) map[string]any {
	c, ok := m[k].(map[string]any)
	if !ok {
		c = map[string]any{}
		m[k] = c
	}
	return c
}

// addresses adds the server addresses found in an outbound's settings to list.
func addresses(v any, list []string) []string {
	switch x := v.(type) {
	case map[string]any:
		if s, ok := x["address"].(string); ok && s != "" {
			list = append(list, s)
		}
		if s, ok := x["endpoint"].(string); ok {
			if h, _, err := net.SplitHostPort(s); err == nil {
				list = append(list, h)
			}
		}
		for _, k := range []string{"vnext", "servers", "peers"} {
			list = addresses(x[k], list)
		}
	case []any:
		for _, c := range x {
			list = addresses(c, list)
		}
	}
	return list
}
