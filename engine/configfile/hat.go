package configfile

import (
	"crypto/aes"
	"crypto/sha1"
	"encoding/base64"
	"strings"
)

// hatKey is the fixed value every copy of HA Tunnel Plus uses to write .hat
// files, as published by tunnelcodec (Apache-2.0).
const hatKey = "8515D40BD04D8C97"

// decodeHAT returns the text in a .hat file.
func decodeHAT(data []byte) ([]byte, error) {
	s := strings.NewReplacer("-", "+", "_", "/", "=", "").Replace(strings.Join(strings.Fields(string(data)), ""))
	b, err := base64.RawStdEncoding.DecodeString(s)
	if err != nil || len(b) == 0 || len(b)%aes.BlockSize != 0 {
		return nil, ErrNotConfig
	}
	sum := sha1.Sum([]byte(hatKey))
	c, err := aes.NewCipher(sum[:aes.BlockSize])
	if err != nil {
		return nil, err
	}
	for i := 0; i < len(b); i += aes.BlockSize { // the app uses ECB
		c.Decrypt(b[i:], b[i:])
	}
	if b = unpad(b); len(b) == 0 || !readable(b) {
		return nil, ErrPassword
	}
	return b, nil
}
