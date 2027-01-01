// Command vpn-engine does the networking for the apps. An app starts it and
// exchanges one JSON object per line with it. When the app goes away, its end of
// the pipe closes, and the engine puts the Mac's settings back and exits.
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"os"
	"os/signal"
	"sync"
	"syscall"

	"macvpn/front"
	"macvpn/fulltunnel"
	"macvpn/inject"
	"macvpn/psiphon"
	"macvpn/spoof"
)

// Command is what the app asks for.
type Command struct {
	Cmd     string          `json:"cmd"` // connect, disconnect, inspect, share, newPassword, testEdges, findSites, testSite, stopTest, check, findProxies, testProxies, readProxies, formats, export, qr, network, quit
	Mode    string          `json:"mode"`
	Region  string          `json:"region"`
	On      bool            `json:"on"`
	Name    string          `json:"name"`
	Inject  *inject.Config  `json:"inject"`
	Spoof   *spoof.Config   `json:"spoof"`
	Full    bool            `json:"full"`    // cover every app, not only those that use the system proxy
	Options *psiphon.Choice `json:"options"` // for mode "psiphon"
	Text    string          `json:"text"`    // for qr, the commands about Telegram proxies and mode "telegram": links, best first
	Format  string          `json:"format"`  // for export
	Addrs   []front.Addr    `json:"addrs"`   // for network, on Android: the phone's addresses
	VPN     bool            `json:"vpn"`     // and whether another VPN is on
	Path    string          `json:"path"`    // a file from another app, for inspect and mode "file"

	way fulltunnel.Route // with Full: how to reach the server
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == fulltunnel.Arg {
		os.Exit(fulltunnel.Helper(os.Args[2:]))
	}
	var o Options
	flag.StringVar(&o.Dir, "dir", "", "folder for settings")
	flag.StringVar(&o.Core, "psiphon", "", "Psiphon tunnel core")
	flag.StringVar(&o.PsiphonConfig, "psiphon-config", "", "Psiphon settings")
	flag.StringVar(&o.Servers, "psiphon-servers", "", "Psiphon server list")
	flag.StringVar(&o.Spoofer, "spoofer", "", "SNI spoofing helper")
	flag.StringVar(&o.Seed, "seed", "", "list of Telegram proxies for the first start")
	flag.IntVar(&o.BasePort, "port", 20800, "first local port")
	flag.StringVar(&o.Name, "name", "This app", "name of the app, shown when macOS asks for the password")
	flag.BoolVar(&o.ShareOther, "share-other", false, "share whatever VPN this Mac is using")
	flag.BoolVar(&o.KeepProxy, "keep-system-proxy", false, "do not change the Mac's proxy settings (for testing)")
	flag.Parse()
	if o.Dir == "" {
		os.Stderr.WriteString("vpn-engine: -dir is required\n")
		os.Exit(2)
	}
	var mu sync.Mutex
	enc := json.NewEncoder(os.Stdout)
	c := New(o, func(e Event) { e.inWords(); mu.Lock(); defer mu.Unlock(); _ = enc.Encode(e) })

	lines := make(chan Command)
	go func() {
		defer close(lines)
		sc := bufio.NewScanner(os.Stdin)
		sc.Buffer(nil, 1<<20)
		for sc.Scan() {
			var cmd Command
			if json.Unmarshal(sc.Bytes(), &cmd) == nil {
				lines <- cmd
			}
		}
	}()
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	signal.Ignore(syscall.SIGPIPE)
	for {
		select {
		case <-sig:
			c.Shutdown()
			return
		case cmd, ok := <-lines:
			if !ok || cmd.Cmd == "quit" {
				c.Shutdown()
				return
			}
			c.Do(cmd)
		}
	}
}
