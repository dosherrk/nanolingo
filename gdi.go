//go:build windows

package main

import (
	"syscall"
	"unsafe"
)

const (
	WM_DRAWITEM       = 0x002B
	WM_LBUTTONDOWN    = 0x0201
	WM_CTLCOLOREDIT   = 0x0133
	WM_CTLCOLORBTN    = 0x0135
	WM_CTLCOLORSTATIC = 0x0138

	EM_SETMARGINS  = 0x00D3
	EC_LEFTMARGIN  = 0x0001
	EC_RIGHTMARGIN = 0x0002

	BS_OWNERDRAW = 0x0000000B
	WS_TABSTOP   = 0x00010000
	ODS_SELECTED = 0x0001

	DT_LEFT       = 0x0000
	DT_RIGHT      = 0x0002
	DT_CENTER     = 0x0001
	DT_VCENTER    = 0x0004
	DT_SINGLELINE = 0x0020

	TRANSPARENT    = 1
	NULL_PEN       = 8
	PS_SOLID       = 0
	DI_NORMAL      = 0x0003
	SWP_SHOWWINDOW = 0x0040
	IDC_HAND       = 32649

	FW_NORMAL   = 400
	FW_MEDIUM   = 500
	FW_SEMIBOLD = 600
	FW_BOLD     = 700
)

var (
	procCreateFontW                = gdi32.NewProc("CreateFontW")
	procSelectObject               = gdi32.NewProc("SelectObject")
	procDeleteObject               = gdi32.NewProc("DeleteObject")
	procCreateSolidBrush           = gdi32.NewProc("CreateSolidBrush")
	procCreatePen                  = gdi32.NewProc("CreatePen")
	procCreateRoundRectRgn         = gdi32.NewProc("CreateRoundRectRgn")
	procRoundRect                  = gdi32.NewProc("RoundRect")
	procSetTextColor               = gdi32.NewProc("SetTextColor")
	procSetBkColor                 = gdi32.NewProc("SetBkColor")
	procSetBkMode                  = gdi32.NewProc("SetBkMode")
	procBeginPaint                 = user32.NewProc("BeginPaint")
	procEndPaint                   = user32.NewProc("EndPaint")
	procFillRect                   = user32.NewProc("FillRect")
	procDrawTextW                  = user32.NewProc("DrawTextW")
	procDrawIconEx                 = user32.NewProc("DrawIconEx")
	procGetClientRect              = user32.NewProc("GetClientRect")
	procGetWindowRect              = user32.NewProc("GetWindowRect")
	procSetWindowRgn               = user32.NewProc("SetWindowRgn")
	procAdjustWindowRect           = user32.NewProc("AdjustWindowRect")
	procSetProcessDPIAware         = user32.NewProc("SetProcessDPIAware")
	procInvalidateRect             = user32.NewProc("InvalidateRect")
	procGetClipboardSequenceNumber = user32.NewProc("GetClipboardSequenceNumber")
	procGetTickCount               = kernel32.NewProc("GetTickCount")
	procDwmSetWindowAttribute      = syscall.NewLazyDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute")
)

type HDC uintptr
type HRGN uintptr

type DRAWITEMSTRUCT struct {
	CtlType    uint32
	CtlID      uint32
	ItemID     uint32
	ItemAction uint32
	ItemState  uint32
	HwndItem   HWND
	HDC        HDC
	RcItem     RECT
	ItemData   uintptr
}

type PAINTSTRUCT struct {
	Hdc         HDC
	FErase      int32
	RcPaint     RECT
	FRestore    int32
	FIncUpdate  int32
	RgbReserved [32]byte
}

func rgb(r, g, b uint8) uint32 {
	return uint32(r) | uint32(g)<<8 | uint32(b)<<16
}

// Тёмная палитра в стиле arena.ai: почти чёрный фон, тёмно-серые карточки,
// тонкие рамки, светлые основные кнопки.
var (
	colBg          = rgb(9, 9, 11)      // фон страницы
	colCard        = rgb(24, 24, 27)    // карточки и выпадающие списки
	colInput       = rgb(18, 18, 21)    // поля ввода внутри карточек (мягче)
	colBorder      = rgb(30, 30, 33)    // рамки (тонкие)
	colFieldBorder = rgb(24, 24, 27)    // рамка полей ввода (мягче)
	colSoft        = rgb(39, 39, 42)    // наведение в списках
	colPressed     = rgb(52, 52, 56)    // нажатая кнопка
	colInk         = rgb(250, 250, 250) // основная (светлая) кнопка
	colInkSoft     = rgb(212, 212, 216) // нажатая основная кнопка
	colOnInk       = rgb(9, 9, 11)      // текст на светлой кнопке
	colText        = rgb(250, 250, 250) // основной текст
	colMuted       = rgb(161, 161, 170) // подписи
	colDanger      = rgb(248, 113, 113) // ошибки
)

