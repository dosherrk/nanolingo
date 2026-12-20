//go:build windows

package main

// Собственный выпадающий список в стиле приложения (вместо системного меню).

const (
	ddItemH        = 34
	ddPad          = 6
	ddMaxVisible   = 8
	ddMinW         = 220
	WM_APP_DD_HIDE = WM_APP + 12
	WM_MOUSEMOVE   = 0x0200
	WM_MOUSEWHEEL  = 0x020A
)

var (
	ddHWND     HWND
	ddVisible  bool
	ddItems    []string
	ddSelected int
	ddHover    int
	ddScroll   int
	ddScrollF  float64 // плавная позиция прокрутки (для анимации)
	ddOnPick   func(int)
	ddAnchor   RECT
	ddOwnerBtn HWND
)

func createDropdownWindow() {
	cls := mustUTF16("TranslatorDropdown")
	wc := WNDCLASSEX{
		LpfnWndProc:   NewCallback(ddWndProc),
		HInstance:     hInstance,
		HCursor:       LoadCursorHand(),
		LpszClassName: cls,
	}
	RegisterClassEx(&wc)
	hwnd, err := CreateWindowEx(
		WS_EX_TOPMOST|WS_EX_TOOLWINDOW|WS_EX_NOACTIVATE|WS_EX_LAYERED,
		cls, mustUTF16(""), WS_POPUP,
		-1000, -1000, ddMinW, 100,
		0, 0, hInstance, nil,
	)
	if err == nil {
		ddHWND = hwnd
		setLayered(hwnd, 255)
	}
}

// toggleDropdown открывает список у кнопки или закрывает, если он уже открыт этой кнопкой.
func toggleDropdown(btn HWND, items []string, current int, onPick func(int)) {
	if ddVisible && ddOwnerBtn == btn {
		ddHide()
		return
	}
	ddShow(windowRectOf(btn), btn, items, current, onPick)
}

// ddShow показывает список под прямоугольником anchor (экранные координаты).
func ddShow(anchor RECT, ownerBtn HWND, items []string, selected int, onPick func(int)) {
	if ddHWND == 0 || len(items) == 0 {
		return
	}
	ddItems = items
	ddSelected = selected
	ddHover = selected
	ddOnPick = onPick
	ddAnchor = anchor
	ddOwnerBtn = ownerBtn
	ddScroll = 0
	if selected >= ddMaxVisible {
		ddScroll = selected - ddMaxVisible + 1
	}
	clampDDScroll()

	w := anchor.Right - anchor.Left
	if w < ddMinW {
		w = ddMinW
	}
	visible := min(len(items), ddMaxVisible)
	h := int32(visible*ddItemH + 2*ddPad)

	x := anchor.Left
	y := anchor.Bottom + 6
	wa := workAreaAt(POINT{X: anchor.Left, Y: anchor.Top})
	sw, sh := wa.Right, wa.Bottom
	if y+h > sh {
		y = anchor.Top - h - 6
	}
	if x+w > sw {
		x = sw - w - 8
	}
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}

	SetWindowRegion(ddHWND, CreateRoundRectRegion(0, 0, w+1, h+1, 14, 14))
	ddVisible = true
	ddScrollF = float64(ddScroll)
	setLayered(ddHWND, 0)
	SetWindowPos(ddHWND, HWND_TOPMOST, x, y+8, w, h, SWP_NOACTIVATE|SWP_SHOWWINDOW)
	animMove(ddHWND, x, y+8, y, w, h, 150)
	InvalidateWindow(ddHWND)
}

func ddHide() {
	if ddHWND == 0 {
		return
	}
	animWindow(ddHWND, 255, 0, 110, true)
	ddVisible = false
	ddOnPick = nil
}

func clampDDScroll() {
	maxScroll := len(ddItems) - ddMaxVisible
	if maxScroll < 0 {
		maxScroll = 0
	}
	if ddScroll > maxScroll {
		ddScroll = maxScroll
	}
	if ddScroll < 0 {
		ddScroll = 0
	}
}

// ddRowAt возвращает индекс пункта под координатой y окна списка или -1.
func ddRowAt(y int32) int {
	y -= ddPad
	if y < 0 {
		return -1
	}
	slot := int(y) / ddItemH
	if slot >= min(len(ddItems), ddMaxVisible) {
		return -1
	}
	row := slot + ddScroll
	if row < 0 || row >= len(ddItems) {
		return -1
	}
	return row
}

func ddWndProc(hwnd HWND, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case WM_PAINT:
		paintDropdown(hwnd)
		return 0
	case WM_MOUSEMOVE:
		if idx := ddRowAt(int32(int16(lParam >> 16))); idx != ddHover {
			ddHover = idx
			InvalidateWindow(hwnd)
		}
		return 0
	case WM_MOUSEWHEEL:
		if int16(wParam>>16) < 0 {
			ddScroll++
		} else {
			ddScroll--
		}
		clampDDScroll()
		InvalidateWindow(hwnd)
		return 0
	case WM_LBUTTONUP:
		idx := ddRowAt(int32(int16(lParam >> 16)))
		if idx >= 0 {
			cb := ddOnPick
			ddHide()
			if cb != nil {
				cb(idx)
			}
		}
		return 0
	case WM_APP_DD_HIDE, WM_CLOSE:
		ddHide()
		return 0
	}
	return DefWindowProc(hwnd, msg, wParam, lParam)
}

func paintDropdown(hwnd HWND) {
	var ps PAINTSTRUCT
	hdc := BeginPaint(hwnd, &ps)
	var rc RECT
	GetClientRect(hwnd, &rc)
	drawPill(hdc, rc, colCard, colBorder, 14)

	SetBkMode(hdc, TRANSPARENT)
	// Строки рисуются с дробной прокруткой, чтобы анимация была плавной
	base := ddScrollF
	first := int(base)
	for idx := first; idx < len(ddItems) && idx <= first+ddMaxVisible+1; idx++ {
		top := int32(float64(ddPad) + (float64(idx)-base)*float64(ddItemH))
		if top+ddItemH <= 0 || top >= rc.Bottom {
			continue
		}
		if idx == ddHover {
			row := RECT{ddPad, top, rc.Right - ddPad, top + ddItemH}
			drawPill(hdc, row, colSoft, 0, 10)
		}
		selectObject(hdc, uintptr(fontUI))
		SetTextColor(hdc, colText)
		tr := RECT{ddPad + 12, top, rc.Right - ddPad - 30, top + ddItemH}
		drawText(hdc, ddItems[idx], &tr, DT_LEFT|DT_VCENTER|DT_SINGLELINE)
		if idx == ddSelected {
			ck := RECT{rc.Right - ddPad - 28, top, rc.Right - ddPad - 8, top + ddItemH}
			selectObject(hdc, uintptr(fontBtn))
			drawText(hdc, "✓", &ck, DT_CENTER|DT_VCENTER|DT_SINGLELINE)
		}
	}
	EndPaint(hwnd, &ps)
}

// --- Вспомогательные функции проверки попадания точки ---

func windowRectOf(h HWND) RECT {
	var rc RECT
	GetWindowRect(h, &rc)
	return rc
}

func pointInRect(rc RECT, pt POINT) bool {
	return pt.X >= rc.Left && pt.X < rc.Right && pt.Y >= rc.Top && pt.Y < rc.Bottom
}

func pointInWindow(h HWND, pt POINT) bool {
	if h == 0 {
		return false
	}
	return pointInRect(windowRectOf(h), pt)
}
