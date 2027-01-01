package psiphon

import (
	"os/exec"
	"strconv"
	"strings"
)

// programOf is the path of the program that a process runs.
func programOf(pid int) string {
	out, _ := exec.Command("/bin/ps", "-p", strconv.Itoa(pid), "-o", "comm=").Output()
	return strings.TrimSpace(string(out))
}
