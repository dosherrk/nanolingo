//go:build windows

package main

import (
	"strings"
	"sync"
	"unsafe"
)

// Точка, где отпустили мышь после выделения: плашка закрепляется здесь и не едет при прокрутке.
var (
	anchorMu  sync.Mutex
	selAnchor POINT
)

func setSelectionAnchor(pt POINT) {
	anchorMu.Lock()
	selAnchor = pt
	anchorMu.Unlock()
}

func getSelectionAnchor() POINT {
	anchorMu.Lock()
	defer anchorMu.Unlock()
	return selAnchor
}

const (
	popupW            = 128
	popupH            = 34
	popupTimerID      = 1
	popupLifeMs       = 5000
	WM_APP_SHOW_POPUP = WM_APP + 10
	WM_APP_HIDE_POPUP = WM_APP + 11
	WM_APP_OPEN_TEXT  = WM_APP + 14 // текст скопирован по клику, открыть окно перевода
)

var (
	popupVisible bool

	pendingMu   sync.Mutex
	pendingText string
)

// Все операции с окном плашки выполняются в главном потоке (через PostMessage).

func setPendingText(s string) {
	pendingMu.Lock()
	pendingText = s
	pendingMu.Unlock()
}

func getPendingText() string {
	pendingMu.Lock()
	defer pendingMu.Unlock()
	return pendingText
}

func createPopupWindow() {
	cls := mustUTF16("TranslatorPopup")
	wc := WNDCLASSEX{
		LpfnWndProc:   NewCallback(popupWndProc),
		HInstance:     hInstance,
		HIcon:         hIcon,
		HIconSm:       hIcon,
		HCursor:       LoadCursorHand(),
		LpszClassName: cls,
	}
	RegisterClassEx(&wc)

	hwnd, err := CreateWindowEx(
		WS_EX_TOPMOST|WS_EX_TOOLWINDOW|WS_EX_NOACTIVATE|WS_EX_LAYERED,
		cls, mustUTF16("NanoLingo"),
		WS_POPUP,
		-1000, -1000, popupW, popupH,
		0, 0, hInstance, nil,
	)
	if err != nil {
		return
	}
	popupHWND = hwnd
	setLayered(hwnd, 255)
	hoverTargets = append(hoverTargets, hwnd) // плавная подсветка при наведении (uiTick)
	// Без рамки и тени DWM: только сама таблетка (иначе появляется лишний белый контур)
	noFrame := uint32(dwmncrpDisabled)
	procDwmSetWindowAttribute.Call(uintptr(hwnd), dwmwaNCRenderingPolicy, uintptr(unsafe.Pointer(&noFrame)), 4)
	noBorder := uint32(0xFFFFFFFE) // DWMWA_COLOR_NONE
	procDwmSetWindowAttribute.Call(uintptr(hwnd), dwmwaBorderColor, uintptr(unsafe.Pointer(&noBorder)), 4)
	SetWindowRegion(hwnd, CreateRoundRectRegion(0, 0, popupW+1, popupH+1, popupH, popupH))
}

func popupWndProc(hwnd HWND, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case WM_PAINT:
		paintPopup(hwnd)
		return 0
	case WM_LBUTTONUP:
		// Текст копируем только сейчас, по клику на плашку; сам клик не трогает буфер раньше
		hidePopup()
		go func() {
			text := strings.TrimSpace(copySelectionNow())
			if text == "" || len([]rune(text)) > 5000 {
				return
			}
			lastClipboard = text
			setPendingText(text)
			PostMessage(popupHWND, WM_APP_OPEN_TEXT, 0, 0)
		}()
		return 0
	case WM_APP_OPEN_TEXT:
		if text := getPendingText(); text != "" {
			openMini(text)
		}
		return 0
	case WM_TIMER:
		if wParam == popupTimerID {
			hidePopup()
		}
		return 0
	case WM_APP_SHOW_POPUP:
		showPopupNearCursor()
		return 0
	case WM_APP_MOVE_POPUP:
		// Двигаем плашку за выделенным текстом (координаты упакованы в wParam)
		if popupVisible {
			x := int32(uint32(wParam))
			y := int32(uint32(wParam >> 32))
			x, y = clampToWork(POINT{X: x, Y: y}, x, y, popupW, popupH)
			SetWindowPos(hwnd, HWND_TOPMOST, x, y, popupW, popupH, SWP_NOACTIVATE|SWP_NOZORDER)
		}
		return 0
	case WM_APP_HIDE_POPUP, WM_CLOSE:
		hidePopup()
		return 0
	}
	return DefWindowProc(hwnd, msg, wParam, lParam)
}

func paintPopup(hwnd HWND) {
	var ps PAINTSTRUCT
	hdc := BeginPaint(hwnd, &ps)
	var rc RECT
	GetClientRect(hwnd, &rc)
	// Наведение: плавно светлеет заливка и рамка
	t := hoverT[hwnd]
	fillRect(hdc, &rc, brBg)
	drawPill(hdc, rc, lerpColor(colCard, rgb(46, 46, 52), t), lerpColor(colBorder, rgb(113, 113, 122), t), popupH)

	if hIcon != 0 {
		DrawIconAt(hdc, 10, (popupH-16)/2, hIcon, 16)
	}
	SetBkMode(hdc, TRANSPARENT)
	SetTextColor(hdc, lerpColor(colMuted, colText, t))
	selectObject(hdc, uintptr(fontBtn))
	tr := RECT{34, 0, rc.Right - 8, rc.Bottom}
	drawText(hdc, "Translate", &tr, DT_LEFT|DT_VCENTER|DT_SINGLELINE)

	EndPaint(hwnd, &ps)
}

// showPopupNearCursor показывает плашку рядом с курсором (только из главного потока).
func showPopupNearCursor() {
	if popupHWND == 0 {
		return
	}
	pt := getSelectionAnchor()
	x := pt.X + 12
	y := pt.Y + 18

	x, y = clampToWork(pt, x, y, popupW, popupH)

	dbg("плашка: показ")
	// Появление: выезд снизу вверх и проявление
	setLayered(popupHWND, 0)
	SetWindowPos(popupHWND, HWND_TOPMOST, x, y+8, popupW, popupH, SWP_NOACTIVATE|SWP_SHOWWINDOW)
	popupVisible = true
	animMove(popupHWND, x, y+8, y, popupW, popupH, 170)
	startSelectionTracking()
	// Автоскрытие через 5 с (повторный показ сбрасывает таймер)
	SetTimer(popupHWND, popupTimerID, popupLifeMs)
}

func hidePopup() {
	if popupHWND == 0 {
		return
	}
	KillTimer(popupHWND, popupTimerID)
	animWindow(popupHWND, 255, 0, 110, true)
	popupVisible = false
}

func pointInPopup(pt POINT) bool {
	if popupHWND == 0 {
		return false
	}
	var rc RECT
	GetWindowRect(popupHWND, &rc)
	return pt.X >= rc.Left && pt.X < rc.Right && pt.Y >= rc.Top && pt.Y < rc.Bottom
}
