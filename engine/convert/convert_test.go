package convert

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"macvpn/tgproxy"

	xcore "github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/infra/conf/serial"
	_ "github.com/xtls/xray-core/main/distro/all"
	"gopkg.in/yaml.v3"
)

var servers = []Server{
	{Kind: "socks5", Name: "one:1080", Host: "192.0.2.1", Port: 1080},
	{Kind: "socks5", Name: `bad, "name" = [x]`, Host: "proxy.example.com", Port: 443, User: "a b", Pass: `p"w: #1`},
	{Kind: "ss", Name: "one:1080", Host: "172.20.10.2", Port: 8388, Method: "aes-256-gcm", Pass: "secret123"},
}

func TestVPN(t *testing.T) {
	for _, n := range []int{1, 3} {
		for _, f := range Formats {
			if !f.VPN {
				continue
			}
			out, err := VPN(f.ID, servers[:n])
			if err != nil || !strings.HasSuffix(out, "\n") {
				t.Fatal(f.ID, err)
			}
			if d := os.Getenv("OUT"); d != "" { // for the apps' own checkers
				_ = os.WriteFile(d+"/"+strings.Repeat("n", n)+"-"+f.File, []byte(out), 0o600)
			}
			switch f.ID {
			case "xray":
				pb, err := serial.LoadJSONConfig(strings.NewReader(out))
				if err != nil {
					t.Fatal(err)
				}
				i, err := xcore.New(pb)
				if err != nil {
					t.Fatal(err)
				}
				i.Close()
			case "singbox":
				var v map[string]any
				if json.Unmarshal([]byte(out), &v) != nil || len(v["outbounds"].([]any)) != n+2 {
					t.Error(out)
				}
			case "clash":
				var v struct {
					Proxies []map[string]any
					Groups  []struct{ Proxies []string } `yaml:"proxy-groups"`
				}
				if err := yaml.Unmarshal([]byte(out), &v); err != nil || len(v.Proxies) != n || len(v.Groups[0].Proxies) != n {
					t.Fatal(err, out)
				}
				for i, p := range v.Proxies {
					if p["name"] != v.Groups[0].Proxies[i] || p["server"] != servers[i].Host {
						t.Error(p)
					}
				}
				if n == 3 && (v.Proxies[1]["password"] != servers[1].Pass || v.Proxies[2]["name"] != "one:1080 2") {
					t.Error(v.Proxies)
				}
			case "sub":
				b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(out))
				if err != nil || strings.Count(string(b), "\n") != n {
					t.Error(err, string(b))
				}
			case "links":
				for i, l := range strings.Split(strings.TrimSpace(out), "\n") {
					if servers[i].Kind != "socks5" {
						continue
					}
					p, err := tgproxy.ParseLink(l)
					if i == 1 && (err != nil || p.User != "a b" || p.Pass != servers[1].Pass || p.Host != "proxy.example.com") {
						t.Error(p, err)
					}
				}
			}
		}
	}
	if _, err := VPN("clash", nil); err == nil {
		t.Error("nothing was converted")
	}
}

func TestTelegram(t *testing.T) {
	list := tgproxy.Find("tg://proxy?server=a.example.com&port=443&secret=dd000102030405060708090a0b0c0d0e0f\ntg://socks?server=b.example.com&port=1080&user=u&pass=p")
	if len(list) != 2 {
		t.Fatal(list)
	}
	for _, f := range Formats {
		if f.VPN {
			continue
		}
		out, err := Telegram(f.ID, list)
		if err != nil {
			t.Fatal(err)
		}
		if back := tgproxy.Find(out); len(back) != 2 || back[0] != list[0] || back[1] != list[1] {
			t.Errorf("%s: %v\n%s", f.ID, back, out)
		}
	}
}
