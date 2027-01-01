package configfile

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/chacha20poly1305"
)

// The writers below make files from scratch, so that the tests need no one
// else's. They follow the published description of the formats.

func pad(b []byte) []byte {
	n := 16 - len(b)%16
	return append(bytes.Clone(b), bytes.Repeat([]byte{byte(n)}, n)...)
}

func seal(key, iv, b []byte) []byte {
	c, _ := aes.NewCipher(key)
	b = pad(b)
	cipher.NewCBCEncrypter(c, iv).CryptBlocks(b, b)
	return b
}

func xxteaSeal(b, key []byte) []byte {
	n := (len(b)+3)/4 + 1
	v := make([]uint32, n)
	full := append(bytes.Clone(b), 0, 0, 0)
	for i := range n - 1 {
		v[i] = binary.LittleEndian.Uint32(full[i*4:])
	}
	v[n-1] = uint32(len(b))
	var k [4]uint32
	for i := range k {
		k[i] = binary.LittleEndian.Uint32(key[i*4:])
	}
	z, sum := v[n-1], uint32(0)
	for range 6 + 52/n {
		sum += 0x9E3779B9
		e := sum >> 2 & 3
		for p := range n {
			y := v[(p+1)%n]
			v[p] += ((z>>5 ^ y<<2) + (y>>3 ^ z<<4)) ^ ((sum ^ y) + (k[uint32(p)&3^e] ^ z))
			z = v[p]
		}
	}
	out := make([]byte, 4*n)
	for i, w := range v {
		binary.LittleEndian.PutUint32(out[i*4:], w)
	}
	return out
}

func scramble(s, key string) string {
	b := []byte(s)
	for i := range b {
		b[i] ^= key[i%len(key)]
	}
	r := []byte(ehiBase64.EncodeToString([]byte(hex.EncodeToString(b))))
	for i, j := 0, len(r)-1; i < j; i, j = i+1, j-1 {
		r[i], r[j] = r[j], r[i]
	}
	return string(r)
}

func message(s string) string {
	r := []rune(s)
	for i := range r {
		r[i] ^= rune("EHIMSG"[i%6])
	}
	return base64.StdEncoding.EncodeToString([]byte(string(r)))
}

const salt = "s4ltS4lt"

// ehi writes a file. With sealed, its contents are protected and outer holds the
// settings that stay outside.
func ehi(t *testing.T, fields, outer map[string]any, sealed bool) []byte {
	t.Helper()
	inner := map[string]any{}
	for k, v := range fields {
		if s, ok := v.(string); ok && k == "configMessage" {
			v = message(s)
		} else if ok && s != "" {
			v = scramble(s, salt)
		}
		inner[k] = v
	}
	m, iv := map[string]any{"configSalt": salt}, ehiOpen[1]
	for k, v := range outer {
		m[k] = v
	}
	if !sealed {
		for k, v := range inner {
			m[k] = v
		}
	} else {
		iv = ehiSealed[2]
		secret := ""
		for _, k := range []string{"configAesKey", "configIdentifier", "configSalt", "configTimestamp", "configExpiryTimestamp", "lockModes", "lockModesHash", "configHwid"} {
			if v, ok := m[k]; ok {
				b, _ := json.Marshal(v)
				secret += strings.Trim(string(b), `"`)
			} else if strings.HasSuffix(k, "Timestamp") {
				secret += "0"
			}
		}
		sum := sha256.Sum256([]byte(secret))
		head := make([]byte, 50)
		rand.Read(head)
		binary.LittleEndian.PutUint32(head[1:], 1)
		binary.LittleEndian.PutUint32(head[5:], 1024)
		head[9] = 1
		a, _ := chacha20poly1305.NewX(argon2.IDKey(sum[:], head[10:26], 1, 1024, 1, 32))
		body, _ := json.Marshal(inner)
		m["configData"] = scramble(base64.StdEncoding.EncodeToString(append(head, a.Seal(nil, head[26:50], body, head[:26])...)), salt)
	}
	body, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	iv2 := make([]byte, 16)
	rand.Read(iv2)
	b64 := base64.StdEncoding.EncodeToString
	layer := seal(ehiKey1, unhex(iv), []byte(b64(iv2)+":x:"+b64(seal(ehiKey2, iv2, xxteaSeal(body, ehiXXTEA)))))
	var out bytes.Buffer
	for _, s := range []string{"ehi", "6.5.0"} {
		binary.Write(&out, binary.BigEndian, uint16(len(s)))
		out.WriteString(s)
		out.Write(make([]byte, 8))
	}
	binary.Write(&out, binary.BigEndian, uint32(len(layer)))
	out.Write(make([]byte, 8))
	out.Write(layer)
	return out.Bytes()
}

