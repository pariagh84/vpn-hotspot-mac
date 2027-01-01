// Package spoof prepares a server for SNI spoofing. A small helper listens on
// this Mac, and for every connection first sends a decoy greeting that names an
// allowed site, with a sequence number the real server ignores.
package spoof

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"time"

	"macvpn/fulltunnel"
	"macvpn/links"
)

// Config is what the user enters.
type Config struct {
	Link string `json:"link"` // vless, vmess or trojan over TLS
	SNI  string `json:"sni"`  // the allowed site to name
	IP   string `json:"ip"`   // address to use instead of the link's, optional

	// Seconds; 0 leaves the helper's own value.
	Connect   int `json:"connect"`   // wait for the server to pick up
	Confirm   int `json:"confirm"`   // wait until the decoy has passed
	KeepAlive int `json:"keepAlive"` // quiet time before the line is checked
}

// Plan is a checked Config: what the helper does, and the outbound that uses it.
type Plan struct {
	Name     string
	Helper   []byte // settings file of the helper
	Outbound []byte
	Server   string // where the helper connects to
	Target   string // the same with the port
}

var hostname = regexp.MustCompile(`^([a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?\.)+[a-zA-Z]{2,63}$`)

// lookup is replaced in tests.
var lookup = func(ctx context.Context, host string) ([]netip.Addr, error) {
	return fulltunnel.Resolve(ctx, host)
}

// Prepare checks c and points its server at the helper on port.
func Prepare(ctx context.Context, c Config, port int) (Plan, error) {
	sni := strings.TrimSpace(c.SNI)
	if !hostname.MatchString(sni) || len(sni) > 219 {
		return Plan{}, errors.New("enter the allowed site as a plain name, such as www.example.com")
	}
	cfg, err := links.Parse(c.Link)
	if err != nil {
		return Plan{}, errors.New("that server link was not understood")
	}
	var ob map[string]any
	if err := json.Unmarshal(cfg.Outbound, &ob); err != nil {
		return Plan{}, err
	}
	st, _ := ob["streamSettings"].(map[string]any)
	if st["security"] != "tls" {
		return Plan{}, errors.New("SNI spoofing only works with TLS servers, usually ones behind Cloudflare")
	}
	set, _ := ob["settings"].(map[string]any)
	var server map[string]any
	for _, k := range []string{"vnext", "servers"} {
		if l, ok := set[k].([]any); ok && len(l) > 0 {
			server, _ = l[0].(map[string]any)
		}
	}
	host, _ := server["address"].(string)
	remote, _ := server["port"].(float64)
	if host == "" || remote < 1 || remote > 65535 {
		return Plan{}, errors.New("that server link has no address")
	}
	target := strings.TrimSpace(c.IP)
	if target == "" {
		target = host
	}
	ip, err := netip.ParseAddr(target)
	if err != nil {
		if c.IP != "" {
			return Plan{}, errors.New("the server address must be an IP such as 104.18.4.130")
		}
		ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		ips, err := lookup(ctx, host)
		if err != nil || len(ips) == 0 {
			return Plan{}, errors.New("the server's name could not be looked up; enter its IP address")
		}
		ip = ips[0].Unmap()
	}
	if ip.IsPrivate() || ip.IsLoopback() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() {
		return Plan{}, errors.New("this network gives a false address for the server; enter its IP address")
	}
	// The real name still has to reach the server once the helper is in between.
	tls, _ := st["tlsSettings"].(map[string]any)
	if tls == nil {
		tls = map[string]any{}
		st["tlsSettings"] = tls
	}
	if s, _ := tls["serverName"].(string); s == "" {
		tls["serverName"] = host
	}
	server["address"], server["port"] = "127.0.0.1", port
	out, err := json.Marshal(ob)
	if err != nil {
		return Plan{}, err
	}
	l := map[string]any{"listen": net.JoinHostPort("127.0.0.1", strconv.Itoa(port)),
		"connect": netip.AddrPortFrom(ip, uint16(remote)).String(), "fake_sni": sni}
	for k, v := range map[string]int{"conn_timeout_sec": c.Connect, "handshake_timeout_sec": c.Confirm, "keepalive_time_sec": c.KeepAlive} {
		if v < 0 || v > 120 {
			return Plan{}, errors.New("times must be between 1 and 120 seconds")
		}
		if v > 0 {
			l[k] = v
		}
	}
	helper, err := json.Marshal(map[string]any{"listeners": []any{l}})
	return Plan{Name: cfg.Name, Helper: helper, Outbound: out, Server: ip.String(),
		Target: netip.AddrPortFrom(ip, uint16(remote)).String()}, err
}
