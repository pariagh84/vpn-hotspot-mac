// Package convert writes proxies in the formats of other VPN apps.
//
// No VPN app can use an MTProto proxy, because it only carries Telegram. For
// those the configuration leads to the device that runs this app and shares its
// connection, which is a Shadowsocks server on the local network.
package convert

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"macvpn/tgproxy"
)

// Server is one way out that a VPN app can use.
type Server struct {
	Kind   string // "socks5" or "ss"
	Name   string
	Host   string
	Port   int
	User   string // socks5
	Pass   string
	Method string // ss
}

// Format describes one kind of output.
type Format struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Apps string `json:"apps"`
	File string `json:"file"`
	VPN  bool   `json:"vpn"` // covers a whole device, so it needs a Server
}

// Formats lists every kind of output.
var Formats = []Format{
	{"singbox", "sing-box", "sing-box, Karing, Hiddify, NekoBox", "sing-box.json", true},
	{"clash", "Clash", "Clash Verge, FlClash, Clash Meta, Stash", "clash.yaml", true},
	{"xray", "Xray and V2Ray", "v2rayN, v2rayNG, V2Box, Streisand", "xray.json", true},
	{"links", "Share links", "V2Box, v2rayNG, Shadowrocket, Hiddify", "links.txt", true},
	{"sub", "Subscription", "Any app that takes a subscription file", "subscription.txt", true},
	{"surge", "Surge", "Surge, Surfboard, Shadowrocket", "surge.conf", true},
	{"quantumult", "Quantumult X", "Quantumult X", "quantumult-x.conf", true},
	{"telegram", "Telegram links", "Telegram on any device", "telegram-proxies.txt", false},
	{"list", "Plain list", "Scripts and other Telegram apps", "proxies.txt", false},
	{"json", "JSON", "Scripts and bots", "proxies.json", false},
}

// Telegram writes a list for Telegram itself.
func Telegram(format string, list []tgproxy.Proxy) (string, error) {
	if len(list) == 0 {
		return "", errors.New("choose a proxy first")
	}
	var b strings.Builder
	switch format {
	case "telegram":
		for _, p := range list {
			b.WriteString(p.WebLink() + "\n")
		}
	case "list":
		for _, p := range list {
			b.WriteString(p.Addr())
			if p.Secret != "" {
				b.WriteString(":" + p.Secret)
			} else if p.User != "" {
				b.WriteString(":" + p.User + ":" + p.Pass)
			}
			b.WriteByte('\n')
		}
	case "json":
		return pretty(list), nil
	default:
		return "", errors.New("unknown format")
	}
	return b.String(), nil
}

// FromProxy turns a SOCKS5 proxy into a Server.
func FromProxy(p tgproxy.Proxy) (Server, bool) {
	return Server{Kind: "socks5", Name: p.Addr(), Host: p.Host, Port: p.Port, User: p.User, Pass: p.Pass}, p.Kind == tgproxy.SOCKS5
}

type obj = map[string]any

func pretty(v any) string {
	var b strings.Builder
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	_ = e.Encode(v)
	return b.String()
}

// VPN writes a configuration that covers a whole device. With several servers
// the app picks the fastest by itself, where the format allows that.
func VPN(format string, list []Server) (string, error) {
	if len(list) == 0 {
		return "", errors.New("choose a proxy first")
	}
	list = named(list)
	switch format {
	case "singbox":
		return singbox(list), nil
	case "clash":
		return clash(list), nil
	case "xray":
		return xray(list), nil
	case "links":
		return links(list), nil
	case "sub":
		return base64.StdEncoding.EncodeToString([]byte(links(list))) + "\n", nil
	case "surge":
		return surge(list), nil
	case "quantumult":
		return quantumult(list), nil
	}
	return "", errors.New("unknown format")
}

