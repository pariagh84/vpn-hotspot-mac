package spoof

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"strings"
	"testing"
)

const link = "vless://11111111-1111-1111-1111-111111111111@cdn.example.com:443?type=ws&security=tls&path=%2Fa&host=cdn.example.com#Mine"

func TestPrepare(t *testing.T) {
	lookup = func(_ context.Context, h string) ([]netip.Addr, error) {
		switch h {
		case "cdn.example.com":
			return []netip.Addr{netip.MustParseAddr("104.18.4.130")}, nil
		case "poisoned.example.com":
			return []netip.Addr{netip.MustParseAddr("10.10.34.35")}, nil
		}
		return nil, errors.New("no such host")
	}
	p, err := Prepare(context.Background(), Config{Link: link, SNI: "www.allowed.com"}, 4044)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(p.Helper), `"connect":"104.18.4.130:443"`) || !strings.Contains(string(p.Helper), `"listen":"127.0.0.1:4044"`) || !strings.Contains(string(p.Helper), `"fake_sni":"www.allowed.com"`) {
		t.Errorf("helper %s", p.Helper)
	}
	var ob struct {
		Settings struct {
			Vnext []struct {
				Address string
				Port    int
			}
		}
		StreamSettings struct{ TLSSettings struct{ ServerName string } }
	}
	if err := json.Unmarshal(p.Outbound, &ob); err != nil {
		t.Fatal(err)
	}
	if v := ob.Settings.Vnext[0]; v.Address != "127.0.0.1" || v.Port != 4044 || ob.StreamSettings.TLSSettings.ServerName != "cdn.example.com" {
		t.Errorf("outbound %s", p.Outbound)
	}
	for name, c := range map[string]Config{
		"bad site":      {Link: link, SNI: `a"; rm -rf /`},
		"bad link":      {Link: "nope", SNI: "www.allowed.com"},
		"no TLS":        {Link: strings.Replace(link, "security=tls", "security=none", 1), SNI: "www.allowed.com"},
		"poisoned name": {Link: strings.Replace(link, "@cdn", "@poisoned", 1), SNI: "www.allowed.com"},
		"unknown name":  {Link: strings.Replace(link, "@cdn", "@gone", 1), SNI: "www.allowed.com"},
		"bad IP":        {Link: link, SNI: "www.allowed.com", IP: "one.two"},
	} {
		if _, err := Prepare(context.Background(), c, 4044); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}
