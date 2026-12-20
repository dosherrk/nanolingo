//go:build windows

package main

import (
	"syscall"
	"unsafe"
)

// --- Типы Win32 ---

type HWND uintptr
type HINSTANCE uintptr
type HICON uintptr
type HCURSOR uintptr
type HFONT uintptr
type HANDLE uintptr
type HHOOK uintptr
type HMENU uintptr
type HBRUSH uintptr

type POINT struct {
	X int32
	Y int32
}

type RECT struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

type MSG struct {
	HWND    HWND
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      POINT
}

type WNDCLASSEX struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     HINSTANCE
	HIcon         HICON
	HCursor       HCURSOR
	HbrBackground HBRUSH
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       HICON
}

type NOTIFYICONDATA struct {
	CbSize            uint32
	HWND              HWND
	UID               uint32
	UFlags            uint32
	UCallbackMessage  uint32
	HIcon             HICON
	SzTip             [128]uint16
	DwState           uint32
	DwStateMask       uint32
	SzInfo            [256]uint16
	UTimeoutOrVersion uint32
	SzInfoTitle       [64]uint16
	DwInfoFlags       uint32
	GuidItem          [16]byte
	HBalloonIcon      HICON
}

type MSLLHOOKSTRUCT struct {
	Pt          POINT
	MouseData   uint32
	Flags       uint32
	Time        uint32
	DwExtraInfo uintptr
}

// --- Константы ---

const (
	WS_OVERLAPPED   = 0x00000000
	WS_POPUP        = 0x80000000
	WS_CHILD        = 0x40000000
	WS_VISIBLE      = 0x10000000
	WS_BORDER       = 0x00800000
	WS_VSCROLL      = 0x00200000
	WS_CLIPCHILDREN = 0x02000000
	WS_CAPTION      = 0x00C00000
	WS_SYSMENU      = 0x00080000
	WS_MINIMIZEBOX  = 0x00020000

	WS_EX_TOPMOST    = 0x00000008
	WS_EX_TOOLWINDOW = 0x00000080
	WS_EX_NOACTIVATE = 0x08000000

	WM_CREATE        = 0x0001
	WM_DESTROY       = 0x0002
	WM_CLOSE         = 0x0010
	WM_PAINT         = 0x000F
	WM_SIZE          = 0x0005
	WM_COMMAND       = 0x0111
	WM_HOTKEY        = 0x0312
	WM_TIMER         = 0x0113
	WM_SETTEXT       = 0x000C
	WM_GETTEXT       = 0x000D
	WM_GETTEXTLENGTH = 0x000E
	WM_SETFONT       = 0x0030
	WM_SETICON       = 0x0080

	WM_LBUTTONUP     = 0x0202
	WM_RBUTTONUP     = 0x0205
	WM_LBUTTONDBLCLK = 0x0203

	SW_HIDE           = 0
	SW_SHOWNORMAL     = 1
	SW_SHOW           = 5
	SW_SHOWNOACTIVATE = 4
	SW_SHOWDEFAULT    = 10

	CW_USEDEFAULT = -2147483648 // 0x80000000 as int32

	CF_TEXT        = 1
	CF_UNICODETEXT = 13
	GMEM_MOVEABLE  = 0x0002

	MOD_ALT     = 0x0001
	MOD_CONTROL = 0x0002

	WH_MOUSE_LL = 14

	SM_CXSCREEN = 0
	SM_CYSCREEN = 1

	SWP_NOACTIVATE = 0x0010

	BM_SETCHECK   = 0x00F1
	BM_GETCHECK   = 0x00F0
	BST_UNCHECKED = 0
	BST_CHECKED   = 1

	BM_SETIMAGE = 0x00F7
	IMAGE_ICON  = 1

	ICON_SMALL = 0
	ICON_BIG   = 1

	TPM_LEFTBUTTON  = 0x0000
	TPM_RIGHTBUTTON = 0x0002
	TPM_RETURNCMD   = 0x0100

	MF_STRING    = 0x0000
	MF_SEPARATOR = 0x0800

	KEYEVENTF_KEYUP = 0x0002
	VK_CONTROL      = 0x11
	VK_MENU         = 0x12

	DEFAULT_GUI_FONT = 8
	WHITE_BRUSH      = 0
)

