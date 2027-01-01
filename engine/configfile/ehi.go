package configfile

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strings"
	"unicode/utf16"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/chacha20poly1305"
)

// The fixed values every copy of HTTP Injector uses to write .ehi files, as
// published by tunnelcodec (Apache-2.0) and multi-vpn-decryptor-rs (MIT).
var (
	ehiKey1   = unhex("7e1210f7aab956f7a668bda6e57feddb7f84ad840aef8d27b1b969959be3ab6c")
	ehiKey2   = unhex("b2bc617c32d8b9eb1943a5ffa8051eea")
	ehiXXTEA  = []byte("null=V5kU5+FFrY\x00")
	ehiOpen   = []string{"221d572349555f1d112133236b1f4a3f", "5543494c53443e3f4a6a4539384e776a", "374c2541575e4d531a3c327b75431e5f"}
	ehiSealed = []string{"2c5d1147bbad422b3b334d4d235f1a53", "522b01433a5e8b2fc7549e1ad368e541", "337a1035aaedf3458ca167e92d74b839"}
	ehiBase64 = base64.NewEncoding("RkLC2QaVMPYgGJW/A4f7qzDb9e+t6Hr0Zp8OlNyjuxKcTw1o5EIimhBn3UvdSFXs").WithPadding(base64.NoPadding)
	version   = regexp.MustCompile(`^[0-9]+(\.[0-9]+)*$`)
)

func unhex(s string) []byte {
	b, err := hex.DecodeString(s)
	if err != nil {
		panic(err)
	}
	return b
}

// decodeEHI returns the settings in an .ehi file.
func decodeEHI(data []byte) (map[string]any, error) {
	payload, ver, err := ehiContainer(data)
	if err != nil {
		return nil, ErrNotConfig
	}
	for i, iv := range append(append([]string{}, ehiOpen...), ehiSealed...) {
		outer := ehiOuter(payload, unhex(iv))
		if outer == nil {
			continue
		}
		salt := text(outer["configSalt"])
		if salt == "" {
			salt = "EVZJNI"
		}
		if err := checkLocks(outer); err != nil {
			return nil, err
		}
		inner := outer
		if i >= len(ehiOpen) {
			if inner, err = ehiUnseal(outer, salt); err != nil {
				return nil, err
			}
		}
		out := ehiFields(inner, salt)
		for k, v := range outer { // expiry and locks sit outside the sealed part
			if _, ok := out[k]; !ok {
				out[k] = v
			}
		}
		return out, nil
	}
	if ver != "" {
		return nil, fmt.Errorf("this file was made with HTTP Injector %s, which this app cannot read. Ask the sender to export it again with a current version", ver)
	}
	return nil, ErrNotConfig
}

// ehiContainer takes the encrypted part out of the Java-style wrapper.
func ehiContainer(data []byte) (payload []byte, ver string, err error) {
	r := bytes.NewReader(data)
	for i := range 2 {
		var n uint16
		if err := binary.Read(r, binary.BigEndian, &n); err != nil {
			return nil, "", err
		}
		s := make([]byte, n)
		if _, err := io.ReadFull(r, s); err != nil {
			return nil, "", err
		}
		if i == 1 && version.Match(s) {
			ver = string(s)
		}
		if _, err := r.Seek(8, io.SeekCurrent); err != nil {
			return nil, "", err
		}
	}
	var n uint32
	if err := binary.Read(r, binary.BigEndian, &n); err != nil {
		return nil, "", err
	}
	if _, err := r.Seek(8, io.SeekCurrent); err != nil {
		return nil, "", err
	}
	if int64(n) > int64(r.Len()) || n == 0 {
		return nil, "", io.ErrUnexpectedEOF
	}
	payload = make([]byte, n)
	_, err = io.ReadFull(r, payload)
	return payload, ver, err
}

func cbc(key, iv, data []byte) []byte {
	if len(data) == 0 || len(data)%aes.BlockSize != 0 || len(iv) != aes.BlockSize {
		return nil
	}
	b, err := aes.NewCipher(key)
	if err != nil {
		return nil
	}
	out := make([]byte, len(data))
	cipher.NewCBCDecrypter(b, iv).CryptBlocks(out, data)
	return unpad(out)
}

// unpad strips PKCS#7 padding and returns nil when there is none.
func unpad(b []byte) []byte {
	if len(b) == 0 {
		return nil
	}
	n := int(b[len(b)-1])
	if n < 1 || n > aes.BlockSize || n > len(b) || !bytes.Equal(b[len(b)-n:], bytes.Repeat([]byte{byte(n)}, n)) {
		return nil
	}
	return b[:len(b)-n]
}

func ehiOuter(payload, iv []byte) map[string]any {
	parts := strings.Split(string(cbc(ehiKey1, iv, payload)), ":")
	if len(parts) < 3 {
		return nil
	}
	iv2, err1 := base64.StdEncoding.DecodeString(parts[0])
	body, err2 := base64.StdEncoding.DecodeString(parts[2])
	if err1 != nil || err2 != nil {
		return nil
	}
	raw := xxtea(cbc(ehiKey2, iv2, body), ehiXXTEA)
	start := bytes.IndexByte(raw, '{')
	if start < 0 {
		return nil
	}
	return object(raw[start:])
}

