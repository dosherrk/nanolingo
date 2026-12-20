//go:build windows

package main

import (
	"strings"
	"syscall"
	"unsafe"
)

var (
	procGetForegroundWindow        = user32.NewProc("GetForegroundWindow")
	procGetWindowThreadProcessId   = user32.NewProc("GetWindowThreadProcessId")
	procGetAsyncKeyState           = user32.NewProc("GetAsyncKeyState")
	procOpenProcess                = kernel32.NewProc("OpenProcess")
	procCloseHandle                = kernel32.NewProc("CloseHandle")
	procQueryFullProcessImageNameW = kernel32.NewProc("QueryFullProcessImageNameW")
)

// Программы, с которыми приложение не должно работать: инструменты скриншотов,
// оверлеи и запись NVIDIA, игровые оверлеи Windows.
var blockedProcesses = map[string]bool{
	"screenclippinghost.exe":    true, // Win+Shift+S (Windows 10/11)
	"snippingtool.exe":          true, // Средство просмотра/Ножницы
	"sharex.exe":                true,
	"greenshot.exe":             true,
	"lightshot.exe":             true,
	"nvidia share.exe":          true, // оверлей NVIDIA (Alt+Z)
	"nvsphelper64.exe":          true,
	"nvidia overlay.exe":        true,
	"gamebar.exe":               true,
	"gamebarpresencewriter.exe": true,
	"xboxgamebar.exe":           true,
}

func foregroundProcessName() string {
	h, _, _ := procGetForegroundWindow.Call()
	if h == 0 {
		return ""
	}
	var pid uint32
	procGetWindowThreadProcessId.Call(h, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 {
		return ""
	}
	ph, _, _ := procOpenProcess.Call(0x1000, 0, uintptr(pid)) // PROCESS_QUERY_LIMITED_INFORMATION
	if ph == 0 {
		return ""
	}
	defer procCloseHandle.Call(ph)

	buf := make([]uint16, 1024)
	size := uint32(len(buf))
	r, _, _ := procQueryFullProcessImageNameW.Call(ph, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	if r == 0 {
		return ""
	}
	full := syscall.UTF16ToString(buf[:size])
	if i := strings.LastIndexAny(full, `\/`); i >= 0 {
		full = full[i+1:]
	}
	return strings.ToLower(full)
}

func keyDown(vk int) bool {
	r, _, _ := procGetAsyncKeyState.Call(uintptr(vk))
	// GetAsyncKeyState возвращает SHORT: читаем только младшие 16 бит
	return uint16(r)&0x8000 != 0
}

// foregroundBlocked — сейчас активен скриншот-инструмент или оверлей, с которым работать нельзя.
func foregroundBlocked() bool {
	return blockedProcesses[foregroundProcessName()]
}

// selectionAllowed — можно ли реагировать на выделение мышью.
// Не реагируем, если зажаты Win/Shift/Ctrl/Alt (это горячие клавиши, например Win+Shift+S)
// или активен инструмент скриншотов/оверлей.
func selectionAllowed() bool {
	for _, vk := range []int{0x5B, 0x5C, 0x10, 0x11, 0x12} { // Win L/R, Shift, Ctrl, Alt
		if keyDown(vk) {
			return false
		}
	}
	return !foregroundBlocked()
}
