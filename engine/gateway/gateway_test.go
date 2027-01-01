package gateway

import (
	"context"
	"io"
	"net"
	"sync"
	"testing"
	"time"

	"macvpn/tgproxy"
)

func echo(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() { _, _ = io.Copy(c, c); c.Close() }()
		}
	}()
	return l.Addr().String()
}

func TestSplit(t *testing.T) {
	server := echo(t)
	var mu sync.Mutex
	var outer, other []string
	note := func(list *[]string) func(context.Context, string, string) (net.Conn, error) {
		return func(ctx context.Context, network, addr string) (net.Conn, error) {
			mu.Lock()
			*list = append(*list, addr)
			mu.Unlock()
			return (&net.Dialer{}).DialContext(ctx, network, server)
		}
	}
	g, err := Start(0, note(&outer))
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	dial := Through((&net.Dialer{}).DialContext, g.l.Addr().String(), "", "")
	try := func(addr, say string) error {
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		c, err := dial(ctx, "tcp", addr)
		if err != nil {
			return err
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(8 * time.Second))
		if _, err := io.WriteString(c, say); err != nil {
			return err
		}
		b := make([]byte, len(say))
		if _, err := io.ReadFull(c, b); err != nil || string(b) != say {
			t.Errorf("%s: %q, %v", addr, b, err)
		}
		return nil
	}
	if try("example.com:80", "x") == nil {
		t.Error("something carried a connection while there was no tunnel")
	}
	g.UseOther(note(&other))
	g.UseProxy(&tgproxy.Proxy{Kind: tgproxy.MTProto, Host: "p.example.com", Port: 443, Secret: "00112233445566778899aabbccddeeff"})
	for _, a := range []string{"example.com:80", "93.184.216.34:443", "[2606:4700::1111]:443"} {
		if err := try(a, "hello there"); err != nil {
			t.Error(a, err)
		}
	}
	if len(outer) != 0 || len(other) != 3 || g.Telegram() != 0 {
		t.Errorf("outer %v, other %v", outer, other)
	}
	if err := try("149.154.167.51:80", "GET / HTTP/1.1\r\n\r\n"); err != nil || g.Telegram() != 1 || len(other) != 4 {
		t.Errorf("web page of Telegram: %v, %v", err, other)
	}
	// Telegram's own protocol goes to the proxy.
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	c, err := dial(ctx, "tcp", "149.154.167.51:443")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, _ = c.Write([]byte{0xee, 0xee, 0xee, 0xee})
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		mu.Lock()
		n := len(outer)
		mu.Unlock()
		if n == 1 {
			break
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(outer) != 1 || outer[0] != "p.example.com:443" {
		t.Errorf("Telegram went to %v", outer)
	}
}
