//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"unsafe"
)

// Компактное окно перевода без рамки Windows: своя шапка, кнопка закрытия,
// перетаскивание за шапку и скруглённые углы.

const (
	IDC_MINI_ORIG  = 501
	IDC_MINI_TRANS = 502
	IDC_MINI_COPY  = 503
	IDC_MINI_SRC   = 504
	IDC_MINI_DST   = 505
	IDC_MINI_SWAP  = 506

	miniClientW = 420
	miniClientH = 356
	miniMinW    = 320
	miniMinH    = 320
	miniLangY   = 52 // строка выбора языков
	miniLangH   = 32
	miniCard1Y  = 94
	miniCard2Y  = 190

	wmNCCalcSize    = 0x0083
	wmGetMinMaxInfo = 0x0024
	wsThickFrame    = 0x00040000
	miniHeaderH     = 44
	miniRadius      = 18
	htCaption       = 2
	wmNCLButton     = 0x00A1
)

var (
	miniHWND, miniOrig, miniTrans, miniStatus HWND
	miniOuterW, miniOuterH                    int32
	miniCloseRC                               RECT
	miniCopyBtn                               HWND
	miniSrcBtn, miniDstBtn, miniSwapBtn       HWND
	miniSrc, miniDst                          string // коды языков окна перевода ("auto" — определить)
	miniLastOK                                bool   // последний перевод удался (можно поменять местами)

	procReleaseCapture = user32.NewProc("ReleaseCapture")
)

// fontFace выбирает Segoe UI Variable (есть в Windows 11), иначе Segoe UI.
func fontFace() string {
	if _, err := os.Stat(filepath.Join(os.Getenv("WINDIR"), "Fonts", "SegoeUIVariable.ttf")); err == nil {
		return "Segoe UI Variable Text"
	}
	return "Segoe UI"
}

func createMiniWindow() {
	miniSrc = "auto"
	miniDst = cfg.TargetLang
	cls := mustUTF16("TranslatorMini")
	wc := WNDCLASSEX{
		LpfnWndProc:   NewCallback(miniWndProc),
		HInstance:     hInstance,
		HIcon:         hIcon,
		HIconSm:       hIcon,
		HCursor:       LoadCursorArrow(),
		HbrBackground: brBg,
		LpszClassName: cls,
	}
	RegisterClassEx(&wc)

	// Без рамки и заголовка Windows
	miniOuterW = miniClientW
	miniOuterH = miniClientH

	hwnd, err := CreateWindowEx(WS_EX_TOOLWINDOW|WS_EX_LAYERED, cls, mustUTF16("Перевод — NanoLingo"), WS_POPUP|wsThickFrame,
		0, 0, miniOuterW, miniOuterH, 0, 0, hInstance, nil)
	if err != nil {
		return
	}
	miniHWND = hwnd
	// Без системной рамки DWM (белая обводка при переключении окон); растягивание по краям работает
	noFrame := uint32(dwmncrpDisabled)
	procDwmSetWindowAttribute.Call(uintptr(hwnd), dwmwaNCRenderingPolicy, uintptr(unsafe.Pointer(&noFrame)), 4)
	noBorder := uint32(0xFFFFFFFE) // DWMWA_COLOR_NONE (Windows 11)
	procDwmSetWindowAttribute.Call(uintptr(hwnd), dwmwaBorderColor, uintptr(unsafe.Pointer(&noBorder)), 4)
	setLayered(hwnd, 255)
	SetWindowRegion(hwnd, CreateRoundRectRegion(0, 0, miniOuterW+1, miniOuterH+1, miniRadius, miniRadius))
	showWindow(hwnd, SW_HIDE)
}

func buildMiniControls(parent HWND) {
	miniOrig = makeTextView(parent, "", 22, 62, 376, 64, IDC_MINI_ORIG, true)
	miniTrans = makeTextView(parent, "", 22, 156, 376, 94, IDC_MINI_TRANS, true)

	miniSrcBtn = makeButton(parent, "", 22, miniLangY, 150, miniLangH, IDC_MINI_SRC)
	miniSwapBtn = makeButton(parent, "↔", 180, miniLangY, 40, miniLangH, IDC_MINI_SWAP)
	miniDstBtn = makeButton(parent, "", 228, miniLangY, 150, miniLangH, IDC_MINI_DST)
	updateMiniLangButtons()

	// Статус скрыт: ошибки выводятся в поле перевода
	miniStatus = makeStatus(parent, "", 22, 258, 256, 32, colMuted, brCard)
	showWindow(miniStatus, SW_HIDE)
	// Иконка «копировать» в правом нижнем углу карточки перевода
	miniCopyBtn = makeButton(parent, "", 0, 0, 28, 28, IDC_MINI_COPY)
	layoutMini(miniClientW, miniClientH)
}

