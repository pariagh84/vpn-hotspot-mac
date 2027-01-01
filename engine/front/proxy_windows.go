package front

import (
	"net"
	"strconv"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// systemSocks is the port of a SOCKS proxy on this computer that Windows uses.
func systemSocks() int {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Internet Settings`, registry.QUERY_VALUE)
	if err != nil {
		return 0
	}
	defer k.Close()
	on, _, _ := k.GetIntegerValue("ProxyEnable")
	s, _, _ := k.GetStringValue("ProxyServer")
	if on == 0 {
		return 0
	}
	return parseProxy(s)
}

func parseProxy(s string) int {
	for _, e := range strings.Split(s, ";") {
		v, ok := strings.CutPrefix(strings.TrimSpace(e), "socks=")
		if !ok {
			continue
		}
		h, p, err := net.SplitHostPort(strings.TrimPrefix(v, "socks5://"))
		if err == nil && (h == "127.0.0.1" || h == "localhost") {
			n, _ := strconv.Atoi(p)
			return n
		}
	}
	return 0
}
