//go:build windows

package main

import (
	"os"
	"os/exec"
	"syscall"
)

// Автозапуск: запись в разделе Run текущего пользователя (через встроенную утилиту reg).

const (
	runKeyPath   = `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`
	runValueName = "NanoLingo"
)

func regCommand(args ...string) *exec.Cmd {
	c := exec.Command("reg", args...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // без окна консоли
	return c
}

func autostartEnabled() bool {
	return regCommand("query", runKeyPath, "/v", runValueName).Run() == nil
}

func setAutostart(on bool) error {
	if !on {
		_ = regCommand("delete", runKeyPath, "/v", runValueName, "/f").Run()
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return regCommand("add", runKeyPath, "/v", runValueName, "/t", "REG_SZ", "/d", "\""+exe+"\" --tray", "/f").Run()
}