func miniWndProc(hwnd HWND, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case WM_CREATE:
		buildMiniControls(hwnd)
		return 0
	case WM_NCHITTEST:
		return miniHitTest(hwnd, lParam)
	case wmNCCalcSize:
		// Без рамки Windows: клиентская область занимает всё окно (растягивание работает по краям)
		if wParam != 0 {
			return 0
		}
	case wmGetMinMaxInfo:
		mmi := (*[10]int32)(unsafe.Pointer(lParam))
		mmi[6] = miniMinW
		mmi[7] = miniMinH
		return 0
	case WM_SIZE:
		w := int32(lParam & 0xFFFF)
		h := int32((lParam >> 16) & 0xFFFF)
		layoutMini(w, h)
		SetWindowRegion(hwnd, CreateRoundRectRegion(0, 0, w+1, h+1, miniRadius, miniRadius))
		InvalidateWindow(hwnd)
		return 0
	case WM_PAINT:
		var ps PAINTSTRUCT
		hdc := BeginPaint(hwnd, &ps)
		var client RECT
		GetClientRect(hwnd, &client)
		fillRect(hdc, &client, brBg)
		// Шапка: название и кнопка закрытия
		SetBkMode(hdc, TRANSPARENT)
		selectObject(hdc, uintptr(fontSub))
		SetTextColor(hdc, colMuted)
		title := RECT{18, 0, client.Right - 60, miniHeaderH}
		drawText(hdc, "Перевод", &title, DT_LEFT|DT_VCENTER|DT_SINGLELINE)
		selectObject(hdc, uintptr(fontUI))
		if titleHover[hwnd] == tbClose {
			drawPill(hdc, miniCloseRC, colCloseHover, 0, 8)
		}
		SetTextColor(hdc, colMuted)
		if titleHover[hwnd] == tbClose {
			SetTextColor(hdc, colText)
		}
		drawText(hdc, "×", &miniCloseRC, DT_CENTER|DT_VCENTER|DT_SINGLELINE)
		// Карточки
		drawCard(hdc, RECT{12, miniCard1Y, client.Right - 12, miniCard1Y + 84})
		drawCard(hdc, RECT{12, miniCard2Y, client.Right - 12, client.Bottom - 12})
		EndPaint(hwnd, &ps)
		return 0
	case WM_CTLCOLORSTATIC, WM_CTLCOLORBTN:
		return ctlColorStatic(wParam, lParam)
	case WM_CTLCOLOREDIT:
		return ctlColorEdit(wParam)
	case WM_DRAWITEM:
		drawButton((*DRAWITEMSTRUCT)(unsafe.Pointer(lParam)))
		return 1
	case WM_LBUTTONDOWN:
		x := int32(int16(lParam & 0xFFFF))
		y := int32(int16((lParam >> 16) & 0xFFFF))
		pt := POINT{x, y}
		if pointInRect(miniCloseRC, pt) {
			hideMini()
			return 0
		}
		if y < miniHeaderH {
			// Перетаскивание окна за шапку
			procReleaseCapture.Call()
			SendMessage(hwnd, wmNCLButton, htCaption, 0)
		}
		return 0
	case WM_COMMAND:
		switch int(uint16(wParam & 0xFFFF)) {
		case IDC_MINI_COPY:
			if text := getEditText(miniTrans); text != "" && writeClipboard(text) == nil {
				setWindowText(miniStatus, "Перевод скопирован")
			}
		case IDC_MINI_SRC:
			items := append([]string{"Определить язык"}, langNames()...)
			sel := 0
			if miniSrc != "auto" {
				sel = LangIndex(miniSrc) + 1
			}
			toggleDropdown(miniSrcBtn, items, sel, func(i int) {
				if i == 0 {
					miniSrc = "auto"
				} else {
					miniSrc = Languages[i-1].Code
				}
				updateMiniLangButtons()
				miniRetranslate()
			})
		case IDC_MINI_DST:
			toggleDropdown(miniDstBtn, langNames(), LangIndex(miniDst), func(i int) {
				miniDst = Languages[i].Code
				updateMiniLangButtons()
				miniRetranslate()
			})
		case IDC_MINI_SWAP:
			miniSwap()
		}
		return 0
	case WM_CLOSE:
		hideMini()
		return 0
	}
	return DefWindowProc(hwnd, msg, wParam, lParam)
}

// layoutMini расставляет элементы окна перевода под текущий размер.
func layoutMini(w, h int32) {
	miniOuterW = w
	miniOuterH = h
	miniCloseRC = RECT{w - 44, 6, w - 8, miniHeaderH - 6}
	if miniSrcBtn != 0 {
		// Строка языков: [источник] [↔] [перевод]; кнопки растягиваются вместе с окном
		swapW, gap := int32(40), int32(8)
		btnW := (w - 44 - swapW - 2*gap) / 2
		MoveWindow(miniSrcBtn, 22, miniLangY, btnW, miniLangH, true)
		MoveWindow(miniSwapBtn, 22+btnW+gap, miniLangY, swapW, miniLangH, true)
		MoveWindow(miniDstBtn, 22+btnW+gap+swapW+gap, miniLangY, btnW, miniLangH, true)
	}
	if miniOrig != 0 {
		MoveWindow(miniOrig, 22, miniCard1Y+10, w-44, 64, true)
	}
	iconTop := h - 48 // иконка копирования в правом нижнем углу карточки перевода
	if miniTrans != 0 {
		MoveWindow(miniTrans, 22, miniCard2Y+10, w-44, iconTop-6-(miniCard2Y+10), true)
	}
	if miniCopyBtn != 0 {
		MoveWindow(miniCopyBtn, w-48, iconTop, 28, 28, true)
	}
}