// named gives every server a name of its own without characters that mean
// something in one of the formats.
func named(list []Server) []Server {
	out := append([]Server{}, list...)
	seen := map[string]int{}
	for i := range out {
		n := strings.Map(func(r rune) rune {
			if r < ' ' || strings.ContainsRune(`,=#"'[]{}&*!|>%@\`, r) {
				return ' '
			}
			return r
		}, out[i].Name)
		if n = strings.TrimSpace(n); n == "" {
			n = "Server"
		}
		if seen[n]++; seen[n] > 1 {
			n += " " + strconv.Itoa(seen[n])
		}
		out[i].Name = n
	}
	return out
}

func links(list []Server) string {
	var b strings.Builder
	for _, s := range list {
		b.WriteString(s.Link() + "\n")
	}
	return b.String()
}

// Link is the address that V2Ray apps import.
func (s Server) Link() string {
	at := net.JoinHostPort(s.Host, strconv.Itoa(s.Port)) + "#" + url.PathEscape(s.Name)
	if s.Kind == "ss" {
		return "ss://" + base64.RawURLEncoding.EncodeToString([]byte(s.Method+":"+s.Pass)) + "@" + at
	}
	return "socks://" + base64.RawURLEncoding.EncodeToString([]byte(s.User+":"+s.Pass)) + "@" + at
}

func singbox(list []Server) string {
	tags := []any{}
	outs := []any{}
	for _, s := range list {
		o := obj{"tag": s.Name, "server": s.Host, "server_port": s.Port}
		if s.Kind == "ss" {
			o["type"], o["method"], o["password"] = "shadowsocks", s.Method, s.Pass
		} else {
			o["type"], o["version"] = "socks", "5"
			if s.User != "" {
				o["username"], o["password"] = s.User, s.Pass
			}
		}
		if net.ParseIP(s.Host) == nil {
			o["domain_resolver"] = "local"
		}
		tags, outs = append(tags, s.Name), append(outs, o)
	}
	outs = append([]any{obj{"type": "urltest", "tag": "Fastest", "outbounds": tags, "url": "https://www.gstatic.com/generate_204", "interval": "3m"}}, outs...)
	outs = append(outs, obj{"type": "direct", "tag": "direct"})
	return pretty(obj{
		"log": obj{"level": "warn"},
		"dns": obj{"servers": []any{
			obj{"tag": "remote", "type": "https", "server": "1.1.1.1", "detour": "Fastest"},
			obj{"tag": "local", "type": "local"}}, "final": "remote", "strategy": "ipv4_only"},
		"inbounds":  []any{obj{"type": "tun", "tag": "tun", "address": []string{"172.19.0.1/30", "fdfe:dcba:9876::1/126"}, "auto_route": true, "strict_route": true}},
		"outbounds": outs,
		"route": obj{"auto_detect_interface": true, "final": "Fastest", "default_domain_resolver": "local", "rules": []any{
			obj{"action": "sniff"}, obj{"protocol": "dns", "action": "hijack-dns"}, obj{"network": "udp", "port": 443, "action": "reject"}, obj{"ip_is_private": true, "outbound": "direct"}}},
	})
}

// quoted writes a YAML string.
func quoted(s string) string { b, _ := json.Marshal(s); return string(b) }

func clash(list []Server) string {
	var b strings.Builder
	b.WriteString("mixed-port: 7890\nmode: rule\nipv6: false\ntun:\n  enable: true\n  stack: mixed\n  auto-route: true\n  auto-detect-interface: true\n  dns-hijack:\n    - any:53\ndns:\n  enable: true\n  enhanced-mode: fake-ip\n  nameserver:\n    - https://1.1.1.1/dns-query#Fastest\n  proxy-server-nameserver:\n    - system\n  default-nameserver:\n    - 1.1.1.1\nproxies:\n")
	for _, s := range list {
		fmt.Fprintf(&b, "  - name: %s\n    type: %s\n    server: %s\n    port: %d\n", quoted(s.Name), map[string]string{"ss": "ss", "socks5": "socks5"}[s.Kind], quoted(s.Host), s.Port)
		if s.Kind == "ss" {
			fmt.Fprintf(&b, "    cipher: %s\n    password: %s\n", s.Method, quoted(s.Pass))
		} else if s.User != "" {
			fmt.Fprintf(&b, "    username: %s\n    password: %s\n", quoted(s.User), quoted(s.Pass))
		}
	}
	b.WriteString("proxy-groups:\n  - name: Fastest\n    type: url-test\n    url: https://www.gstatic.com/generate_204\n    interval: 180\n    proxies:\n")
	for _, s := range list {
		fmt.Fprintf(&b, "      - %s\n", quoted(s.Name))
	}
	b.WriteString("rules:\n  - IP-CIDR,10.0.0.0/8,DIRECT,no-resolve\n  - IP-CIDR,172.16.0.0/12,DIRECT,no-resolve\n  - IP-CIDR,192.168.0.0/16,DIRECT,no-resolve\n  - AND,((NETWORK,UDP),(DST-PORT,443)),REJECT\n  - MATCH,Fastest\n")
	return b.String()
}

func xray(list []Server) string {
	outs := []any{}
	for i, s := range list {
		server := obj{"address": s.Host, "port": s.Port}
		proto := "socks"
		if s.Kind == "ss" {
			proto = "shadowsocks"
			server["method"], server["password"] = s.Method, s.Pass
		} else if s.User != "" {
			server["users"] = []any{obj{"user": s.User, "pass": s.Pass}}
		}
		outs = append(outs, obj{"tag": "proxy" + strconv.Itoa(i+1), "protocol": proto, "settings": obj{"servers": []any{server}}})
	}
	rules := []any{
		obj{"type": "field", "ip": []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "127.0.0.0/8", "fc00::/7", "fe80::/10"}, "outboundTag": "direct"},
		obj{"type": "field", "network": "udp", "port": 443, "outboundTag": "block"}}
	c := obj{
		"remarks": list[0].Name,
		"log":     obj{"loglevel": "warning"},
		"dns":     obj{"servers": []any{"https://1.1.1.1/dns-query"}, "queryStrategy": "UseIPv4"},
		"inbounds": []any{
			obj{"tag": "socks", "listen": "127.0.0.1", "port": 10808, "protocol": "socks", "settings": obj{"udp": true}, "sniffing": obj{"enabled": true, "destOverride": []string{"http", "tls"}}},
			obj{"tag": "http", "listen": "127.0.0.1", "port": 10809, "protocol": "http", "settings": obj{}}},
	}
	routing := obj{"domainStrategy": "AsIs"}
	if len(list) > 1 {
		c["observatory"] = obj{"subjectSelector": []string{"proxy"}, "probeUrl": "https://www.gstatic.com/generate_204", "probeInterval": "3m"}
		routing["balancers"] = []any{obj{"tag": "fastest", "selector": []string{"proxy"}, "strategy": obj{"type": "leastPing"}, "fallbackTag": "proxy1"}}
		rules = append(rules, obj{"type": "field", "network": "tcp,udp", "balancerTag": "fastest"})
	}
	routing["rules"] = rules
	c["routing"] = routing
	c["outbounds"] = append(outs, obj{"tag": "direct", "protocol": "freedom"}, obj{"tag": "block", "protocol": "blackhole"})
	return pretty(c)
}

func surge(list []Server) string {
	var b strings.Builder
	b.WriteString("[General]\ndns-server = 1.1.1.1, 8.8.8.8\nskip-proxy = 127.0.0.1, 192.168.0.0/16, 10.0.0.0/8, 172.16.0.0/12, localhost, *.local\n\n[Proxy]\n")
	var names []string
	for _, s := range list {
		n := strings.ReplaceAll(s.Name, ":", " ")
		names = append(names, n)
		if s.Kind == "ss" {
			fmt.Fprintf(&b, "%s = ss, %s, %d, encrypt-method=%s, password=%s, udp-relay=true\n", n, s.Host, s.Port, s.Method, s.Pass)
		} else if s.User != "" {
			fmt.Fprintf(&b, "%s = socks5, %s, %d, %s, %s\n", n, s.Host, s.Port, s.User, s.Pass)
		} else {
			fmt.Fprintf(&b, "%s = socks5, %s, %d\n", n, s.Host, s.Port)
		}
	}
	b.WriteString("\n[Proxy Group]\nFastest = url-test, " + strings.Join(names, ", ") + ", url=http://www.gstatic.com/generate_204, interval=180\n\n[Rule]\nIP-CIDR,192.168.0.0/16,DIRECT\nIP-CIDR,10.0.0.0/8,DIRECT\nIP-CIDR,172.16.0.0/12,DIRECT\nFINAL,Fastest\n")
	return b.String()
}

func quantumult(list []Server) string {
	var b strings.Builder
	b.WriteString("[general]\nserver_check_url=http://www.gstatic.com/generate_204\n\n[dns]\nserver=1.1.1.1\nserver=8.8.8.8\n\n[policy]\nurl-latency-benchmark=Fastest, ")
	var names []string
	for _, s := range list {
		names = append(names, strings.ReplaceAll(s.Name, ":", " "))
	}
	b.WriteString(strings.Join(names, ", ") + ", check-interval=180, tolerance=0\n\n[server_local]\n")
	for i, s := range list {
		at := net.JoinHostPort(s.Host, strconv.Itoa(s.Port))
		if s.Kind == "ss" {
			fmt.Fprintf(&b, "shadowsocks=%s, method=%s, password=%s, udp-relay=true, tag=%s\n", at, s.Method, s.Pass, names[i])
		} else if s.User != "" {
			fmt.Fprintf(&b, "socks5=%s, username=%s, password=%s, tag=%s\n", at, s.User, s.Pass, names[i])
		} else {
			fmt.Fprintf(&b, "socks5=%s, tag=%s\n", at, names[i])
		}
	}
	b.WriteString("\n[filter_local]\nip-cidr, 192.168.0.0/16, direct\nip-cidr, 10.0.0.0/8, direct\nip-cidr, 172.16.0.0/12, direct\nfinal, Fastest\n")
	return b.String()
}
