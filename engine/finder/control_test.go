package finder

import (
	"net"
	"os"
	"testing"

	"macvpn/front"
	"macvpn/tgproxy"
)

// TestGoodSocks proves the SOCKS5 test on a server that certainly works, so that
// "nothing works" can be believed when it says so about a list.
func TestGoodSocks(t *testing.T) {
	if os.Getenv("LIVE") == "" {
		t.Skip("set LIVE=1")
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	f, err := front.Start(front.Config{LocalSocks: port})
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	r := Test(t.Context(), (&net.Dialer{}).DialContext, Found{Proxy: tgproxy.Proxy{Kind: tgproxy.SOCKS5, Host: "127.0.0.1", Port: port}})
	if !r.OK || r.Country == "" {
		t.Fatalf("%+v", r)
	}
	t.Log("works:", r.Country, r.Took)
}
