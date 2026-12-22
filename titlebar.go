//go:build windows

package main

// Собственная шапка окон без рамки Windows: иконка, «–» (свернуть), «×» (закрыть).
// Перетаскивание окна — за шапку.

const (
	tbNone  = 0
	tbMin   = 1
	tbClose = 2
	tbGear  = 3 // настройки (только главное окно)

	colCloseHover = 0x1B1BB9 // приглушённый красный при наведении на «×» (BGR: rgb(185,27,27))
)

var titleHover = map[HWND]int{}

// titleHitAt возвращает, какая кнопка шапки под курсором.
func titleHitAt(w HWND, pt POINT) int {
	if !IsWindowVisible(w) || !hoveredAt(w, pt) {
		return tbNone
	}
	rc := windowRectOf(w)
	ly := pt.Y - rc.Top
	if ly < 0 || ly >= titleBarH {
		return tbNone
	}
	lx := pt.X - rc.Left
	width := rc.Right - rc.Left
	if lx >= width-46 {
		return tbClose
	}
	if lx >= width-92 {
		return tbMin
	}
	if w == mainHWND && lx >= width-130 && lx < width-92 {
		return tbGear
	}
	return tbNone
}

// drawTitleBar рисует шапку окна поверх фона страницы.
func drawTitleBar(hdc HDC, hwnd HWND, rc RECT) {
	hover := titleHover[hwnd]
	if hIcon != 0 {
		DrawIconAt(hdc, 16, 10, hIcon, 16)
	}
	minR := RECT{rc.Right - 92 + 6, 6, rc.Right - 46 - 6, titleBarH - 6}
	closeR := RECT{rc.Right - 46 + 6, 6, rc.Right - 6, titleBarH - 6}
	gearR := RECT{rc.Right - 130 + 4, 6, rc.Right - 92 - 4, titleBarH - 6}
	if hwnd == mainHWND {
		if hover == tbGear {
			drawPill(hdc, gearR, colSoft, 0, 8)
		}
		SetBkMode(hdc, TRANSPARENT)
		selectObject(hdc, uintptr(fontUI))
		if hover == tbGear {
			SetTextColor(hdc, colText)
		} else {
			SetTextColor(hdc, colMuted)
		}
		drawText(hdc, "⚙", &gearR, DT_CENTER|DT_VCENTER|DT_SINGLELINE)
	}
	if hover == tbMin {
		drawPill(hdc, minR, colSoft, 0, 8)
	}
	if hover == tbClose {
		drawPill(hdc, closeR, colCloseHover, 0, 8)
	}
	SetBkMode(hdc, TRANSPARENT)
	selectObject(hdc, uintptr(fontUI))
	SetTextColor(hdc, colMuted)
	if hover == tbMin {
		SetTextColor(hdc, colText)
	}
	drawText(hdc, "–", &minR, DT_CENTER|DT_VCENTER|DT_SINGLELINE)
	SetTextColor(hdc, colMuted)
	if hover == tbClose {
		SetTextColor(hdc, colText)
	}
	drawText(hdc, "×", &closeR, DT_CENTER|DT_VCENTER|DT_SINGLELINE)
}

// miniCloseHit — находится ли курсор над крестиком окна перевода.
func miniCloseHit(pt POINT) bool {
	if !IsWindowVisible(miniHWND) || !hoveredAt(miniHWND, pt) {
		return false
	}
	rc := windowRectOf(miniHWND)
	return pointInRect(miniCloseRC, POINT{pt.X - rc.Left, pt.Y - rc.Top})
}

// titleGearClick — клик по шестерёнке в шапке главного окна.
func titleGearClick(hwnd HWND, lParam uintptr, onClick func()) bool {
	if hwnd != mainHWND {
		return false
	}
	x := int32(int16(lParam & 0xFFFF))
	y := int32(int16((lParam >> 16) & 0xFFFF))
	if y < 0 || y >= titleBarH {
		return false
	}
	var rc RECT
	GetClientRect(hwnd, &rc)
	if x >= rc.Right-130 && x < rc.Right-92 {
		onClick()
		return true
	}
	return false
}

// titleBarClick обрабатывает клик в шапке. Возвращает false, если клик не в шапке.
func titleBarClick(hwnd HWND, lParam uintptr, onClose func()) bool {
	x := int32(int16(lParam & 0xFFFF))
	y := int32(int16((lParam >> 16) & 0xFFFF))
	if y < 0 || y >= titleBarH {
		return false
	}
	var rc RECT
	GetClientRect(hwnd, &rc)
	if x >= rc.Right-46 {
		onClose()
		return true
	}
	if x >= rc.Right-92 {
		ShowWindow(hwnd, SW_MINIMIZE)
		return true
	}
	procReleaseCapture.Call()
	SendMessage(hwnd, wmNCLButton, htCaption, 0)
	return true
}
