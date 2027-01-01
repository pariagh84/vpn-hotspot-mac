package inject

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// sshServer accepts user/pass and forwards direct-tcpip channels.
func sshServer(t *testing.T) (port int) {
	t.Helper()
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{PasswordCallback: func(m ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
		if m.User() == "user" && string(p) == "pass" {
			return nil, nil
		}
		return nil, errors.New("no")
	}}
	cfg.AddHostKey(signer)
	ln := listen(t)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				_, chans, reqs, err := ssh.NewServerConn(c, cfg)
				if err != nil {
					return
				}
				go ssh.DiscardRequests(reqs)
				for nc := range chans {
					var d struct {
						Host  string
						Port  uint32
						OHost string
						OPort uint32
					}
					_ = ssh.Unmarshal(nc.ExtraData(), &d)
					up, err := net.Dial("tcp", net.JoinHostPort(d.Host, fmt.Sprint(d.Port)))
					if err != nil {
						_ = nc.Reject(ssh.ConnectionFailed, "")
						continue
					}
					ch, r, _ := nc.Accept()
					go ssh.DiscardRequests(r)
					go func() { _, _ = io.Copy(up, ch); up.Close() }()
					go func() { _, _ = io.Copy(ch, up); ch.Close() }()
				}
			}()
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}

func listen(t *testing.T) net.Listener {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	return ln
}

// proxy answers reply to the first request and then joins the client to target.
func proxy(t *testing.T, target int, reply string, seen chan<- string) string {
	ln := listen(t)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				r := bufio.NewReader(c)
				req := ""
				for !strings.HasSuffix(req, "\r\n\r\n") {
					l, err := r.ReadString('\n')
					if err != nil {
						return
					}
					req += l
				}
				select {
				case seen <- req:
				default:
				}
				_, _ = io.WriteString(c, reply)
				if target == 0 {
					c.Close()
					return
				}
				up, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", target))
				if err != nil {
					return
				}
				go func() { _, _ = io.Copy(up, r); up.Close() }()
				_, _ = io.Copy(c, up)
				c.Close()
			}()
		}
	}()
	return ln.Addr().String()
}

func get(t *testing.T, tun *Tunnel, target string) string {
	t.Helper()
	u, _ := url.Parse(fmt.Sprintf("socks5://127.0.0.1:%d", tun.Port))
	res, err := (&http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{Proxy: http.ProxyURL(u)}}).Get(target)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return string(b)
}

func TestTunnels(t *testing.T) {
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "through") }))
	defer web.Close()
	port := sshServer(t)
	for name, tc := range map[string]struct{ reply, payload, want string }{
		"direct":        {},
		"default proxy": {"HTTP/1.1 200 Connection established\r\n\r\n", "", "CONNECT 127.0.0.1:"},
		"websocket":     {"HTTP/1.1 101 Switching\r\nUpgrade: websocket\r\n\r\n", "GET / HTTP/1.1[crlf]Host: allowed.example[crlf]Upgrade: websocket[crlf][crlf]", "Host: allowed.example\r\n"},
		"body first":    {"HTTP/1.1 302 Found\r\nContent-Length: 5\r\n\r\nhelloHTTP/1.1 200 OK\r\n\r\n", "GET / HTTP/1.1[crlf][split][crlf]", "GET /"},
	} {
		t.Run(name, func(t *testing.T) {
			c := Config{Host: "127.0.0.1", Port: port, User: "user", Password: "pass", Payload: tc.payload}
			seen := make(chan string, 1)
			if tc.reply != "" {
				c.Proxy = proxy(t, port, tc.reply, seen)
			}
			key := ""
			tun, err := Start(context.Background(), c, func(f string) error { key = f; return nil })
			if err != nil {
				t.Fatal(err)
			}
			defer tun.Close()
			if got := get(t, tun, web.URL); got != "through" {
				t.Errorf("got %q", got)
			}
			if !strings.HasPrefix(key, "SHA256:") {
				t.Errorf("fingerprint %q", key)
			}
			if tc.reply != "" {
				if req := <-seen; !strings.Contains(req, tc.want) {
					t.Errorf("request %q lacks %q", req, tc.want)
				}
			}
			tun.Close()
			select {
			case <-tun.Done():
			case <-time.After(time.Second):
				t.Error("not done after Close")
			}
		})
	}
}

func TestErrors(t *testing.T) {
	port := sshServer(t)
	ok := Config{Host: "127.0.0.1", Port: port, User: "user", Password: "pass"}
	yes := func(string) error { return nil }
	for name, tc := range map[string]struct {
		edit func(*Config)
		key  func(string) error
		want string
	}{
		"password":    {func(c *Config) { c.Password = "x" }, yes, "wrong user name or password"},
		"changed key": {func(*Config) {}, func(string) error { return errors.New("key changed") }, "key changed"},
		"no host":     {func(c *Config) { c.Host = "" }, yes, "server address"},
		"bad proxy":   {func(c *Config) { c.Proxy = "nope" }, yes, "address:port"},
		"forbidden":   {func(c *Config) { c.Proxy = proxy(t, 0, "HTTP/1.1 403 Forbidden\r\n\r\n", nil) }, yes, "403"},
		"closed":      {func(c *Config) { c.Proxy = proxy(t, 0, "HTTP/1.1 400 Bad\r\n\r\n", nil) }, yes, "400 Bad"},
	} {
		c := ok
		tc.edit(&c)
		if _, err := Start(context.Background(), c, tc.key); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	silent := listen(t) // accepts and never answers
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	c := ok
	c.Proxy = silent.Addr().String()
	start := time.Now()
	if _, err := Start(ctx, c, yes); err == nil || time.Since(start) > 3*time.Second {
		t.Errorf("cancel: %v after %v", err, time.Since(start))
	}
}

func TestExpand(t *testing.T) {
	got := Expand(`GET / HTTP/1.1[crlf]Host: [host]:[port]\r\n[split][raw]`, Config{Host: "h", Port: 22})
	want := []string{"GET / HTTP/1.1\r\nHost: h:22\r\n", "CONNECT h:22 HTTP/1.0\r\n\r\n"}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("%q", got)
	}
}
