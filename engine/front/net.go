package front

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"syscall"

	"macvpn/fulltunnel"
)

// Addr is an address other devices could use to reach this Mac.
type Addr struct {
	IP      string `json:"ip"`
	Iface   string `json:"iface"`
	IPhone  bool   `json:"iphone"`  // joined to an iPhone's hotspot
	Hosting bool   `json:"hosting"` // this Mac is itself the hotspot
}

// SystemRoute reports how this computer itself reaches the internet: a VPN that
// owns the default route, a proxy on this computer, or neither.
func SystemRoute() (vpn bool, socksPort int) {
	return fulltunnel.OverVPN(), systemSocks()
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
	return s, s.save(dir)
}

func (s Share) save(dir string) error {
	s.IP = ""
	data, _ := json.Marshal(s)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "sharing.json"), data, 0o600)
}

// reserved tells whether Windows refuses a port to everybody. Hyper-V, WSL and
// Docker set aside ranges that change with every start of the computer.
var reserved = func(err error) bool {
	var n syscall.Errno
	return runtime.GOOS == "windows" && errors.As(err, &n) && n == 10013 // WSAEACCES
}

// MovePorts chooses and saves other ports in place of the ones that no program
// can have. It leaves a port alone that another app uses, because phones know it.
func MovePorts(dir string, s Share) (Share, bool) {
	moved := false
	for _, port := range []*int{&s.HTTPPort, &s.SSPort} {
		try := func(n int) error {
			l, err := net.Listen("tcp", net.JoinHostPort(s.IP, strconv.Itoa(n)))
			if err == nil {
				_ = l.Close()
			}
			return err
		}
		if err := try(*port); err == nil || !reserved(err) {
			continue
		}
		for k := 1; k < 40; k++ {
			n := 10000 + (*port+k*997)%30000
			if try(n) == nil {
				*port, moved = n, true
				break
			}
		}
	}
	return s, moved && s.save(dir) == nil
}

// Link is the address a phone app imports, usually by scanning it.
func (s Share) Link(name string) string {
	auth := base64.RawURLEncoding.EncodeToString([]byte(SSMethod + ":" + s.Password))
	return fmt.Sprintf("ss://%s@%s#%s", auth, net.JoinHostPort(s.IP, strconv.Itoa(s.SSPort)), url.PathEscape(name))
}
