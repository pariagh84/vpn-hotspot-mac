package fulltunnel

import (
	"context"
	"net"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

var short = os.TempDir()

// system checks that only the tunnel's name server can be asked, and that
// nothing stays behind.
func system(t *testing.T, tun *Tunnel, up bool) {
	ask := func() error { // a program of its own, because this one may ask anybody
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, "nslookup", "-timeout=3", "www.example.com", "9.9.9.9").CombinedOutput()
		t.Logf("up %v: %s %v", up, strings.Join(strings.Fields(string(out)), " "), err)
		if err == nil && strings.Contains(strings.ToLower(string(out)), "timed") {
			err = context.DeadlineExceeded
		}
		return err
	}
	if up && tun.nets == nil {
		if ask() == nil {
			t.Error("another name server could be asked")
		}
	} else if !up {
		if err := ask(); err != nil {
			t.Error("the DNS rule stayed behind:", err)
		}
		if _, err := net.InterfaceByName(deviceName); err == nil {
			t.Error("the tunnel stayed behind")
		}
	}
}

func TestSystem(t *testing.T) {
	r, err := lookup("1.1.1.1")
	if err != nil || r.Gateway == "" || !validIface(r.Iface) {
		t.Errorf("%+v %v", r, err)
	}
	if d, err := lookup("default"); err != nil || d != r {
		t.Errorf("%+v %v", d, err)
	}
	if len(DNS()) == 0 {
		t.Error("no name server")
	}
	t.Log(r, DNS(), IsVPN(r.Iface))
}

// A helper that asks back over the socket has to be this same program.
func TestTrusted(t *testing.T) {
	path := shortDir(t) + `\t.sock`
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() { c, _ := net.Dial("unix", path); time.Sleep(2 * time.Second); c.Close() }()
	c, err := l.AcceptUnix()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	self, _ := os.Executable()
	if !trusted(c, self) || trusted(c, `C:\Windows\System32\cmd.exe`) {
		t.Error("wrong")
	}
}
