package mtproto

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
	"time"

	"macvpn/tgproxy"
)

// Relay carries the connections that Telegram apps open to Telegram's servers.
// The apps need no setting: each connection is rewritten on the way, so that it
// goes through Proxy. Whatever the proxy cannot carry goes through Other.
type Relay struct {
	Proxy tgproxy.Proxy
	Dial  Dialer // reaches Proxy
	Other Dialer // the tunnel for everything else; may be nil
}

// networks are the addresses Telegram announces.
var networks = prefixes("91.108.4.0/22", "91.108.8.0/22", "91.108.12.0/22", "91.108.16.0/22", "91.108.20.0/22",
	"91.108.56.0/22", "91.105.192.0/23", "149.154.160.0/20", "185.76.151.0/24",
	"2001:67c:4e8::/48", "2001:b28:f23c::/47", "2001:b28:f23f::/48", "2a0a:f280::/32")

func prefixes(list ...string) (out []netip.Prefix) {
	for _, s := range list {
		out = append(out, netip.MustParsePrefix(s))
	}
	return
}

// Networks returns the address ranges of Telegram's servers.
func Networks() []netip.Prefix { return append([]netip.Prefix{}, networks...) }

// IsTelegram tells whether ip belongs to Telegram.
func IsTelegram(ip netip.Addr) bool {
	for _, p := range networks {
		if p.Contains(ip.Unmap()) {
			return true
		}
	}
	return false
}

// centers are the data centers by address. Not every app says which one it wants.
var centers = []struct {
	net netip.Prefix
	dc  int16
}{
	{netip.MustParsePrefix("149.154.175.48/28"), 1},
	{netip.MustParsePrefix("149.154.175.96/27"), 3},
	{netip.MustParsePrefix("149.154.167.32/27"), 2},
	{netip.MustParsePrefix("149.154.167.88/29"), 4},
	{netip.MustParsePrefix("149.154.171.0/24"), 5},
	{netip.MustParsePrefix("91.108.56.0/22"), 5},
	{netip.MustParsePrefix("2001:b28:f23d:f001::/64"), 1},
	{netip.MustParsePrefix("2001:67c:4e8:f002::/64"), 2},
	{netip.MustParsePrefix("2001:b28:f23d:f003::/64"), 3},
	{netip.MustParsePrefix("2001:67c:4e8:f004::/64"), 4},
	{netip.MustParsePrefix("2001:b28:f23f:f005::/64"), 5},
}

// center picks the data center from the address, or from what the app said if
// that is a real one. It returns 0 if neither tells.
func center(ip netip.Addr, said int16) int16 {
	abs := max(said, -said)
	for _, c := range centers {
		if c.net.Contains(ip.Unmap()) {
			if abs == c.dc {
				return said // keeps the sign, which asks for a media server
			}
			return c.dc
		}
	}
	if abs >= 1 && abs <= 5 || abs == 203 {
		return said
	}
	return 0
}

// Serve carries one connection that an app opened to dst, until it ends.
func (r *Relay) Serve(ctx context.Context, c net.Conn, dst netip.AddrPort) error {
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()

	_ = c.SetReadDeadline(time.Now().Add(20 * time.Second))
	head := make([]byte, 64)
	n, err := io.ReadFull(c, head[:4])
	if err != nil {
		return err
	}
	var app io.ReadWriter
	var tag uint32
	var said int16
	switch v := binary.LittleEndian.Uint32(head); {
	case head[0] == 0xef:
		tag, app = abridged, join(head[1:4], c)
	case v == intermediate || v == padded:
		tag, app = v, c
	case head[0] == 0x16 && head[1] == 3, isHTTP(head[:4]):
	default:
		_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
		m, err := io.ReadFull(c, head[4:])
		n += m
		if err != nil {
			break // not Telegram's protocol, which always starts with 64 bytes
		}
		rd, wr := keys(head, nil)
		plain := make([]byte, 64)
		rd.XORKeyStream(plain, head)
		switch t := binary.LittleEndian.Uint32(plain[56:]); t {
		case abridged, intermediate, padded:
			tag, said = t, int16(binary.LittleEndian.Uint16(plain[60:]))
			app = &stream{Conn: c, r: c, rd: rd, wr: wr}
		}
	}
	_ = c.SetReadDeadline(time.Time{})

	if app != nil {
		if dc := center(dst.Addr(), said); dc != 0 {
			dctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			up, err := Dial(dctx, r.Dial, r.Proxy, dc)
			cancel()
			if err == nil {
				return carry(c, app, tag, up)
			}
		}
	}
	// A web page, a call, or a proxy that stopped working.
	if r.Other == nil {
		return errors.New("nothing can carry this connection")
	}
	up, err := r.Other(ctx, "tcp", dst.String())
	if err != nil {
		return err
	}
	return both(c, up, func() error {
		if _, err := up.Write(head[:n]); err != nil {
			return err
		}
		_, err := io.Copy(up, c)
		return err
	}, func() error { _, err := io.Copy(c, up); return err })
}

func isHTTP(b []byte) bool {
	switch string(b) {
	case "GET ", "POST", "HEAD", "OPTI", "PUT ", "CONN":
		return true
	}
	return false
}

// carry translates between the app's framing and the proxy's.
func carry(c net.Conn, app io.ReadWriter, tag uint32, up net.Conn) error {
	a, p := packets{app, tag}, packets{up, padded}
	return both(c, up, func() error {
		for {
			b, ack, err := a.read(false)
			if err != nil {
				return err
			}
			if err := p.write(b, ack); err != nil {
				return err
			}
		}
	}, func() error {
		for {
			b, ack, err := p.read(true)
			if err != nil {
				return err
			}
			if ack {
				err = a.writeAck(b)
			} else {
				err = a.write(b, false)
			}
			if err != nil {
				return err
			}
		}
	})
}

// both runs the two directions and ends them together.
func both(a, b net.Conn, one, two func() error) error {
	done := make(chan error, 2)
	go func() { done <- one() }()
	go func() { done <- two() }()
	err := <-done
	a.Close()
	b.Close()
	<-done
	if errors.Is(err, io.EOF) {
		return nil
	}
	return err
}

type joined struct {
	io.Reader
	io.Writer
}

// join puts back bytes that were already read.
func join(b []byte, c net.Conn) io.ReadWriter {
	return joined{io.MultiReader(bytes.NewReader(b), c), c}
}
