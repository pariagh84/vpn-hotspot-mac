package configfile

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"net"
	"slices"
	"strconv"
	"strings"

	"macvpn/inject"
	"macvpn/links"
)

var (
	errNoServer = errors.New("this file holds no server that this app can use")
	errNewHAT   = errors.New("this file uses the newest HA Tunnel Plus format, which only that app can read")
)

// fromEHI finds the server in an HTTP Injector file, which is an Xray server in
// one piece, an Xray server in separate fields, or an SSH server.
func fromEHI(m map[string]any) (*File, error) {
	if f := findXray(m, 0); f != nil {
		return f, nil
	}
	if f := flatXray(m); f != nil {
		return f, nil
	}
	get := func(names ...string) string {
		for _, n := range names {
			if v := m[n]; given(v) {
				if s := strings.TrimSpace(text(v)); s != "" {
					return s
				}
			}
		}
		return ""
	}
	tunnel := strings.ToLower(get("tunnelType"))
	for _, other := range []string{"dns", "psiphon", "shadowsocks", "wireguard", "hysteria"} {
		if strings.Contains(tunnel, other) {
			return nil, errors.New("this file uses a connection type that this app does not have")
		}
	}
	c := inject.Config{Host: get("sshHost", "host", "server"), User: get("sshUsername", "username", "user"),
		Password: get("sshPassword", "password"), Payload: get("payload"), SNI: get("sniHostname", "sni")}
	c.Port, _ = strconv.Atoi(get("sshPort", "port"))
	if h, p, err := net.SplitHostPort(c.Host); err == nil {
		c.Host = h
		if c.Port == 0 {
			c.Port, _ = strconv.Atoi(p)
		}
	}
	if c.Port == 0 {
		c.Port = 22
	}
	if p := get("remoteProxy", "proxyHost"); p != "" {
		if _, _, err := net.SplitHostPort(p); err != nil {
			port := get("remoteProxyPort", "proxyPort")
			if port == "" {
				port = "80"
			}
			p = net.JoinHostPort(p, port)
		}
		c.Proxy = p
	}
	// The type says whether TLS is used. Without one, a site name implies it.
	c.TLS = strings.Contains(tunnel, "ssl") || strings.Contains(tunnel, "tls")
	if _, err := strconv.Atoi(tunnel); tunnel == "" || err == nil {
		c.TLS = c.SNI != ""
	}
	if c.Validate() != nil {
		return nil, errNoServer
	}
	return &File{Info: Info{Kind: "SSH"}, Inject: &c}, nil
}

func fromHAT(b []byte) (*File, error) {
	if m := object(bytes.TrimSpace(b)); m != nil {
		if f := findXray(m, 0); f != nil {
			return f, nil
		}
		if given(m["profilev5"]) {
			return nil, errNewHAT
		}
		return nil, errNoServer
	}
	if f := fromLink(string(b)); f != nil {
		return f, nil
	}
	return nil, errNoServer
}

var kinds = map[string]string{"vless": "VLESS", "vmess": "VMess", "trojan": "Trojan", "shadowsocks": "Shadowsocks"}

func fromLink(s string) *File {
	for _, l := range strings.Fields(s) {
		if !strings.Contains(l, "://") {
			continue
		}
		if c, err := links.Parse(l); err == nil {
			var ob map[string]any
			if json.Unmarshal(c.Outbound, &ob) == nil {
				return xray(ob)
			}
		}
	}
	return nil
}

// findXray looks for an Xray settings object or a server link at any depth.
func findXray(v any, depth int) *File {
	if depth > 6 {
		return nil
	}
	switch v := v.(type) {
	case string:
		s := strings.TrimSpace(v)
		if strings.HasPrefix(s, "{") {
			if m := object([]byte(s)); m != nil {
				return findXray(m, depth+1)
			}
		}
		return fromLink(s)
	case []any:
		for _, x := range v {
			if f := findXray(x, depth+1); f != nil {
				return f
			}
		}
	case map[string]any:
		if f := xray(v); f != nil {
			return f
		}
		if obs, ok := v["outbounds"]; ok { // these come before anything else
			return findXray(obs, depth+1)
		}
		for _, k := range slices.Sorted(maps.Keys(v)) {
			if k == "configMessage" { // the sender's note may hold links too
				continue
			}
			if f := findXray(v[k], depth+1); f != nil {
				return f
			}
		}
	}
	return nil
}