// updateMiniLangButtons обновляет подписи кнопок языков.
func updateMiniLangButtons() {
	src := "Определить язык"
	if miniSrc != "auto" {
		src = langName(miniSrc)
	}
	if miniSrcBtn != 0 {
		setWindowText(miniSrcBtn, src)
	}
	if miniDstBtn != 0 {
		setWindowText(miniDstBtn, langName(miniDst))
	}
}

// miniSwap меняет языки местами. Если перевод уже готов, он становится исходным текстом.
func miniSwap() {
	orig := getEditText(miniOrig)
	trans := getEditText(miniTrans)
	oldSrc, oldDst := miniSrc, miniDst
	miniSrc = oldDst
	if oldSrc == "auto" {
		// Язык оригинала заранее неизвестен: новый перевод берём на противоположный язык
		if oldDst == "ru" {
			miniDst = "en"
		} else {
			miniDst = "ru"
		}
	} else {
		miniDst = oldSrc
	}
	updateMiniLangButtons()

	text := orig
	if miniLastOK && trans != "" {
		text = trans
		setEditText(miniOrig, trans)
	}
	if text == "" {
		return
	}
	miniRun(text)
}

// miniRetranslate повторно переводит текст в окне после смены языка.
func miniRetranslate() {
	if text := getEditText(miniOrig); text != "" {
		miniRun(text)
	}
}

// miniRun переводит текст с выбранными языками и выводит результат.
func miniRun(text string) {
	setEditText(miniTrans, "")
	setWindowText(miniStatus, "Переводим…")
	miniLastOK = false
	provider := cfg.Provider
	src, dst := miniSrc, miniDst
	cfgCopy := *cfg
	go func() {
		res, err := Translate(provider, text, src, dst, &cfgCopy)
		if err != nil {
			setEditText(miniTrans, err.Error())
			setWindowText(miniStatus, "Ошибка перевода")
			return
		}
		miniLastOK = true
		setEditText(miniTrans, res.Text)
		from := "Определить язык"
		if src != "auto" {
			from = langName(src)
		}
		status := fmt.Sprintf("%s · %s → %s", providerName(res.Provider), from, langName(dst))
		if res.Note != "" {
			status += "\nзапасной: " + res.Note
		}
		setWindowText(miniStatus, status)
	}()
}

func hideMini() {
	if miniHWND != 0 {
		animWindow(miniHWND, 255, 0, 120, true)
	}
}

// miniVisibleNow — открыто ли окно перевода (клики по нему не должны запускать захват выделения).
func miniVisibleNow() bool {
	return miniHWND != 0 && IsWindowVisible(miniHWND)
}

// openMini показывает окно перевода рядом с курсором и переводит текст.
func openMini(text string) {
	if miniHWND == 0 {
		translateAndShow(text)
		return
	}
	setEditText(miniOrig, text)
	updateMiniLangButtons()

	var pt POINT
	GetCursorPos(&pt)
	x := pt.X - 40
	y := pt.Y - 20
	x, y = clampToWork(pt, x, y, miniOuterW, miniOuterH)
	setLayered(miniHWND, 0)
	SetWindowPos(miniHWND, HWND_TOPMOST, x, y, miniOuterW, miniOuterH, SWP_SHOWWINDOW)
	SetForegroundWindow(miniHWND)
	animWindow(miniHWND, 0, 255, 160, false)

	miniRun(text)
}

const (
	dwmwaNCRenderingPolicy = 2
	dwmwaBorderColor       = 34
	dwmncrpDisabled        = 1
	WM_NCHITTEST           = 0x0084
	miniEdge               = 6
)

// miniHitTest даёт системе растягивать окно за края и углы.
func miniHitTest(hwnd HWND, lParam uintptr) uintptr {
	var rc RECT
	GetWindowRect(hwnd, &rc)
	x := int32(int16(lParam & 0xFFFF))
	y := int32(int16((lParam >> 16) & 0xFFFF))
	left := x < rc.Left+miniEdge
	right := x >= rc.Right-miniEdge
	top := y < rc.Top+miniEdge
	bottom := y >= rc.Bottom-miniEdge
	switch {
	case top && left:
		return 13
	case top && right:
		return 14
	case bottom && left:
		return 16
	case bottom && right:
		return 17
	case left:
		return 10
	case right:
		return 11
	case top:
		return 12
	case bottom:
		return 15
	}
	return 1 // HTCLIENT
}
