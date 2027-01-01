package fulltunnel

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.zx2c4.com/wireguard/windows/tunnel/winipcfg"

	"macvpn/fulltunnel/dnsguard"
)

const (
	cancelText = "Windows was not allowed to make the change. It is needed to cover every app"
	ownAddress = "10.254.210.2"
	deviceName = "VPN app tunnel"
	elevateArg = "elevate"
)

// launchHelper starts this program once more, which then asks Windows to start
// the helper as administrator and waits for it.
func launchHelper(ctx context.Context, program, socket, spoofer, _ string) *exec.Cmd {
	c := exec.CommandContext(ctx, program, Arg, elevateArg, program, socket, spoofer)
	Hide(c)
	return c
}

const cancelCode = 126

func cancelled(c *exec.Cmd, _ string) bool {
	return c.ProcessState != nil && c.ProcessState.ExitCode() == cancelCode
}

type shellExecuteInfo struct {
	size         uint32
	mask         uint32
	hwnd         uintptr
	verb         *uint16
	file         *uint16
	parameters   *uint16
	directory    *uint16
	show         int32
	instApp      uintptr
	idList       uintptr
	class        *uint16
	keyClass     uintptr
	hotKey       uint32
	iconOrScreen uintptr
	process      windows.Handle
}

var shellExecuteEx = windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")

// elevate shows Windows' own question and runs the helper after a yes.
func elevate(args []string) int {
	if len(args) != 3 {
		return 2
	}
	line := Arg + " " + syscall.EscapeArg(args[1]) + " " + syscall.EscapeArg(args[2])
	var token windows.Token
	if windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_QUERY, &token) == nil && token.IsElevated() {
		return Helper(args[1:]) // no question needed
	}
	verb, _ := windows.UTF16PtrFromString("runas")
	file, err1 := windows.UTF16PtrFromString(args[0])
	params, err2 := windows.UTF16PtrFromString(line)
	if err1 != nil || err2 != nil {
		return 2
	}
	const noCloseProcess, noAsync = 0x40, 0x100
	i := shellExecuteInfo{mask: noCloseProcess | noAsync, verb: verb, file: file, parameters: params, show: windows.SW_HIDE}
	i.size = uint32(unsafe.Sizeof(i))
	_ = windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE)
	if ok, _, err := shellExecuteEx.Call(uintptr(unsafe.Pointer(&i))); ok == 0 {
		if errors.Is(err, windows.ERROR_CANCELLED) {
			return cancelCode
		}
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer windows.CloseHandle(i.process)
	_, _ = windows.WaitForSingleObject(i.process, windows.INFINITE)
	var code uint32
	_ = windows.GetExitCodeProcess(i.process, &code)
	return int(code)
}

var helperUser uint32 // unused here; tests share the name

// trusted reports whether the other end of c is this same program.
func trusted(c *net.UnixConn, program string) bool {
	raw, err := c.SyscallConn()
	if err != nil {
		return false
	}
	var pid, n uint32
	_ = raw.Control(func(fd uintptr) {
		const getPeerPID = 0x58000100 // SIO_AF_UNIX_GETPEERPID
		err = windows.WSAIoctl(windows.Handle(fd), getPeerPID, nil, 0, (*byte)(unsafe.Pointer(&pid)), 4, &n, nil, 0)
	})
	if err != nil || pid == 0 {
		return false
	}
	p, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(p)
	buf := make([]uint16, 1024)
	size := uint32(len(buf))
	if windows.QueryFullProcessImageName(p, 0, &buf[0], &size) != nil {
		return false
	}
	a, err1 := os.Stat(windows.UTF16ToString(buf[:size]))
	b, err2 := os.Stat(program)
	return err1 == nil && err2 == nil && os.SameFile(a, b)
}

func validIface(name string) bool {
	return name != "" && len(name) < 257 && !strings.ContainsFunc(name, unicode.IsControl)
}

