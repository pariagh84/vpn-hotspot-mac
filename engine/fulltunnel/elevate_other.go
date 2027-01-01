//go:build !windows

package fulltunnel

const elevateArg = "elevate"

func elevate([]string) int { return 2 } // the system's own prompt does it
