package main

import (
	"runtime"
	"strings"
)

// The messages were written for the Mac. Other systems get their own words.
var words = func() *strings.Replacer {
	name, system := "computer", "Windows"
	switch runtime.GOOS {
	case "darwin":
		return strings.NewReplacer()
	case "android":
		name, system = "phone", "Android"
	case "linux":
		system = "Linux"
	}
	return strings.NewReplacer("macOS", system, "the Mac's", "the "+name+"'s", "Your Mac", "Your "+name, "your Mac", "your "+name,
		"on a Mac", "on a "+name, "this Mac", "this "+name, "This Mac", "This "+name, "the whole Mac", "the whole "+name, "the Mac", "the "+name)
}()

// inWords changes the texts of an event for this system.
func (e *Event) inWords() {
	if e.Event != "qr" && e.Event != "using" { // these are links
		e.Detail = words.Replace(e.Detail)
	}
	if e.Share != nil {
		s := *e.Share
		s.Why = words.Replace(s.Why)
		e.Share = &s
	}
	if e.Proxies != nil {
		p := *e.Proxies
		p.Error = words.Replace(p.Error)
		e.Proxies = &p
	}
	if e.File != nil {
		f := *e.File
		f.Error = words.Replace(f.Error)
		e.File = &f
	}
}