// IsVPN reports whether an interface belongs to a VPN.
func IsVPN(iface string) bool {
	l, err := luid(iface)
	if err != nil {
		return false
	}
	row, err := l.Interface()
	if err != nil {
		return false
	}
	switch row.Type {
	case 23, 53, 131: // PPP, virtual, tunnel
		return !strings.HasPrefix(iface, "vEthernet")
	}
	d := strings.ToLower(row.Description())
	return strings.Contains(d, "tap-") || strings.Contains(d, "vpn") || strings.Contains(d, "wireguard") || strings.Contains(d, "wintun")
}

func luid(iface string) (winipcfg.LUID, error) {
	i, err := net.InterfaceByName(iface)
	if err != nil {
		return 0, err
	}
	return winipcfg.LUIDFromIndex(uint32(i.Index))
}

// Hide keeps a program from opening a window.
func Hide(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
}

// bind ties a socket to an interface.
func bind(network string, c syscall.RawConn, iface string) error {
	i, err := net.InterfaceByName(iface)
	if err != nil {
		return err
	}
	const unicastIF = 31 // IP_UNICAST_IF and IPV6_UNICAST_IF
	var be [4]byte
	binary.BigEndian.PutUint32(be[:], uint32(i.Index)) // IPv4 wants the other byte order
	var serr error
	err = c.Control(func(fd uintptr) {
		if strings.HasSuffix(network, "6") {
			serr = windows.SetsockoptInt(windows.Handle(fd), windows.IPPROTO_IPV6, unicastIF, i.Index)
		} else {
			serr = windows.SetsockoptInt(windows.Handle(fd), windows.IPPROTO_IP, unicastIF, int(binary.LittleEndian.Uint32(be[:])))
		}
	})
	if err == nil {
		err = serr
	}
	return err
}

// raise makes the interface and sends the traffic into it. Everything that hangs
// on the interface goes away with it, also if this program is killed.
func (d *device) raise() error {
	if _, err := net.InterfaceByName(deviceName); err == nil {
		return errors.New("another of these apps already covers the whole computer. Disconnect it first")
	}
	d.name = deviceName
	out, err := luid(d.Route.Iface)
	if err != nil {
		return errors.New("this computer is not connected to a network")
	}
	inst, err := start(tunConfig(d.name, d.Port))
	if err != nil {
		return fmt.Errorf("the tunnel could not be set up: %w", err)
	}
	d.undo = append(d.undo, func() { _ = inst.Close() })
	var tun winipcfg.LUID
	for i := 0; ; i++ {
		if tun, err = luid(d.name); err == nil {
			break
		}
		if i == 50 {
			return fmt.Errorf("the tunnel did not appear: %w", err)
		}
		time.Sleep(100 * time.Millisecond)
	}
	v6 := true
	for _, family := range []winipcfg.AddressFamily{windows.AF_INET, windows.AF_INET6} {
		i, err := tun.IPInterface(family)
		if err == nil {
			i.RouterDiscoveryBehavior = winipcfg.RouterDiscoveryDisabled
			i.DadTransmits = 0
			i.ManagedAddressConfigurationSupported, i.OtherStatefulConfigurationSupported = false, false
			i.NLMTU, i.UseAutomaticMetric, i.Metric = 1500, false, 0
			err = i.Set()
		}
		if err != nil && family == windows.AF_INET6 {
			v6 = false
		} else if err != nil {
			return fmt.Errorf("Windows refused the tunnel's settings: %w", err)
		}
	}
	if err := tun.SetIPAddressesForFamily(windows.AF_INET, []netip.Prefix{netip.MustParsePrefix(ownAddress + "/30")}); err != nil {
		return fmt.Errorf("Windows refused the tunnel's address: %w", err)
	}
	hop := netip.IPv4Unspecified()
	if g, err := netip.ParseAddr(d.Route.Gateway); err == nil {
		hop = g
	}
	for _, h := range d.Hosts {
		to := netip.MustParsePrefix(h + "/32")
		if err := out.AddRoute(to, hop, 0); errors.Is(err, windows.ERROR_OBJECT_ALREADY_EXISTS) {
			continue
		} else if err != nil {
			return fmt.Errorf("Windows refused a route: %w", err)
		}
		d.undo = append(d.undo, func() { _ = out.DeleteRoute(to, hop) })
	}
	if d.Match == "" {
		if err := tun.SetDNS(windows.AF_INET, []netip.Addr{netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("8.8.8.8")}, nil); err != nil {
			return fmt.Errorf("Windows did not accept the tunnel's DNS server: %w", err)
		}
		// Windows asks the name servers of every network at once and takes the
		// first answer. The ones outside must not be asked, or a filter's answer
		// would win.
		self, _ := os.Executable()
		end, err := dnsguard.Start([]string{self, filepath.Join(filepath.Dir(self), "psiphon-core.exe")},
			netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr("127.0.0.1"))
		if err != nil {
			return fmt.Errorf("Windows did not accept the tunnel's DNS rule: %w", err)
		}
		d.undo = append(d.undo, end)
	}
	for _, n := range d.networks() {
		p := netip.MustParsePrefix(n)
		via := netip.IPv4Unspecified()
		if p.Addr().Is6() {
			if !v6 {
				continue // there is no IPv6 that could go around the tunnel
			}
			via = netip.IPv6Unspecified()
		}
		if err := tun.AddRoute(p, via, 0); err != nil && !errors.Is(err, windows.ERROR_OBJECT_ALREADY_EXISTS) {
			return fmt.Errorf("Windows refused a route: %w", err)
		}
	}
	flushDNS()
	d.undo = append(d.undo, flushDNS)
	return nil
}

