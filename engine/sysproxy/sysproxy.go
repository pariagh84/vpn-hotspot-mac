// Package sysproxy points the macOS system proxy at the app's local listeners,
// so Connect works for a normal user without root. The previous settings are
// written to disk before anything changes, so they can be put back on
// disconnect, on quit, or on the next launch after a crash.
package sysproxy

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

const localhost = "127.0.0.1"

// kinds are networksetup's names for the proxies we manage.
var kinds = []string{"webproxy", "securewebproxy", "socksfirewallproxy"}

// setting is one proxy entry of one network service.
type setting struct {
	Service string `json:"service"`
	Kind    string `json:"kind"`
	Enabled bool   `json:"enabled"`
	Server  string `json:"server"`
	Port    int    `json:"port"`
}

// Manager applies and restores the system proxy.
type Manager struct {
	mu        sync.Mutex
	statePath string
	run       func(args ...string) (string, error)
}

// New returns a Manager that keeps its restore file in dir.
func New(dir string) *Manager {
	return &Manager{
		statePath: filepath.Join(dir, "sysproxy-restore.json"),
		run: func(args ...string) (string, error) {
			out, err := exec.Command("/usr/sbin/networksetup", args...).CombinedOutput()
			if err != nil {
				return "", fmt.Errorf("networksetup %s: %w: %s", args[0], err, strings.TrimSpace(string(out)))
			}
			return string(out), nil
		},
	}
}

// Enable saves the current settings of every usable network service and then
// points them at the local proxies. On failure it puts back what it changed.
func (m *Manager) Enable(socksPort, httpPort int) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	// A leftover file means an earlier session was never undone. Undo it first,
	// or our own proxy would be recorded as the user's original setting.
	if err := m.restore(); err != nil {
		return err
	}
	services, err := m.services()
	if err != nil {
		return err
	}
	var saved []setting
	for _, svc := range services {
		var entries []setting
		for _, kind := range kinds {
			s, err := m.read(svc, kind)
			if err != nil {
				entries = nil // e.g. a VPN entry that has no proxy settings
				break
			}
			entries = append(entries, s)
		}
		saved = append(saved, entries...)
	}
	if len(saved) == 0 {
		return errors.New("no network service accepts proxy settings")
	}
	data, err := json.MarshalIndent(saved, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(m.statePath), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(m.statePath, data, 0o600); err != nil {
		return err
	}
	for _, s := range saved {
		port := httpPort
		if s.Kind == "socksfirewallproxy" {
			port = socksPort
		}
		if err := m.set(s.Service, s.Kind, localhost, port, true); err != nil {
			return errors.Join(err, m.restore())
		}
	}
	return nil
}

// Restore puts back the settings saved by Enable. It does nothing if there is
// nothing to undo, so it is safe to call at startup and on every exit path.
func (m *Manager) Restore() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.restore()
}

func (m *Manager) restore() error {
	data, err := os.ReadFile(m.statePath)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var saved []setting
	if err := json.Unmarshal(data, &saved); err != nil {
		return fmt.Errorf("read saved proxy settings: %w", err)
	}
	current, err := m.services()
	if err != nil {
		return err
	}
	exists := map[string]bool{}
	for _, svc := range current {
		exists[svc] = true
	}
	var errs []error
	for _, s := range saved {
		if !exists[s.Service] {
			continue // the service was removed while connected
		}
		if err := m.set(s.Service, s.Kind, s.Server, s.Port, s.Enabled); err != nil {
			errs = append(errs, err)
		}
	}
	if err := errors.Join(errs...); err != nil {
		return err // keep the file so the next launch tries again
	}
	return os.Remove(m.statePath)
}

func (m *Manager) set(service, kind, server string, port int, enabled bool) error {
	// An entry that never had a server can only be switched off: networksetup
	// does not accept an empty address.
	if server != "" {
		if _, err := m.run("-set"+kind, service, server, strconv.Itoa(port)); err != nil {
			return err
		}
	}
	state := "off"
	if enabled {
		state = "on"
	}
	_, err := m.run("-set"+kind+"state", service, state)
	return err
}

// services lists the enabled network services backed by real hardware. Entries
// that VPN apps add have no device, and they are left alone. The output is a
// legend followed by pairs of lines:
//
//	(2) Wi-Fi
//	(Hardware Port: Wi-Fi, Device: en0)
//
// where a disabled service has (*) in place of its number.
func (m *Manager) services() ([]string, error) {
	out, err := m.run("-listnetworkserviceorder")
	if err != nil {
		return nil, err
	}
	var services []string
	name := ""
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "(Hardware Port:") {
			_, dev, _ := strings.Cut(line, "Device:")
			if name != "" && strings.Trim(dev, " )") != "" {
				services = append(services, name)
			}
			name = ""
			continue
		}
		name = ""
		num, rest, ok := strings.Cut(line, ") ")
		if _, err := strconv.Atoi(strings.TrimPrefix(num, "(")); ok && err == nil {
			name = rest
		}
	}
	return services, nil
}

func (m *Manager) read(service, kind string) (setting, error) {
	s := setting{Service: service, Kind: kind}
	out, err := m.run("-get"+kind, service)
	if err != nil {
		return s, err
	}
	seen := false
	for _, line := range strings.Split(out, "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		switch strings.TrimSpace(k) {
		case "Enabled":
			s.Enabled = v == "Yes"
			seen = true
		case "Server":
			s.Server = v
		case "Port":
			s.Port, _ = strconv.Atoi(v)
		}
	}
	if !seen {
		return s, fmt.Errorf("unexpected networksetup output for %q: %q", service, out)
	}
	return s, nil
}
