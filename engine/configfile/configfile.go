// Package configfile reads the files that HTTP Injector (.ehi) and HA Tunnel
// Plus (.hat) export.
//
// It connects with what is inside but never shows it, and it refuses files that
// have expired or are locked to one device, network or password, as the person
// who made the file intended.
package configfile

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"macvpn/inject"
)

var (
	ErrNotConfig = errors.New("this is not a file from HTTP Injector or HA Tunnel Plus, or it is damaged")
	ErrDamaged   = errors.New("this file is damaged. Ask the sender for a new copy")
	ErrPassword  = errors.New("this file is protected with a password or is damaged, so it cannot be opened here")
)

func text(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case json.Number:
		return v.String()
	case nil:
		return ""
	}
	return fmt.Sprint(v)
}

func readable(b []byte) bool {
	if !utf8.Valid(b) {
		return false
	}
	bad := 0
	for _, c := range b {
		if c < 32 && c != '\t' && c != '\n' && c != '\r' {
			bad++
		}
	}
	return bad*20 <= len(b)
}

// given reports whether a setting was filled in. The app writes 0, false or an
// empty text when it was not.
func given(v any) bool {
	switch v := v.(type) {
	case nil:
		return false
	case bool:
		return v
	case string:
		return v != ""
	case json.Number:
		f, err := v.Float64()
		return err != nil || f != 0
	}
	return true
}

var now = time.Now

func expiry(m map[string]any) time.Time {
	if n, _ := strconv.ParseInt(text(m["configExpiryTimestamp"]), 10, 64); n > 0 {
		return time.UnixMilli(n)
	}
	return time.Time{}
}

func checkLocks(m map[string]any) error {
	if at := expiry(m); !at.IsZero() && now().After(at) {
		return fmt.Errorf("this file expired on %s. Ask the sender for a new one", at.Format("2 January 2006"))
	}
	if given(m["configHwid"]) {
		return errors.New("the sender locked this file to one phone, so it cannot be used on a Mac")
	}
	if given(m["configLockMobileOperatorId"]) {
		return errors.New("the sender locked this file to one mobile network, so it cannot be used on a Mac")
	}
	return nil
}

// File is a file that can be connected with. Only Info may be shown.
type File struct {
	Info
	Inject   *inject.Config // an SSH server, or
	Outbound []byte         // an Xray server
}

// Info is what may be shown about a file.
type Info struct {
	App     string `json:"app"`
	Kind    string `json:"kind"`              // SSH, VLESS, VMess, Trojan or Shadowsocks
	Note    string `json:"note,omitempty"`    // the sender's message
	Expires int64  `json:"expires,omitempty"` // Unix seconds
}

// Load reads a file from disk.
func Load(path string) (*File, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, errors.New("the file is no longer there. Add it again")
	}
	if st.IsDir() || st.Size() > 8<<20 {
		return nil, ErrNotConfig
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, errors.New("the file could not be read")
	}
	return Open(path, b)
}

// Open reads the contents of a file called name.
func Open(name string, data []byte) (*File, error) {
	if len(data) == 0 {
		return nil, errors.New("this file is empty")
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".ehi":
		m, err := decodeEHI(data)
		if err != nil {
			return nil, err
		}
		if err := checkLocks(m); err != nil {
			return nil, err
		}
		f, err := fromEHI(m)
		if err != nil {
			return nil, err
		}
		f.App, f.Note = "HTTP Injector", plain(text(m["configMessage"]))
		if at := expiry(m); !at.IsZero() {
			f.Expires = at.Unix()
		}
		return f, nil
	case ".hat", ".ha":
		b, err := decodeHAT(data)
		if err != nil {
			return nil, err
		}
		f, err := fromHAT(b)
		if err != nil {
			return nil, err
		}
		f.App = "HA Tunnel Plus"
		return f, nil
	}
	return nil, errors.New("open a file that ends in .ehi or .hat")
}

var tags = regexp.MustCompile(`<[^>]*>`)

// plain turns the sender's message, which may be HTML, into short plain text.
func plain(s string) string {
	s = regexp.MustCompile(`(?i)<br\s*/?>|</p>|</div>`).ReplaceAllString(s, "\n")
	s = strings.TrimSpace(html.UnescapeString(tags.ReplaceAllString(s, "")))
	if r := []rune(s); len(r) > 600 {
		s = string(r[:600]) + "…"
	}
	return s
}
