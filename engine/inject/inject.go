// Package inject connects to an SSH server the way HTTP Injector style apps do:
// through an optional HTTP proxy or TLS layer, after sending a custom request,
// and then offers the SSH session as a local SOCKS5 proxy.
package inject

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// Config is one connection.
type Config struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	User     string `json:"user"`
	Password string `json:"password"`
	Proxy    string `json:"proxy"`   // host:port, optional
	Payload  string `json:"payload"` // optional; see Expand
	TLS      bool   `json:"tls"`
	SNI      string `json:"sni"`

	// Dial replaces the way to the server, optional.
	Dial func(ctx context.Context, network, addr string) (net.Conn, error) `json:"-"`
}

// Validate says in plain words what is missing.
func (c Config) Validate() error {
	switch {
	case c.Host == "":
		return errors.New("enter the server address")
	case c.Port < 1 || c.Port > 65535:
		return errors.New("the port must be between 1 and 65535")
	case c.User == "":
		return errors.New("enter the user name")
	case c.Proxy != "":
		if _, _, err := net.SplitHostPort(c.Proxy); err != nil {
			return errors.New("write the proxy as address:port")
		}
	}
	return nil
}

// Expand fills in the placeholders these apps share and cuts the payload at
// every [split], which is sent as separate packets.
func Expand(payload string, c Config) []string {
	host := net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
	p := strings.NewReplacer(
		"[host_port]", host, "[host]", c.Host, "[port]", strconv.Itoa(c.Port), "[ssh]", host,
		"[protocol]", "HTTP/1.0", "[crlf]", "\r\n", "[lfcr]", "\n\r", "[cr]", "\r", "[lf]", "\n",
		`\r`, "\r", `\n`, "\n", "[method]", "CONNECT",
		"[netData]", "CONNECT "+host+" HTTP/1.0", "[raw]", "CONNECT "+host+" HTTP/1.0\r\n\r\n",
		"[realData]", "CONNECT "+host+" HTTP/1.0\r\n\r\n",
		"[ua]", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)",
		"[instant_split]", "[split]", "[delay_split]", "[split]",
	).Replace(payload)
	var parts []string
	for _, s := range strings.Split(p, "[split]") {
		if s != "" {
			parts = append(parts, s)
		}
	}
	return parts
}

// ErrLogin means the server refused the user name or password.
var ErrLogin = errors.New("wrong user name or password")

// bufConn reads what the handshake already buffered before the socket.
type bufConn struct {
	net.Conn
	r *bufio.Reader
}

func (b bufConn) Read(p []byte) (int, error) { return b.r.Read(p) }