const (
	kindSecondary = iota
	kindPrimary
	kindSelector
	kindCheck
	kindIcon
	kindSwap
)

var (
	brBg    HBRUSH
	brCard  HBRUSH
	brInput HBRUSH
	brInk   HBRUSH

	fontTitle HFONT
	fontSub   HFONT
	fontUI    HFONT
	fontLabel HFONT
	fontBtn   HFONT
	fontBody  HFONT
)

// initUI создаёт кисти и шрифты. Вызывается один раз при старте.
func initUI() {
	brBg = createSolidBrush(colBg)
	brCard = createSolidBrush(colCard)
	brInput = createSolidBrush(colInput)
	brInk = createSolidBrush(colInk)

	fontTitle = createFont(-24, FW_SEMIBOLD)
	fontSub = createFont(-13, FW_NORMAL)
	fontUI = createFont(-14, FW_NORMAL)
	fontLabel = createFont(-12, FW_MEDIUM)
	fontBtn = createFont(-14, FW_SEMIBOLD)
	fontBody = createFont(-15, FW_NORMAL)

	hFont = fontUI
}

func createFont(height int32, weight int32) HFONT {
	face, _ := syscall.UTF16PtrFromString(fontFace())
	r, _, _ := procCreateFontW.Call(
		uintptr(height), 0, 0, 0, uintptr(weight),
		0, 0, 0, 1, 0, 0, 5, 0,
		uintptr(unsafe.Pointer(face)),
	)
	return HFONT(r)
}

func createSolidBrush(c uint32) HBRUSH {
	r, _, _ := procCreateSolidBrush.Call(uintptr(c))
	return HBRUSH(r)
}

func createPen(c uint32) uintptr {
	r, _, _ := procCreatePen.Call(PS_SOLID, 1, uintptr(c))
	return r
}

func selectObject(hdc HDC, obj uintptr) uintptr {
	r, _, _ := procSelectObject.Call(uintptr(hdc), obj)
	return r
}

func DeleteObject(obj uintptr) {
	procDeleteObject.Call(obj)
}

func SetTextColor(hdc HDC, c uint32) {
	procSetTextColor.Call(uintptr(hdc), uintptr(c))
}

func SetBkColor(hdc HDC, c uint32) {
	procSetBkColor.Call(uintptr(hdc), uintptr(c))
}

func SetBkMode(hdc HDC, mode int32) {
	procSetBkMode.Call(uintptr(hdc), uintptr(mode))
}

func BeginPaint(h HWND, ps *PAINTSTRUCT) HDC {
	r, _, _ := procBeginPaint.Call(uintptr(h), uintptr(unsafe.Pointer(ps)))
	return HDC(r)
}

func EndPaint(h HWND, ps *PAINTSTRUCT) {
	procEndPaint.Call(uintptr(h), uintptr(unsafe.Pointer(ps)))
}

func fillRect(hdc HDC, rc *RECT, br HBRUSH) {
	procFillRect.Call(uintptr(hdc), uintptr(unsafe.Pointer(rc)), uintptr(br))
}

func drawText(hdc HDC, text string, rc *RECT, format uint32) {
	buf, _ := syscall.UTF16FromString(text)
	procDrawTextW.Call(
		uintptr(hdc),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)-1),
		uintptr(unsafe.Pointer(rc)),
		uintptr(format),
	)
}

func DrawIconAt(hdc HDC, x, y int32, icon HICON, size int32) {
	procDrawIconEx.Call(uintptr(hdc), uintptr(x), uintptr(y), uintptr(icon), uintptr(size), uintptr(size), 0, 0, DI_NORMAL)
}

func GetClientRect(h HWND, rc *RECT) {
	procGetClientRect.Call(uintptr(h), uintptr(unsafe.Pointer(rc)))
}

func GetWindowRect(h HWND, rc *RECT) {
	procGetWindowRect.Call(uintptr(h), uintptr(unsafe.Pointer(rc)))
}

