// Package tgproxy reads and writes Telegram's two kinds of proxy.
//
// A SOCKS5 proxy passes on any connection, so it can serve as a VPN. An MTProto
// proxy only passes on connections to Telegram's own servers.
package tgproxy

import (
	"encoding/base64"
	"encoding/hex"
	"errors"
	"html"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Kinds of proxy.
const (
	MTProto = "mtproto"
	SOCKS5  = "socks5"
)

// Proxy is one server.
type Proxy struct {
	Kind   string `json:"kind"`
	Host   string `json:"host"`
	Port   int    `json:"port"`
	Secret string `json:"secret,omitempty"` // MTProto, as lower-case hex
	User   string `json:"user,omitempty"`   // SOCKS5
	Pass   string `json:"pass,omitempty"`
}

// ID tells proxies apart.
func (p Proxy) ID() string {
	return p.Kind + "|" + strings.ToLower(p.Host) + "|" + strconv.Itoa(p.Port) + "|" + p.Secret + "|" + p.User + "|" + p.Pass
}

// Addr is the address to connect to.
func (p Proxy) Addr() string { return net.JoinHostPort(p.Host, strconv.Itoa(p.Port)) }

// Masked returns the site that a proxy with a "fake TLS" secret pretends to be.
func (p Proxy) Masked() string {
	if s, err := p.Key(); err == nil {
		return s.Domain
	}
	return ""
}

// Secret is a decoded MTProto secret.
type Secret struct {
	Key    []byte // 16 bytes
	Padded bool   // packets have random lengths
	Domain string // connections look like TLS to this site; implies Padded
}

var errSecret = errors.New("the secret of this proxy is damaged")

// Key decodes p's secret.
func (p Proxy) Key() (Secret, error) {
	b, err := hex.DecodeString(p.Secret)
	if err != nil {
		return Secret{}, errSecret
	}
	switch {
	case len(b) == 16:
		return Secret{Key: b}, nil
	case len(b) == 17 && b[0] == 0xdd:
		return Secret{Key: b[1:], Padded: true}, nil
	case len(b) > 17 && len(b) < 17+254 && b[0] == 0xee && goodHost(string(b[17:])):
		return Secret{Key: b[1:17], Padded: true, Domain: string(b[17:])}, nil
	}
	return Secret{}, errSecret
}

var hexOnly = regexp.MustCompile(`^[0-9a-fA-F]+$`)

// secretHex accepts a secret as hex or as either kind of base64.
func secretHex(s string) (string, error) {
	s = strings.TrimSpace(s)
	if hexOnly.MatchString(s) && len(s)%2 == 0 && len(s) >= 32 {
		s = strings.ToLower(s)
		// Some lists cut long secrets or add characters to short ones.
		if (Proxy{Secret: s}).valid() {
			return s, nil
		}
		return "", errSecret
	}
	s = strings.TrimRight(strings.NewReplacer("+", "-", "/", "_", " ", "-").Replace(s), "=")
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return "", errSecret
	}
	h := hex.EncodeToString(b)
	if !(Proxy{Secret: h}).valid() {
		return "", errSecret
	}
	return h, nil
}

func (p Proxy) valid() bool { _, err := p.Key(); return err == nil }

var hostName = regexp.MustCompile(`^([a-zA-Z0-9_]([a-zA-Z0-9_-]{0,61}[a-zA-Z0-9_])?\.)+[a-zA-Z0-9-]{2,63}\.?$`)

func goodHost(h string) bool {
	if ip, err := netip.ParseAddr(h); err == nil {
		return ip.IsGlobalUnicast() && !ip.IsPrivate()
	}
	return len(h) < 254 && hostName.MatchString(h) && !allDigits.MatchString(h)
}

var allDigits = regexp.MustCompile(`^[0-9.]+$`)

func build(kind, host, port, secret, user, pass string) (Proxy, error) {
	p := Proxy{Kind: kind, Host: strings.Trim(strings.ToLower(strings.TrimSpace(host)), "[]"), User: user, Pass: pass}
	p.Host = strings.TrimSuffix(p.Host, ".")
	if !goodHost(p.Host) {
		return p, errors.New("the server address is not usable")
	}
	n, err := strconv.Atoi(strings.TrimSpace(port))
	if err != nil || n < 1 || n > 65535 {
		return p, errors.New("the port is not usable")
	}
	p.Port = n
	if kind == MTProto {
		if p.Secret, err = secretHex(secret); err != nil {
			return p, err
		}
		p.User, p.Pass = "", ""
	}
	return p, nil
}

// ParseLink reads one link: tg://proxy, tg://socks, the same on t.me, or
// socks5://user:password@host:port.
func ParseLink(s string) (Proxy, error) {
	s = strings.TrimSpace(html.UnescapeString(s))
	u, err := url.Parse(s)
	if err != nil {
		return Proxy{}, errors.New("this is not a proxy link")
	}
	what := ""
	switch strings.ToLower(u.Scheme) {
	case "tg":
		what = strings.ToLower(u.Host + strings.Trim(u.Path, "/"))
		if u.Opaque != "" {
			what, _, _ = strings.Cut(u.Opaque, "?")
		}
	case "http", "https":
		switch strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.") {
		case "t.me", "telegram.me", "telegram.dog":
			what = strings.ToLower(strings.Trim(u.Path, "/"))
		}
	case "socks5", "socks5h", "socks":
		return parseSocks(u)
	}
	// "+" belongs to base64 here and never means a space.
	q, err := url.ParseQuery(strings.ReplaceAll(u.RawQuery, "+", "%2B"))
	if err != nil {
		return Proxy{}, errors.New("this is not a proxy link")
	}
	switch what {
	case "proxy":
		return build(MTProto, q.Get("server"), q.Get("port"), q.Get("secret"), "", "")
	case "socks":
		return build(SOCKS5, q.Get("server"), q.Get("port"), "", q.Get("user"), q.Get("pass"))
	}
	return Proxy{}, errors.New("this is not a Telegram proxy link")
}

