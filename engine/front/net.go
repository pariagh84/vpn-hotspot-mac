package front

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// Addr is an address other devices could use to reach this Mac.
type Addr struct {
	IP      string `json:"ip"`
	Iface   string `json:"iface"`
	IPhone  bool   `json:"iphone"`  // joined to an iPhone's hotspot
	Hosting bool   `json:"hosting"` // this Mac is itself the hotspot
}

// hotspotNet is the range every iPhone uses for Personal Hotspot.
var hotspotNet = net.IPNet{IP: net.IPv4(172, 20, 10, 0).To4(), Mask: net.CIDRMask(28, 32)}

// Addrs lists usable addresses, best first. VPN interfaces are left out.
func Addrs() []Addr {
	var out []Addr
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&(net.FlagLoopback|net.FlagPointToPoint) != 0 {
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
			e := Addr{IP: ip.String(), Iface: i.Name, IPhone: hotspotNet.Contains(ip), Hosting: strings.HasPrefix(i.Name, "bridge")}
			if e.Hosting || e.IPhone {
				out = append([]Addr{e}, out...)
			} else {
				out = append(out, e)
			}
		}
	}
	return out
}

// SystemRoute reports how this Mac itself reaches the internet: a VPN that owns
// the default route, a proxy on this Mac, or neither.
func SystemRoute() (vpn bool, socksPort int) {
	if out, err := exec.Command("/sbin/route", "-n", "get", "1.1.1.1").Output(); err == nil {
		vpn = parseRoute(string(out))
	}
	if out, err := exec.Command("/usr/sbin/scutil", "--proxy").Output(); err == nil {
		socksPort = parseProxy(string(out))
	}
	return vpn, socksPort
}

func parseRoute(s string) bool {
	for _, l := range strings.Split(s, "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(l), ":"); ok && k == "interface" {
			v = strings.TrimSpace(v)
			return strings.HasPrefix(v, "utun") || strings.HasPrefix(v, "ppp") || strings.HasPrefix(v, "ipsec")
		}
	}
	return false
}

func parseProxy(s string) int {
	m := map[string]string{}
	for _, l := range strings.Split(s, "\n") {
		if k, v, ok := strings.Cut(l, ":"); ok {
			m[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	if h := m["SOCKSProxy"]; m["SOCKSEnable"] == "1" && (h == "127.0.0.1" || h == "localhost") {
		p, _ := strconv.Atoi(m["SOCKSPort"])
		return p
	}
	return 0
}

// LoadShare returns the saved sharing details, creating them the first time, so
// that phones keep working after a restart.
func LoadShare(dir string) (Share, error) {
	path := filepath.Join(dir, "sharing.json")
	var s Share
	if b, err := os.ReadFile(path); err == nil && json.Unmarshal(b, &s) == nil && len(s.Password) >= 8 {
		return s, nil
	}
	return NewShare(dir)
}

// NewShare makes and saves a new password, which locks out every phone that has
// the old one.
func NewShare(dir string) (Share, error) {
	const letters = "abcdefghjkmnpqrstuvwxyz23456789" // nothing that looks alike
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return Share{}, err
	}
	for i := range b {
		b[i] = letters[int(b[i])%len(letters)]
	}
	s := Share{HTTPPort: 8899, SSPort: 8388, User: "iphone", Password: string(b)}
	data, _ := json.Marshal(s)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return s, err
	}
	return s, os.WriteFile(filepath.Join(dir, "sharing.json"), data, 0o600)
}

// Link is the address a phone app imports, usually by scanning it.
func (s Share) Link(name string) string {
	auth := base64.RawURLEncoding.EncodeToString([]byte(SSMethod + ":" + s.Password))
	return fmt.Sprintf("ss://%s@%s#%s", auth, net.JoinHostPort(s.IP, strconv.Itoa(s.SSPort)), url.PathEscape(name))
}
