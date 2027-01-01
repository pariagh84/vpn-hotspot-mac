package fulltunnel

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"

	xcore "github.com/xtls/xray-core/core"
	"golang.org/x/sys/unix"
)

// On Android the system makes the tunnel and hands over its file. The app keeps
// itself out of the tunnel, so no socket has to be bound to anything.

const cancelText = "Android did not get your permission for a VPN. It is needed to cover every app"

// Ask tells the app to open the tunnel and to send its file to the socket at
// path: one byte, 1 with the file or 0 if the user said no.
var Ask func(path string)

// The app tells these, because Android does not let programs look them up.
var (
	netMu sync.Mutex
	vpn   bool
)

// SetVPN says whether another app's VPN carries this phone's traffic.
func SetVPN(on bool) { netMu.Lock(); vpn = on; netMu.Unlock() }

// OverVPN reports whether a VPN carries this phone's traffic.
func OverVPN() bool { netMu.Lock(); defer netMu.Unlock(); return vpn }

func WayOut() (Route, error)                     { return Route{}, nil }
func IsVPN(string) bool                          { return false }
func DNS() []string                              { return nil }
func bind(string, syscall.RawConn, string) error { return nil }

// Hide keeps a program from opening a window. Only Windows needs it.
func Hide(*exec.Cmd) {}

// Helper is not needed here.
func Helper([]string) int { return 2 }

// Tunnel covers every app of the phone.
type Tunnel struct {
	Program, Spoofer, Dir, Prompt string

	mu   sync.Mutex
	inst *xcore.Instance
	fd   int
	port int
}

func (t *Tunnel) Route() (Route, error) { return Route{}, nil }
func (t *Tunnel) Gone() <-chan struct{} { return nil }
func (t *Tunnel) Unspoof()              {}
func (t *Tunnel) Close()                { _ = t.Down() }
func (t *Tunnel) Spoof(context.Context, []byte) error {
	return errors.New("Android does not allow this without root")
}

// Up sends every app into the SOCKS port. hosts need no exception here.
func (t *Tunnel) Up(ctx context.Context, port int, _ Route, _ []string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.inst != nil && t.port == port {
		return nil
	}
	t.down()
	fd, err := receive(ctx, filepath.Join(t.Dir, "tunnel.sock"))
	if err != nil {
		return err
	}
	_ = os.Setenv("XRAY_TUN_FD", strconv.Itoa(fd))
	inst, err := start(tunConfig("tun", port))
	if err != nil {
		unix.Close(fd)
		return errors.New("the tunnel could not be set up: " + err.Error())
	}
	t.inst, t.fd, t.port = inst, fd, port
	return nil
}

// receive asks the app for the tunnel's file.
func receive(ctx context.Context, path string) (int, error) {
	if Ask == nil {
		return 0, errors.New("nobody can open the tunnel")
	}
	_ = os.Remove(path)
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return 0, err
	}
	defer l.Close()
	stop := context.AfterFunc(ctx, func() { l.Close() })
	defer stop()
	_ = l.SetDeadline(time.Now().Add(2 * time.Minute)) // the user may have to allow it first
	Ask(path)
	c, err := l.AcceptUnix()
	if err != nil {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		return 0, ErrCancelled
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	b, oob := make([]byte, 1), make([]byte, unix.CmsgSpace(4))
	_, n, _, _, err := c.ReadMsgUnix(b, oob)
	if err != nil {
		return 0, err
	}
	if b[0] != 1 {
		return 0, ErrCancelled
	}
	ms, err := unix.ParseSocketControlMessage(oob[:n])
	if err != nil || len(ms) != 1 {
		return 0, errors.New("Android did not open the tunnel")
	}
	fds, err := unix.ParseUnixRights(&ms[0])
	if err != nil || len(fds) != 1 {
		return 0, errors.New("Android did not open the tunnel")
	}
	unix.CloseOnExec(fds[0])
	return fds[0], nil
}

// Down gives the phone its own connection back.
func (t *Tunnel) Down() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.down()
	return nil
}

func (t *Tunnel) down() {
	if t.inst == nil {
		return
	}
	// Xray may still wait on the file, so its number must not be used for
	// something else. A silent socket takes its place, which closes the tunnel.
	if s, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, 0); err == nil {
		_ = unix.Dup3(s[0], t.fd, unix.O_CLOEXEC)
		unix.Close(s[0])
	}
	_ = t.inst.Close()
	t.inst = nil
}

// Check makes sure that the connection behind the tunnel loads a page. The app
// itself is outside, so it asks the port that the tunnel leads to.
func (t *Tunnel) Check(ctx context.Context) error {
	t.mu.Lock()
	port := t.port
	t.mu.Unlock()
	var err error
	for try := 0; try < 3 && ctx.Err() == nil; try++ {
		if err = load(ctx, CheckURL, "socks5h://127.0.0.1:"+strconv.Itoa(port)); err == nil {
			return nil
		}
		time.Sleep(time.Second)
	}
	return errors.New("the tunnel is open, but pages do not load")
}
