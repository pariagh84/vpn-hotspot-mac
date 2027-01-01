// Package mtproto talks to Telegram through an MTProto proxy, and lets Telegram
// apps that know nothing about the proxy use it.
//
// The wire format is the one Telegram documents under "Transport obfuscation"
// and "MTProxy": https://core.telegram.org/mtproto/mtproto-transports.
package mtproto

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"

	"macvpn/tgproxy"

	utls "github.com/refraction-networking/utls"
)

// Framings, by the tag in the connection's first 64 bytes.
const (
	abridged     = 0xefefefef
	intermediate = 0xeeeeeeee
	padded       = 0xdddddddd
)

// Dialer opens plain connections.
type Dialer func(ctx context.Context, network, addr string) (net.Conn, error)

// stream is a connection with both directions encrypted.
type stream struct {
	net.Conn
	r  io.Reader // where encrypted bytes come from
	rd cipher.Stream
	wr cipher.Stream
	mu sync.Mutex
}

func (s *stream) Read(b []byte) (int, error) {
	n, err := s.r.Read(b)
	s.rd.XORKeyStream(b[:n], b[:n])
	return n, err
}

func (s *stream) Write(b []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := make([]byte, len(b))
	s.wr.XORKeyStream(c, b)
	return s.Conn.Write(c)
}

func ctr(key, iv []byte) cipher.Stream {
	b, err := aes.NewCipher(key)
	if err != nil {
		panic(err) // the key is always 32 bytes
	}
	return cipher.NewCTR(b, iv)
}

func reversed(b []byte) []byte {
	r := make([]byte, len(b))
	for i := range b {
		r[len(b)-1-i] = b[i]
	}
	return r
}

// keys derives the ciphers of both directions from the first 64 bytes. secret is
// empty on a direct connection.
func keys(head, secret []byte) (forward, back cipher.Stream) {
	f, r := head[8:56], reversed(head[8:56])
	key := func(b []byte) []byte {
		if len(secret) == 0 {
			return b
		}
		h := sha256.Sum256(append(append([]byte{}, b...), secret...))
		return h[:]
	}
	return ctr(key(f[:32]), f[32:48]), ctr(key(r[:32]), r[32:48])
}

// newHead makes the first 64 bytes, which must not look like another protocol.
func newHead(tag uint32, dc int16) []byte {
	for {
		b := make([]byte, 64)
		_, _ = rand.Read(b)
		switch binary.LittleEndian.Uint32(b) {
		case 0x44414548, 0x54534f50, 0x20544547, 0x4954504f, intermediate, padded, 0x02010316:
			continue
		}
		if b[0] == 0xef || binary.LittleEndian.Uint32(b[4:]) == 0 {
			continue
		}
		binary.LittleEndian.PutUint32(b[56:], tag)
		binary.LittleEndian.PutUint16(b[60:], uint16(dc))
		return b
	}
}

// Dial opens a connection to Telegram's data center dc through p. Packets on it
// are framed as "padded intermediate", which every proxy accepts.
func Dial(ctx context.Context, dial Dialer, p tgproxy.Proxy, dc int16) (net.Conn, error) {
	s, err := p.Key()
	if err != nil {
		return nil, err
	}
	c, err := dial(ctx, "tcp", p.Addr())
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { c.Close() })
	conn := c
	if s.Domain != "" {
		if conn, err = fakeTLS(c, s); err != nil {
			stop()
			c.Close()
			return nil, err
		}
	}
	head := newHead(padded, dc)
	wr, rd := keys(head, s.Key)
	sent := make([]byte, 64)
	wr.XORKeyStream(sent, head)
	copy(sent, head[:56])
	if _, err := conn.Write(sent); err != nil {
		stop()
		c.Close()
		return nil, err
	}
	if !stop() {
		return nil, ctx.Err()
	}
	return &stream{Conn: conn, r: conn, rd: rd, wr: wr}, nil
}

