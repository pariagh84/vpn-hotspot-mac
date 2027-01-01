package fulltunnel

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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

	xcore "github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/infra/conf/serial"
	_ "github.com/xtls/xray-core/main/distro/all"
)

// everything is the whole internet in pieces smaller than the ones other VPN
// apps use, so that it also works on top of another VPN. The Mac's own network
// keeps its more exact routes, so printers and phones stay reachable.
var everything = []string{
	"1.0.0.0/9", "1.128.0.0/9", "2.0.0.0/8", "3.0.0.0/8", "4.0.0.0/7", "6.0.0.0/7", "8.0.0.0/6", "12.0.0.0/6",
	"16.0.0.0/5", "24.0.0.0/5", "32.0.0.0/4", "48.0.0.0/4", "64.0.0.0/3", "96.0.0.0/3", "128.0.0.0/2", "192.0.0.0/2",
	"2000::/4", "3000::/4",
}

const ownAddress = "169.254.10.2" // what Xray gives its interface on a Mac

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

var ifaceName = regexp.MustCompile(`^[a-z]{1,10}[0-9]{1,4}$`)
var domainName = regexp.MustCompile(`^[a-z0-9.-]{0,100}$`)

// check refuses anything that is not what the app would send.
func (r request) check() error {
	if r.Port < 1 || r.Port > 65535 || !ifaceName.MatchString(r.Route.Iface) || !domainName.MatchString(r.Match) {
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
	for n := 200; ; n++ {
		if n == 240 {
			return d, errors.New("this Mac has no room for another tunnel")
		}
		d.name = "utun" + itoa(n)
		if _, err := net.InterfaceByName(d.name); err != nil {
			break
		}
	}
	inst, err := start(tunConfig(d.name, r.Port))
	if err != nil {
		return d, fmt.Errorf("the tunnel could not be set up: %w", err)
	}
	d.undo = append(d.undo, func() { _ = inst.Close() }) // takes its routes along

	// On top of another VPN, connections tied to that VPN need a route of their own.
	if def, _ := lookup("default"); def.Iface != r.Route.Iface {
		args := []string{"-ifscope", r.Route.Iface, "-net", "default"}
		if r.Route.Gateway != "" {
			args = append(args, r.Route.Gateway)
		} else {
			args = append(args, "-interface", r.Route.Iface)
		}
		if route("add", args...) == nil {
			d.undo = append(d.undo, func() { _ = route("delete", args...) })
		}
	}
	for _, h := range r.Hosts {
		args := []string{"-host", h, r.Route.Gateway}
		if r.Route.Gateway == "" {
			args = []string{"-host", h, "-interface", r.Route.Iface}
		}
		if err := route("add", args...); err != nil {
			return d, err
		}
		d.undo = append(d.undo, func() { _ = route("delete", args...) })
	}
	end, err := setDNS(d.name, r.Match)
	if err != nil {
		return d, err
	}
	d.undo = append(d.undo, end)
	nets := r.Nets
	if nets == nil {
		nets = everything
	}
	for _, n := range nets {
		args := []string{"-net", n, "-interface", d.name}
		if strings.Contains(n, ":") {
			args = append([]string{"-inet6"}, args...)
		}
		if err := route("add", args...); err != nil {
			return d, err
		}
	}
	flushDNS()
	d.undo = append(d.undo, flushDNS)
	return d, nil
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

func route(verb string, args ...string) error {
	out, err := exec.Command("/sbin/route", append([]string{"-n", verb}, args...)...).CombinedOutput()
	// route reports some failures in words only.
	if err != nil || bytes.Contains(out, []byte("route: ")) || bytes.Contains(out, []byte("not in table")) || bytes.Contains(out, []byte("File exists")) {
		return fmt.Errorf("macOS refused a route: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

// tunConfig takes packets from the interface to the SOCKS port. Names are
// looked up over HTTPS inside the tunnel, whichever DNS server was asked.
func tunConfig(name string, port int) []byte {
	type obj = map[string]any
	b, _ := json.Marshal(obj{
		"log":      obj{"loglevel": "none"},
		"dns":      obj{"servers": []any{"https://1.1.1.1/dns-query", "https://8.8.8.8/dns-query"}, "queryStrategy": "UseIPv4"},
		"inbounds": []any{obj{"tag": "tun", "port": 0, "protocol": "tun", "settings": obj{"name": name, "mtu": 1500}}},
		"outbounds": []any{
			obj{"tag": "up", "protocol": "socks", "settings": obj{"servers": []any{obj{"address": "127.0.0.1", "port": port}}}},
			obj{"tag": "dns", "protocol": "dns", "settings": obj{"nonIPQuery": "reject"}}},
		"routing": obj{"rules": []any{obj{"type": "field", "inboundTag": []string{"tun"}, "port": 53, "outboundTag": "dns"}}},
	})
	return b
}

func start(config []byte) (*xcore.Instance, error) {
	pb, err := serial.LoadJSONConfig(bytes.NewReader(config))
	if err != nil {
		return nil, err
	}
	inst, err := xcore.New(pb)
	if err != nil {
		return nil, err
	}
	if err := inst.Start(); err != nil {
		_ = inst.Close()
		return nil, err
	}
	return inst, nil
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
	if err := cmd.Start(); err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	time.AfterFunc(3*time.Second, func() { _ = os.RemoveAll(dir) }) // it has read its settings by then
	return cmd, nil
}
