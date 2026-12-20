//go:build windows

package main

import (
	"runtime"
	"time"
)

func main() {
	// Окна и цикл сообщений должны работать в одном потоке ОС
	runtime.LockOSThread()
	SetProcessDPIAware()

	cfg = LoadConfig()
	dbg("запуск, автоплашка=%v", cfg.AutoTranslate)
	hInstance = GetModuleHandle()
	hIcon = LoadIconApp()

	initUI()
	createMainWindow()
	createPopupWindow()
	createDropdownWindow()
	createMiniWindow()
	createSettingsWindow()
	createUpdateWindow()

	trayAdd()
	showMainWindow()
	cleanupAfterUpdate()
	if cfg.AutoUpdate {
		go func() {
			time.Sleep(5 * time.Second) // сначала даём окну появиться
			checkForUpdates(false)
		}()
	}

	_ = RegisterHotKey(mainHWND, ID_HOTKEY, MOD_CONTROL|MOD_ALT, 'T')
	registerRegionHotkey()
	createRegionWindow()
	installMouseHook()

	var msg MSG
	for {
		ret := GetMessage(&msg, 0, 0, 0)
		if ret <= 0 {
			break
		}
		TranslateMessage(&msg)
		DispatchMessage(&msg)
	}

	uninstallMouseHook()
	UnregisterHotKey(mainHWND, ID_HOTKEY)
	UnregisterHotKey(mainHWND, ID_HOTKEY_OCR)
	trayRemove()
}

func exitApp() {
	trayRemove()
	uninstallMouseHook()
	UnregisterHotKey(mainHWND, ID_HOTKEY)
	UnregisterHotKey(mainHWND, ID_HOTKEY_OCR)
	PostQuitMessage(0)
}
