package main

/*
#cgo pkg-config: gtk+-3.0 webkit2gtk-4.1
#include <stdlib.h>
#include "window_linux.h"
*/
import "C"

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/godbus/dbus/v5"
)

const exe = ""

type gtkWindow struct {
	message func(string)
	closed  func()
}

var gtk *gtkWindow

func newWindow(title, html string, message func(string), closed func()) (window, error) {
	gtk = &gtkWindow{message, closed}
	t, h, id := C.CString(title), C.CString(html), C.CString("vpn-"+App)
	defer C.free(unsafe.Pointer(t))
	defer C.free(unsafe.Pointer(h))
	defer C.free(unsafe.Pointer(id))
	if C.win_open(t, h, id, (*C.uchar)(unsafe.Pointer(&iconPNG[0])), C.int(len(iconPNG))) == 0 {
		return nil, errors.New("there is no screen to open a window on")
	}
	return gtk, nil
}

func runWindow() { C.win_run() }

//export goMessage
func goMessage(s *C.char) { gtk.message(C.GoString(s)) }

//export goClose
func goClose() { gtk.closed() }

// do runs f on the window's thread and waits for it.
var (
	doMu sync.Mutex
	next func()
)

//export goDo
func goDo() { next() }

func do(f func()) {
	doMu.Lock()
	defer doMu.Unlock()
	done := make(chan struct{})
	next = func() { f(); close(done) }
	C.win_do()
	<-done
}

func (w *gtkWindow) Eval(js string) { c := C.CString(js); C.win_eval(c) } // win_eval frees it
func (w *gtkWindow) Show()          { C.win_show(1) }
func (w *gtkWindow) Quit()          { C.win_quit() }
func (w *gtkWindow) Hide() {
	if hasTray() {
		C.win_show(0)
	} else {
		C.win_show(2) // without a tray it only becomes small
	}
}
func (w *gtkWindow) Copy(text string) {
	c := C.CString(text)
	defer C.free(unsafe.Pointer(c))
	C.win_copy(c)
}
func (w *gtkWindow) Paste() (text string) {
	do(func() {
		if c := C.win_paste(); c != nil {
			text = C.GoString(c)
			C.free(unsafe.Pointer(c))
		}
	})
	return
}
func (w *gtkWindow) pick(save int, name string) (path string) {
	do(func() {
		n := C.CString(name)
		defer C.free(unsafe.Pointer(n))
		if c := C.win_pick(C.int(save), n); c != nil {
			path = C.GoString(c)
			C.free(unsafe.Pointer(c))
		}
	})
	return
}
func (w *gtkWindow) Open(kinds []string) []string {
	if s := w.pick(0, strings.Join(kinds, " ")); s != "" {
		return strings.Split(s, "\n")
	}
	return nil
}
func (w *gtkWindow) Save(name string) string { return w.pick(1, name) }

var tray1 struct {
	sync.Once
	yes bool
}

// hasTray asks the desktop. GNOME without its extension has none.
func hasTray() bool {
	tray1.Do(func() {
		got := make(chan bool, 1)
		go func() {
			c, err := dbus.SessionBus()
			if err != nil {
				got <- false
				return
			}
			var has bool
			err = c.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, "org.kde.StatusNotifierWatcher").Store(&has)
			got <- err == nil && has
		}()
		select {
		case tray1.yes = <-got:
		case <-time.After(2 * time.Second):
		}
	})
	return tray1.yes
}

func openURL(u string) error { return exec.Command("xdg-open", u).Run() }
func allowFront()            {}
func hide(*exec.Cmd)         {}

// The file is readable by its user only.
func protect(b []byte) ([]byte, error)   { return b, nil }
func unprotect(b []byte) ([]byte, error) { return b, nil }

func fail(name, why string) {
	os.Stderr.WriteString(name + ": " + why + "\n")
	t, w := C.CString(name), C.CString(why)
	C.win_fail(t, w)
	os.Exit(1)
}
