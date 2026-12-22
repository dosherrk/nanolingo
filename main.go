//go:build windows

package main

import (
	"os"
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
	uiaOnce.Do(func() { go uiaWorker() }) // поток UI Automation готовим заранее
	// Обновляем запись автозапуска (старые версии писали её без --tray)
	if autostartEnabled() {
		_ = setAutostart(true)
	}
	// При автозапуске с Windows (флаг --tray) программа сразу уходит в трей, окно не показывается
	if !startedInTray() {
		showMainWindow()
	}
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

// startedInTray — программа запущена с флагом --tray (автозапуск Windows).
func startedInTray() bool {
	for _, a := range os.Args[1:] {
		if a == "--tray" || a == "/tray" {
			return true
		}
	}
	return false
}
