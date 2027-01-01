package probe

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestEdges(t *testing.T) {
	got := Edges("👑 CDN edge ips 6️⃣\n104.64.188.5\n104.64.169.82, 104.64.188.5;104.17.1.2:443\n۲۳.۲۱۵.۰.۲۰۶ 23.32.0.7/24 10.0.0.1 127.0.0.1 999.1.1.1 1.2.3 0.0.0.0/0 https://t.me/x/16132?single v1.2.3.4x")
	if s := strings.Join(got, " "); s != "104.64.188.5 104.64.169.82 104.17.1.2 23.215.0.206 23.32.0.0/24" {
		t.Error(s)
	}
}

func TestNames(t *testing.T) {
	if s := strings.Join(Names("a.akamaihd.net, WWW.Example.com.\n1.2.3.4 bad_name.com localhost a.akamaihd.net"), " "); s != "a.akamaihd.net www.example.com" {
		t.Error(s)
	}
	if n := len(Sites()); n < 500 {
		t.Error(n, "sites")
	}
}

func TestGreet(t *testing.T) {
	s := httptest.NewTLSServer(http.NotFoundHandler())
	defer s.Close()
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	defer l.Close()
	go func() {
		for i := 0; ; i++ {
			c, err := l.Accept()
			if err != nil {
				return
			}
			b := make([]byte, 2000)
			_, _ = c.Read(b)
			if i == 0 { // a filter that cuts the line, then a server that refuses
				c.Close()
				continue
			}
			_, _ = c.Write([]byte{0x15, 3, 3, 0, 2, 2, 80})
			_, _ = io.Copy(io.Discard, c)
		}
	}()
	d := (&net.Dialer{}).DialContext
	if r := Site(t.Context(), d, s.Listener.Addr().String(), "www.example.com", 3*time.Second); !r.OK || r.Ping == 0 {
		t.Errorf("%+v", r)
	}
	for _, want := range []string{"blocked", "refuses this greeting"} {
		if r := Site(t.Context(), d, l.Addr().String(), "www.example.com", 3*time.Second); r.OK || r.Why != want || r.Ping == 0 {
			t.Errorf("want %q: %+v", want, r)
		}
	}
	hang := func(ctx context.Context, _, _ string) (net.Conn, error) { <-ctx.Done(); return nil, ctx.Err() }
	if r := Edge(t.Context(), hang, "104.64.188.5", "", 50*time.Millisecond); r.OK || r.Ping != 0 || r.Why != "does not answer" {
		t.Errorf("%+v", r)
	}
	n := 0
	Each(t.Context(), Sites()[:100], 7, func(s string) Result { return Result{Name: s} }, func(Result) { n++ })
	if n != 100 {
		t.Error(n)
	}
}
