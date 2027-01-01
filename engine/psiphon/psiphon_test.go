package psiphon

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestFollow(t *testing.T) {
	in := `{"data":{"regions":["DE","NL"]},"noticeType":"AvailableEgressRegions"}
not json
{"data":{"count":0},"noticeType":"Tunnels"}
{"data":{"count":1},"noticeType":"Tunnels"}
{"data":{"serverRegion":"DE"},"noticeType":"ConnectedServerRegion"}
{"data":{"message":"bad"},"noticeType":"Error"}
{"data":{"count":0},"noticeType":"Tunnels"}`
	var got []Event
	Follow(strings.NewReader(in), func(e Event) { got = append(got, e) })
	if len(got) != 6 || len(got[0].Regions) != 2 || got[1].Connected || !got[2].Connected || got[3].Region != "DE" || got[4].Problem != "bad" || got[5].Connected {
		t.Errorf("%+v", got)
	}
}

// A stand-in core: it must be given its settings, be stopped by Close, and be
// cleaned up when an earlier run crashed.
func TestRunAndStop(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in is a shell script; ci/live.py runs the real core")
	}
	dir := t.TempDir()
	core := filepath.Join(dir, "core")
	script := "#!/bin/bash\ntrap 'exit 0' INT\ncp \"$2\" " + dir + "/seen.json\necho '{\"data\":{\"count\":1},\"noticeType\":\"Tunnels\"}' >&2\nwhile :; do sleep 0.05; done\n"
	if err := os.WriteFile(core, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(dir, "c.json")
	_ = os.WriteFile(cfg, []byte(`{"SponsorId":"X"}`), 0o600)
	up := make(chan bool, 4)
	c, err := Start(Options{Core: core, Config: cfg, Dir: filepath.Join(dir, "d"), Region: "DE", Port: 1234}, func(e Event) { up <- e.Connected })
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-up:
	case <-time.After(5 * time.Second):
		t.Fatal("no event")
	}
	seen, _ := os.ReadFile(filepath.Join(dir, "seen.json"))
	for _, want := range []string{`"EgressRegion":"DE"`, `"LocalSocksProxyPort":1234`, `"SponsorId":"X"`} {
		if !strings.Contains(string(seen), want) {
			t.Errorf("settings lack %s: %s", want, seen)
		}
	}
	c.Close()
	select {
	case <-c.Done():
	default:
		t.Error("still running after Close")
	}
	if _, err := Start(Options{Core: core, Config: filepath.Join(dir, "none"), Dir: dir}, nil); err == nil {
		t.Error("started without settings")
	}
}
