//go:build darwin || (linux && !android)

package fulltunnel

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const short = "/tmp"

// plain makes launch start the helper without the password prompt.
func plain(t *testing.T) {
	old, user := launch, helperUser
	launch = func(ctx context.Context, program, socket, spoofer, _ string) *exec.Cmd {
		return exec.CommandContext(ctx, program, Arg, socket, spoofer)
	}
	helperUser = uint32(os.Getuid())
	t.Cleanup(func() { launch, helperUser = old, user })
}

func TestHelperStopsWithApp(t *testing.T) {
	plain(t)
	dir := filepath.Join(shortDir(t), `it's "odd"`)
	_ = os.MkdirAll(dir, 0o700)
	prog, got := filepath.Join(dir, "spoofer"), filepath.Join(dir, "got")
	_ = os.WriteFile(prog, []byte("#!/bin/sh\necho $$ > \"$(dirname \"$0\")/got\"\ncat \"$1\" >> \"$(dirname \"$0\")/got\"\nexec sleep 30\n"), 0o755)
	tun := &Tunnel{Dir: dir, Spoofer: prog}
	if err := tun.Spoof(context.Background(), []byte(`{"a":1}`)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(500 * time.Millisecond)
	b, _ := os.ReadFile(got)
	pid, conf, _ := strings.Cut(strings.TrimSpace(string(b)), "\n")
	if conf != `{"a":1}` {
		t.Fatalf("the spoofer got %q", b)
	}
	tun.conn.Close() // as if the app died
	select {
	case <-tun.Gone():
	case <-time.After(4 * time.Second):
		t.Fatal("the helper still runs")
	}
	if exec.Command("/bin/kill", "-0", pid).Run() == nil {
		t.Error("the spoofer still runs")
	}
}

func TestErrorsReachTheApp(t *testing.T) {
	plain(t)
	tun := &Tunnel{Dir: shortDir(t)}
	defer tun.Close()
	if os.Getuid() != 0 {
		if err := tun.Up(context.Background(), 1080, Route{Iface: "en0"}, nil); err == nil {
			t.Error("covered the Mac without rights")
		}
	}
	for _, r := range []Route{{Iface: "en0; reboot"}, {Iface: "en0", Gateway: "x"}} {
		if err := tun.Up(context.Background(), 1080, r, nil); err == nil || !strings.Contains(err.Error(), "wrong") {
			t.Errorf("%+v: %v", r, err)
		}
	}
	if err := tun.Up(context.Background(), 1080, Route{Iface: "en0"}, []string{"1.2.3.4", "-x"}); err == nil || !strings.Contains(err.Error(), "wrong address") {
		t.Error(err)
	}
	if err := tun.Down(); err != nil {
		t.Error(err)
	}
}

func TestStrangerIsRefused(t *testing.T) {
	plain(t)
	helperUser = 99999
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := (&Tunnel{Dir: shortDir(t)}).Up(ctx, 1, Route{Iface: "en0"}, nil); err == nil || errors.Is(err, ErrCancelled) {
		t.Error("accepted a helper that is not the administrator:", err)
	}
}
