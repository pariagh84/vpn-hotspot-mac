//go:build !android

package front

import (
	"os/exec"
	"strconv"
	"strings"
)

// systemSocks is the port of a SOCKS proxy on this computer that the desktop uses.
func systemSocks() int {
	get := func(a ...string) string {
		out, _ := exec.Command("gsettings", append([]string{"get"}, a...)...).Output()
		return strings.Trim(strings.TrimSpace(string(out)), "'")
	}
	if get("org.gnome.system.proxy", "mode") != "manual" {
		return 0
	}
	if h := get("org.gnome.system.proxy.socks", "host"); h != "127.0.0.1" && h != "localhost" {
		return 0
	}
	n, _ := strconv.Atoi(get("org.gnome.system.proxy.socks", "port"))
	return n
}
