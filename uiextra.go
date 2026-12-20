//go:build windows

package main

import (
	"syscall"
	"unsafe"
)

// Дополнительные константы и вызовы WinAPI для анимаций и собственной шапки окон.

const (
	SW_MINIMIZE     = 6
	SW_RESTORE      = 9
	LWA_ALPHA       = 0x00000002
	WS_EX_LAYERED   = 0x00080000
	WS_EX_APPWINDOW = 0x00040000
	BS_NOTIFY       = 0x00004000
	SS_CENTERIMAGE  = 0x00000200
	SWP_NOZORDER    = 0x0004
	GA_ROOT         = 2
	BN_CLICKED      = 0
	titleBarH       = 36
)

var (
	procSetLayeredWindowAttributes = user32.NewProc("SetLayeredWindowAttributes")
	procIsWindowVisible            = user32.NewProc("IsWindowVisible")
	procIsIconic                   = user32.NewProc("IsIconic")
	procWindowFromPoint            = user32.NewProc("WindowFromPoint")
	procGetAncestor                = user32.NewProc("GetAncestor")
)

// setLayered задаёт прозрачность окна (0 — невидимо, 255 — полностью видимо).
func setLayered(h HWND, alpha byte) {
	if h == 0 {
		return
	}
	procSetLayeredWindowAttributes.Call(uintptr(h), 0, uintptr(alpha), LWA_ALPHA)
}

func IsWindowVisible(h HWND) bool {
	r, _, _ := procIsWindowVisible.Call(uintptr(h))
	return r != 0
}

func isIconic(h HWND) bool {
	r, _, _ := procIsIconic.Call(uintptr(h))
	return r != 0
}

// hitRootAt возвращает корневое окно, которое находится под точкой pt (экранные координаты).
func hitRootAt(pt POINT) HWND {
	packed := uintptr(uint32(pt.X)) | uintptr(uint32(pt.Y))<<32
	h, _, _ := procWindowFromPoint.Call(packed)
	if h == 0 {
		return 0
	}
	root, _, _ := procGetAncestor.Call(h, GA_ROOT)
	return HWND(root)
}

func rootOf(h HWND) HWND {
	root, _, _ := procGetAncestor.Call(uintptr(h), GA_ROOT)
	return HWND(root)
}

// hoveredAt — находится ли точка над окном h, и не перекрыто ли оно другим окном.
func hoveredAt(h HWND, pt POINT) bool {
	if !pointInWindow(h, pt) {
		return false
	}
	return hitRootAt(pt) == rootOf(h)
}

// ownWindowAt — попадает ли точка в одно из видимых окон приложения.
func ownWindowAt(pt POINT) bool {
	for _, h := range []HWND{mainHWND, settingsHWND, popupHWND, miniHWND, ddHWND, ocrHWND} {
		// Важен и порядок окон: клик по Steam под нашим скрытым/перекрытым окном — не наш клик
		if h != 0 && IsWindowVisible(h) && pointInWindow(h, pt) && hitRootAt(pt) == rootOf(h) {
			return true
		}
	}
	return false
}

var procMoveWindow = user32.NewProc("MoveWindow")

func MoveWindow(h HWND, x, y, w, hh int32, repaint bool) {
	r := uintptr(0)
	if repaint {
		r = 1
	}
	procMoveWindow.Call(uintptr(h), uintptr(x), uintptr(y), uintptr(w), uintptr(hh), r)
}

var procSetWindowTheme = syscall.NewLazyDLL("uxtheme.dll").NewProc("SetWindowTheme")

// darkScrollbars включает тёмную полосу прокрутки (Windows 10 1809 и новее).
func darkScrollbars(h HWND) {
	name, err := syscall.UTF16PtrFromString("DarkMode_Explorer")
	if err != nil {
		return
	}
	procSetWindowTheme.Call(uintptr(h), uintptr(unsafe.Pointer(name)), 0)
}