// fakeTLS makes the connection look like a visit to s.Domain. The secret is
// proven by the "random" bytes of the greeting, and the proxy answers alike.
func fakeTLS(c net.Conn, s Secret) (net.Conn, error) {
	u := utls.UClient(c, &utls.Config{ServerName: s.Domain}, utls.HelloChrome_120)
	if err := u.BuildHandshakeState(); err != nil {
		return nil, err
	}
	body := u.HandshakeState.Hello.Raw
	rec := append([]byte{0x16, 3, 1, byte(len(body) >> 8), byte(len(body))}, body...)
	if len(rec) < 76 || rec[43] != 32 {
		return nil, errors.New("could not make a greeting")
	}
	_, _ = rand.Read(rec[44:76]) // session id
	clear(rec[11:43])
	mac := hmac.New(sha256.New, s.Key)
	mac.Write(rec)
	sum := mac.Sum(nil)
	t := binary.LittleEndian.Uint32(sum[28:]) ^ uint32(time.Now().Unix())
	binary.LittleEndian.PutUint32(sum[28:], t)
	copy(rec[11:43], sum)
	if _, err := c.Write(rec); err != nil {
		return nil, err
	}
	// ServerHello, ChangeCipherSpec and one record of noise.
	var answer []byte
	for i, kind := range []byte{0x16, 0x14, 0x17} {
		h := make([]byte, 5)
		if _, err := io.ReadFull(c, h); err != nil {
			return nil, errRefused
		}
		n := int(binary.BigEndian.Uint16(h[3:]))
		if h[0] != kind || h[1] != 3 || n > 1<<14+256 || i == 0 && n < 38 {
			return nil, errRefused
		}
		b := make([]byte, n)
		if _, err := io.ReadFull(c, b); err != nil {
			return nil, errRefused
		}
		answer = append(append(answer, h...), b...)
	}
	got := bytes.Clone(answer[11:43])
	clear(answer[11:43])
	mac = hmac.New(sha256.New, s.Key)
	mac.Write(sum)
	mac.Write(answer)
	if !hmac.Equal(got, mac.Sum(nil)) {
		return nil, errRefused
	}
	return &records{Conn: c}, nil
}

var errRefused = errors.New("the proxy did not accept its secret")

// Secret is re-exported for brevity.
type Secret = tgproxy.Secret

// records carries a stream inside TLS application data.
type records struct {
	net.Conn
	left  int
	begun bool
}

func (r *records) Read(b []byte) (int, error) {
	for r.left == 0 {
		var h [5]byte
		if _, err := io.ReadFull(r.Conn, h[:]); err != nil {
			return 0, err
		}
		n := int(binary.BigEndian.Uint16(h[3:]))
		switch h[0] {
		case 0x17:
			r.left = n
		case 0x14:
			if _, err := io.CopyN(io.Discard, r.Conn, int64(n)); err != nil {
				return 0, err
			}
		default:
			return 0, io.EOF // an alert
		}
	}
	n, err := r.Conn.Read(b[:min(len(b), r.left)])
	r.left -= n
	return n, err
}

func (r *records) Write(b []byte) (int, error) {
	var out []byte
	if !r.begun {
		r.begun = true
		out = append(out, 0x14, 3, 3, 0, 1, 1)
	}
	for rest := b; len(rest) > 0; {
		n := min(len(rest), 1<<14)
		out = append(out, 0x17, 3, 3, byte(n>>8), byte(n))
		out = append(out, rest[:n]...)
		rest = rest[n:]
	}
	if _, err := r.Conn.Write(out); err != nil {
		return 0, err
	}
	return len(b), nil
}

// Check asks Telegram itself a question through p, so a proxy only passes if it
// really reaches Telegram. took is the time of one question and answer on an
// open connection; total includes connecting.
func Check(ctx context.Context, dial Dialer, p tgproxy.Proxy) (took, total time.Duration, err error) {
	start := time.Now()
	c, err := Dial(ctx, dial, p, 2)
	if err != nil {
		return 0, 0, err
	}
	defer c.Close()
	took, err = Ask(ctx, c)
	return took, time.Since(start), err
}

// Ask sends req_pq_multi, the first message of every MTProto session, and waits
// for the matching answer. c uses padded intermediate framing.
func Ask(ctx context.Context, c net.Conn) (time.Duration, error) { return ask(ctx, c, padded) }