func hat(s string) []byte {
	sum := sha1.Sum([]byte(hatKey))
	c, _ := aes.NewCipher(sum[:16])
	b := pad([]byte(s))
	for i := 0; i < len(b); i += 16 {
		c.Encrypt(b[i:], b[i:])
	}
	return []byte(base64.StdEncoding.EncodeToString(b) + "\n")
}

var sshFields = map[string]any{"sshHost": "ssh.example.com", "sshPort": "443", "sshUsername": "me", "sshPassword": "secret",
	"payload": "GET / HTTP/1.1[crlf][crlf]", "remoteProxy": "front.example.com", "remoteProxyPort": 8080, "sniHostname": "www.example.com", "configMessage": "<b>Free</b> سلام<br>Join &amp; enjoy"}

func TestSSH(t *testing.T) {
	later := time.Now().Add(time.Hour)
	for name, sealed := range map[string]bool{"open": false, "protected": true} {
		t.Run(name, func(t *testing.T) {
			f, err := Open("A.EHI", ehi(t, sshFields, map[string]any{"configExpiryTimestamp": later.UnixMilli(), "configTimestamp": 123, "lockModes": "abc", "configIdentifier": "id"}, sealed))
			if err != nil {
				t.Fatal(err)
			}
			c := f.Inject
			if c == nil || c.Host != "ssh.example.com" || c.Port != 443 || c.User != "me" || c.Password != "secret" || c.Proxy != "front.example.com:8080" || !c.TLS || c.SNI != "www.example.com" || c.Payload != sshFields["payload"] {
				t.Fatalf("%+v", c)
			}
			if f.App != "HTTP Injector" || f.Kind != "SSH" || f.Note != "Free سلام\nJoin & enjoy" || f.Expires != later.Unix() {
				t.Fatalf("%+v", f.Info)
			}
		})
	}
}

func TestInfoHidesTheServer(t *testing.T) {
	f, err := Open("a.ehi", ehi(t, sshFields, nil, true))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(f.Info)
	for _, s := range []string{"example.com", "secret", "me\""} {
		if strings.Contains(string(b), s) {
			t.Errorf("%q is in %s", s, b)
		}
	}
}

func TestLocksAreKept(t *testing.T) {
	for want, outer := range map[string]map[string]any{
		"expired":        {"configExpiryTimestamp": time.Now().Add(-time.Hour).UnixMilli()},
		"one phone":      {"configHwid": "abcdef"},
		"mobile network": {"configLockMobileOperatorId": "43211"},
	} {
		for _, sealed := range []bool{false, true} {
			if _, err := Open("a.ehi", ehi(t, sshFields, outer, sealed)); err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("%s: %v", want, err)
			}
		}
	}
	fields := map[string]any{"configHwid": "abcdef"}
	for k, v := range sshFields {
		fields[k] = v
	}
	if _, err := Open("a.ehi", ehi(t, fields, nil, true)); err == nil {
		t.Error("a lock inside the protected part was ignored")
	}
	if _, err := Open("a.ehi", ehi(t, sshFields, map[string]any{"configHwid": "", "configLockMobileOperatorId": 0, "configExpiryTimestamp": 0}, true)); err != nil {
		t.Errorf("empty locks: %v", err)
	}
}

