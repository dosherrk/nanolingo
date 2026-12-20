//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Журнал диагностики: %APPDATA%\Translator\log.txt (путь рядом с config.json).
var logMu sync.Mutex

func logPath() string {
	return filepath.Join(filepath.Dir(configPath()), "log.txt")
}

func dbg(format string, args ...interface{}) {
	logMu.Lock()
	defer logMu.Unlock()
	p := logPath()
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s %s\n", time.Now().Format("15:04:05.000"), fmt.Sprintf(format, args...))
}
