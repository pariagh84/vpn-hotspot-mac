package tgproxy

import (
	"encoding/base64"
	"encoding/hex"
	"strings"
	"testing"
)

const key = "00112233445566778899aabbccddeeff"

var ee = "ee" + key + hex.EncodeToString([]byte("www.example.com"))

func TestLinks(t *testing.T) {
	raw, _ := hex.DecodeString(ee)
	b64 := base64.RawURLEncoding.EncodeToString(raw)
	for in, want := range map[string]Proxy{
		"tg://proxy?server=a.example.com&port=443&secret=" + key:                     {Kind: MTProto, Host: "a.example.com", Port: 443, Secret: key},
		"https://t.me/proxy?server=1.2.3.4&amp;port=443&amp;secret=dd" + key:         {Kind: MTProto, Host: "1.2.3.4", Port: 443, Secret: "dd" + key},
		"tg://proxy?server=Example.COM.&port=8443&secret=" + b64:                     {Kind: MTProto, Host: "example.com", Port: 8443, Secret: ee},
		"https://telegram.me/socks?server=1.2.3.4&port=1080":                         {Kind: SOCKS5, Host: "1.2.3.4", Port: 1080},
		"tg://socks?server=1.2.3.4&port=1080&user=a%20b&pass=c%26d":                  {Kind: SOCKS5, Host: "1.2.3.4", Port: 1080, User: "a b", Pass: "c&d"},
		"socks5://u:p@1.2.3.4:1080":                                                  {Kind: SOCKS5, Host: "1.2.3.4", Port: 1080, User: "u", Pass: "p"},
		"socks://" + base64.StdEncoding.EncodeToString([]byte("u:p")) + "@1.2.3.4:1": {Kind: SOCKS5, Host: "1.2.3.4", Port: 1, User: "u", Pass: "p"},
	} {
		p, err := ParseLink(in)
		if err != nil || p != want {
			t.Errorf("%s:\n got %+v, %v", in, p, err)
			continue
		}
		for _, l := range []string{p.Link(), p.WebLink()} {
			if q, err := ParseLink(l); err != nil || q != p {
				t.Errorf("%s does not come back: %+v, %v", l, q, err)
			}
		}
	}
	for _, in := range []string{"", "tg://resolve?domain=x", "https://evil.example/proxy?server=a.b&port=1&secret=" + key,
		"tg://proxy?server=a.example.com&port=443&secret=12", "tg://proxy?server=a.example.com&port=0&secret=" + key,
		"tg://proxy?server=127.0.0.1&port=443&secret=" + key, "tg://socks?server=192.168.1.1&port=1", "tg://proxy?server=a_b&port=443&secret=" + key,
		"tg://proxy?server=a.example.com&port=443&secret=ee" + key} {
		if p, err := ParseLink(in); err == nil {
			t.Errorf("%q was accepted: %+v", in, p)
		}
	}
}

func TestFind(t *testing.T) {
	text := `<a href="https://t.me/proxy?server=a.example.com&amp;port=443&amp;secret=` + key + `">Connect</a> and
		again tg://proxy?server=a.example.com&port=443&secret=` + strings.ToUpper(key) + `
[link](t.me/socks?server=5.6.7.8&port=1080), **tg://proxy?server=b.example.com&port=80&secret=dd` + key + `**
9.9.9.9:1081
9.9.9.8:1081:user:pass
c.example.com:443:` + ee + `
Server: d.example.com
Port: 443
Secret: ` + key + `
server: 8.8.4.4
port: 99
just text with 12:30 in it
12:30
300.1.1.1:80
`
	var got []string
	for _, p := range Find(text) {
		got = append(got, p.Kind+" "+p.Addr()+" "+p.User)
	}
	want := "mtproto a.example.com:443 ,socks5 5.6.7.8:1080 ,mtproto b.example.com:80 ,socks5 9.9.9.9:1081 ,socks5 9.9.9.8:1081 user,mtproto c.example.com:443 ,mtproto d.example.com:443 ,socks5 8.8.4.4:99 "
	if s := strings.Join(got, ","); s != want {
		t.Errorf("got  %s\nwant %s", s, want)
	}
}

func TestFindJSON(t *testing.T) {
	l := Find(`{"list":[{"server":"a.example.com","port":443,"secret":"` + key + `"},{"ip":"5.6.7.8","port":"1080","protocol":"socks5"},{"ip":"5.6.7.9","port":80,"protocol":"http"}]}`)
	if len(l) != 2 || l[0].Kind != MTProto || l[1].Addr() != "5.6.7.8:1080" {
		t.Errorf("%+v", l)
	}
}

func TestMasked(t *testing.T) {
	if d := (Proxy{Kind: MTProto, Secret: ee}).Masked(); d != "www.example.com" {
		t.Error(d)
	}
}

func FuzzFind(f *testing.F) {
	f.Add("tg://proxy?server=a.example.com&port=443&secret=" + key)
	f.Add("1.2.3.4:5:u:p\nserver: x.yz\nport: 1")
	f.Fuzz(func(t *testing.T, s string) {
		for _, p := range Find(s) {
			if q, err := ParseLink(p.Link()); err != nil || q != p {
				t.Errorf("%+v came back as %+v, %v", p, q, err)
			}
		}
	})
}
