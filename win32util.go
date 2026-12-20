//go:build windows

package main

import (
	"unsafe"
)

// --- Дополнительные константы ---

const (
	WM_APP = 0x8000

	WM_APP_TRAY     = WM_APP + 1
	WM_APP_POPUP    = WM_APP + 2
	WM_APP_SETTINGS = WM_APP + 3

	CB_ADDSTRING    = 0x0143
	CB_SETCURSEL    = 0x014E
	CB_GETCURSEL    = 0x0147
	CB_GETLBTEXTLEN = 0x0148
	CB_GETLBTEXT    = 0x0149

	EM_SETREADONLY = 0x00CF

	ES_MULTILINE   = 0x0004
	ES_AUTOVSCROLL = 0x0040
	ES_READONLY    = 0x2000

	BS_PUSHBUTTON = 0x00000000

	SS_LEFT = 0x00000000

	CBS_DROPDOWNLIST = 0x0003

	IDC_ORIGINAL    = 101
	IDC_TRANSLATION = 102
	IDC_TARGET_LANG = 103
	IDC_PROVIDER    = 104
	IDC_COPY        = 105
	IDC_SETTINGS    = 106
	IDC_CLOSE       = 107
	IDC_STATUS      = 108
	IDC_TRANSLATE   = 109

	IDC_SET_TARGET   = 201
	IDC_SET_PROVIDER = 202
	IDC_SET_DEEPL    = 203
	IDC_SET_YANDEX   = 204
	IDC_SET_LIBREURL = 205
	IDC_SET_LIBREKEY = 206
	IDC_SET_AUTO     = 207
	IDC_SET_SAVE     = 208
	IDC_SET_CANCEL   = 209

	IDC_POPUP_BTN = 301

	IDM_OPEN     = 1001
	IDM_SETTINGS = 1002
	IDM_EXIT     = 1003

	ID_HOTKEY = 1
)

// --- Глобальное состояние ---

var (
	hInstance    HINSTANCE
	mainHWND     HWND
	popupHWND    HWND
	settingsHWND HWND

	hFont HFONT
	hIcon HICON

	cfg *Config

	lastClipboard string
	lastPopupText string

	mouseHook HHOOK
)

// --- Утилиты ---

func mustUTF16(s string) *uint16 {
	return UTF16Ptr(s)
}

func utf16ToString(buf []uint16) string {
	n := 0
	for n < len(buf) && buf[n] != 0 {
		n++
	}
	return UTF16ToString(buf[:n])
}

func sendText(hwnd HWND, msg uint32, text string) {
	SendMessage(hwnd, msg, 0, uintptr(unsafe.Pointer(mustUTF16(text))))
}

func getEditText(hwnd HWND) string {
	if tv := tvLookup(hwnd); tv != nil {
		return tv.getText()
	}
	length := int(SendMessage(hwnd, WM_GETTEXTLENGTH, 0, 0))
	if length <= 0 {
		return ""
	}
	buf := make([]uint16, length+1)
	SendMessage(hwnd, WM_GETTEXT, uintptr(len(buf)), uintptr(unsafe.Pointer(&buf[0])))
	return utf16ToString(buf)
}

func comboAddString(hwnd HWND, s string) {
	SendMessage(hwnd, CB_ADDSTRING, 0, uintptr(unsafe.Pointer(mustUTF16(s))))
}

func comboSetCurSel(hwnd HWND, idx int) {
	SendMessage(hwnd, CB_SETCURSEL, uintptr(idx), 0)
}

func comboGetCurSel(hwnd HWND) int {
	return int(SendMessage(hwnd, CB_GETCURSEL, 0, 0))
}

func comboGetText(hwnd HWND, idx int) string {
	length := int(SendMessage(hwnd, CB_GETLBTEXTLEN, uintptr(idx), 0))
	if length < 0 {
		return ""
	}
	buf := make([]uint16, length+1)
	SendMessage(hwnd, CB_GETLBTEXT, uintptr(idx), uintptr(unsafe.Pointer(&buf[0])))
	return utf16ToString(buf)
}

func createControl(className, text string, style uint32, x, y, w, h int32, parent HWND, id uintptr) HWND {
	hwnd, err := CreateWindowEx(
		0,
		mustUTF16(className),
		mustUTF16(text),
		style,
		x, y, w, h,
		parent,
		HMENU(id),
		hInstance,
		nil,
	)
	if err != nil {
		return 0
	}
	SendMessage(hwnd, WM_SETFONT, uintptr(hFont), 1)
	return hwnd
}

func showWindow(hwnd HWND, cmd int32) {
	ShowWindow(hwnd, cmd)
	UpdateWindow(hwnd)
}

func setWindowText(hwnd HWND, text string) {
	SendMessage(hwnd, WM_SETTEXT, 0, uintptr(unsafe.Pointer(mustUTF16(text))))
}

func getWindowText(hwnd HWND) string {
	length := int(SendMessage(hwnd, WM_GETTEXTLENGTH, 0, 0))
	if length <= 0 {
		return ""
	}
	buf := make([]uint16, length+1)
	SendMessage(hwnd, WM_GETTEXT, uintptr(len(buf)), uintptr(unsafe.Pointer(&buf[0])))
	return utf16ToString(buf)
}

func simulateCtrlC() {
	KeybdEvent(VK_CONTROL, 0)
	KeybdEvent('C', 0)
	KeybdEvent('C', KEYEVENTF_KEYUP)
	KeybdEvent(VK_CONTROL, KEYEVENTF_KEYUP)
}