// HWND_TOPMOST = -1
var HWND_TOPMOST = HWND(^uintptr(0))

// --- DLL и процедуры ---

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")

	procGetModuleHandleW = kernel32.NewProc("GetModuleHandleW")
	procGlobalAlloc      = kernel32.NewProc("GlobalAlloc")
	procGlobalLock       = kernel32.NewProc("GlobalLock")
	procGlobalUnlock     = kernel32.NewProc("GlobalUnlock")
	procGlobalFree       = kernel32.NewProc("GlobalFree")

	procRegisterClassExW           = user32.NewProc("RegisterClassExW")
	procMessageBoxW                = user32.NewProc("MessageBoxW")
	procCreateWindowExW            = user32.NewProc("CreateWindowExW")
	procShowWindow                 = user32.NewProc("ShowWindow")
	procUpdateWindow               = user32.NewProc("UpdateWindow")
	procGetMessageW                = user32.NewProc("GetMessageW")
	procTranslateMessage           = user32.NewProc("TranslateMessage")
	procDispatchMessageW           = user32.NewProc("DispatchMessageW")
	procDefWindowProcW             = user32.NewProc("DefWindowProcW")
	procSetWindowPos               = user32.NewProc("SetWindowPos")
	procGetCursorPos               = user32.NewProc("GetCursorPos")
	procSetForegroundWindow        = user32.NewProc("SetForegroundWindow")
	procSendMessageW               = user32.NewProc("SendMessageW")
	procPostMessageW               = user32.NewProc("PostMessageW")
	procPostQuitMessage            = user32.NewProc("PostQuitMessage")
	procRegisterHotKey             = user32.NewProc("RegisterHotKey")
	procUnregisterHotKey           = user32.NewProc("UnregisterHotKey")
	procSetWindowsHookExW          = user32.NewProc("SetWindowsHookExW")
	procUnhookWindowsHookEx        = user32.NewProc("UnhookWindowsHookEx")
	procCallNextHookEx             = user32.NewProc("CallNextHookEx")
	procGetSystemMetrics           = user32.NewProc("GetSystemMetrics")
	procLoadIconW                  = user32.NewProc("LoadIconW")
	procLoadCursorW                = user32.NewProc("LoadCursorW")
	procOpenClipboard              = user32.NewProc("OpenClipboard")
	procCloseClipboard             = user32.NewProc("CloseClipboard")
	procIsClipboardFormatAvailable = user32.NewProc("IsClipboardFormatAvailable")
	procGetClipboardData           = user32.NewProc("GetClipboardData")
	procSetClipboardData           = user32.NewProc("SetClipboardData")
	procEmptyClipboard             = user32.NewProc("EmptyClipboard")
	procSetTimer                   = user32.NewProc("SetTimer")
	procKillTimer                  = user32.NewProc("KillTimer")
	procCreatePopupMenu            = user32.NewProc("CreatePopupMenu")
	procAppendMenuW                = user32.NewProc("AppendMenuW")
	procTrackPopupMenu             = user32.NewProc("TrackPopupMenu")
	procDestroyMenu                = user32.NewProc("DestroyMenu")
	procKeybdEvent                 = user32.NewProc("keybd_event")

	procShellNotifyIconW = shell32.NewProc("Shell_NotifyIconW")
	procGetStockObject   = gdi32.NewProc("GetStockObject")
)

// --- Обёртки ---

func GetModuleHandle() HINSTANCE {
	r1, _, _ := procGetModuleHandleW.Call(0)
	return HINSTANCE(r1)
}

func RegisterClassEx(wc *WNDCLASSEX) error {
	wc.CbSize = uint32(unsafe.Sizeof(*wc))
	r1, _, e1 := procRegisterClassExW.Call(uintptr(unsafe.Pointer(wc)))
	if r1 == 0 {
		msg := "Не удалось зарегистрировать окно: " + e1.Error()
		MessageBox("NanoLingo — ошибка", msg)
		return e1
	}
	return nil
}

func MessageBox(title, text string) {
	procMessageBoxW.Call(0, uintptr(unsafe.Pointer(UTF16Ptr(text))), uintptr(unsafe.Pointer(UTF16Ptr(title))), 0x40)
}

