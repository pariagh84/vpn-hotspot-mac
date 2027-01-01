package front

import (
	"net"
	"testing"
)

// Ports that the system keeps for itself are replaced, ports that another app
// uses are not.
func TestMovePorts(t *testing.T) {
	dir := t.TempDir()
	s, err := NewShare(dir)
	if err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	s.IP, s.HTTPPort = "127.0.0.1", l.Addr().(*net.TCPAddr).Port
	if got, moved := MovePorts(dir, s); moved || got != s {
		t.Errorf("moved away from a port in use: %+v", got)
	}
	old := reserved
	defer func() { reserved = old }()
	reserved = func(error) bool { return true }
	got, moved := MovePorts(dir, s)
	if !moved || got.HTTPPort == s.HTTPPort || got.SSPort != s.SSPort && got.SSPort == 0 || got.Password != s.Password {
		t.Errorf("%+v, moved %v", got, moved)
	}
	if again, err := LoadShare(dir); err != nil || again.HTTPPort != got.HTTPPort || again.IP != "" {
		t.Errorf("not saved: %+v %v", again, err)
	}
}
