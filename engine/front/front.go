// Package front is what the apps and the phones talk to. Whatever makes the
// tunnel (Psiphon, SSH, Xray) ends in a local SOCKS port; front puts an HTTP and
// a SOCKS proxy for this Mac before it and, when sharing is on, password
// protected proxies for other devices on the same network.
package front

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"macvpn/fulltunnel"

	xnet "github.com/xtls/xray-core/common/net"
	xcore "github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/features/stats"
	"github.com/xtls/xray-core/infra/conf/serial"
	_ "github.com/xtls/xray-core/main/distro/all"
)

// Upstream says where traffic goes.
type Upstream struct {
	SocksPort int              // a local tunnel; 0 means the Mac's own connection
	UDP       bool             // whether that tunnel carries UDP
	Outbound  json.RawMessage  // an Xray outbound, used instead of SocksPort
	Way       fulltunnel.Route // how Outbound leaves this Mac, if not as macOS chooses
}

// Share describes what other devices connect to.
type Share struct {
	IP       string `json:"ip"`
	HTTPPort int    `json:"httpPort"`
	SSPort   int    `json:"ssPort"`
	User     string `json:"user"`
	Password string `json:"password"`
}

// Config is one running front. Local ports of 0 are left out.
type Config struct {
	LocalSocks, LocalHTTP int
	Upstream              Upstream
	Share                 *Share
}

// Front is a running instance.
type Front struct{ inst *xcore.Instance }

// SSMethod is understood by every common iPhone client.
const SSMethod = "chacha20-ietf-poly1305"

// private lists addresses a phone must not reach through the Mac: the Mac
// itself and the devices around it.
var private = []string{
	"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12",
	"192.168.0.0/16", "224.0.0.0/3", "::/127", "fc00::/7", "fe80::/10", "ff00::/8",
}

type obj = map[string]any

func build(c Config) ([]byte, error) {
	sniff := obj{"enabled": true, "destOverride": []string{"http", "tls"}, "routeOnly": true}
	var in []any
	var shared []string
	if c.LocalSocks != 0 {
		in = append(in, obj{"tag": "socks", "listen": "127.0.0.1", "port": c.LocalSocks, "protocol": "socks",
			"settings": obj{"udp": true, "auth": "noauth"}, "sniffing": sniff})
	}
	if c.LocalHTTP != 0 {
		in = append(in, obj{"tag": "http", "listen": "127.0.0.1", "port": c.LocalHTTP, "protocol": "http",
			"settings": obj{}, "sniffing": sniff})
	}
	if s := c.Share; s != nil {
		if ip := net.ParseIP(s.IP); ip == nil || ip.IsUnspecified() || ip.IsLoopback() {
			return nil, fmt.Errorf("cannot share on address %q", s.IP)
		}
		if len(s.Password) < 8 || s.User == "" {
			return nil, errors.New("sharing needs a password")
		}
		in = append(in,
			obj{"tag": "share-http", "listen": s.IP, "port": s.HTTPPort, "protocol": "http",
				"settings": obj{"accounts": []any{obj{"user": s.User, "pass": s.Password}}}, "sniffing": sniff},
			obj{"tag": "share-ss", "listen": s.IP, "port": s.SSPort, "protocol": "shadowsocks",
				"settings": obj{"method": SSMethod, "password": s.Password, "network": "tcp,udp"}, "sniffing": sniff})
		shared = []string{"share-http", "share-ss"}
	}
	if len(in) == 0 {
		return nil, errors.New("nothing to listen on")
	}

	out := obj{"protocol": "freedom", "settings": obj{"domainStrategy": "UseIP"}}
	udp := true
	switch {
	case len(c.Upstream.Outbound) > 0:
		if err := json.Unmarshal(c.Upstream.Outbound, &out); err != nil {
			return nil, err
		}
	case c.Upstream.SocksPort != 0:
		out = obj{"protocol": "socks", "settings": obj{"servers": []any{obj{"address": "127.0.0.1", "port": c.Upstream.SocksPort}}}}
		udp = c.Upstream.UDP
	}
	out["tag"] = "up"

	var rules []any
	if shared != nil {
		rules = append(rules,
			obj{"type": "field", "inboundTag": shared, "ip": private, "outboundTag": "block"},
			obj{"type": "field", "inboundTag": shared, "domain": []string{"full:localhost", "domain:local"}, "outboundTag": "block"})
	}
	if !udp {
		// DNS is answered over HTTPS inside the tunnel. Other UDP is refused, so
		// that browsers fall back from QUIC at once.
		rules = append(rules,
			obj{"type": "field", "network": "udp", "port": 53, "outboundTag": "dns"},
			obj{"type": "field", "network": "udp", "outboundTag": "block"})
	}
	rules = append(rules, obj{"type": "field", "network": "tcp,udp", "outboundTag": "up"})

	strategy := "AsIs"
	if shared != nil && c.Upstream.SocksPort == 0 && len(c.Upstream.Outbound) == 0 {
		strategy = "IPOnDemand" // names are resolved here, so check what they resolve to
	}
	cfg := obj{
		"log":      obj{"loglevel": "none"},
		"stats":    obj{},
		"policy":   obj{"system": obj{"statsOutboundUplink": true, "statsOutboundDownlink": true}},
		"dns":      obj{"servers": dnsServers(c.Upstream), "queryStrategy": "UseIPv4"},
		"inbounds": in,
		"outbounds": []any{out, obj{"tag": "dns", "protocol": "dns"},
			obj{"tag": "block", "protocol": "blackhole", "settings": obj{"response": obj{"type": "none"}}}},
		"routing": obj{"domainStrategy": strategy, "rules": rules},
	}
	if c.Upstream.Way.Iface != "" {
		c.Upstream.Way.Bind(context.Background(), cfg)
	}
	return json.Marshal(cfg)
}