func AdjustWindowRect(rc *RECT, style uint32) {
	procAdjustWindowRect.Call(uintptr(unsafe.Pointer(rc)), uintptr(style), 0)
}

func SetWindowRegion(h HWND, rgn HRGN) {
	procSetWindowRgn.Call(uintptr(h), uintptr(rgn), 1)
}

func CreateRoundRectRegion(l, t, r, b, w, h int32) HRGN {
	rg, _, _ := procCreateRoundRectRgn.Call(uintptr(l), uintptr(t), uintptr(r), uintptr(b), uintptr(w), uintptr(h))
	return HRGN(rg)
}

func InvalidateWindow(h HWND) {
	if h != 0 {
		procInvalidateRect.Call(uintptr(h), 0, 1)
	}
}

// applyDarkTitleBar включает тёмную строку заголовка окна (Windows 10 1809+ / 11).
func applyDarkTitleBar(h HWND) {
	if h == 0 {
		return
	}
	on := int32(1)
	// 20 — DWMWA_USE_IMMERSIVE_DARK_MODE (новые сборки), 19 — для старых Windows 10
	if r, _, _ := procDwmSetWindowAttribute.Call(uintptr(h), 20, uintptr(unsafe.Pointer(&on)), 4); r != 0 {
		procDwmSetWindowAttribute.Call(uintptr(h), 19, uintptr(unsafe.Pointer(&on)), 4)
	}
}

func SetProcessDPIAware() {
	procSetProcessDPIAware.Call()
}

func GetTickCount() uint32 {
	r, _, _ := procGetTickCount.Call()
	return uint32(r)
}

func ClipboardSequence() uint32 {
	r, _, _ := procGetClipboardSequenceNumber.Call()
	return uint32(r)
}

func LoadCursorHand() HCURSOR {
	r, _, _ := procLoadCursorW.Call(0, IDC_HAND)
	return HCURSOR(r)
}

// drawPill рисует скруглённый прямоугольник с заливкой и (опционально) рамкой.
func drawPill(hdc HDC, rc RECT, fill uint32, border uint32, radius int32) {
	brush := createSolidBrush(fill)
	oldBrush := selectObject(hdc, uintptr(brush))

	var pen uintptr
	if border != 0 {
		pen = createPen(border)
	} else {
		pen = uintptr(GetStockObject(NULL_PEN))
	}
	oldPen := selectObject(hdc, pen)

	procRoundRect.Call(uintptr(hdc), uintptr(rc.Left), uintptr(rc.Top), uintptr(rc.Right), uintptr(rc.Bottom), uintptr(radius), uintptr(radius))

	selectObject(hdc, oldPen)
	selectObject(hdc, oldBrush)
	DeleteObject(uintptr(brush))
	if border != 0 {
		DeleteObject(pen)
	}
}

// drawCard рисует карточку со скруглёнными углами и тонкой рамкой.
func drawCard(hdc HDC, rc RECT) {
	drawPill(hdc, rc, colCard, colBorder, 16)
}

// drawHeader рисует заголовок страницы и подзаголовок.
func drawHeader(hdc HDC, title, sub string, right int32) {
	SetBkMode(hdc, TRANSPARENT)

	selectObject(hdc, uintptr(fontTitle))
	SetTextColor(hdc, colText)
	t := RECT{24, 46, right - 24, 80}
	drawText(hdc, title, &t, DT_LEFT|DT_VCENTER|DT_SINGLELINE)

	selectObject(hdc, uintptr(fontSub))
	SetTextColor(hdc, colMuted)
	s := RECT{24, 80, right - 24, 100}
	drawText(hdc, sub, &s, DT_LEFT|DT_VCENTER|DT_SINGLELINE)
}

// buttonKind определяет внешний вид кнопки по её ID.
func buttonKind(id int) int {
	switch id {
	case IDC_TRANSLATE, IDC_SET_SAVE, IDC_UPD_OK:
		return kindPrimary
	case IDC_LANG_BTN, IDC_PROV_BTN, IDC_SET_LANG_BTN, IDC_SET_PROV_BTN, IDC_MINI_SRC, IDC_MINI_DST, IDC_MAIN_SRC:
		return kindSelector
	case IDC_SET_AUTO, IDC_SET_AUTOSTART:
		return kindCheck
	case IDC_COPY, IDC_MINI_COPY:
		return kindIcon
	case IDC_MAIN_SWAP:
		return kindSwap
	}
	return kindSecondary
}

