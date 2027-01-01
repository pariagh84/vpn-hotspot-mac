package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"github.com/jchv/go-webview2/pkg/edge"
	"golang.org/x/sys/windows"
)

const exe = ".exe"

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	comdlg32 = windows.NewLazySystemDLL("comdlg32.dll")
	dwmapi   = windows.NewLazySystemDLL("dwmapi.dll")
)

func call(d *windows.LazyDLL, name string, a ...uintptr) uintptr {
	r, _, _ := d.NewProc(name).Call(a...)
	return r
}

const (
	wmDestroy, wmSize, wmClose, wmSettingChange, wmMove, wmMinMax, wmMoving, wmDpi, wmApp = 0x2, 0x5, 0x10, 0x1A, 0x3, 0x24, 0x216, 0x2E0, 0x8001

	styleOverlapped = 0x00CF0000
)

type winWindow struct {
	hwnd    uintptr
	web     *edge.Chromium
	message func(string)
	closed  func()
	mu      sync.Mutex
	queue   []func()
}

type wndClass struct {
	size, style                        uint32
	proc                               uintptr
	clsExtra, wndExtra                 int32
	instance, icon, cursor, background uintptr
	menu, name                         *uint16
	small                              uintptr
}
type point struct{ x, y int32 }
type rect struct{ l, t, r, b int32 }
type msg struct {
	hwnd    uintptr
	message uint32
	w, l    uintptr
	time    uint32
	pt      point
	private uint32
}

var theWindow *winWindow

var kept []*uint16 // Windows reads these texts after Go has forgotten them

func wide(s string) uintptr {
	p, _ := windows.UTF16PtrFromString(strings.ReplaceAll(s, "\x00", ""))
	kept = append(kept, p)
	return uintptr(unsafe.Pointer(p))
}

func newWindow(title, html string, message func(string), closed func()) (window, error) {
	call(user32, "SetProcessDpiAwarenessContext", ^uintptr(3)) // per monitor, version 2
	_ = windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED)
	w := &winWindow{message: message, closed: closed, web: edge.NewChromium()}
	theWindow = w
	instance := call(kernel32, "GetModuleHandleW", 0)
	icon := call(user32, "LoadImageW", instance, 1, 1, 0, 0, 0x8040) // number 1, at its default size, shared
	small := call(user32, "LoadImageW", instance, 1, 1, call(user32, "GetSystemMetrics", 49), call(user32, "GetSystemMetrics", 50), 0x8000)
	class, _ := windows.UTF16PtrFromString("VPNApp." + App)
	dark := darkMode()
	color := uintptr(0x00DCE4E9)
	if dark {
		color = 0x00141211
	}
	wc := wndClass{proc: windows.NewCallback(wndProc), instance: instance, icon: icon, small: small, name: class, cursor: call(user32, "LoadCursorW", 0, 32512), background: call(windows.NewLazySystemDLL("gdi32.dll"), "CreateSolidBrush", color)}
	wc.size = uint32(unsafe.Sizeof(wc))
	if call(user32, "RegisterClassExW", uintptr(unsafe.Pointer(&wc))) == 0 {
		return nil, errors.New("Windows did not allow the app to open a window.")
	}
	dpi := call(user32, "GetDpiForSystem")
	if dpi == 0 {
		dpi = 96
	}
	var area rect
	call(user32, "SystemParametersInfoW", 0x30, 0, uintptr(unsafe.Pointer(&area)), 0) // the screen without the taskbar
	width, height := int(436*dpi/96), int(840*dpi/96)
	if h := int(area.b-area.t) - 16; height > h && h > 0 {
		height = h
	}
	x, y := (int(area.l+area.r)-width)/2, (int(area.t+area.b)-height)/2
	w.hwnd = call(user32, "CreateWindowExW", 0, uintptr(unsafe.Pointer(class)), wide(title), styleOverlapped, uintptr(x), uintptr(y), uintptr(width), uintptr(height), 0, 0, instance, 0)
	if w.hwnd == 0 {
		return nil, errors.New("Windows did not allow the app to open a window.")
	}
	w.colors()
	base, err := os.UserCacheDir()
	if err != nil {
		base = os.TempDir()
	}
	w.web.DataPath = filepath.Join(base, title, "WebView")
	w.web.MessageCallback = func(s string) { w.message(s) }
	w.web.SetGlobalPermission(edge.CoreWebView2PermissionStateDeny)
	// Shown before the page is made, or the page may stay blank.
	call(user32, "ShowWindow", w.hwnd, 5)
	call(user32, "SetForegroundWindow", w.hwnd)
	if !w.web.Embed(w.hwnd) {
		call(user32, "ShowWindow", w.hwnd, 0)
		return nil, errors.New("This app needs Microsoft Edge WebView2, which is part of Windows 11 and of most Windows 10 computers.\n\nInstall it from https://go.microsoft.com/fwlink/p/?LinkId=2124703 and open the app again.")
	}
	if set, err := w.web.GetSettings(); err == nil {
		_ = set.PutAreDefaultContextMenusEnabled(false)
		_ = set.PutAreDevToolsEnabled(false)
		_ = set.PutIsStatusBarEnabled(false)
		_ = set.PutIsZoomControlEnabled(false)
	}
	w.web.Resize()
	w.web.NavigateToString(html)
	w.web.Focus()
	return w, nil
}

