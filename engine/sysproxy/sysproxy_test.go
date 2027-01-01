package sysproxy

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"strconv"
	"strings"
	"testing"
)

// fakeMac stands in for networksetup so the tests never touch real settings.
type fakeMac struct {
	services []string
	proxies  map[string]setting // key: service/kind
	failSet  string             // service whose -set calls fail
}

func newFake() *fakeMac {
	f := &fakeMac{services: []string{"Wi-Fi", "USB LAN"}, proxies: map[string]setting{}}
	for _, svc := range f.services {
		for _, k := range kinds {
			f.proxies[svc+"/"+k] = setting{Service: svc, Kind: k}
		}
	}
	// The user already has an HTTP proxy of their own on Wi-Fi.
	f.proxies["Wi-Fi/webproxy"] = setting{"Wi-Fi", "webproxy", true, "10.0.0.5", 3128}
	return f
}

func (f *fakeMac) run(args ...string) (string, error) {
	cmd := args[0]
	if cmd == "-listnetworkserviceorder" {
		out := "An asterisk (*) denotes that a network service is disabled.\n"
		for i, svc := range f.services {
			out += fmt.Sprintf("(%d) %s\n(Hardware Port: %s, Device: en%d)\n\n", i+1, svc, svc, i)
		}
		return out + "(*) Old LAN\n(Hardware Port: Ethernet, Device: en9)\n\n" +
			"(8) Other VPN\n(Hardware Port: com.example.vpn, Device: )\n", nil
	}
	svc := args[1]
	if kind, ok := strings.CutPrefix(cmd, "-get"); ok {
		p, ok := f.proxies[svc+"/"+kind]
		if !ok {
			return "", errors.New("not supported")
		}
		yes := "No"
		if p.Enabled {
			yes = "Yes"
		}
		return fmt.Sprintf("Enabled: %s\nServer: %s\nPort: %d\nAuthenticated Proxy Enabled: 0\n", yes, p.Server, p.Port), nil
	}
	if svc == f.failSet && args[len(args)-1] != "off" {
		return "", errors.New("denied")
	}
	kind := strings.TrimPrefix(cmd, "-set")
	if k, ok := strings.CutSuffix(kind, "state"); ok {
		p := f.proxies[svc+"/"+k]
		p.Enabled = args[2] == "on"
		f.proxies[svc+"/"+k] = p
		return "", nil
	}
	if args[2] == "" {
		return "", errors.New("empty server")
	}
	p := f.proxies[svc+"/"+kind]
	p.Server = args[2]
	p.Port, _ = strconv.Atoi(args[3])
	p.Enabled = true // as the real tool does
	f.proxies[svc+"/"+kind] = p
	return "", nil
}

func enabledState(f *fakeMac) map[string]string {
	out := map[string]string{}
	for k, p := range f.proxies {
		if p.Enabled {
			out[k] = fmt.Sprintf("%s:%d", p.Server, p.Port)
		}
	}
	return out
}

func manager(t *testing.T, f *fakeMac, dir string) *Manager {
	t.Helper()
	m := New(dir)
	m.run = f.run
	return m
}

func TestServicesSkipsVPNsAndDisabled(t *testing.T) {
	got, err := manager(t, newFake(), t.TempDir()).services()
	if err != nil || strings.Join(got, "|") != "Wi-Fi|USB LAN" {
		t.Errorf("services = %q, %v", got, err)
	}
}

func TestEnableThenRestore(t *testing.T) {
	f := newFake()
	before := enabledState(f)
	m := manager(t, f, t.TempDir())
	if err := m.Enable(10809, 10810); err != nil {
		t.Fatal(err)
	}
	for _, svc := range f.services {
		if got := f.proxies[svc+"/socksfirewallproxy"]; !got.Enabled || got.Server != localhost || got.Port != 10809 {
			t.Errorf("%s socks = %+v", svc, got)
		}
		for _, k := range []string{"webproxy", "securewebproxy"} {
			if got := f.proxies[svc+"/"+k]; !got.Enabled || got.Server != localhost || got.Port != 10810 {
				t.Errorf("%s %s = %+v", svc, k, got)
			}
		}
	}
	if err := m.Restore(); err != nil {
		t.Fatal(err)
	}
	if after := enabledState(f); !maps.Equal(before, after) {
		t.Errorf("after restore = %v, want %v", after, before)
	}
	if _, err := os.Stat(m.statePath); !os.IsNotExist(err) {
		t.Error("restore file should be gone")
	}
}

// A crash leaves the proxy on. The next launch, or a second Enable, must still
// know what the user's own settings were.
func TestRecoverAfterCrash(t *testing.T) {
	f, dir := newFake(), t.TempDir()
	before := enabledState(f)
	if err := manager(t, f, dir).Enable(10809, 10810); err != nil {
		t.Fatal(err)
	}
	next := manager(t, f, dir) // new process, nothing in memory
	if err := next.Enable(10809, 10810); err != nil {
		t.Fatal(err)
	}
	if err := next.Restore(); err != nil {
		t.Fatal(err)
	}
	if after := enabledState(f); !maps.Equal(before, after) {
		t.Errorf("after recovery = %v, want %v", after, before)
	}
}

func TestEnableFailureRollsBack(t *testing.T) {
	f := newFake()
	before := enabledState(f)
	f.failSet = "USB LAN"
	if err := manager(t, f, t.TempDir()).Enable(10809, 10810); err == nil {
		t.Fatal("want an error")
	}
	if after := enabledState(f); !maps.Equal(before, after) {
		t.Errorf("after failed enable = %v, want %v", after, before)
	}
}

func TestRestoreSkipsRemovedService(t *testing.T) {
	f := newFake()
	m := manager(t, f, t.TempDir())
	if err := m.Enable(10809, 10810); err != nil {
		t.Fatal(err)
	}
	f.services = []string{"Wi-Fi"}
	f.failSet = "USB LAN"
	if err := m.Restore(); err != nil {
		t.Fatal(err)
	}
}

func TestRestoreWithNothingSaved(t *testing.T) {
	m := New(t.TempDir())
	m.run = func(...string) (string, error) { return "", errors.New("must not be called") }
	if err := m.Restore(); err != nil {
		t.Fatal(err)
	}
}
