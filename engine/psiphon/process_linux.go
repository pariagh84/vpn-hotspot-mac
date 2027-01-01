package psiphon

import (
	"os"
	"strconv"
)

// programOf is the path of the program that a process runs.
func programOf(pid int) string {
	p, _ := os.Readlink("/proc/" + strconv.Itoa(pid) + "/exe")
	return p
}
