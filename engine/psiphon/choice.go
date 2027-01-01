package psiphon

import (
	"fmt"
	"strings"

	"macvpn/probe"
)

// Choice is what Shir o Khorshid for Android offers under "More options". Each
// field sets the same things in the core as it does there.
type Choice struct {
	Protocol string   `json:"protocol"`         // auto, cdn, direct, conduit or custom
	Custom   []string `json:"custom,omitempty"` // protocols, for custom
	Edges    string   `json:"edges"`            // CDN addresses and ranges, in any form
	SNI      string   `json:"sni"`              // site names to try with them; none is always tried too
	Beast    bool     `json:"beast"`            // try every protocol on every server
	Workers  int      `json:"workers"`          // attempts at the same time, with Beast
	Conduit  string   `json:"conduit"`          // auto, dedicated or public
	Patient  bool     `json:"patient"`          // longer time limits, for slow networks
}

var cdn = []string{"FRONTED-MEEK-CDN-OSSH", "FRONTED-MEEK-CDN-HTTP-OSSH", "FRONTED-MEEK-CDN-QUIC-OSSH"}

var direct = append([]string{"SSH", "OSSH", "TLS-OSSH", "UNFRONTED-MEEK-OSSH", "UNFRONTED-MEEK-HTTPS-OSSH",
	"UNFRONTED-MEEK-SESSION-TICKET-OSSH", "QUIC-OSSH", "SHADOWSOCKS-OSSH",
	"FRONTED-MEEK-OSSH", "FRONTED-MEEK-HTTP-OSSH", "FRONTED-MEEK-QUIC-OSSH"}, cdn...)

var conduit = []string{"INPROXY-WEBRTC-SSH", "INPROXY-WEBRTC-OSSH", "INPROXY-WEBRTC-TLS-OSSH",
	"INPROXY-WEBRTC-UNFRONTED-MEEK-OSSH", "INPROXY-WEBRTC-UNFRONTED-MEEK-HTTPS-OSSH",
	"INPROXY-WEBRTC-UNFRONTED-MEEK-SESSION-TICKET-OSSH", "INPROXY-WEBRTC-FRONTED-MEEK-OSSH",
	"INPROXY-WEBRTC-FRONTED-MEEK-HTTP-OSSH", "INPROXY-WEBRTC-QUIC-OSSH",
	"INPROXY-WEBRTC-FRONTED-MEEK-QUIC-OSSH", "INPROXY-WEBRTC-SHADOWSOCKS-OSSH"}

func known(p string) bool {
	for _, l := range [][]string{direct, conduit} {
		for _, k := range l {
			if k == p {
				return true
			}
		}
	}
	return false
}

// protocols returns the limits to set; none means that the core decides.
func (c Choice) protocols() []string {
	switch c.Protocol {
	case "cdn":
		return cdn
	case "direct":
		return direct
	case "conduit":
		return conduit
	case "custom":
		var l []string
		for _, p := range c.Custom {
			if known(p) {
				l = append(l, p)
			}
		}
		return l // an empty list acts like auto instead of never connecting
	}
	return nil
}

// UsesCDN tells whether CDN addresses play a part.
func (c Choice) UsesCDN() bool {
	l := c.protocols()
	if l == nil {
		return true
	}
	for _, p := range l {
		if strings.Contains(p, "-CDN-") {
			return true
		}
	}
	return false
}

func (c Choice) relays() (some, all bool) {
	l := c.protocols()
	all = len(l) > 0
	for _, p := range l {
		if strings.HasPrefix(p, "INPROXY-") {
			some = true
		} else {
			all = false
		}
	}
	return
}

// TwoSteps tells whether relays of the community are tried first and public ones
// after a while.
func (c Choice) TwoSteps() bool {
	_, all := c.relays()
	return all && c.Conduit != "dedicated" && c.Conduit != "public"
}

// apply writes c into the core's settings. edges replaces c.Edges, without the
// ones that were found dead. public is the second of the two steps.
func (c Choice) apply(cfg map[string]any, edges []string, public bool) error {
	l := c.protocols()
	if l != nil {
		cfg["LimitTunnelProtocols"] = l
	}
	if c.UsesCDN() {
		names := probe.Names(c.SNI)
		cfg["FrontedMeekDialOverrides"] = overrides(names)
		cfg["FrontedMeekDialOverridesProbability"] = 1.0
		cfg["FrontedMeekCDNScanUseBuiltInSpec"] = true
		if len(edges) > 0 {
			spec := map[string]any{"IPCandidates": edges}
			if len(names) > 0 {
				spec["SNIServerNames"] = names
			}
			cfg["FrontedMeekCDNScanSpec"] = spec
		}
	}
	some, all := c.relays()
	if l != nil && !some {
		cfg["DisableTactics"] = true // they could replace the protocols chosen here
	}
	id, _ := cfg["ConduitPersonalCompartmentID"].(string)
	if all && c.Conduit != "public" && !public {
		if id == "" {
			if c.Conduit == "dedicated" {
				return fmt.Errorf("this copy of the app has no address for the Shir o Khorshid relays. Choose public relays")
			}
		} else {
			cfg["InproxyClientPersonalCompartmentID"] = id
		}
	}
	if c.Beast {
		n := c.Workers
		if n == 0 {
			n = 30
		}
		n = min(max(n, 1), 100)
		cfg["AggressiveEstablishment"] = true
		cfg["ConnectionWorkerPoolSize"], cfg["ConnectionWorkerPoolMaxSize"] = n, n
	}
	if c.Patient {
		cfg["NetworkLatencyMultiplierLambda"] = 0.1
	}
	return nil
}

// overrides are the CDN addresses that the Android app always tries, in its order.
func overrides(names []string) []any {
	type obj = map[string]any
	fastly := obj{"DialAddresses": []string{"pypi.org"}, "SNIServerName": "pypi.org",
		"VerifyServerNames": []string{"www.python.org", "pypi.org", "fastly.com", "www.fastly.com", "developer.fastly.com",
			"githubassets.com", "github.com", "github.io", "githubusercontent.com"}, "ALPNProtocols": []string{"h2", "http/1.1"}, "TLSProfile": "Chrome-83"}
	with := func(base obj, more obj) obj {
		o := obj{}
		for _, m := range []obj{base, more} {
			for k, v := range m {
				o[k] = v
			}
		}
		return o
	}
	out := []any{with(fastly, obj{"OverrideID": "fastly-provider", "MatchFrontingProviderIDRegexes": []string{"(?i)fastly"}}),
		with(fastly, obj{"OverrideID": "fastly-address", "MatchDialAddressRegexes": []string{"(?i)(fastly|pypi|python|github)"}})}
	for i, ip := range []string{"23.215.0.206", "23.215.0.203", "23.212.250.91", "23.212.250.78", "23.12.147.13", "23.12.147.29", "23.73.207.8", "23.73.207.15", "92.123.102.43"} {
		sni := ip
		if len(names) > 0 {
			sni = names[0]
		}
		verify := []string{ip}
		if sni != ip {
			verify = append(verify, sni)
		}
		verify = append(verify, "a248.e.akamai.net", "a.akamaized.net", "a.akamaized-staging.net", "a.akamaihd.net", "a.akamaihd-staging.net", "www.akamai.com")
		out = append(out, obj{"OverrideID": fmt.Sprintf("edge-%d", i+1), "MatchDialAddressRegexes": []string{".*"},
			"DialAddresses": []string{ip}, "SNIServerName": sni, "VerifyServerNames": verify, "ALPNProtocols": []string{"http/1.1"}, "TLSProfile": "Chrome-83"})
	}
	return out
}
