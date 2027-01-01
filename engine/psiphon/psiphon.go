// Package psiphon runs the Psiphon tunnel core as a child process and follows
// its progress. The core offers a SOCKS port on this Mac.
package psiphon

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"macvpn/fulltunnel"
)

// Options says what to run.
type Options struct {
	Core    string   // path of the tunnel core program
	Config  string   // JSON with the client's identifiers
	Servers string   // embedded server list, optional
	Dir     string   // working folder
	Region  string   // two letter exit country, or "" for the fastest
	Port    int      // local SOCKS port
	Iface   string   // network interface to use, or "" to let macOS choose
	DNS     []string // asked on Iface
	Choice  *Choice  // how to connect, or nil to leave it to the core
	Edges   []string // the CDN addresses of Choice that are worth trying
	Public  bool     // the second of Choice's two steps
}

// Notice is one line the core prints.
type Notice struct {
	Type string         `json:"noticeType"`
	Data map[string]any `json:"data"`
}

// Event is what the caller needs to know.
type Event struct {
	Connected bool     // the tunnel is up (or down again, when false)
	Region    string   // exit country, when it becomes known
	Regions   []string // countries that can be chosen
	Problem   string
	Tried     int  // CDN addresses tried so far
	Found     bool // one of them works
}

// Client is a running core.
type Client struct {
	cmd  *exec.Cmd
	pid  string
	done chan struct{}
	once sync.Once
}

// Start launches the core. on is called from one goroutine, in order.
func Start(o Options, on func(Event)) (*Client, error) {
	raw, err := os.ReadFile(o.Config)
	if err != nil {
		return nil, errors.New("the app is missing its Psiphon settings; install it again")
	}
	var cfg map[string]any
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, fmt.Errorf("the Psiphon settings are damaged: %w", err)
	}
	if err := os.MkdirAll(o.Dir, 0o700); err != nil {
		return nil, err
	}
	cfg["DataRootDirectory"] = o.Dir
	cfg["LocalSocksProxyPort"] = o.Port
	cfg["DisableLocalHTTPProxy"] = true
	cfg["EgressRegion"] = o.Region
	if cfg["RemoteServerListURLs"] == nil {
		cfg["DisableRemoteServerListFetcher"] = true
	}
	if o.Choice != nil {
		if err := o.Choice.apply(cfg, o.Edges, o.Public); err != nil {
			return nil, err
		}
	}
	data, _ := json.Marshal(cfg)
	path := filepath.Join(o.Dir, "client.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return nil, err
	}
	c := &Client{pid: filepath.Join(o.Dir, "core.pid"), done: make(chan struct{})}
	stopLeftover(c.pid, o.Core)
	args := []string{"-config", path}
	if o.Servers != "" {
		args = append(args, "-serverList", o.Servers)
	}
	if o.Iface != "" {
		args = append(args, "-bindInterface", o.Iface, "-bindDNSServers", strings.Join(append(o.DNS[:len(o.DNS):len(o.DNS)], "8.8.8.8", "1.1.1.1"), ","))
	}
	c.cmd = exec.Command(o.Core, args...)
	fulltunnel.Hide(c.cmd)
	out, err := c.cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	c.cmd.Stdout = c.cmd.Stderr
	if err := c.cmd.Start(); err != nil {
		return nil, fmt.Errorf("could not start the tunnel: %w", err)
	}
	_ = os.WriteFile(c.pid, []byte(strconv.Itoa(c.cmd.Process.Pid)), 0o600)
	go func() {
		Follow(out, on)
		_ = c.cmd.Wait()
		_ = os.Remove(c.pid)
		close(c.done)
	}()
	return c, nil
}

var scanned = regexp.MustCompile(`^cdn fronting scan progress \(attempts: (\d+)`)

// Follow turns the core's output into events until r ends.
func Follow(r io.Reader, on func(Event)) {
	sc := bufio.NewScanner(r)
	sc.Buffer(nil, 4<<20)
	for sc.Scan() {
		var n Notice
		if json.Unmarshal(sc.Bytes(), &n) != nil {
			continue
		}
		str := func(k string) string { s, _ := n.Data[k].(string); return s }
		switch n.Type {
		case "Tunnels":
			count, _ := n.Data["count"].(float64)
			on(Event{Connected: count > 0})
		case "ConnectedServerRegion":
			on(Event{Connected: true, Region: str("serverRegion")})
		case "AvailableEgressRegions":
			e := Event{}
			list, _ := n.Data["regions"].([]any)
			for _, v := range list {
				if s, ok := v.(string); ok {
					e.Regions = append(e.Regions, s)
				}
			}
			on(e)
		case "Info":
			if m := scanned.FindStringSubmatch(str("message")); m != nil {
				n, _ := strconv.Atoi(m[1])
				on(Event{Tried: n})
			} else if strings.HasPrefix(str("message"), "cdn fronting scan found") {
				on(Event{Found: true})
			}
		case "Error", "SocksProxyPortInUse", "UpstreamProxyError":
			p := str("message")
			if p == "" {
				p = n.Type
			}
			on(Event{Problem: p})
		}
	}
	_, _ = io.Copy(io.Discard, r) // an overlong line ends the scan; keep the core from blocking
}

// Done is closed when the core has exited.
func (c *Client) Done() <-chan struct{} { return c.done }

// Close stops the core and waits for it.
func (c *Client) Close() {
	c.once.Do(func() {
		if c.cmd.Process.Signal(os.Interrupt) != nil { // Windows has no such signal
			_ = c.cmd.Process.Kill()
		}
		select {
		case <-c.done:
		case <-time.After(3 * time.Second):
			_ = c.cmd.Process.Kill()
			<-c.done
		}
	})
}

// stopLeftover ends a core that an earlier crash left running. The process must
// be running our own program; a reused number is left alone.
func stopLeftover(pidFile, core string) {
	b, err := os.ReadFile(pidFile)
	if err != nil {
		return
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || pid < 2 {
		return
	}
	if programOf(pid) == core {
		if p, err := os.FindProcess(pid); err == nil {
			_ = p.Kill()
		}
	}
	_ = os.Remove(pidFile)
}
