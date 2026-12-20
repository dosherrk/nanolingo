//go:build windows

package main

import (
	"unsafe"
)

const (
	NIM_ADD    = 0x00000000
	NIM_MODIFY = 0x00000001
	NIM_DELETE = 0x00000002

	NIF_MESSAGE = 0x00000001
	NIF_ICON    = 0x00000002
	NIF_TIP     = 0x00000004
)

func trayAdd() {
	nid := NOTIFYICONDATA{}
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.HWND = mainHWND
	nid.UID = 1
	nid.UFlags = NIF_MESSAGE | NIF_ICON | NIF_TIP
	nid.UCallbackMessage = WM_APP_TRAY
	nid.HIcon = hIcon
	if tip, err := UTF16FromString("NanoLingo — переводчик"); err == nil {
		copy(nid.SzTip[:], tip)
	}
	ShellNotifyIcon(NIM_ADD, &nid)
}

func trayRemove() {
	nid := NOTIFYICONDATA{}
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.HWND = mainHWND
	nid.UID = 1
	ShellNotifyIcon(NIM_DELETE, &nid)
}

// showTrayMenu показывает меню трея в стиле приложения (тот же выпадающий список).
func showTrayMenu() {
	var pt POINT
	GetCursorPos(&pt)
	SetForegroundWindow(mainHWND)
	ddShow(RECT{pt.X, pt.Y, pt.X, pt.Y}, 0,
		[]string{"Открыть переводчик", "Настройки", "Проверить обновления", "Выход"}, -1,
		func(i int) {
			switch i {
			case 0:
				showMainWindow()
			case 1:
				showSettingsWindow()
			case 2:
				go checkForUpdates(true)
			case 3:
				exitApp()
			}
		})
}
