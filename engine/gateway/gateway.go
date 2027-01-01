// Package gateway is a local SOCKS port that makes one tunnel out of several
// ways: Telegram goes through a Telegram proxy, everything else through Other.
package gateway

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"macvpn/mtproto"
	"macvpn/tgproxy"

	"golang.org/x/net/proxy"
)

// Gateway is a running port.
type Gateway struct {
	l      net.Listener
	ctx    context.Context
	stop   context.CancelFunc
	wg     sync.WaitGroup
	outer  mtproto.Dialer
	proxy  atomic.Pointer[tgproxy.Proxy]
	other  atomic.Pointer[mtproto.Dialer]
	inUse  atomic.Int64
	viaTel atomic.Int64
}

// Start listens on port (0 for any). outer makes connections outside the tunnel.
func Start(port int, outer mtproto.Dialer) (*Gateway, error) {
	l, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return nil, err
	}
	g := &Gateway{l: l, outer: outer}
	g.ctx, g.stop = context.WithCancel(context.Background())
	g.wg.Add(1)
	go func() {
		defer g.wg.Done()
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			g.wg.Add(1)
			go func() {
				defer g.wg.Done()
				g.inUse.Add(1)
				defer g.inUse.Add(-1)
				g.serve(c)
			}()
		}
	}()
	return g, nil
}

// Port is where it listens.
func (g *Gateway) Port() int { return g.l.Addr().(*net.TCPAddr).Port }

// UseProxy sends Telegram through p, or nowhere special if p is nil. New
// connections follow at once.
func (g *Gateway) UseProxy(p *tgproxy.Proxy) { g.proxy.Store(p) }

// UseOther sets the tunnel for everything else; nil means that there is none.
func (g *Gateway) UseOther(d mtproto.Dialer) {
	if d == nil {
		g.other.Store(nil)
		return
	}
	g.other.Store(&d)
}

// Telegram counts the connections that went to the Telegram proxy.
func (g *Gateway) Telegram() int64 { return g.viaTel.Load() }

// Close stops listening and ends every connection.
func (g *Gateway) Close() {
	g.stop()
	g.l.Close()
	g.wg.Wait()
}

// Through returns a Dialer that goes through the SOCKS5 server at addr.
func Through(dial mtproto.Dialer, addr, user, pass string) mtproto.Dialer {
	var auth *proxy.Auth
	if user != "" {
		auth = &proxy.Auth{User: user, Password: pass}
	}
	return func(ctx context.Context, network, to string) (net.Conn, error) {
		d, err := proxy.SOCKS5("tcp", addr, auth, forward(dial))
		if err != nil {
			return nil, err
		}
		return d.(proxy.ContextDialer).DialContext(ctx, network, to)
	}
}

type forward mtproto.Dialer

func (f forward) Dial(network, addr string) (net.Conn, error) {
	return f(context.Background(), network, addr)
}
func (f forward) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	return f(ctx, network, addr)
}

func (g *Gateway) serve(c net.Conn) {
	defer c.Close()
	stop := context.AfterFunc(g.ctx, func() { c.Close() })
	defer stop()
	_ = c.SetDeadline(time.Now().Add(15 * time.Second))
	host, port, err := greet(c)
	if err != nil {
		return
	}
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	p := g.proxy.Load()
	var other mtproto.Dialer
	if d := g.other.Load(); d != nil {
		other = *d
	}
	if ip, err := netip.ParseAddr(host); err == nil && p != nil && p.Kind == tgproxy.MTProto && mtproto.IsTelegram(ip) {
		if answer(c, 0) != nil {
			return
		}
		_ = c.SetDeadline(time.Time{})
		g.viaTel.Add(1)
		r := mtproto.Relay{Proxy: *p, Dial: g.outer, Other: other}
		_ = r.Serve(g.ctx, c, netip.AddrPortFrom(ip, uint16(port)))
		return
	}
	if other == nil {
		_ = answer(c, 3)
		return
	}
	ctx, cancel := context.WithTimeout(g.ctx, 15*time.Second)
	up, err := other(ctx, "tcp", addr)
	cancel()
	if err != nil {
		_ = answer(c, 4)
		return
	}
	defer up.Close()
	if answer(c, 0) != nil {
		return
	}
	_ = c.SetDeadline(time.Time{})
	stop2 := context.AfterFunc(g.ctx, func() { up.Close() })
	defer stop2()
	done := make(chan struct{}, 2)
	pipe := func(to, from net.Conn) {
		_, err := io.Copy(to, from)
		if t, ok := to.(interface{ CloseWrite() error }); ok && err == nil {
			_ = t.CloseWrite() // the other direction may still have something to say
		} else {
			to.Close()
			from.Close()
		}
		done <- struct{}{}
	}
	go pipe(up, c)
	go pipe(c, up)
	<-done
	<-done
}

// greet reads a SOCKS5 request to connect.
func greet(c net.Conn) (host string, port int, err error) {
	b := make([]byte, 256)
	if _, err = io.ReadFull(c, b[:2]); err != nil {
		return
	}
	if b[0] != 5 {
		return "", 0, errors.New("not SOCKS5")
	}
	if _, err = io.ReadFull(c, b[:int(b[1])]); err != nil {
		return
	}
	if _, err = c.Write([]byte{5, 0}); err != nil {
		return
	}
	if _, err = io.ReadFull(c, b[:4]); err != nil {
		return
	}
	cmd, kind, n := b[1], b[3], 0
	switch kind {
	case 1:
		n = 4
	case 4:
		n = 16
	case 3:
		if _, err = io.ReadFull(c, b[:1]); err != nil {
			return
		}
		n = int(b[0])
	default:
		_ = answer(c, 8)
		return "", 0, errors.New("unknown kind of address")
	}
	a := make([]byte, n+2)
	if _, err = io.ReadFull(c, a); err != nil {
		return
	}
	port = int(binary.BigEndian.Uint16(a[n:]))
	if ip, ok := netip.AddrFromSlice(a[:n]); ok && kind != 3 {
		host = ip.Unmap().String()
	} else {
		host = string(a[:n])
	}
	if cmd != 1 {
		_ = answer(c, 7)
		return "", 0, errors.New("only connections are supported")
	}
	return host, port, nil
}

func answer(c net.Conn, code byte) error {
	_, err := c.Write([]byte{5, code, 0, 1, 0, 0, 0, 0, 0, 0})
	return err
}
