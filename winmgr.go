package main

import (
	"math"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Win32 window management for the terminals AgentDeck opened (and any other
// Windows Terminal / console window): list, focus, close, minimize, snap, tile.

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	dwmapi   = windows.NewLazySystemDLL("dwmapi.dll")

	pEnumWindows         = user32.NewProc("EnumWindows")
	pGetClassName        = user32.NewProc("GetClassNameW")
	pGetWindowText       = user32.NewProc("GetWindowTextW")
	pIsWindowVisible     = user32.NewProc("IsWindowVisible")
	pIsIconic            = user32.NewProc("IsIconic")
	pIsZoomed            = user32.NewProc("IsZoomed")
	pGetWindowRect       = user32.NewProc("GetWindowRect")
	pSetWindowPos        = user32.NewProc("SetWindowPos")
	pShowWindow          = user32.NewProc("ShowWindow")
	pSetForeground       = user32.NewProc("SetForegroundWindow")
	pPostMessage         = user32.NewProc("PostMessageW")
	pMonitorFromWindow   = user32.NewProc("MonitorFromWindow")
	pGetMonitorInfo      = user32.NewProc("GetMonitorInfoW")
	pKeybdEvent          = user32.NewProc("keybd_event")
	pGetWindow           = user32.NewProc("GetWindow")
	pSetDpiAwareness     = user32.NewProc("SetProcessDpiAwarenessContext")
	pGetConsoleWindow    = kernel32.NewProc("GetConsoleWindow")
	pDwmGetWindowAttrib  = dwmapi.NewProc("DwmGetWindowAttribute")
)

const (
	swMinimize = 6
	swMaximize = 3
	swRestore  = 9

	swpNoZOrder   = 0x0004
	swpNoActivate = 0x0010

	wmClose = 0x0010

	monitorNearest = 2
	gwOwner        = 4
	dwmFrameBounds = 9
	vkMenu         = 0x12
	keyUp          = 0x2
)

type RECT struct{ L, T, R, B int32 }

func (r RECT) W() int32 { return r.R - r.L }
func (r RECT) H() int32 { return r.B - r.T }

type Win struct {
	HWND    uintptr
	Title   string
	Class   string
	Rect    RECT
	Min     bool
	Max     bool
	Self    bool // the window AgentDeck itself runs in
	Ours    bool // opened by AgentDeck (title starts with ◆)
	Monitor uintptr
}

const titleMark = "◆ "

func enableDPIAwareness() {
	if pSetDpiAwareness.Find() == nil {
		pSetDpiAwareness.Call(uintptr(^uintptr(3))) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 (-4)
	}
}

func selfWindow() uintptr {
	c, _, _ := pGetConsoleWindow.Call()
	if c == 0 {
		return 0
	}
	// Under Windows Terminal the console window is a hidden pseudo window owned by the real one.
	if owner, _, _ := pGetWindow.Call(c, gwOwner); owner != 0 {
		return owner
	}
	return c
}

func winText(h uintptr, p *windows.LazyProc) string {
	buf := make([]uint16, 512)
	n, _, _ := p.Call(h, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return windows.UTF16ToString(buf[:n])
}

func terminalClass(c string) bool {
	return c == "CASCADIA_HOSTING_WINDOW_CLASS" || c == "ConsoleWindowClass"
}

// listWindows returns every visible terminal window, AgentDeck's own first-opened ones marked.
func listWindows() []Win {
	self := selfWindow()
	var out []Win
	cb := syscall.NewCallback(func(h uintptr, _ uintptr) uintptr {
		if v, _, _ := pIsWindowVisible.Call(h); v == 0 {
			return 1
		}
		cls := winText(h, pGetClassName)
		if !terminalClass(cls) {
			return 1
		}
		title := winText(h, pGetWindowText)
		if title == "" {
			return 1
		}
		w := Win{HWND: h, Title: title, Class: cls, Self: h == self, Ours: strings.HasPrefix(title, titleMark)}
		w.Rect = visibleRect(h)
		mi, _, _ := pIsIconic.Call(h)
		mx, _, _ := pIsZoomed.Call(h)
		w.Min, w.Max = mi != 0, mx != 0
		w.Monitor, _, _ = pMonitorFromWindow.Call(h, monitorNearest)
		out = append(out, w)
		return 1
	})
	pEnumWindows.Call(cb, 0)
	return out
}

type monitorInfo struct {
	Size    uint32
	Monitor RECT
	Work    RECT
	Flags   uint32
}

func workArea(h uintptr) RECT {
	mon, _, _ := pMonitorFromWindow.Call(h, monitorNearest)
	mi := monitorInfo{Size: uint32(unsafe.Sizeof(monitorInfo{}))}
	pGetMonitorInfo.Call(mon, uintptr(unsafe.Pointer(&mi)))
	return mi.Work
}

func winRect(h uintptr) RECT {
	var r RECT
	pGetWindowRect.Call(h, uintptr(unsafe.Pointer(&r)))
	return r
}

// place moves the window so its *visible* frame fills target (Windows 10/11
// windows carry invisible resize borders that would otherwise leave gaps).
func place(h uintptr, target RECT) error {
	if z, _, _ := pIsZoomed.Call(h); z != 0 {
		pShowWindow.Call(h, swRestore)
	} else if i, _, _ := pIsIconic.Call(h); i != 0 {
		pShowWindow.Call(h, swRestore)
	}
	r := winRect(h)
	var f RECT
	if pDwmGetWindowAttrib.Find() == nil {
		if hr, _, _ := pDwmGetWindowAttrib.Call(h, dwmFrameBounds, uintptr(unsafe.Pointer(&f)), unsafe.Sizeof(f)); hr != 0 {
			f = r
		}
	} else {
		f = r
	}
	dl, dt, dr, db := f.L-r.L, f.T-r.T, r.R-f.R, r.B-f.B
	ok, _, err := pSetWindowPos.Call(h, 0,
		uintptr(int(target.L-dl)), uintptr(int(target.T-dt)),
		uintptr(int(target.W()+dl+dr)), uintptr(int(target.H()+dt+db)),
		swpNoZOrder|swpNoActivate)
	if ok == 0 {
		return err
	}
	return nil
}

// visibleRect is the window's frame without the invisible borders.
func visibleRect(h uintptr) RECT {
	r := winRect(h)
	var f RECT
	if pDwmGetWindowAttrib.Find() == nil {
		if hr, _, _ := pDwmGetWindowAttrib.Call(h, dwmFrameBounds, uintptr(unsafe.Pointer(&f)), unsafe.Sizeof(f)); hr == 0 {
			return f
		}
	}
	return r
}

func focusWindow(h uintptr) {
	if i, _, _ := pIsIconic.Call(h); i != 0 {
		pShowWindow.Call(h, swRestore)
	}
	// A synthetic Alt press lifts the foreground lock Windows puts on background processes.
	pKeybdEvent.Call(vkMenu, 0, 0, 0)
	pKeybdEvent.Call(vkMenu, 0, keyUp, 0)
	pSetForeground.Call(h)
}

func closeWindow(h uintptr)    { pPostMessage.Call(h, wmClose, 0, 0) }
func minimizeWindow(h uintptr) { pShowWindow.Call(h, swMinimize) }

func toggleMaximize(h uintptr) {
	if z, _, _ := pIsZoomed.Call(h); z != 0 {
		pShowWindow.Call(h, swRestore)
	} else {
		pShowWindow.Call(h, swMaximize)
	}
}

// snapRect computes a layout zone inside the work area.
func snapRect(w RECT, zone string) RECT {
	hw, hh := w.W()/2, w.H()/2
	switch zone {
	case "left":
		return RECT{w.L, w.T, w.L + hw, w.B}
	case "right":
		return RECT{w.L + hw, w.T, w.R, w.B}
	case "top":
		return RECT{w.L, w.T, w.R, w.T + hh}
	case "bottom":
		return RECT{w.L, w.T + hh, w.R, w.B}
	case "tl":
		return RECT{w.L, w.T, w.L + hw, w.T + hh}
	case "tr":
		return RECT{w.L + hw, w.T, w.R, w.T + hh}
	case "bl":
		return RECT{w.L, w.T + hh, w.L + hw, w.B}
	case "br":
		return RECT{w.L + hw, w.T + hh, w.R, w.B}
	case "left3":
		return RECT{w.L, w.T, w.L + w.W()/3, w.B}
	case "mid3":
		return RECT{w.L + w.W()/3, w.T, w.L + 2*w.W()/3, w.B}
	case "right3":
		return RECT{w.L + 2*w.W()/3, w.T, w.R, w.B}
	}
	// center: 70% × 80%
	cw, ch := w.W()*7/10, w.H()*8/10
	return RECT{w.L + (w.W()-cw)/2, w.T + (w.H()-ch)/2, w.L + (w.W()+cw)/2, w.T + (w.H()+ch)/2}
}

func snapWindow(h uintptr, zone string) error {
	if zone == "max" {
		toggleMaximize(h)
		return nil
	}
	return place(h, snapRect(workArea(h), zone))
}

// nudge moves (dx,dy) or grows (dw,dh) by a step of 5% of the work area,
// clamped to stay on screen.
func nudge(h uintptr, dx, dy, dw, dh int32) error {
	wa := workArea(h)
	r := visibleRect(h)
	sx, sy := wa.W()/20, wa.H()/20
	r.L += dx * sx
	r.R += dx*sx + dw*sx
	r.T += dy * sy
	r.B += dy*sy + dh*sy
	minW, minH := wa.W()/6, wa.H()/6
	if r.W() < minW {
		r.R = r.L + minW
	}
	if r.H() < minH {
		r.B = r.T + minH
	}
	if r.W() > wa.W() {
		r.L, r.R = wa.L, wa.R
	}
	if r.H() > wa.H() {
		r.T, r.B = wa.T, wa.B
	}
	if r.L < wa.L {
		r.R += wa.L - r.L
		r.L = wa.L
	}
	if r.T < wa.T {
		r.B += wa.T - r.T
		r.T = wa.T
	}
	if r.R > wa.R {
		r.L -= r.R - wa.R
		r.R = wa.R
	}
	if r.B > wa.B {
		r.T -= r.B - wa.B
		r.B = wa.B
	}
	return place(h, r)
}

// tile arranges the windows in a grid over the work area of the first one.
func tile(hs []uintptr) {
	if len(hs) == 0 {
		return
	}
	wa := workArea(hs[0])
	n := len(hs)
	cols := int(math.Ceil(math.Sqrt(float64(n))))
	if n == 2 {
		cols = 2
	}
	rows := (n + cols - 1) / cols
	i := 0
	for row := 0; row < rows; row++ {
		inRow := cols
		if left := n - i; left < cols {
			inRow = left // the last row stretches to fill the width
		}
		top := wa.T + wa.H()*int32(row)/int32(rows)
		bot := wa.T + wa.H()*int32(row+1)/int32(rows)
		for c := 0; c < inRow; c++ {
			l := wa.L + wa.W()*int32(c)/int32(inRow)
			r := wa.L + wa.W()*int32(c+1)/int32(inRow)
			place(hs[i], RECT{l, top, r, bot})
			i++
		}
	}
}

// cascade staggers the windows from the top-left corner.
func cascade(hs []uintptr) {
	if len(hs) == 0 {
		return
	}
	wa := workArea(hs[0])
	w, h := wa.W()*6/10, wa.H()*7/10
	step := int32(36)
	for i, hw := range hs {
		off := step * int32(i%10)
		place(hw, RECT{wa.L + off, wa.T + off, wa.L + off + w, wa.T + off + h})
		focusWindowQuiet(hw)
	}
}

// focusWindowQuiet raises without the Alt trick (used in bulk operations).
func focusWindowQuiet(h uintptr) {
	pSetWindowPos.Call(h, 0, 0, 0, 0, 0, 0x0001|0x0002|swpNoActivate) // HWND_TOP, NOSIZE|NOMOVE
}
