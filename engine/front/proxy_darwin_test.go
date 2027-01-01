package front

import (
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	p := "<dictionary> {\n  SOCKSEnable : 1\n  SOCKSPort : 10808\n  SOCKSProxy : 127.0.0.1\n}"
	if parseProxy(p) != 10808 || parseProxy(strings.Replace(p, "127.0.0.1", "10.0.0.9", 1)) != 0 || parseProxy(strings.Replace(p, "Enable : 1", "Enable : 0", 1)) != 0 {
		t.Error("proxy")
	}
}
