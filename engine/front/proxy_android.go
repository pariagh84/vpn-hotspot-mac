package front

import "sync"

// systemSocks: a phone has no such setting.
func systemSocks() int { return 0 }

var (
	toldMu sync.Mutex
	told   []Addr
)

// SetAddrs takes the phone's addresses from the app, because Android does not
// let other programs list them.
func SetAddrs(a []Addr) { toldMu.Lock(); told = a; toldMu.Unlock() }

// Addrs lists usable addresses, best first.
func Addrs() []Addr { toldMu.Lock(); defer toldMu.Unlock(); return append([]Addr{}, told...) }