func parseSocks(u *url.URL) (Proxy, error) {
	user := u.User.Username()
	pass, has := u.User.Password()
	if user != "" && !has { // V2Ray apps write base64 of user:password
		for _, enc := range []*base64.Encoding{base64.RawURLEncoding, base64.RawStdEncoding} {
			if b, err := enc.DecodeString(strings.TrimRight(user, "=")); err == nil {
				if a, b, ok := strings.Cut(string(b), ":"); ok {
					user, pass = a, b
					break
				}
			}
		}
	}
	return build(SOCKS5, u.Hostname(), u.Port(), "", user, pass)
}

var (
	link     = regexp.MustCompile(`(?i)(?:tg:/{0,2}(?:proxy|socks)/?|(?:https?://)?(?:www\.)?(?:t\.me|telegram\.me|telegram\.dog)/(?:proxy|socks))\?[^\s"'<>` + "`" + `\\|)\]]+|socks5?h?://[^\s"'<>` + "`" + `\\|)\]]+`)
	hostPort = regexp.MustCompile(`^(\[[0-9a-fA-F:]+\]|[a-zA-Z0-9._-]+):(\d{1,5})(?:[:\s|,;]+(.+))?$`)
	fields   = regexp.MustCompile(`(?im)^\W*(server|host|port|secret|user(?:name)?|pass(?:word)?)\s*[:=]\s*(\S+)\s*$`)
)

// Find collects every proxy in a text: links anywhere, lines such as
// host:port, host:port:secret or host:port:user:password, and the
// "Server: / Port: / Secret:" form used in channels. Each is given once.
func Find(text string) []Proxy {
	var list []Proxy
	seen := map[string]bool{}
	add := func(p Proxy, err error) {
		if err == nil && !seen[p.ID()] {
			seen[p.ID()] = true
			list = append(list, p)
		}
	}
	findJSON(text, add)
	text = html.UnescapeString(text)
	for _, s := range link.FindAllString(text, -1) {
		if i := strings.IndexByte(strings.ToLower(s), 't'); !strings.Contains(s, ":/") && !strings.HasPrefix(strings.ToLower(s), "tg:") && i == 0 {
			s = "https://" + s
		}
		s = strings.TrimRight(s, ".,;*_~")
		if l := strings.ToLower(s); strings.HasPrefix(l, "tg:") && !strings.HasPrefix(l, "tg://") {
			s = "tg://" + strings.TrimLeft(s[3:], "/")
		}
		add(ParseLink(s))
	}
	for _, line := range strings.FieldsFunc(text, func(r rune) bool { return r == '\n' || r == '\r' }) {
		line = strings.TrimSpace(line)
		m := hostPort.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		rest := strings.TrimSpace(m[3])
		if rest == "" {
			add(build(SOCKS5, m[1], m[2], "", "", ""))
			continue
		}
		if p, err := build(MTProto, m[1], m[2], rest, "", ""); err == nil {
			add(p, nil)
		} else if user, pass, ok := strings.Cut(rest, ":"); ok && !strings.ContainsAny(rest, " \t") {
			add(build(SOCKS5, m[1], m[2], "", user, pass))
		}
	}
	var f map[string]string
	flush := func() {
		if f["server"] != "" && f["port"] != "" {
			if f["secret"] != "" {
				add(build(MTProto, f["server"], f["port"], f["secret"], "", ""))
			} else {
				add(build(SOCKS5, f["server"], f["port"], "", f["user"], f["pass"]))
			}
		}
		f = map[string]string{}
	}
	flush()
	for _, m := range fields.FindAllStringSubmatch(text, -1) {
		k := strings.ToLower(m[1])
		switch {
		case k == "host":
			k = "server"
		case strings.HasPrefix(k, "user"):
			k = "user"
		case strings.HasPrefix(k, "pass"):
			k = "pass"
		}
		if k == "server" {
			flush()
		}
		f[k] = m[2]
	}
	flush()
	return list
}

// Link is the form that opens in Telegram from any app.
func (p Proxy) Link() string { return "tg://" + p.query() }

// WebLink is the form that also works in a browser.
func (p Proxy) WebLink() string { return "https://t.me/" + p.query() }

func (p Proxy) query() string {
	s := "server=" + escape(p.Host) + "&port=" + strconv.Itoa(p.Port)
	if p.Kind == MTProto {
		return "proxy?" + s + "&secret=" + p.Secret
	}
	if p.User != "" {
		s += "&user=" + escape(p.User) + "&pass=" + escape(p.Pass)
	}
	return "socks?" + s
}

// escape writes a space as %20, because "+" is kept as it is when reading.
func escape(s string) string { return strings.ReplaceAll(url.QueryEscape(s), "+", "%20") }