// xray takes only the server out of ob. Everything else in the file, such as
// routes, log files or certificates on disk, is left behind.
func xray(ob map[string]any) *File {
	kind := kinds[strings.ToLower(text(ob["protocol"]))]
	if _, ok := ob["settings"].(map[string]any); !ok || kind == "" {
		return nil
	}
	clean := map[string]any{"protocol": strings.ToLower(text(ob["protocol"])), "settings": ob["settings"]}
	if st, ok := ob["streamSettings"].(map[string]any); ok {
		delete(st, "sockopt")
		for _, k := range []string{"tlsSettings", "realitySettings", "xtlsSettings"} {
			if t, ok := st[k].(map[string]any); ok {
				for _, x := range []string{"allowInsecure", "certificates", "masterKeyLog"} {
					delete(t, x)
				}
			}
		}
		clean["streamSettings"] = st
	}
	b, err := json.Marshal(clean)
	if err != nil {
		return nil
	}
	return &File{Info: Info{Kind: kind}, Outbound: b}
}

// flatXray builds a server from HTTP Injector's v2r fields. Some names really
// are spelled "Tle" in its files.
func flatXray(m map[string]any) *File {
	get := func(names ...string) string {
		for _, n := range names {
			if s := strings.TrimSpace(text(m[n])); s != "" {
				return s
			}
		}
		return ""
	}
	proto, host, id := strings.ToLower(get("v2rProtocol")), get("v2rHost"), get("v2rUserId")
	port, _ := strconv.Atoi(get("v2rPort"))
	if kinds[proto] == "" || proto == "shadowsocks" || host == "" || id == "" || port < 1 || port > 65535 {
		return nil
	}
	type obj = map[string]any
	front, path, network := get("v2rHttpHost"), get("v2rHttpPath"), strings.ToLower(get("v2rNetwork"))
	if network == "" {
		network = "tcp"
	}
	if path == "" {
		path = "/"
	}
	stream := obj{"network": network}
	if sec := strings.ToLower(get("v2rTleSecurityType", "v2rTlsSecurityType")); sec == "tls" || sec == "xtls" {
		name := host
		for _, n := range []string{front, get("v2rTlsSni")} {
			if n != "" {
				name = n
			}
		}
		t := obj{"serverName": name}
		if fp := get("v2rTleFingerprintType", "v2rTlsFingerprintType"); fp != "" && fp != "none" {
			t["fingerprint"] = fp
		}
		stream["security"], stream["tlsSettings"] = "tls", t
	} else if sec == "reality" {
		return nil // its keys are not among these fields
	}
	switch network {
	case "ws":
		stream["wsSettings"] = obj{"path": path, "host": front}
	case "httpupgrade":
		stream["httpupgradeSettings"] = obj{"path": path, "host": front}
	case "grpc":
		service := get("v2rGrpcServiceName")
		if service == "" {
			service = strings.Trim(path, "/")
		}
		stream["grpcSettings"] = obj{"serviceName": service}
	case "tcp":
		if strings.EqualFold(get("v2rTcpHeaderType"), "http") {
			h := obj{"type": "http", "request": obj{"path": []string{path}}}
			if front != "" {
				h["request"].(obj)["headers"] = obj{"Host": []string{front}}
			}
			stream["tcpSettings"] = obj{"header": h}
		}
	default:
		return nil
	}
	settings := obj{"servers": []obj{{"address": host, "port": port, "password": id}}}
	if proto != "trojan" {
		user := obj{"id": id, "encryption": "none"}
		if proto == "vmess" {
			user = obj{"id": id, "security": "auto"}
		}
		settings = obj{"vnext": []obj{{"address": host, "port": port, "users": []obj{user}}}}
	}
	return xray(obj{"protocol": proto, "settings": settings, "streamSettings": stream})
}
