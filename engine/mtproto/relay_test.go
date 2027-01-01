package mtproto

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"testing"
	"time"

	"macvpn/tgproxy"
)

const secret = "dd00112233445566778899aabbccddeeff"

var dc4 = netip.MustParseAddrPort("149.154.167.91:443")

// fakeProxy is the server side of an MTProto proxy. It answers the first
// question of a session, and sends a quick acknowledgement when asked to.
func fakeProxy(t *testing.T, got chan<- int16) Dialer {
	return func(context.Context, string, string) (net.Conn, error) {
		a, b := net.Pipe()
		go func() {
			defer b.Close()
			s, _ := tgproxy.Proxy{Secret: secret}.Key()
			head := make([]byte, 64)
			if _, err := io.ReadFull(b, head); err != nil {
				return
			}
			rd, wr := keys(head, s.Key)
			plain := make([]byte, 64)
			rd.XORKeyStream(plain, head)
			if tag := binary.LittleEndian.Uint32(plain[56:]); tag != padded {
				t.Errorf("the proxy got the tag %x", tag)
			}
			got <- int16(binary.LittleEndian.Uint16(plain[60:]))
			p := packets{&stream{Conn: b, r: b, rd: rd, wr: wr}, padded}
			for {
				q, ack, err := p.read(false)
				if err != nil {
					return
				}
				if ack {
					_, _ = p.c.Write([]byte{1, 2, 3, 0x84})
					continue
				}
				r := make([]byte, 84)
				binary.LittleEndian.PutUint32(r[16:], 64)
				binary.LittleEndian.PutUint32(r[20:], 0x05162463)
				copy(r[24:40], q[24:40])
				if p.write(r, false) != nil {
					return
				}
			}
		}()
		return a, nil
	}
}

// open starts a connection as an app would: in one of the three framings, with
// or without the 64 random-looking bytes.
func open(t *testing.T, c net.Conn, tag uint32, hidden bool, dc int16) net.Conn {
	t.Helper()
	if !hidden {
		b := binary.LittleEndian.AppendUint32(nil, tag)
		if tag == abridged {
			b = b[:1]
		}
		if _, err := c.Write(b); err != nil {
			t.Fatal(err)
		}
		return c
	}
	head := newHead(tag, dc)
	wr, rd := keys(head, nil)
	sent := make([]byte, 64)
	wr.XORKeyStream(sent, head)
	copy(sent, head[:56])
	if _, err := c.Write(sent); err != nil {
		t.Fatal(err)
	}
	return &stream{Conn: c, r: c, rd: rd, wr: wr}
}

func everyWay(t *testing.T, r *Relay, each func(t *testing.T, c net.Conn, tag uint32)) {
	for name, tag := range map[string]uint32{"abridged": abridged, "intermediate": intermediate, "padded": padded} {
		for _, hidden := range []bool{true, false} {
			t.Run(name+map[bool]string{true: " hidden", false: " open"}[hidden], func(t *testing.T) {
				t.Parallel()
				a, b := net.Pipe()
				defer a.Close()
				go r.Serve(t.Context(), b, dc4)
				_ = a.SetDeadline(time.Now().Add(25 * time.Second))
				each(t, open(t, a, tag, hidden, 31000), tag)
			})
		}
	}
}

func TestRelay(t *testing.T) {
	got := make(chan int16, 6)
	r := &Relay{Proxy: tgproxy.Proxy{Kind: tgproxy.MTProto, Host: "a.example.com", Port: 443, Secret: secret}, Dial: fakeProxy(t, got)}
	everyWay(t, r, func(t *testing.T, c net.Conn, tag uint32) {
		for range 3 {
			if _, err := ask(t.Context(), c, tag); err != nil {
				t.Fatal(err)
			}
		}
		if dc := <-got; dc != 4 {
			t.Errorf("data center %d", dc)
		}
		if err := (packets{c, tag}).write(make([]byte, 40), true); err != nil {
			t.Fatal(err)
		}
		if b, ack, err := (packets{c, tag}).read(true); err != nil || !ack || !bytes.Equal(b, []byte{1, 2, 3, 0x84}) {
			t.Errorf("acknowledgement %x %v %v", b, ack, err)
		}
	})
}

// Anything that is not Telegram's protocol, or that the proxy fails to carry,
// must arrive unchanged through the other tunnel.
func TestRelayOther(t *testing.T) {
	broken := func(context.Context, string, string) (net.Conn, error) { return nil, io.ErrClosedPipe }
	for name, sent := range map[string][]byte{
		"web": []byte("GET / HTTP/1.1\r\n\r\n"), "tls": append([]byte{0x16, 3, 1, 2, 0}, make([]byte, 90)...),
		"short": []byte("hello"), "proxy is down": newHead(padded, 2),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a, b := net.Pipe()
			defer a.Close()
			r := &Relay{Proxy: tgproxy.Proxy{Kind: tgproxy.MTProto, Host: "a.example.com", Port: 443, Secret: secret}, Dial: broken,
				Other: func(_ context.Context, _, addr string) (net.Conn, error) {
					if addr != dc4.String() {
						t.Errorf("went to %s", addr)
					}
					x, y := net.Pipe()
					go func() { _, _ = io.Copy(y, y) }()
					return x, nil
				}}
			go r.Serve(t.Context(), b, dc4)
			_ = a.SetDeadline(time.Now().Add(10 * time.Second))
			go a.Write(sent)
			back := make([]byte, len(sent))
			if _, err := io.ReadFull(a, back); err != nil || !bytes.Equal(back, sent) {
				t.Errorf("%q, %v", back, err)
			}
		})
	}
}

func TestCenter(t *testing.T) {
	for _, c := range []struct {
		ip         string
		said, want int16
	}{{"149.154.175.53", 0, 1}, {"149.154.167.51", -2, -2}, {"149.154.175.100", 999, 3}, {"149.154.167.91", 2, 4},
		{"91.108.56.130", 0, 5}, {"::ffff:149.154.167.91", 0, 4}, {"149.154.166.120", -4, -4}, {"149.154.166.120", 31000, 0}, {"2001:67c:4e8:f002::a", 0, 2}} {
		if got := center(netip.MustParseAddr(c.ip), c.said); got != c.want {
			t.Errorf("%s said %d: %d, want %d", c.ip, c.said, got, c.want)
		}
	}
}

// TestLive asks Telegram through a public proxy, in every way an app may speak.
func TestLive(t *testing.T) {
	list := os.Getenv("PROXY_LIST")
	if list == "" {
		t.Skip("set PROXY_LIST to the address of a list")
	}
	res, err := http.Get(list)
	if err != nil {
		t.Fatal(err)
	}
	text, _ := io.ReadAll(res.Body)
	res.Body.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	d := (&net.Dialer{}).DialContext
	all := tgproxy.Find(string(text))
	all = all[:min(len(all), 40)]
	found := make(chan tgproxy.Proxy, len(all))
	for _, p := range all {
		go func() {
			if _, _, err := Check(ctx, d, p); err == nil {
				found <- p
			}
		}()
	}
	select {
	case p := <-found:
		cancel()
		everyWay(t, &Relay{Proxy: p, Dial: d}, func(t *testing.T, c net.Conn, tag uint32) {
			took, err := ask(t.Context(), c, tag)
			if err != nil {
				t.Fatal(err)
			}
			t.Log("Telegram answered in", took.Round(time.Millisecond))
		})
	case <-ctx.Done():
		t.Fatal("no proxy in the list works")
	}
}
