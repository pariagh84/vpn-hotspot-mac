package main

import (
	"runtime"
	"sync"

	"fyne.io/systray"
)

// tray is the app's item beside the clock.
type tray struct {
	mu     sync.Mutex
	ready  bool
	state  string
	toggle *systray.MenuItem
}

func newTray(s *shell) *tray {
	t := &tray{state: "off"}
	if !hasTray() {
		return t
	}
	go func() {
		runtime.LockOSThread() // its messages arrive on the thread that made it
		systray.Run(func() {
			if runtime.GOOS == "windows" {
				systray.SetIcon(iconICO)
			} else {
				systray.SetIcon(iconPNG)
			}
			systray.SetTooltip(s.name)
			open := systray.AddMenuItem("Open "+s.name, "")
			toggle := systray.AddMenuItem("Connect", "")
			if App == "hotspot" {
				toggle.Hide()
			}
			systray.AddSeparator()
			quit := systray.AddMenuItem("Quit "+s.name, "")
			systray.SetOnTapped(s.win.Show)
			t.mu.Lock()
			t.ready, t.toggle = true, toggle
			state := t.state
			t.mu.Unlock()
			t.show(state)
			for {
				select {
				case <-open.ClickedCh:
					s.win.Show()
				case <-toggle.ClickedCh:
					s.win.Eval("toggle()")
				case <-quit.ClickedCh:
					s.win.Quit()
					return
				}
			}
		}, nil)
	}()
	return t
}

func (t *tray) show(state string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.state = state
	if t.ready {
		t.toggle.SetTitle(map[string]string{"connected": "Disconnect", "connecting": "Cancel"}[state])
		if state != "connected" && state != "connecting" {
			t.toggle.SetTitle("Connect")
		}
	}
}

func (t *tray) remove() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.ready {
		systray.Quit()
	}
}
