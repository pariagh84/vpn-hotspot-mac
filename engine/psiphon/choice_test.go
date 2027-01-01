package psiphon

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestChoice(t *testing.T) {
	for _, c := range []struct {
		name       string
		c          Choice
		edges      []string
		public     bool
		want, lack string
	}{
		{"auto", Choice{Beast: true}, nil, false, `"FrontedMeekCDNScanUseBuiltInSpec":true "AggressiveEstablishment":true "ConnectionWorkerPoolSize":30`, `LimitTunnelProtocols FrontedMeekCDNScanSpec DisableTactics Inproxy`},
		{"cdn", Choice{Protocol: "cdn", SNI: "a.akamaihd.net"}, []string{"1.2.3.4"}, false, `"LimitTunnelProtocols":["FRONTED-MEEK-CDN-OSSH", "IPCandidates":["1.2.3.4"] "SNIServerNames":["a.akamaihd.net"] "DisableTactics":true "SNIServerName":"a.akamaihd.net"`, `Aggressive INPROXY`},
		{"cdn without a name", Choice{Protocol: "cdn"}, []string{"1.2.3.4"}, false, `"IPCandidates":["1.2.3.4"]`, `SNIServerNames`},
		{"relays", Choice{Protocol: "conduit", Patient: true}, []string{"1.2.3.4"}, false, `"InproxyClientPersonalCompartmentID":"id" "INPROXY-WEBRTC-OSSH" "NetworkLatencyMultiplierLambda":0.1`, `CDNScan DisableTactics`},
		{"relays, second step", Choice{Protocol: "conduit"}, nil, true, `INPROXY-WEBRTC-OSSH`, `InproxyClientPersonalCompartmentID`},
		{"mixed", Choice{Protocol: "custom", Custom: []string{"OSSH", "INPROXY-WEBRTC-OSSH", "nonsense"}}, nil, false, `"LimitTunnelProtocols":["OSSH","INPROXY-WEBRTC-OSSH"]`, `InproxyClientPersonalCompartmentID CDNScan DisableTactics`},
		{"nothing ticked", Choice{Protocol: "custom"}, nil, false, `CDNScanUseBuiltIn`, `LimitTunnelProtocols`},
	} {
		cfg := map[string]any{"ConduitPersonalCompartmentID": "id"}
		if err := c.c.apply(cfg, c.edges, c.public); err != nil {
			t.Error(c.name, err)
		}
		b, _ := json.Marshal(cfg)
		s := string(b)
		for _, w := range strings.Fields(c.want) {
			if !strings.Contains(s, w) {
				t.Errorf("%s lacks %s: %s", c.name, w, s)
			}
		}
		for _, w := range strings.Fields(c.lack) {
			if strings.Contains(strings.ReplaceAll(s, `"ConduitPersonalCompartmentID"`, ""), w) {
				t.Errorf("%s has %s", c.name, w)
			}
		}
	}
	if (Choice{Protocol: "conduit", Conduit: "dedicated"}).apply(map[string]any{}, nil, false) == nil {
		t.Error("dedicated relays without an address")
	}
}

func TestFollowScan(t *testing.T) {
	var got []Event
	Follow(strings.NewReader(`{"data":{"message":"cdn fronting scan progress (attempts: 51, working: 0)"},"noticeType":"Info"}
{"data":{"message":"cdn fronting scan found (ip: x, sni: y)"},"noticeType":"Info"}
{"data":{"message":"something else"},"noticeType":"Info"}`), func(e Event) { got = append(got, e) })
	if len(got) != 2 || got[0].Tried != 51 || !got[1].Found {
		t.Errorf("%+v", got)
	}
}