func CreateWindowEx(exStyle uint32, className, windowName *uint16, style uint32, x, y, cx, cy int32, parent HWND, menu HMENU, inst HINSTANCE, param unsafe.Pointer) (HWND, error) {
	r1, _, e1 := procCreateWindowExW.Call(
		uintptr(exStyle),
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(windowName)),
		uintptr(style),
		uintptr(x), uintptr(y), uintptr(cx), uintptr(cy),
		uintptr(parent),
		uintptr(menu),
		uintptr(inst),
		uintptr(param),
	)
	if r1 == 0 {
		MessageBox("NanoLingo — ошибка", "Не удалось создать окно: "+e1.Error())
		return 0, e1
	}
	return HWND(r1), nil
}

func ShowWindow(hwnd HWND, cmd int32) bool {
	r1, _, _ := procShowWindow.Call(uintptr(hwnd), uintptr(cmd))
	return r1 != 0
}

func UpdateWindow(hwnd HWND) {
	procUpdateWindow.Call(uintptr(hwnd))
}

func GetMessage(msg *MSG, hwnd HWND, min, max uint32) int32 {
	r1, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(msg)), uintptr(hwnd), uintptr(min), uintptr(max))
	return int32(r1)
}

func TranslateMessage(msg *MSG) {
	procTranslateMessage.Call(uintptr(unsafe.Pointer(msg)))
}

func DispatchMessage(msg *MSG) {
	procDispatchMessageW.Call(uintptr(unsafe.Pointer(msg)))
}

func DefWindowProc(hwnd HWND, msg uint32, wParam, lParam uintptr) uintptr {
	r1, _, _ := procDefWindowProcW.Call(uintptr(hwnd), uintptr(msg), wParam, lParam)
	return r1
}

func SetWindowPos(hwnd HWND, after HWND, x, y, cx, cy int32, flags uint32) {
	procSetWindowPos.Call(uintptr(hwnd), uintptr(after), uintptr(x), uintptr(y), uintptr(cx), uintptr(cy), uintptr(flags))
}

func GetCursorPos(pt *POINT) {
	procGetCursorPos.Call(uintptr(unsafe.Pointer(pt)))
}

func SetForegroundWindow(hwnd HWND) {
	procSetForegroundWindow.Call(uintptr(hwnd))
}

func SendMessage(hwnd HWND, msg uint32, wParam, lParam uintptr) uintptr {
	r1, _, _ := procSendMessageW.Call(uintptr(hwnd), uintptr(msg), wParam, lParam)
	return r1
}

func PostMessage(hwnd HWND, msg uint32, wParam, lParam uintptr) {
	procPostMessageW.Call(uintptr(hwnd), uintptr(msg), wParam, lParam)
}

func PostQuitMessage(code int32) {
	procPostQuitMessage.Call(uintptr(code))
}

func RegisterHotKey(hwnd HWND, id int32, modifiers, vk uint32) error {
	r1, _, e1 := procRegisterHotKey.Call(uintptr(hwnd), uintptr(id), uintptr(modifiers), uintptr(vk))
	if r1 == 0 {
		return e1
	}
	return nil
}

func UnregisterHotKey(hwnd HWND, id int32) {
	procUnregisterHotKey.Call(uintptr(hwnd), uintptr(id))
}

func SetWindowsHookEx(idHook int32, callback uintptr, mod HINSTANCE) HHOOK {
	r1, _, _ := procSetWindowsHookExW.Call(uintptr(idHook), callback, uintptr(mod), 0)
	return HHOOK(r1)
}

func UnhookWindowsHookEx(hook HHOOK) {
	procUnhookWindowsHookEx.Call(uintptr(hook))
}

func CallNextHookEx(hook HHOOK, code int32, wParam, lParam uintptr) uintptr {
	r1, _, _ := procCallNextHookEx.Call(uintptr(hook), uintptr(code), wParam, lParam)
	return r1
}

func GetSystemMetrics(index int32) int32 {
	r1, _, _ := procGetSystemMetrics.Call(uintptr(index))
	return int32(r1)
}

func LoadIconApp() HICON {
	// Сначала встроенная иконка (ресурс ID 1 из rsrc_windows_amd64.syso)
	if h := GetModuleHandle(); h != 0 {
		r1, _, _ := procLoadIconW.Call(uintptr(h), 1)
		if r1 != 0 {
			return HICON(r1)
		}
	}
	r1, _, _ := procLoadIconW.Call(0, 32512) // IDI_APPLICATION
	return HICON(r1)
}