// object reads one JSON object and ignores what follows it.
func object(b []byte) map[string]any {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var m map[string]any
	if d.Decode(&m) != nil {
		return nil
	}
	return m
}

func xxtea(data, key []byte) []byte {
	if len(data) < 8 {
		return nil
	}
	for len(data)%4 != 0 {
		data = append(data, 0)
	}
	var k [4]uint32
	for i := range k {
		k[i] = binary.LittleEndian.Uint32(key[i*4:])
	}
	n := len(data) / 4
	v := make([]uint32, n)
	for i := range v {
		v[i] = binary.LittleEndian.Uint32(data[i*4:])
	}
	const delta = 0x9E3779B9
	y := v[0]
	for sum := uint32(6+52/n) * delta; sum != 0; sum -= delta {
		e := sum >> 2 & 3
		for p := n - 1; p >= 0; p-- {
			z := v[(p+n-1)%n]
			v[p] -= ((z>>5 ^ y<<2) + (y>>3 ^ z<<4)) ^ ((sum ^ y) + (k[uint32(p)&3^e] ^ z))
			y = v[p]
		}
	}
	out := make([]byte, 4*n)
	for i, w := range v {
		binary.LittleEndian.PutUint32(out[i*4:], w)
	}
	if l := v[n-1]; l > 0 && int64(l) <= int64(len(out)) {
		return out[:l]
	}
	return bytes.TrimRight(out, "\x00")
}

// ehiUnseal opens the sealed part that files with protected contents have.
func ehiUnseal(outer map[string]any, salt string) (map[string]any, error) {
	plain, ok := ehiText(text(outer["configData"]), salt)
	raw, err := base64.StdEncoding.DecodeString(plain)
	if !ok || err != nil || len(raw) <= 50+chacha20poly1305.Overhead {
		return nil, ErrDamaged
	}
	passes, memory, lanes := binary.LittleEndian.Uint32(raw[1:]), binary.LittleEndian.Uint32(raw[5:]), raw[9]
	// These come from the file, so a hostile one could ask for hours of work.
	if passes < 1 || passes > 10 || memory < 8 || memory > 256<<10 || lanes < 1 || lanes > 8 {
		return nil, ErrDamaged
	}
	secret := sha256.New()
	for _, f := range []string{"configAesKey", "configIdentifier", "configSalt", "configTimestamp", "configExpiryTimestamp", "lockModes", "lockModesHash", "configHwid", "configLockMobileOperatorId"} {
		v, present := outer[f]
		switch {
		case !strings.HasSuffix(f, "Timestamp"):
			if given(v) {
				io.WriteString(secret, text(v))
			}
		case !present:
			io.WriteString(secret, "0")
		default:
			io.WriteString(secret, text(v))
		}
	}
	aead, err := chacha20poly1305.NewX(argon2.IDKey(secret.Sum(nil), raw[10:26], passes, memory, lanes, 32))
	if err != nil {
		return nil, err
	}
	body, err := aead.Open(nil, raw[26:50], raw[50:], raw[:26])
	if err != nil {
		return nil, ErrPassword
	}
	m := object(body)
	if m == nil {
		return nil, ErrDamaged
	}
	return m, nil
}

// ehiFields decodes the values, which are scrambled one by one.
func ehiFields(m map[string]any, salt string) map[string]any {
	out := map[string]any{}
	for k, v := range m {
		s, ok := v.(string)
		switch {
		case !ok || strings.TrimSpace(s) == "":
			out[k] = v
		case k == "configMessage":
			out[k] = ehiMessage(s)
		default:
			if d, ok := ehiText(s, salt); ok {
				out[k] = d
			} else if k == "overwriteServerData" || k == "lockModes" {
				out[k] = s
			}
		}
	}
	return out
}

func ehiText(s, key string) (string, bool) {
	r := []byte(strings.NewReplacer("?", "", "=", "").Replace(s))
	for i, j := 0, len(r)-1; i < j; i, j = i+1, j-1 {
		r[i], r[j] = r[j], r[i]
	}
	h, err := ehiBase64.DecodeString(string(r))
	if err != nil || len(h) == 0 {
		return "", false
	}
	if len(h)%2 == 1 {
		h = append([]byte("0"), h...)
	}
	b, err := hex.DecodeString(string(h))
	if err != nil {
		return "", false
	}
	var out []byte
	for i, c := range b {
		if c ^= key[i%len(key)]; c != 0 {
			out = append(out, c)
		}
	}
	return string(out), readable(out)
}

func ehiMessage(s string) string {
	b, err := base64.StdEncoding.DecodeString(s + strings.Repeat("=", (4-len(s)%4)%4))
	if err != nil {
		return ""
	}
	u := utf16.Encode([]rune(string(b)))
	for i := range u {
		u[i] ^= uint16("EHIMSG"[i%6])
	}
	return string(utf16.Decode(u))
}