func flushDNS() {
	c := exec.Command("ipconfig", "/flushdns")
	Hide(c)
	_ = c.Run()
}

// lookup finds which way a packet for dest would go. "default" asks for the way
// below a tunnel.
func lookup(dest string) (Route, error) {
	below := dest == "default"
	if below {
		dest = "1.1.1.1"
	}
	to := netip.MustParseAddr(dest)
	none := errors.New("this computer is not connected to a network")
	rows, err := winipcfg.GetIPForwardTable2(windows.AF_INET)
	if err != nil {
		return Route{}, none
	}
	type way struct {
		Route
		bits   int
		metric uint32
	}
	var found []way
	for i := range rows {
		r := &rows[i]
		p := r.DestinationPrefix.Prefix()
		if !p.Contains(to) {
			continue
		}
		ip, err := r.InterfaceLUID.IPInterface(windows.AF_INET)
		if err != nil || !ip.Connected {
			continue
		}
		f, err := r.InterfaceLUID.Interface()
		if err != nil || below && f.Alias() == deviceName {
			continue
		}
		w := way{Route{Iface: f.Alias()}, p.Bits(), r.Metric + ip.Metric}
		if g := r.NextHop.Addr(); g.IsValid() && !g.IsUnspecified() {
			w.Gateway = g.String()
		}
		found = append(found, w)
	}
	if len(found) == 0 {
		return Route{}, none
	}
	return slices.MinFunc(found, func(a, b way) int {
		if a.bits != b.bits {
			return b.bits - a.bits
		}
		return int(int64(a.metric) - int64(b.metric))
	}).Route, nil
}

// DNS lists the servers this computer uses now, to be asked outside the tunnel.
func DNS() []string {
	r, err := lookup("default")
	if err != nil {
		return nil
	}
	l, err := luid(r.Iface)
	if err != nil {
		return nil
	}
	ips, _ := l.DNS()
	var list []string
	for _, ip := range ips {
		if ip = ip.Unmap(); ip.Zone() == "" && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() && !strings.HasPrefix(ip.String(), "fec0:") {
			list = append(list, ip.String())
		}
	}
	return list
}