func LoadCursorArrow() HCURSOR {
	r1, _, _ := procLoadCursorW.Call(0, 32512) // IDC_ARROW
	return HCURSOR(r1)
}

func GetStockObject(obj int32) HANDLE {
	r1, _, _ := procGetStockObject.Call(uintptr(obj))
	return HANDLE(r1)
}

func OpenClipboard(hwnd HWND) error {
	r1, _, e1 := procOpenClipboard.Call(uintptr(hwnd))
	if r1 == 0 {
		return e1
	}
	return nil
}

func CloseClipboard() {
	procCloseClipboard.Call()
}

func IsClipboardFormatAvailable(format uint32) bool {
	r1, _, _ := procIsClipboardFormatAvailable.Call(uintptr(format))
	return r1 != 0
}

func GetClipboardData(format uint32) (HANDLE, error) {
	r1, _, e1 := procGetClipboardData.Call(uintptr(format))
	if r1 == 0 {
		return 0, e1
	}
	return HANDLE(r1), nil
}

func SetClipboardData(format uint32, h HANDLE) error {
	r1, _, e1 := procSetClipboardData.Call(uintptr(format), uintptr(h))
	if r1 == 0 {
		return e1
	}
	return nil
}

func EmptyClipboard() error {
	r1, _, e1 := procEmptyClipboard.Call()
	if r1 == 0 {
		return e1
	}
	return nil
}

func GlobalAlloc(flags uint32, size uintptr) (HANDLE, error) {
	r1, _, e1 := procGlobalAlloc.Call(uintptr(flags), size)
	if r1 == 0 {
		return 0, e1
	}
	return HANDLE(r1), nil
}

func GlobalLock(h HANDLE) (unsafe.Pointer, error) {
	r1, _, e1 := procGlobalLock.Call(uintptr(h))
	if r1 == 0 {
		return nil, e1
	}
	return unsafe.Pointer(r1), nil
}

func GlobalUnlock(h HANDLE) {
	procGlobalUnlock.Call(uintptr(h))
}

func GlobalFree(h HANDLE) {
	procGlobalFree.Call(uintptr(h))
}

func SetTimer(hwnd HWND, id uintptr, timeout uint32) {
	procSetTimer.Call(uintptr(hwnd), id, uintptr(timeout), 0)
}

func KillTimer(hwnd HWND, id uintptr) {
	procKillTimer.Call(uintptr(hwnd), id)
}

func CreatePopupMenu() (HMENU, error) {
	r1, _, e1 := procCreatePopupMenu.Call()
	if r1 == 0 {
		return 0, e1
	}
	return HMENU(r1), nil
}

func AppendMenu(menu HMENU, flags uint32, id uintptr, text *uint16) {
	var p uintptr
	if text != nil {
		p = uintptr(unsafe.Pointer(text))
	}
	procAppendMenuW.Call(uintptr(menu), uintptr(flags), id, p)
}

func TrackPopupMenu(menu HMENU, flags uint32, x, y int32, hwnd HWND) uint32 {
	r1, _, _ := procTrackPopupMenu.Call(uintptr(menu), uintptr(flags), uintptr(x), uintptr(y), 0, uintptr(hwnd), 0)
	return uint32(r1)
}

func DestroyMenu(menu HMENU) {
	procDestroyMenu.Call(uintptr(menu))
}

func ShellNotifyIcon(msg uint32, data *NOTIFYICONDATA) bool {
	r1, _, _ := procShellNotifyIconW.Call(uintptr(msg), uintptr(unsafe.Pointer(data)))
	return r1 != 0
}

func KeybdEvent(vk byte, flags uint32) {
	procKeybdEvent.Call(uintptr(vk), 0, uintptr(flags), 0)
}

// --- UTF16 хелперы ---

func UTF16Ptr(s string) *uint16 {
	p, err := syscall.UTF16PtrFromString(s)
	if err != nil {
		p, _ = syscall.UTF16PtrFromString("")
	}
	return p
}

func UTF16FromString(s string) ([]uint16, error) {
	return syscall.UTF16FromString(s)
}

func UTF16ToString(buf []uint16) string {
	return syscall.UTF16ToString(buf)
}

func NewCallback(fn interface{}) uintptr {
	return syscall.NewCallback(fn)
}
