//go:build !android

package fulltunnel

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

// everything is the whole internet in pieces smaller than the ones other VPN
// apps use, so that it also works on top of another VPN. The Mac's own network
// keeps its more exact routes, so printers and phones stay reachable.
var everything = []string{
	"1.0.0.0/9", "1.128.0.0/9", "2.0.0.0/8", "3.0.0.0/8", "4.0.0.0/7", "6.0.0.0/7", "8.0.0.0/6", "12.0.0.0/6",
	"16.0.0.0/5", "24.0.0.0/5", "32.0.0.0/4", "48.0.0.0/4", "64.0.0.0/3", "96.0.0.0/3", "128.0.0.0/2", "192.0.0.0/2",
	"2000::/4", "3000::/4",
}

// device is what the helper has set up, and how to undo it.
type device struct {
	request
	name string
	undo []func()
}

func (d *device) close() {
	for i := len(d.undo) - 1; i >= 0; i-- {
		d.undo[i]()
	}
	d.undo = nil
}

// Helper is the part that runs as administrator. args are the socket to report
// to and the path of the spoofing helper. It returns the exit code.
func Helper(args []string) int {
	if len(args) > 1 && args[0] == elevateArg {
		return elevate(args[1:])
	}
	if len(args) != 2 {
		return 2
	}
	signal.Ignore(syscall.SIGHUP, syscall.SIGINT, syscall.SIGPIPE)
	c, err := net.Dial("unix", args[0])
	if err != nil {
		fmt.Fprintln(os.Stderr, "the app is gone")
		return 1
	}
	defer c.Close()
	term := make(chan os.Signal, 1)
	signal.Notify(term, syscall.SIGTERM)
	go func() { <-term; c.Close() }()

	var dev *device
	var spoof *exec.Cmd
	stopSpoof := func() {
		if spoof != nil {
			_ = spoof.Process.Kill()
			_ = spoof.Wait()
			spoof = nil
		}
	}
	defer func() {
		if dev != nil {
			dev.close()
		}
		stopSpoof()
	}()

	in, out := json.NewDecoder(c), json.NewEncoder(c)
	for {
		var r request
		if in.Decode(&r) != nil {
			return 0
		}
		a := reply{ID: r.ID}
		var err error
		switch r.Cmd {
		case "up":
			if dev != nil && same(dev.request, r) {
				a.Device = dev.name
				break
			}
			if dev != nil {
				dev.close()
				dev = nil
			}
			if dev, err = up(r); err == nil {
				a.Device = dev.name
			}
		case "down":
			if dev != nil {
				dev.close()
				dev = nil
			}
		case "spoof":
			stopSpoof()
			spoof, err = startSpoof(args[1], r.Conf)
		case "unspoof":
			stopSpoof()
		default:
			err = errors.New("unknown command")
		}
		if err != nil {
			a.Error = err.Error()
		}
		if out.Encode(a) != nil {
			return 0
		}
	}
}

func same(a, b request) bool {
	a.ID, b.ID = 0, 0
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return bytes.Equal(x, y)
}

var domainName = regexp.MustCompile(`^[a-z0-9.-]{0,100}$`)

// check refuses anything that is not what the app would send.
func (r request) check() error {
	if r.Port < 1 || r.Port > 65535 || !validIface(r.Route.Iface) || !domainName.MatchString(r.Match) {
		return errors.New("the helper got a wrong request")
	}
	if r.Route.Gateway != "" {
		if _, err := netip.ParseAddr(r.Route.Gateway); err != nil {
			return errors.New("the helper got a wrong gateway")
		}
	}
	for _, h := range r.Hosts {
		if ip, err := netip.ParseAddr(h); err != nil || !ip.Is4() {
			return errors.New("the helper got a wrong address")
		}
	}
	for _, n := range r.Nets {
		if _, err := netip.ParsePrefix(n); err != nil {
			return errors.New("the helper got a wrong network")
		}
	}
	return nil
}

func up(r request) (d *device, err error) {
	if err := r.check(); err != nil {
		return nil, err
	}
	if other := owner(ownAddress); other != "" {
		return nil, errors.New("another of these apps already covers the whole Mac. Disconnect it first")
	}
	d = &device{request: r}
	defer func() {
		if err != nil {
			d.close()
			d = nil
		}
	}()
	return d, d.raise()
}

// networks are what goes into the tunnel.
func (d *device) networks() []string {
	if d.Nets != nil {
		return d.Nets
	}
	return everything
}

// owner returns the interface that has the given address, if any.
func owner(addr string) string {
	is, _ := net.Interfaces()
	for _, i := range is {
		as, _ := i.Addrs()
		for _, a := range as {
			if strings.HasPrefix(a.String(), addr+"/") {
				return i.Name
			}
		}
	}
	return ""
}

// startSpoof runs the SNI spoofing helper, which writes raw packets.
func startSpoof(program string, conf []byte) (*exec.Cmd, error) {
	if program == "" || !json.Valid(conf) {
		return nil, errors.New("the helper got a wrong request")
	}
	dir, err := os.MkdirTemp("", "spoof")
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "spoof.json")
	if err := os.WriteFile(path, conf, 0o600); err != nil {
		return nil, err
	}
	cmd := exec.Command(program, path)
	Hide(cmd)
	if err := cmd.Start(); err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	time.AfterFunc(3*time.Second, func() { _ = os.RemoveAll(dir) }) // it has read its settings by then
	return cmd, nil
}