// drawButton рисует кнопки в стиле arena.ai (тёмная тема). Наведение меняет цвет плавно.
func drawButton(dis *DRAWITEMSTRUCT) {
	id := int(dis.CtlID)
	kind := buttonKind(id)
	if kind == kindCheck {
		drawCheckbox(dis)
		return
	}
	pressed := dis.ItemState&ODS_SELECTED != 0
	rc := dis.RcItem
	hdc := dis.HDC

	// Фон под скруглёнными углами: карточка или страница
	bgBrush := brBg
	if id == IDC_SET_LANG_BTN || id == IDC_SET_PROV_BTN || id == IDC_MINI_COPY || id == IDC_SET_UPDATE || id == IDC_COPY || id == IDC_MAIN_SRC || id == IDC_LANG_BTN {
		bgBrush = brCard
	}
	fillRect(hdc, &rc, bgBrush)

	t := hoverT[dis.HwndItem]
	var base, hover, press, border, fg uint32
	if kind == kindPrimary {
		base, hover, press, border, fg = colInk, rgb(228, 228, 231), colInkSoft, 0, colOnInk
	} else if kind == kindIcon {
		base, hover, press, border, fg = colCard, colSoft, colPressed, 0, colText
	} else if kind == kindSwap {
		base, hover, press, border, fg = colCard, colSoft, colPressed, 0, colText
	} else {
		base, hover, press, border, fg = colCard, colSoft, colPressed, colBorder, colText
	}
	fill := lerpColor(base, hover, t)
	if pressed {
		fill = press
	}
	drawPill(hdc, rc, fill, border, (rc.Bottom-rc.Top)/2)

	selectObject(hdc, uintptr(fontBtn))
	SetTextColor(hdc, fg)
	SetBkMode(hdc, TRANSPARENT)
	text := getWindowText(dis.HwndItem)

	if kind == kindIcon {
		drawCopyIcon(hdc, rc, fill)
		return
	}

	if kind == kindSelector {
		tr := rc
		tr.Left += 16
		tr.Right -= 34
		drawText(hdc, text, &tr, DT_LEFT|DT_VCENTER|DT_SINGLELINE)
		ch := RECT{rc.Right - 34, rc.Top, rc.Right - 12, rc.Bottom}
		SetTextColor(hdc, colMuted)
		drawText(hdc, "▾", &ch, DT_CENTER|DT_VCENTER|DT_SINGLELINE)
	} else {
		drawText(hdc, text, &rc, DT_CENTER|DT_VCENTER|DT_SINGLELINE)
	}
}

// drawCheckbox рисует переключатель в стиле приложения: квадрат со скруглением и галочкой.
func drawCheckbox(dis *DRAWITEMSTRUCT) {
	rc := dis.RcItem
	hdc := dis.HDC
	fillRect(hdc, &rc, brCard)

	checked := getCheck(dis.HwndItem)
	box := RECT{rc.Left, rc.Top + (rc.Bottom-rc.Top-18)/2, rc.Left + 18, rc.Top + (rc.Bottom-rc.Top-18)/2 + 18}
	if checked {
		drawPill(hdc, box, colInk, 0, 6)
	} else {
		drawPill(hdc, box, colInput, colBorder, 6)
	}
	if checked {
		selectObject(hdc, uintptr(fontBtn))
		SetTextColor(hdc, colOnInk)
		SetBkMode(hdc, TRANSPARENT)
		drawText(hdc, "✓", &box, DT_CENTER|DT_VCENTER|DT_SINGLELINE)
	}

	selectObject(hdc, uintptr(fontUI))
	SetTextColor(hdc, colText)
	SetBkMode(hdc, TRANSPARENT)
	tr := RECT{rc.Left + 28, rc.Top, rc.Right, rc.Bottom}
	drawText(hdc, getWindowText(dis.HwndItem), &tr, DT_LEFT|DT_VCENTER|DT_SINGLELINE)
}

// drawCopyIcon рисует значок «копировать» (два листа) внутри квадратной кнопки.
func drawCopyIcon(hdc HDC, rc RECT, fill uint32) {
	cx := rc.Left + (rc.Right-rc.Left)/2
	cy := rc.Top + (rc.Bottom-rc.Top)/2
	back := RECT{cx - 7, cy - 8, cx + 3, cy + 2}
	front := RECT{cx - 3, cy - 3, cx + 7, cy + 7}
	drawPill(hdc, back, fill, colMuted, 3)
	drawPill(hdc, front, fill, colText, 3)
}
