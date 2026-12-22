//go:build windows

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

// Автообновление: новые версии ищутся в GitHub Releases репозитория updateRepo.
// Версия подставляется при сборке: go build -ldflags "-X main.appVersion=1.2.3"

var appVersion = "1.0.10"

const (
	updateRepo     = "dosherrk/nanolingo"
	updateExeName  = "nanolingo.exe"
	updateShaName  = "nanolingo.exe.sha256"
	updateMinBytes = 500_000
)

var updateClient = &http.Client{Timeout: 10 * time.Minute}

// Прогресс загрузки (читается из окна обновления)
var (
	updDone  atomic.Int64
	updTotal atomic.Int64
)

// Данные найденного обновления
var (
	updExeURL     string
	updShaURL     string
	updNewVersion string
)

type releaseAsset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
}

type releaseInfo struct {
	TagName string         `json:"tag_name"`
	HTMLURL string         `json:"html_url"`
	Assets  []releaseAsset `json:"assets"`
}

// parseVersion превращает "v1.2.3" в [1 2 3].
func parseVersion(s string) []int {
	s = strings.TrimPrefix(strings.TrimSpace(s), "v")
	var out []int
	for _, part := range strings.Split(s, ".") {
		n, err := strconv.Atoi(strings.TrimFunc(part, func(r rune) bool { return r < '0' || r > '9' }))
		if err != nil {
			n = 0
		}
		out = append(out, n)
	}
	return out
}

// isNewerVersion — true, если remote новее local.
func isNewerVersion(remote, local string) bool {
	a, b := parseVersion(remote), parseVersion(local)
	for i := 0; i < len(a) || i < len(b); i++ {
		var x, y int
		if i < len(a) {
			x = a[i]
		}
		if i < len(b) {
			y = b[i]
		}
		if x != y {
			return x > y
		}
	}
	return false
}

func fetchLatestRelease() (*releaseInfo, error) {
	req, err := http.NewRequest("GET", "https://api.github.com/repos/"+updateRepo+"/releases/latest", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "NanoLingo-Updater")
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub ответил кодом %d", resp.StatusCode)
	}
	var rel releaseInfo
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return nil, err
	}
	return &rel, nil
}

// checkForUpdates ищет обновление. manual=true — окно показывается сразу и сообщает результат.
// Вызывается в фоне, не из потока окон.
func checkForUpdates(manual bool) {
	if manual {
		showUpdateWindow(updChecking, "Ищем новую версию…")
	}
	rel, err := fetchLatestRelease()
	if err != nil {
		dbg("обновление: проверка не удалась: %v", err)
		if manual {
			setUpdateState(updError, "Не удалось проверить обновления: "+err.Error())
		}
		return
	}
	if !isNewerVersion(rel.TagName, appVersion) {
		dbg("обновление: установлена последняя версия %s", appVersion)
		if manual {
			setUpdateState(updUpToDate, "У вас уже последняя версия ("+appVersion+").")
		}
		return
	}
	var exeURL, shaURL string
	for _, a := range rel.Assets {
		switch a.Name {
		case updateExeName:
			exeURL = a.URL
		case updateShaName:
			shaURL = a.URL
		}
	}
	if exeURL == "" {
		dbg("обновление: в релизе %s нет файла %s", rel.TagName, updateExeName)
		if manual {
			setUpdateState(updError, "В релизе "+rel.TagName+" нет файла "+updateExeName)
		}
		return
	}
	dbg("обновление: доступна версия %s (сейчас %s)", rel.TagName, appVersion)
	updExeURL, updShaURL = exeURL, shaURL
	updNewVersion = strings.TrimPrefix(rel.TagName, "v")
	showUpdateWindow(updAvailable, fmt.Sprintf("Доступна версия %s (у вас %s).\nОбновить сейчас? Программа перезапустится.", updNewVersion, appVersion))
}

// startUpdate скачивает и устанавливает найденное обновление (фоновый поток).
func startUpdate() {
	if updExeURL == "" {
		return
	}
	setUpdateState(updDownloading, "Скачиваем обновление "+updNewVersion+"…")
	exeURL, shaURL := updExeURL, updShaURL
	go func() {
		if err := downloadAndReplace(exeURL, shaURL); err != nil {
			dbg("обновление: ошибка установки: %v", err)
			setUpdateState(updError, "Не удалось установить обновление: "+err.Error())
		}
	}()
}

// countingWriter считает скачанные байты для полосы прогресса.
type countingWriter struct{ w io.Writer }

func (c countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	updDone.Add(int64(n))
	return n, err
}

func downloadFile(url string, dst string, track bool) error {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "NanoLingo-Updater")
	resp, err := updateClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("загрузка: код %d", resp.StatusCode)
	}
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	var w io.Writer = f
	if track {
		updDone.Store(0)
		updTotal.Store(resp.ContentLength)
		w = countingWriter{f}
	}
	_, copyErr := io.Copy(w, resp.Body)
	closeErr := f.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

// downloadAndReplace скачивает новый exe, проверяет SHA-256 (если есть), заменяет текущий файл и перезапускает программу.
func downloadAndReplace(exeURL, shaURL string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	dir := filepath.Dir(exe)
	newPath := filepath.Join(dir, "nanolingo.new.exe")
	oldPath := filepath.Join(dir, "nanolingo.old.exe")

	if err := downloadFile(exeURL, newPath, true); err != nil {
		os.Remove(newPath)
		return err
	}
	info, err := os.Stat(newPath)
	if err != nil || info.Size() < updateMinBytes {
		os.Remove(newPath)
		return fmt.Errorf("файл обновления повреждён")
	}
	if shaURL != "" {
		shaPath := newPath + ".sha256"
		if err := downloadFile(shaURL, shaPath, false); err == nil {
			want, _ := os.ReadFile(shaPath)
			os.Remove(shaPath)
			fields := strings.Fields(string(want))
			data, _ := os.ReadFile(newPath)
			sum := sha256.Sum256(data)
			if len(fields) == 0 || !strings.EqualFold(fields[0], hex.EncodeToString(sum[:])) {
				os.Remove(newPath)
				return fmt.Errorf("контрольная сумма не совпала")
			}
		}
	}

	setUpdateState(updInstalling, "Устанавливаем обновление и перезапускаем программу…")
	os.Remove(oldPath)
	if err := os.Rename(exe, oldPath); err != nil {
		os.Remove(newPath)
		return err
	}
	if err := os.Rename(newPath, exe); err != nil {
		os.Rename(oldPath, exe) // откат
		return err
	}
	dbg("обновление: файл заменён, перезапуск")

	// После выхода текущей версии: запускаем новую и удаляем старый файл.
	// Командная строка передаётся как есть (CmdLine): стандартное экранирование Go ломает кавычки для cmd.
	script := fmt.Sprintf(`ping 127.0.0.1 -n 3 >nul & start "" "%s" & ping 127.0.0.1 -n 4 >nul & del /f /q "%s"`, exe, oldPath)
	cmd := exec.Command("cmd")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000,
		CmdLine:       `cmd /C "` + script + `"`,
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	// Выход выполняется в UI-потоке
	PostMessage(mainHWND, WM_APP_EXIT, 0, 0)
	return nil
}

// cleanupAfterUpdate удаляет файлы, оставшиеся после обновления.
func cleanupAfterUpdate() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	os.Remove(filepath.Join(filepath.Dir(exe), "nanolingo.old.exe"))
}
