//go:build windows

package main

import (
	"fmt"
	"math"
	"strings"
	"sync"
	"unsafe"
)

// Окно обновления в стиле приложения: этапы проверки, загрузки и установки, полоса прогресса.

const (
	IDC_UPD_OK          = 601
	IDC_UPD_LATER       = 602
	IDC_SET_UPDATE      = 216
	WM_APP_EXIT         = WM_APP + 30
	WM_APP_UPDATE_STATE = WM_APP + 31
	WM_APP_UPDATE_SHOW  = WM_APP + 32

	updWinW     = 420
	updWinH     = 280
	dtWordBreak = 0x0010
)

type updateState int

const (
	updHidden updateState = iota
	updChecking
	updAvailable
	updDownloading
	updInstalling
	updUpToDate
	updError
)

var (
	updHWND     HWND
	updBtnOK    HWND
	updBtnLater HWND
	updMu       sync.Mutex
	updSt       = updHidden
	updMsg      string
	updShown    float64 // анимированное значение полосы прогресса (0..1)
)

func createUpdateWindow() {
	updHWND = createAppWindow("NanoLingoUpdate", "Обновление — NanoLingo", NewCallback(updateWndProc), updWinW, updWinH)
	if updHWND != 0 {
		showWindow(updHWND, SW_HIDE)
	}
}

func updateWndProc(hwnd HWND, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case WM_CREATE:
		updBtnLater = makeButton(hwnd, "Позже", 200, 224, 92, 36, IDC_UPD_LATER)
		updBtnOK = makeButton(hwnd, "Обновить", 300, 224, 96, 36, IDC_UPD_OK)
		return 0
	case WM_PAINT:
		paintUpdate(hwnd)
		return 0
	case WM_APP_UPDATE_STATE:
		applyUpdateState()
		return 0
	case WM_LBUTTONDOWN:
		titleBarClick(hwnd, lParam, hideUpdate)
		return 0
	case WM_DRAWITEM:
		drawButton((*DRAWITEMSTRUCT)(unsafe.Pointer(lParam)))
		return 1
	case WM_COMMAND:
		switch int(wParam & 0xFFFF) {
		case IDC_UPD_OK:
			startUpdate()
		case IDC_UPD_LATER:
			hideUpdate()
		}
		return 0
	case WM_CLOSE:
		hideUpdate()
		return 0
	}
	return DefWindowProc(hwnd, msg, wParam, lParam)
}

func updateHeader(st updateState) (string, string) {
	switch st {
	case updChecking:
		return "Обновление", "Проверка"
	case updAvailable:
		return "Обновление", "Доступна новая версия"
	case updDownloading:
		return "Обновление", "Загрузка"
	case updInstalling:
		return "Обновление", "Установка"
	case updUpToDate:
		return "Обновление", "Всё актуально"
	case updError:
		return "Обновление", "Не получилось"
	}
	return "Обновление", ""
}

func paintUpdate(hwnd HWND) {
	var ps PAINTSTRUCT
	hdc := BeginPaint(hwnd, &ps)
	var client RECT
	GetClientRect(hwnd, &client)
	updMu.Lock()
	st, msg := updSt, updMsg
	updMu.Unlock()

	fillRect(hdc, &client, brBg)
	drawTitleBar(hdc, hwnd, client)
	title, sub := updateHeader(st)
	drawHeader(hdc, title, sub, client.Right)

	card := RECT{24, 96, client.Right - 24, 206}
	drawCard(hdc, card)

	SetBkMode(hdc, TRANSPARENT)
	SetTextColor(hdc, colText)
	selectObject(hdc, uintptr(fontUI))
	tr := RECT{44, 112, client.Right - 44, 166}
	drawText(hdc, strings.ReplaceAll(msg, "\n", "\r\n"), &tr, DT_LEFT|dtWordBreak)

	if st == updDownloading || st == updInstalling {
		track := RECT{44, 176, client.Right - 44, 184}
		drawPill(hdc, track, colInput, 0, 8)
		if fillW := int32(float64(track.Right-track.Left) * updShown); fillW > 0 {
			drawPill(hdc, RECT{track.Left, track.Top, track.Left + fillW, track.Bottom}, colInk, 0, 8)
		}
		SetTextColor(hdc, colMuted)
		selectObject(hdc, uintptr(fontSub))
		pr := RECT{44, 190, client.Right - 44, 208}
		drawText(hdc, progressLabel(st), &pr, DT_LEFT|DT_SINGLELINE)
	}
	EndPaint(hwnd, &ps)
}