func dnsServers(u Upstream) []any {
	if u.SocksPort == 0 && len(u.Outbound) == 0 {
		return []any{"localhost"} // whatever DNS the Mac's own VPN has set
	}
	return []any{"https://1.1.1.1/dns-query"}
}

// Start runs c.
func Start(c Config) (*Front, error) {
	data, err := build(c)
	if err != nil {
		return nil, err
	}
	pb, err := serial.LoadJSONConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("load config: %w", err)
	}
	inst, err := xcore.New(pb)
	if err != nil {
		return nil, fmt.Errorf("create: %w", err)
	}
	if err := inst.Start(); err != nil {
		_ = inst.Close()
		return nil, fmt.Errorf("start: %w", err)
	}
	return &Front{inst: inst}, nil
}

// Close stops listening and drops every connection.
func (f *Front) Close() {
	if f != nil && f.inst != nil {
		_ = f.inst.Close()
	}
}

// Traffic returns the bytes sent and received so far.
func (f *Front) Traffic() (up, down int64) {
	m, ok := f.inst.GetFeature(stats.ManagerType()).(stats.Manager)
	if !ok {
		return 0, 0
	}
	if c := m.GetCounter("outbound>>>up>>>traffic>>>uplink"); c != nil {
		up = c.Value()
	}
	if c := m.GetCounter("outbound>>>up>>>traffic>>>downlink"); c != nil {
		down = c.Value()
	}
	return up, down
}

// ProbeURL answers with the visitor's country. A var so tests can replace it.
var ProbeURL = "https://www.cloudflare.com/cdn-cgi/trace"

func (f *Front) transport() *http.Transport {
	return &http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		d, err := xnet.ParseDestination(network + ":" + addr)
		if err != nil {
			return nil, err
		}
		return xcore.Dial(ctx, f.inst, d)
	}}
}

// Client returns an HTTP client whose traffic goes through the tunnel.
func (f *Front) Client() *http.Client { return &http.Client{Transport: f.transport()} }

// Probe loads a page through the tunnel and returns the country it comes out in
// and how long the request took.
func (f *Front) Probe(ctx context.Context) (country string, took time.Duration, err error) {
	tr := f.transport()
	tr.DisableKeepAlives = true
	defer tr.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ProbeURL, nil)
	if err != nil {
		return "", 0, err
	}
	start := time.Now()
	res, err := (&http.Client{Transport: tr}).Do(req)
	if err != nil {
		return "", 0, err
	}
	defer res.Body.Close()
	took = time.Since(start)
	var b bytes.Buffer
	if _, err := b.ReadFrom(http.MaxBytesReader(nil, res.Body, 64<<10)); err != nil {
		return "", 0, err
	}
	for _, line := range strings.Split(b.String(), "\n") {
		if c, ok := strings.CutPrefix(line, "loc="); ok {
			return strings.TrimSpace(c), took, nil
		}
	}
	return "", 0, fmt.Errorf("unexpected answer (http %d)", res.StatusCode)
}
