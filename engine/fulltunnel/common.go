package fulltunnel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"time"

	xcore "github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/infra/conf/serial"
	_ "github.com/xtls/xray-core/main/distro/all"
)

// Arg is the first argument of the helper: a program that uses this package
// calls Helper when it is started with it.
const Arg = "full-tunnel-helper"

// ErrCancelled means that the password was not entered.
var ErrCancelled = errors.New(cancelText)

// Route is the way out of this Mac.
type Route struct {
	Iface   string `json:"iface"`
	Gateway string `json:"gateway,omitempty"`
}

// CheckURL is loaded by Check. A var so tests can replace it.
var CheckURL = "https://www.cloudflare.com/cdn-cgi/trace"

// load fetches a page, through a proxy if one is given.
func load(ctx context.Context, page string, proxy ...string) error {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, page, nil)
	if err != nil {
		return err
	}
	tr := &http.Transport{DisableKeepAlives: true} // not the system's proxy
	for _, p := range proxy {
		if u, err := url.Parse(p); err == nil {
			tr.Proxy = http.ProxyURL(u)
		}
	}
	res, err := (&http.Client{Transport: tr}).Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	_, err = io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
	return err
}

// tunConfig takes packets from the interface to the SOCKS port. Names are
// looked up over HTTPS inside the tunnel, whichever DNS server was asked.
func tunConfig(name string, port int) []byte {
	type obj = map[string]any
	b, _ := json.Marshal(obj{
		"log":      obj{"loglevel": "none"},
		"dns":      obj{"servers": []any{"https://1.1.1.1/dns-query", "https://8.8.8.8/dns-query"}, "queryStrategy": "UseIPv4"},
		"inbounds": []any{obj{"tag": "tun", "port": 0, "protocol": "tun", "settings": obj{"name": name, "mtu": 1500}}},
		"outbounds": []any{
			obj{"tag": "up", "protocol": "socks", "settings": obj{"servers": []any{obj{"address": "127.0.0.1", "port": port}}}},
			obj{"tag": "dns", "protocol": "dns", "settings": obj{"nonIPQuery": "reject"}}},
		"routing": obj{"rules": []any{obj{"type": "field", "inboundTag": []string{"tun"}, "port": 53, "outboundTag": "dns"}}},
	})
	return b
}

func start(config []byte) (*xcore.Instance, error) {
	pb, err := serial.LoadJSONConfig(bytes.NewReader(config))
	if err != nil {
		return nil, err
	}
	inst, err := xcore.New(pb)
	if err != nil {
		return nil, err
	}
	if err := inst.Start(); err != nil {
		_ = inst.Close()
		return nil, err
	}
	return inst, nil
}