func progressLabel(st updateState) string {
	if st == updInstalling {
		return "100 %"
	}
	done, total := updDone.Load(), updTotal.Load()
	if total <= 0 {
		return fmt.Sprintf("Загружено %.1f МБ", float64(done)/1048576)
	}
	pct := int(math.Round(float64(done) * 100 / float64(total)))
	return fmt.Sprintf("%d %%  ·  %.1f из %.1f МБ", pct, float64(done)/1048576, float64(total)/1048576)
}

// layoutUpdateButtons показывает кнопки, подходящие этапу.
func layoutUpdateButtons(st updateState) {
	switch st {
	case updAvailable:
		MoveWindow(updBtnLater, 200, 224, 92, 36, true)
		setWindowText(updBtnLater, "Позже")
		showWindow(updBtnLater, SW_SHOW)
		showWindow(updBtnOK, SW_SHOW)
	case updUpToDate, updError:
		showWindow(updBtnOK, SW_HIDE)
		MoveWindow(updBtnLater, 300, 224, 96, 36, true)
		setWindowText(updBtnLater, "Закрыть")
		showWindow(updBtnLater, SW_SHOW)
	default:
		showWindow(updBtnOK, SW_HIDE)
		showWindow(updBtnLater, SW_HIDE)
	}
}

// showUpdateWindow задаёт этап и открывает окно. Может вызываться из любого потока:
// само открытие выполняется в UI-потоке (через сообщение главного окна).
func showUpdateWindow(st updateState, msg string) {
	updMu.Lock()
	updSt, updMsg = st, msg
	updMu.Unlock()
	PostMessage(mainHWND, WM_APP_UPDATE_SHOW, 0, 0)
}

// openUpdateWindow показывает окно с анимацией появления (только в UI-потоке).
func openUpdateWindow() {
	if updHWND == 0 {
		return
	}
	updMu.Lock()
	st := updSt
	updMu.Unlock()
	layoutUpdateButtons(st)
	if !IsWindowVisible(updHWND) {
		wa := workAreaAt(POINT{X: 0, Y: 0})
		x := wa.Left + (wa.Right-wa.Left-updWinW)/2
		y := wa.Top + (wa.Bottom-wa.Top-updWinH)/3
		setLayered(updHWND, 0)
		SetWindowPos(updHWND, HWND_TOPMOST, x, y+14, updWinW, updWinH, SWP_NOACTIVATE|SWP_SHOWWINDOW)
		animMove(updHWND, x, y+14, y, updWinW, updWinH, 220)
		SetForegroundWindow(updHWND)
	}
	InvalidateWindow(updHWND)
}

// setUpdateState меняет этап уже открытого окна (вызывается из фоновых потоков).
func setUpdateState(st updateState, msg string) {
	updMu.Lock()
	updSt, updMsg = st, msg
	updMu.Unlock()
	if updHWND == 0 {
		return
	}
	PostMessage(updHWND, WM_APP_UPDATE_STATE, 0, 0)
}

// applyUpdateState выполняется в UI-потоке.
func applyUpdateState() {
	updMu.Lock()
	st := updSt
	updMu.Unlock()
	layoutUpdateButtons(st)
	InvalidateWindow(updHWND)
}

// hideUpdate закрывает окно; во время загрузки и установки окно не закрывается.
func hideUpdate() {
	updMu.Lock()
	st := updSt
	updMu.Unlock()
	if st == updDownloading || st == updInstalling || updHWND == 0 {
		return
	}
	updMu.Lock()
	updSt = updHidden
	updMu.Unlock()
	animWindow(updHWND, 255, 0, 140, true)
}

// updateTick плавно двигает полосу прогресса (вызывается из uiTick).
func updateTick() {
	if updHWND == 0 || !IsWindowVisible(updHWND) {
		return
	}
	updMu.Lock()
	st := updSt
	updMu.Unlock()
	if st != updDownloading && st != updInstalling {
		updShown = 0
		return
	}
	target := 1.0
	if st == updDownloading {
		target = 0
		if total := updTotal.Load(); total > 0 {
			target = math.Min(float64(updDone.Load())/float64(total), 1)
		}
	}
	updShown += (target - updShown) * 0.18
	InvalidateWindow(updHWND)
}
