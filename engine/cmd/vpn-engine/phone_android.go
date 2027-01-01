package main

import (
	"macvpn/front"
	"macvpn/fulltunnel"
)

// askForTunnel lets the tunnel ask the app, which is the one that may open it.
func askForTunnel(emit func(Event)) {
	fulltunnel.Ask = func(path string) { emit(Event{Event: "tunnel", Detail: path}) }
}

func setNetwork(cmd Command) {
	front.SetAddrs(cmd.Addrs)
	fulltunnel.SetVPN(cmd.VPN)
}