func ask(ctx context.Context, c net.Conn, tag uint32) (time.Duration, error) {
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	msg := make([]byte, 40)
	binary.LittleEndian.PutUint64(msg[8:], uint64(time.Now().Unix())<<32|4)
	binary.LittleEndian.PutUint32(msg[16:], 20)
	binary.LittleEndian.PutUint32(msg[20:], 0xbe7e8ef1)
	nonce := msg[24:40]
	_, _ = rand.Read(nonce)
	sent := time.Now()
	if err := (packets{c, tag}).write(msg, false); err != nil {
		return 0, err
	}
	b, _, err := (packets{c, tag}).read(true)
	took := time.Since(sent)
	if err != nil {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		return 0, errors.New("the proxy does not reach Telegram")
	}
	if len(b) < 40 || binary.LittleEndian.Uint32(b[20:]) != 0x05162463 || !bytes.Equal(b[24:40], nonce) {
		return 0, errors.New("the proxy gives a wrong answer")
	}
	return took, nil
}

// packets reads and writes whole packets in one of the three framings.
type packets struct {
	c   io.ReadWriter
	tag uint32
}

const maxPacket = 1 << 24

// read returns a packet without its padding. From an app, ack means that it wants
// a quick acknowledgement. From a server, ack means that b is such an
// acknowledgement: four bytes that are sent without a length.
func (p packets) read(server bool) (b []byte, ack bool, err error) {
	var h [4]byte
	n := 0
	if p.tag == abridged {
		if _, err = io.ReadFull(p.c, h[:1]); err != nil {
			return
		}
		ack = h[0]&0x80 != 0
		if ack && server {
			if _, err = io.ReadFull(p.c, h[1:]); err != nil {
				return
			}
			return []byte{h[3], h[2], h[1], h[0]}, true, nil
		}
		if n = int(h[0]&0x7f) * 4; n == 0x7f*4 {
			if _, err = io.ReadFull(p.c, h[:3]); err != nil {
				return
			}
			n = int(h[0])*4 | int(h[1])<<10 | int(h[2])<<18
		}
	} else {
		if _, err = io.ReadFull(p.c, h[:]); err != nil {
			return
		}
		v := binary.LittleEndian.Uint32(h[:])
		ack = v&(1<<31) != 0
		if ack && server {
			return h[:], true, nil
		}
		n = int(v &^ (1 << 31))
	}
	if n > maxPacket {
		return nil, ack, errors.New("bad packet")
	}
	b = make([]byte, n)
	if _, err = io.ReadFull(p.c, b); err != nil {
		return nil, ack, err
	}
	if p.tag == padded {
		b = unpad(b)
	}
	return b, ack, nil
}

// unpad finds the real length of a packet, which its contents give away.
func unpad(b []byte) []byte {
	if len(b) < 8 {
		return b[:min(len(b), 4)] // an error code
	}
	if binary.LittleEndian.Uint64(b) == 0 {
		if len(b) >= 20 {
			if n := int(binary.LittleEndian.Uint32(b[16:])); n >= 0 && 20+n <= len(b) {
				return b[:20+n]
			}
		}
		return b
	}
	if len(b) < 24 {
		return b[:4]
	}
	return b[:24+(len(b)-24)/16*16]
}

// writeAck passes a quick acknowledgement on to an app.
func (p packets) writeAck(b []byte) error {
	if p.tag == abridged {
		b = []byte{b[3], b[2], b[1], b[0]}
	}
	_, err := p.c.Write(b)
	return err
}

func (p packets) write(b []byte, ack bool) error {
	var out []byte
	switch p.tag {
	case abridged:
		if len(b)%4 != 0 {
			return fmt.Errorf("cannot send %d bytes", len(b))
		}
		n, flag := len(b)/4, byte(0)
		if ack {
			flag = 0x80
		}
		if n < 0x7f {
			out = append(out, byte(n)|flag)
		} else {
			out = append(out, 0x7f|flag, byte(n), byte(n>>8), byte(n>>16))
		}
		out = append(out, b...)
	default:
		var pad [16]byte
		_, _ = rand.Read(pad[:])
		extra := 0
		if p.tag == padded {
			extra = int(pad[15]) % 16
			if extra > 15 || len(b) == 4 {
				extra = 0
			}
		}
		v := uint32(len(b) + extra)
		if ack {
			v |= 1 << 31
		}
		out = binary.LittleEndian.AppendUint32(out, v)
		out = append(append(out, b...), pad[:extra]...)
	}
	_, err := p.c.Write(out)
	return err
}