func TestXrayFields(t *testing.T) {
	f, err := Open("a.ehi", ehi(t, map[string]any{"v2rProtocol": "vless", "v2rHost": "1.2.3.4", "v2rPort": "443", "v2rUserId": "00000000-0000-0000-0000-000000000000",
		"v2rNetwork": "ws", "v2rHttpHost": "a.example.com", "v2rHttpPath": "/x", "v2rTleSecurityType": "tls", "v2rTlsAllowInsecure": true}, nil, true))
	if err != nil {
		t.Fatal(err)
	}
	s := string(f.Outbound)
	for _, w := range []string{`"address":"1.2.3.4"`, `"serverName":"a.example.com"`, `"path":"/x"`, `"protocol":"vless"`} {
		if !strings.Contains(s, w) {
			t.Errorf("no %s in %s", w, s)
		}
	}
	if f.Kind != "VLESS" || strings.Contains(s, "allowInsecure") {
		t.Error(f.Kind, s)
	}
}

func TestHAT(t *testing.T) {
	full := `{"log":{"access":"/tmp/x"},"inbounds":[{"port":1}],"outbounds":[{"protocol":"freedom","settings":{}},{"protocol":"trojan","tag":"p","settings":{"servers":[{"address":"h.example.com","port":443,"password":"p"}]},"streamSettings":{"security":"tls","sockopt":{"mark":1},"tlsSettings":{"allowInsecure":true,"certificates":[{"certificateFile":"/etc/x"}]}}}]}`
	for name, body := range map[string]string{"settings": full, "nested": `{"config":` + full + `}`, "as text": `{"v2ray":` + string(mustJSON(full)) + `}`, "link": "trojan://p@h.example.com:443?security=tls#x"} {
		f, err := Open("a.hat", hat(body))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		s := string(f.Outbound)
		if f.Kind != "Trojan" || f.App != "HA Tunnel Plus" || !strings.Contains(s, "h.example.com") {
			t.Errorf("%s: %+v %s", name, f.Info, s)
		}
		for _, bad := range []string{"/etc/x", "sockopt", "allowInsecure", "/tmp/x"} {
			if strings.Contains(s, bad) {
				t.Errorf("%s: %s was kept", name, bad)
			}
		}
	}
	if _, err := Open("a.hat", hat(`{"profilev5":{"a":1}}`)); err != errNewHAT {
		t.Error(err)
	}
}

func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }

func TestBadFiles(t *testing.T) {
	good := ehi(t, sshFields, nil, true)
	h := hat(`{"a":"some text that is long enough"}`)
	for name, b := range map[string][]byte{"a.ehi": []byte("hello"), "b.ehi": nil, "c.ehi": good[:len(good)/2], "d.hat": []byte("not base64!"), "e.hat": h[:24], "f.txt": good, "g.ehi": bytes.Repeat([]byte{255}, 4000), "h.hat": []byte(base64.StdEncoding.EncodeToString(make([]byte, 64)))} {
		if _, err := Open(name, b); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	for i := 40; i < len(good); i += 7 { // damage must never crash the reader
		b := bytes.Clone(good)
		b[i] ^= 0x41
		Open("x.ehi", b)
	}
	old := bytes.Replace(good, []byte("6.5.0"), []byte("5.0.7"), 1)
	old[60] ^= 1
	if _, err := Open("x.ehi", old); err == nil || !strings.Contains(err.Error(), "5.0.7") {
		t.Error(err)
	}
}

func FuzzOpen(f *testing.F) {
	f.Add(true, []byte("\x00\x03ehi12345678\x00\x01212345678\x00\x00\x00\x1012345678"))
	f.Fuzz(func(t *testing.T, e bool, b []byte) { Open(map[bool]string{true: "a.ehi", false: "a.hat"}[e], b) })
}