func darkMode() bool {
	v, err := readDword(`Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, "AppsUseLightTheme")
	return err == nil && v == 0
}

// colors gives the title bar the look of the page, where Windows can do that.
func (w *winWindow) colors() {
	dark := darkMode()
	one := uint32(0)
	type look struct{ dark, light uint32 } // as 0xRRGGBB
	c := map[string]look{"shir": {0x111214, 0x111214}, "azadi": {0x080d17, 0xedf2f7}, "sni": {0x0f1020, 0x0f1020}, "payload": {0x0b1b1e, 0x0b1b1e}, "hotspot": {0x10182b, 0xdce9ff}, "kabootar": {0x4a3626, 0xcfae87}}[App]
	rgb := c.light
	if dark {
		rgb = c.dark
	}
	if dark || c.dark == c.light {
		one = 1
	}
	bgr := rgb>>16 | rgb&0xff00 | rgb&0xff<<16
	call(dwmapi, "DwmSetWindowAttribute", w.hwnd, 20, uintptr(unsafe.Pointer(&one)), 4)
	call(dwmapi, "DwmSetWindowAttribute", w.hwnd, 35, uintptr(unsafe.Pointer(&bgr)), 4)
}

func wndProc(hwnd, m, wp, lp uintptr) uintptr {
	w := theWindow
	switch m {
	case wmSize, wmDpi:
		if m == wmDpi {
			r := *(**rect)(unsafe.Pointer(&lp))
			call(user32, "SetWindowPos", hwnd, 0, uintptr(r.l), uintptr(r.t), uintptr(r.r-r.l), uintptr(r.b-r.t), 0x14)
		}
		if w.web.GetController() != nil {
			w.web.Resize()
		}
		return 0
	case wmMove, wmMoving:
		if w.web.GetController() != nil {
			_ = w.web.NotifyParentWindowPositionChanged()
		}
	case wmSettingChange:
		if w.hwnd != 0 {
			w.colors()
		}
	case wmMinMax:
		dpi := call(user32, "GetDpiForWindow", hwnd)
		if dpi != 0 {
			(*(**[5]point)(unsafe.Pointer(&lp)))[3] = point{int32(376 * dpi / 96), int32(560 * dpi / 96)}
		}
		return 0
	case wmClose:
		w.closed()
		return 0
	case wmDestroy:
		call(user32, "PostQuitMessage", 0)
		return 0
	case wmApp:
		w.mu.Lock()
		todo := w.queue
		w.queue = nil
		w.mu.Unlock()
		for _, f := range todo {
			f()
		}
		return 0
	}
	return call(user32, "DefWindowProcW", hwnd, m, wp, lp)
}

func runWindow() {
	var m msg
	for int32(call(user32, "GetMessageW", uintptr(unsafe.Pointer(&m)), 0, 0, 0)) > 0 {
		call(user32, "TranslateMessage", uintptr(unsafe.Pointer(&m)))
		call(user32, "DispatchMessageW", uintptr(unsafe.Pointer(&m)))
	}
}

// post runs f on the window's thread.
func (w *winWindow) post(f func()) {
	w.mu.Lock()
	w.queue = append(w.queue, f)
	w.mu.Unlock()
	call(user32, "PostMessageW", w.hwnd, wmApp, 0, 0)
}
func (w *winWindow) do(f func()) {
	done := make(chan struct{})
	w.post(func() { f(); close(done) })
	<-done
}
func (w *winWindow) Eval(js string) { w.post(func() { w.web.Eval(js) }) }
func (w *winWindow) Show() {
	w.post(func() {
		if call(user32, "IsIconic", w.hwnd) != 0 {
			call(user32, "ShowWindow", w.hwnd, 9)
		} else {
			call(user32, "ShowWindow", w.hwnd, 5)
		}
		_ = w.web.Show()
		call(user32, "SetForegroundWindow", w.hwnd)
		w.web.Focus()
	})
}
func (w *winWindow) Hide() {
	w.post(func() { _ = w.web.Hide(); call(user32, "ShowWindow", w.hwnd, 0) })
}
func (w *winWindow) Quit() { w.post(func() { call(user32, "DestroyWindow", w.hwnd) }) }

func (w *winWindow) Copy(text string) {
	u, err := windows.UTF16FromString(strings.ReplaceAll(text, "\x00", ""))
	if err != nil {
		return
	}
	w.post(func() {
		if call(user32, "OpenClipboard", w.hwnd) == 0 {
			return
		}
		defer call(user32, "CloseClipboard")
		call(user32, "EmptyClipboard")
		h := call(kernel32, "GlobalAlloc", 2, uintptr(len(u)*2))
		if h == 0 {
			return
		}
		p := call(kernel32, "GlobalLock", h)
		copy(unsafe.Slice(*(**uint16)(unsafe.Pointer(&p)), len(u)), u)
		call(kernel32, "GlobalUnlock", h)
		if call(user32, "SetClipboardData", 13, h) == 0 {
			call(kernel32, "GlobalFree", h)
		}
	})
}
func (w *winWindow) Paste() (text string) {
	w.do(func() {
		if call(user32, "OpenClipboard", w.hwnd) == 0 {
			return
		}
		defer call(user32, "CloseClipboard")
		if h := call(user32, "GetClipboardData", 13); h != 0 {
			if p := call(kernel32, "GlobalLock", h); p != 0 {
				text = windows.UTF16PtrToString(*(**uint16)(unsafe.Pointer(&p)))
				call(kernel32, "GlobalUnlock", h)
			}
		}
	})
	return
}

type openFileName struct {
	size                   uint32
	owner, instance        uintptr
	filter, customFilter   *uint16
	maxCustom, filterIndex uint32
	file                   *uint16
	maxFile                uint32
	fileTitle              *uint16
	maxTitle               uint32
	dir, title             *uint16
	flags                  uint32
	offset, extension      uint16
	defExt                 *uint16
	custData, hook         uintptr
	template               *uint16
	reserved               uintptr
	reserved2, flagsEx     uint32
}

// pick shows the system's file window and returns the names it gave, still joined by zeros.
func (w *winWindow) pick(fn, filter, name string, flags uint32) []uint16 {
	buf := make([]uint16, 32768)
	n, _ := windows.UTF16FromString(name)
	copy(buf, n)
	var f []uint16
	for _, part := range strings.Split(filter, "|") {
		u, _ := windows.UTF16FromString(part)
		f = append(f, u...)
	}
	f = append(f, 0)
	ok := false
	w.do(func() {
		o := openFileName{owner: w.hwnd, filter: &f[0], file: &buf[0], maxFile: uint32(len(buf)), flags: flags | 0x80000 | 8} // the new look, and keep the working folder
		o.size = uint32(unsafe.Sizeof(o))
		ok = call(comdlg32, fn, uintptr(unsafe.Pointer(&o))) != 0
	})
	if !ok {
		return nil
	}
	return buf
}
func (w *winWindow) Open(kinds []string) (paths []string) {
	p := "*." + strings.Join(kinds, ";*.")
	buf := w.pick("GetOpenFileNameW", "VPN files|"+p, "", 0x1200) // must exist, several at once
	return splitNames(buf)
}

// splitNames reads one path, or a folder followed by names.
func splitNames(buf []uint16) (paths []string) {
	var parts []string
	for len(buf) > 0 && buf[0] != 0 {
		s := windows.UTF16ToString(buf)
		parts = append(parts, s)
		buf = buf[len(windows.StringToUTF16(s)):]
	}
	if len(parts) < 2 {
		return parts
	}
	for _, n := range parts[1:] {
		paths = append(paths, filepath.Join(parts[0], n))
	}
	return
}
func (w *winWindow) Save(name string) string {
	return windows.UTF16ToString(w.pick("GetSaveFileNameW", "All files|*.*", name, 2)) // asks before it replaces
}

func hasTray() bool { return true }
func allowFront()   { call(user32, "AllowSetForegroundWindow", ^uintptr(0)) }
func openURL(u string) error {
	p, err := windows.UTF16PtrFromString(u)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, windows.StringToUTF16Ptr("open"), p, nil, nil, windows.SW_SHOWNORMAL)
}
func hide(c *exec.Cmd) { c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW} }

// protect encrypts the settings for this Windows user; they may hold passwords.
func protect(b []byte) ([]byte, error) {
	in, out := blob(b), windows.DataBlob{}
	if err := windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, err
	}
	return take(out), nil
}
func unprotect(b []byte) ([]byte, error) {
	if len(b) == 0 {
		return nil, errors.New("empty")
	}
	in, out := blob(b), windows.DataBlob{}
	if err := windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, err
	}
	return take(out), nil
}
func blob(b []byte) windows.DataBlob { return windows.DataBlob{Size: uint32(len(b)), Data: &b[0]} }
func take(o windows.DataBlob) []byte {
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(o.Data)))
	return append([]byte{}, unsafe.Slice(o.Data, o.Size)...)
}

func fail(name, why string) {
	call(user32, "MessageBoxW", 0, wide(why), wide(name), 0x10)
	os.Exit(1)
}
