package front

import (
	"os/exec"
	"strconv"
	"strings"
)

// systemSocks is the port of a SOCKS proxy on this Mac that the system uses.
func systemSocks() int {
	out, _ := exec.Command("/usr/sbin/scutil", "--proxy").Output()
	return parseProxy(string(out))
}

func parseProxy(s string) int {
	m := map[string]string{}
	for _, l := range strings.Split(s, "\n") {
		if k, v, ok := strings.Cut(l, ":"); ok {
			m[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	if h := m["SOCKSProxy"]; m["SOCKSEnable"] == "1" && (h == "127.0.0.1" || h == "localhost") {
		p, _ := strconv.Atoi(m["SOCKSPort"])
		return p
	}
	return 0
}
