package fulltunnel

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os/exec"
	"regexp"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const (
	cancelText = "the Mac's password was not entered. It is needed to cover every app"
	ownAddress = "169.254.10.2" // what Xray gives its interface on a Mac
)

func launchHelper(ctx context.Context, program, socket, spoofer, prompt string) *exec.Cmd {
	sh := quote(program) + " " + Arg + " " + quote(socket) + " " + quote(spoofer)
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	return exec.CommandContext(ctx, "/usr/bin/osascript", "-e",
		`do shell script "`+r.Replace(sh)+`" with prompt "`+r.Replace(prompt)+`" with administrator privileges`)
}

var helperUser uint32 // whom to expect on the other end; tests change it

func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func cancelled(_ *exec.Cmd, out string) bool { return strings.Contains(out, "-128") }

// trusted reports whether the other end of c runs as administrator.
func trusted(c *net.UnixConn, _ string) bool {
	raw, err := c.SyscallConn()
	if err != nil {
		return false
	}
	ok := false
	_ = raw.Control(func(fd uintptr) {
		cred, err := unix.GetsockoptXucred(int(fd), unix.SOL_LOCAL, unix.LOCAL_PEERCRED)
		ok = err == nil && cred.Uid == helperUser
	})
	return ok
}

var ifaceName = regexp.MustCompile(`^[a-z]{1,10}[0-9]{1,4}$`)

func validIface(name string) bool { return ifaceName.MatchString(name) }

// IsVPN reports whether an interface belongs to a VPN.
func IsVPN(iface string) bool {
	return strings.HasPrefix(iface, "utun") || strings.HasPrefix(iface, "ppp") || strings.HasPrefix(iface, "ipsec")
}

// Hide keeps a program from opening a window. Only Windows needs it.
func Hide(*exec.Cmd) {}

// bind ties a socket to an interface.
func bind(network string, c syscall.RawConn, iface string) error {
	i, err := net.InterfaceByName(iface)
	if err != nil {
		return err
	}
	var serr error
	err = c.Control(func(fd uintptr) {
		if strings.HasSuffix(network, "6") {
			serr = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IPV6, syscall.IPV6_BOUND_IF, i.Index)
		} else {
			serr = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IP, syscall.IP_BOUND_IF, i.Index)
		}
	})
	if err == nil {
		err = serr
	}
	return err
}

// raise makes the interface and sends the traffic into it.
func (d *device) raise() error {
	for n := 200; ; n++ {
		if n == 240 {
			return errors.New("this Mac has no room for another tunnel")
		}
		d.name = "utun" + itoa(n)
		if _, err := net.InterfaceByName(d.name); err != nil {
			break
		}
	}
	inst, err := start(tunConfig(d.name, d.Port))
	if err != nil {
		return fmt.Errorf("the tunnel could not be set up: %w", err)
	}
	d.undo = append(d.undo, func() { _ = inst.Close() }) // takes its routes along

	// On top of another VPN, connections tied to that VPN need a route of their own.
	if def, _ := lookup("default"); def.Iface != d.Route.Iface {
		args := []string{"-ifscope", d.Route.Iface, "-net", "default"}
		if d.Route.Gateway != "" {
			args = append(args, d.Route.Gateway)
		} else {
			args = append(args, "-interface", d.Route.Iface)
		}
		if route("add", args...) == nil {
			d.undo = append(d.undo, func() { _ = route("delete", args...) })
		}
	}
	for _, h := range d.Hosts {
		args := []string{"-host", h, d.Route.Gateway}
		if d.Route.Gateway == "" {
			args = []string{"-host", h, "-interface", d.Route.Iface}
		}
		if err := route("add", args...); err != nil {
			return err
		}
		d.undo = append(d.undo, func() { _ = route("delete", args...) })
	}
	end, err := setDNS(d.name, d.Match)
	if err != nil {
		return err
	}
	d.undo = append(d.undo, end)
	for _, n := range d.networks() {
		args := []string{"-net", n, "-interface", d.name}
		if strings.Contains(n, ":") {
			args = append([]string{"-inet6"}, args...)
		}
		if err := route("add", args...); err != nil {
			return err
		}
	}
	flushDNS()
	d.undo = append(d.undo, flushDNS)
	return nil
}

func route(verb string, args ...string) error {
	out, err := exec.Command("/sbin/route", append([]string{"-n", verb}, args...)...).CombinedOutput()
	// route reports some failures in words only.
	if err != nil || bytes.Contains(out, []byte("route: ")) || bytes.Contains(out, []byte("not in table")) || bytes.Contains(out, []byte("File exists")) {
		return fmt.Errorf("macOS refused a route: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

// setDNS makes macOS ask a server that is reached through the tunnel. The entry
// is temporary: macOS drops it when scutil ends, and scutil ends with us.
func setDNS(name, match string) (func(), error) {
	cmd := exec.Command("/usr/sbin/scutil")
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	key := "State:/Network/Service/" + name + "/DNS"
	_, err = io.WriteString(in, dnsScript(key, match))
	end := func() {
		_, _ = io.WriteString(in, "remove "+key+"\nquit\n")
		_ = in.Close()
		t := time.AfterFunc(2*time.Second, func() { _ = cmd.Process.Kill() })
		_ = cmd.Wait()
		t.Stop()
	}
	if err != nil {
		end()
		return nil, err
	}
	for i := 0; i < 20; i++ {
		probe := exec.Command("/usr/sbin/scutil")
		probe.Stdin = strings.NewReader("show " + key + "\nquit\n")
		if out, _ := probe.Output(); bytes.Contains(out, []byte("1.1.1.1")) {
			return end, nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	end()
	return nil, errors.New("macOS did not accept the tunnel's DNS server")
}

func dnsScript(key, match string) string {
	return "d.init\nd.add ServerAddresses * 1.1.1.1 8.8.8.8\nd.add SupplementalMatchDomains * \"" + match + "\"\nadd " + key + " temporary\n"
}

func flushDNS() {
	_ = exec.Command("/usr/bin/dscacheutil", "-flushcache").Run()
	_ = exec.Command("/usr/bin/killall", "-HUP", "mDNSResponder").Run()
}

// lookup asks macOS which way a packet for dest would go.
func lookup(dest string) (Route, error) {
	out, err := exec.Command("/sbin/route", "-n", "get", dest).Output()
	if err != nil {
		return Route{}, errors.New("this Mac is not connected to a network")
	}
	r := parseRoute(string(out))
	if r.Iface == "" {
		return Route{}, errors.New("this Mac is not connected to a network")
	}
	return r, nil
}

func parseRoute(out string) Route {
	var r Route
	for _, line := range strings.Split(out, "\n") {
		k, v, _ := strings.Cut(strings.TrimSpace(line), ":")
		switch v = strings.TrimSpace(v); k {
		case "interface":
			r.Iface = v
		case "gateway":
			if net.ParseIP(v) != nil {
				r.Gateway = v
			}
		}
	}
	return r
}

// DNS lists the servers this Mac uses now, to be asked outside the tunnel.
func DNS() []string {
	out, _ := exec.Command("/usr/sbin/scutil", "--dns").Output()
	return parseDNS(string(out))
}

func parseDNS(out string) []string {
	var list []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "resolver #2" {
			break
		}
		if k, v, ok := strings.Cut(line, ":"); ok && strings.HasPrefix(k, "nameserver") {
			if ip, err := netip.ParseAddr(strings.TrimSpace(v)); err == nil && ip.Zone() == "" && !ip.IsLoopback() {
				list = append(list, ip.String())
			}
		}
	}
	return list
}
