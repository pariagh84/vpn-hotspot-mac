package tgproxy

import (
	"encoding/json"
	"fmt"
	"strings"
)

// findJSON collects proxies from lists such as
// [{"server":"…","port":443,"secret":"…"}], however deep they are.
func findJSON(text string, add func(Proxy, error)) {
	text = strings.TrimSpace(text)
	if text == "" || text[0] != '[' && text[0] != '{' {
		return
	}
	d := json.NewDecoder(strings.NewReader(text))
	d.UseNumber()
	var v any
	if d.Decode(&v) != nil {
		return
	}
	var walk func(v any, depth int)
	walk = func(v any, depth int) {
		if depth > 8 {
			return
		}
		switch v := v.(type) {
		case []any:
			for _, e := range v {
				walk(e, depth+1)
			}
		case map[string]any:
			get := func(names ...string) string {
				for _, n := range names {
					switch s := v[n].(type) {
					case string, json.Number:
						return fmt.Sprint(s)
					}
				}
				return ""
			}
			host, port := get("server", "host", "ip"), get("port")
			if host != "" && port != "" {
				if s := get("secret"); s != "" {
					add(build(MTProto, host, port, s, "", ""))
				} else if k := strings.ToLower(get("type", "protocol")); k == "" || strings.HasPrefix(k, "socks5") {
					add(build(SOCKS5, host, port, "", get("user", "username"), get("pass", "password")))
				}
			}
			for _, e := range v {
				walk(e, depth+1)
			}
		}
	}
	walk(v, 0)
}