// dial opens the transport and leaves it at the first byte of SSH.
func dial(ctx context.Context, c Config) (net.Conn, error) {
	addr := net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
	if c.Proxy != "" {
		addr = c.Proxy
	}
	connect := c.Dial
	if connect == nil {
		connect = (&net.Dialer{Timeout: 15 * time.Second}).DialContext
	}
	conn, err := connect(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("could not reach %s: %w", map[bool]string{true: "the proxy", false: "the server"}[c.Proxy != ""], err)
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	_ = conn.SetDeadline(time.Now().Add(20 * time.Second))
	fail := func(err error) (net.Conn, error) { conn.Close(); return nil, err }
	if c.TLS {
		// The name sent here is chosen to get past a filter and need not match the
		// certificate. SSH, checked below, is what protects the session.
		t := tls.Client(conn, &tls.Config{ServerName: c.SNI, InsecureSkipVerify: true})
		if err := t.HandshakeContext(ctx); err != nil {
			return fail(fmt.Errorf("the TLS step failed: %w", err))
		}
		conn = t
	}
	payload := c.Payload
	if payload == "" && c.Proxy != "" {
		payload = "CONNECT [host_port] HTTP/1.1[crlf]Host: [host_port][crlf][crlf]"
	}
	for i, part := range Expand(payload, c) {
		if i > 0 {
			time.Sleep(80 * time.Millisecond)
		}
		if _, err := io.WriteString(conn, part); err != nil {
			return fail(fmt.Errorf("could not send the payload: %w", err))
		}
	}
	r := bufio.NewReaderSize(conn, 16<<10)
	if payload != "" {
		if err := skipHTTP(r); err != nil {
			return fail(err)
		}
	}
	_ = conn.SetDeadline(time.Time{})
	return bufConn{conn, r}, nil
}

// skipHTTP reads HTTP answers until the SSH greeting. Front servers may send
// several, and not all of them are "200".
func skipHTTP(r *bufio.Reader) error {
	last := ""
	for range 8 {
		head, err := r.Peek(4)
		if err != nil {
			if last != "" {
				return fmt.Errorf("the server answered %q and closed the connection", last)
			}
			return fmt.Errorf("no answer to the payload: %w", err)
		}
		if bytes.HasPrefix(head, []byte("SSH-")) {
			return nil
		}
		if !bytes.Equal(head, []byte("HTTP")) {
			if _, err := r.ReadString('\n'); err != nil {
				return errors.New("the answer to the payload was not understood")
			}
			continue
		}
		status, err := r.ReadString('\n')
		if err != nil {
			return err
		}
		last = strings.TrimSpace(status)
		length := 0
		for {
			l, err := r.ReadString('\n')
			if err != nil {
				return fmt.Errorf("the server answered %q and closed the connection", last)
			}
			if l = strings.TrimSpace(l); l == "" {
				break
			}
			if k, v, ok := strings.Cut(l, ":"); ok && strings.EqualFold(k, "Content-Length") {
				length, _ = strconv.Atoi(strings.TrimSpace(v))
			}
		}
		f := strings.Fields(last)
		code := 0
		if len(f) > 1 {
			code, _ = strconv.Atoi(f[1])
		}
		if code == http.StatusProxyAuthRequired || code == http.StatusForbidden {
			return fmt.Errorf("refused: %s", last)
		}
		// A body follows only if it is not the tunnel itself.
		if code != 200 && code != 101 && length > 0 && length < 1<<20 {
			if _, err := io.CopyN(io.Discard, r, int64(length)); err != nil {
				return fmt.Errorf("the server answered %q and closed the connection", last)
			}
		}
	}
	return fmt.Errorf("no SSH server behind the payload (last answer: %q)", last)
}

// Tunnel is a live SSH session with a SOCKS5 proxy in front of it.
type Tunnel struct {
	Port   int
	client *ssh.Client
	ln     net.Listener
	done   chan struct{}
	once   sync.Once
}

// Done is closed when the session ends for any reason.
func (t *Tunnel) Done() <-chan struct{} { return t.done }

// Close ends the session.
func (t *Tunnel) Close() {
	t.once.Do(func() { t.ln.Close(); t.client.Close(); close(t.done) })
}

// Start connects. hostKey is called with the server's key fingerprint and can
// refuse it.
func Start(ctx context.Context, c Config, hostKey func(fingerprint string) error) (*Tunnel, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	conn, err := dial(ctx, c)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	_ = conn.SetDeadline(time.Now().Add(25 * time.Second))
	sc, chans, reqs, err := ssh.NewClientConn(conn, net.JoinHostPort(c.Host, strconv.Itoa(c.Port)), &ssh.ClientConfig{
		User: c.User,
		Auth: []ssh.AuthMethod{ssh.Password(c.Password), ssh.KeyboardInteractive(func(_, _ string, q []string, _ []bool) ([]string, error) {
			a := make([]string, len(q))
			for i := range a {
				a[i] = c.Password
			}
			return a, nil
		})},
		HostKeyCallback: func(_ string, _ net.Addr, k ssh.PublicKey) error { return hostKey(ssh.FingerprintSHA256(k)) },
	})
	if err != nil {
		conn.Close()
		if strings.Contains(err.Error(), "unable to authenticate") {
			return nil, ErrLogin
		}
		return nil, fmt.Errorf("SSH failed: %w", err)
	}
	_ = conn.SetDeadline(time.Time{})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		sc.Close()
		return nil, err
	}
	t := &Tunnel{Port: ln.Addr().(*net.TCPAddr).Port, client: ssh.NewClient(sc, chans, reqs), ln: ln, done: make(chan struct{})}
	go func() { _ = t.client.Wait(); t.Close() }()
	go t.keepAlive()
	go t.serve()
	return t, nil
}

func (t *Tunnel) keepAlive() {
	tick := time.NewTicker(20 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-t.done:
			return
		case <-tick.C:
			ok := make(chan error, 1)
			go func() { _, _, err := t.client.SendRequest("keepalive@openssh.com", true, nil); ok <- err }()
			select {
			case err := <-ok:
				if err != nil {
					t.Close()
				}
			case <-time.After(15 * time.Second):
				t.Close()
			case <-t.done:
			}
		}
	}
}

func (t *Tunnel) serve() {
	for {
		c, err := t.ln.Accept()
		if err != nil {
			return
		}
		go t.socks(c)
	}
}

// socks handles one CONNECT request (RFC 1928, no authentication: the port is
// only open to this Mac, and front checks everyone else).
func (t *Tunnel) socks(c net.Conn) {
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(30 * time.Second))
	b := make([]byte, 262)
	if _, err := io.ReadFull(c, b[:2]); err != nil || b[0] != 5 {
		return
	}
	if _, err := io.ReadFull(c, b[:b[1]]); err != nil {
		return
	}
	_, _ = c.Write([]byte{5, 0})
	if _, err := io.ReadFull(c, b[:4]); err != nil {
		return
	}
	reply := func(code byte) { _, _ = c.Write([]byte{5, code, 0, 1, 0, 0, 0, 0, 0, 0}) }
	if b[1] != 1 {
		reply(7)
		return
	}
	var host string
	n := 0
	switch b[3] {
	case 1:
		n = 4
	case 4:
		n = 16
	case 3:
		if _, err := io.ReadFull(c, b[:1]); err != nil {
			return
		}
		n = int(b[0])
	default:
		reply(8)
		return
	}
	kind := b[3]
	if _, err := io.ReadFull(c, b[:n+2]); err != nil {
		return
	}
	if host = net.IP(b[:n]).String(); kind == 3 {
		host = string(b[:n])
	}
	port := binary.BigEndian.Uint16(b[n : n+2])
	up, err := t.client.Dial("tcp", net.JoinHostPort(host, strconv.Itoa(int(port))))
	if err != nil {
		reply(5)
		return
	}
	defer up.Close()
	reply(0)
	_ = c.SetDeadline(time.Time{})
	go func() {
		_, _ = io.Copy(up, c)
		if w, ok := up.(interface{ CloseWrite() error }); ok {
			_ = w.CloseWrite()
		}
	}()
	_, _ = io.Copy(c, up)
}
