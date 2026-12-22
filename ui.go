//go:build windows

package main

import (
	"strings"
	"sync/atomic"
	"unsafe"
)

// ID элементов интерфейса
const (
	IDC_LANG_BTN      = 110
	IDC_PROV_BTN      = 111
	IDC_MAIN_SRC      = 112
	IDC_MAIN_SWAP     = 113
	IDC_SET_LANG_BTN  = 213
	IDC_SET_PROV_BTN  = 214
	IDC_SET_AUTOSTART = 215

	// Размеры окон (клиентская область; шапка 36 px входит в высоту)
	mainClientW = 560
	mainClientH = 436
	setClientW  = 500
	setClientH  = 794
)

type labelInfo struct {
	color uint32
	bg    HBRUSH
}

var (
	ctrlOriginal    HWND
	ctrlTranslation HWND
	ctrlLangBtn     HWND
	ctrlSrcBtn      HWND
	ctrlSwapBtn     HWND
	mainSrc         string // язык оригинала главного окна ("auto" — определить); цель — cfg.TargetLang
	mainLastOK      bool
	ctrlProvBtn     HWND
	ctrlStatus      HWND

	setLangBtn       HWND
	setProvBtn       HWND
	setDeepL         HWND
	setYandex        HWND
	setLibreURL      HWND
	setLibreKey      HWND
	setAuto          HWND
	setRunChk        HWND
	settingsLangCode string
	settingsProvCode string

	// Сетка: отступ карточек 24 px от края, внутри карточек 16 px, строки по 44 px.
	mainCards  = []RECT{{24, 116, 536, 248}, {24, 280, 536, 412}}
	mainInputs = []RECT{{40, 166, 520, 236}, {40, 330, 520, 400}}
	setCards   = []RECT{{24, 116, 476, 228}, {24, 240, 476, 440}, {24, 452, 476, 608}, {24, 620, 476, 690}}
	// Рамки полей ключей: x 216..456, высота 36
	settingsInputs = []RECT{{216, 256, 456, 292}, {216, 300, 456, 336}, {216, 344, 456, 380}, {216, 388, 456, 424}}

	labelInfos = map[HWND]labelInfo{}
	checkState = map[HWND]bool{}
	statusErr  atomic.Bool
)

// rowTop — верх строки i внутри карточки, которая начинается с cardTop.
func rowTop(cardTop, i int32) int32 { return cardTop + 16 + 44*i }

// createAppWindow создаёт окно без рамки Windows (своя шапка) и с возможностью анимации.
func createAppWindow(className, title string, proc uintptr, cw, ch int32) HWND {
	cls := mustUTF16(className)
	wc := WNDCLASSEX{
		LpfnWndProc:   proc,
		HInstance:     hInstance,
		HIcon:         hIcon,
		HIconSm:       hIcon,
		HCursor:       LoadCursorArrow(),
		HbrBackground: brBg,
		LpszClassName: cls,
	}
	RegisterClassEx(&wc)

	sw := GetSystemMetrics(SM_CXSCREEN)
	sh := GetSystemMetrics(SM_CYSCREEN)
	x := (sw - cw) / 2
	y := (sh - ch) / 3
	hwnd, err := CreateWindowEx(
		WS_EX_APPWINDOW|WS_EX_LAYERED, cls, mustUTF16(title), WS_POPUP|WS_CLIPCHILDREN,
		x, y, cw, ch, 0, 0, hInstance, nil,
	)
	if err != nil {
		return 0
	}
	setLayered(hwnd, 255)
	// Скруглённые углы у всех окон приложения
	SetWindowRegion(hwnd, CreateRoundRectRegion(0, 0, cw+1, ch+1, appCornerRadius, appCornerRadius))
	SendMessage(hwnd, WM_SETICON, ICON_SMALL, uintptr(hIcon))
	SendMessage(hwnd, WM_SETICON, ICON_BIG, uintptr(hIcon))
	titleWindows = append(titleWindows, hwnd)
	return hwnd
}

const appCornerRadius = 22

// makeLabel — надпись, текст центрируется по вертикали относительно поля рядом.
func makeLabel(parent HWND, text string, x, y, w, h int32, color uint32, font HFONT, bg HBRUSH) HWND {
	hwnd := createControl("STATIC", text, WS_CHILD|WS_VISIBLE|SS_LEFT|SS_CENTERIMAGE, x, y, w, h, parent, 0)
	labelInfos[hwnd] = labelInfo{color, bg}
	SendMessage(hwnd, WM_SETFONT, uintptr(font), 1)
	return hwnd
}

// makeStatus — многострочная строка статуса (текст сверху).
func makeStatus(parent HWND, text string, x, y, w, h int32, color uint32, bg HBRUSH) HWND {
	hwnd := createControl("STATIC", text, WS_CHILD|WS_VISIBLE|SS_LEFT, x, y, w, h, parent, 0)
	labelInfos[hwnd] = labelInfo{color, bg}
	SendMessage(hwnd, WM_SETFONT, uintptr(fontSub), 1)
	return hwnd
}

func makeEdit(parent HWND, text string, x, y, w, h int32, id uintptr, style uint32, margin int32) HWND {
	hwnd := createControl("EDIT", text, WS_CHILD|WS_VISIBLE|WS_TABSTOP|style, x, y, w, h, parent, id)
	SendMessage(hwnd, EM_SETMARGINS, EC_LEFTMARGIN|EC_RIGHTMARGIN, uintptr(margin|margin<<16))
	return hwnd
}

func makeButton(parent HWND, text string, x, y, w, h int32, id uintptr) HWND {
	hwnd := createControl("BUTTON", text, WS_CHILD|WS_VISIBLE|WS_TABSTOP|BS_OWNERDRAW, x, y, w, h, parent, id)
	SendMessage(hwnd, WM_SETFONT, uintptr(fontBtn), 1)
	hoverTargets = append(hoverTargets, hwnd)
	return hwnd
}

// makeCheck — переключатель в стиле приложения (рисуется в drawCheckbox), клик по нему переключает состояние.
func makeCheck(parent HWND, text string, x, y, w, h int32, id uintptr) HWND {
	hwnd := createControl("BUTTON", text, WS_CHILD|WS_VISIBLE|WS_TABSTOP|BS_OWNERDRAW|BS_NOTIFY, x, y, w, h, parent, id)
	SendMessage(hwnd, WM_SETFONT, uintptr(fontUI), 1)
	return hwnd
}

func getCheck(h HWND) bool { return checkState[h] }

func setCheck(h HWND, on bool) {
	checkState[h] = on
	InvalidateWindow(h)
}

// --- Главное окно ---

func createMainWindow() {
	mainHWND = createAppWindow("TranslatorMain", "NanoLingo", NewCallback(mainWndProc), mainClientW, mainClientH)
	if mainHWND != 0 {
		SetTimer(mainHWND, uiTimerID, uiTickMs)
		showWindow(mainHWND, SW_HIDE)
	}
}

func buildMainControls(parent HWND) {
	mainSrc = "auto"
	// Карточка 1 (исходный текст): выбор языка оригинала сверху слева
	ctrlSrcBtn = makeButton(parent, "", 40, 128, 200, 30, IDC_MAIN_SRC)
	ctrlOriginal = makeTextView(parent, "", 52, 168, 456, 66, IDC_ORIGINAL, false)

	// Кнопка смены языков между карточками
	// Узкая вкладка в зазоре между карточками: сливается с ними по цвету
	ctrlSwapBtn = makeButton(parent, "↕", 252, 248, 56, 32, IDC_MAIN_SWAP)

	// Карточка 2 (перевод): выбор языка перевода сверху слева
	ctrlLangBtn = makeButton(parent, "", 40, 292, 200, 30, IDC_LANG_BTN)
	ctrlTranslation = makeTextView(parent, "", 52, 332, 420, 66, IDC_TRANSLATION, true)
	// Иконка «копировать» в правом нижнем углу карточки перевода
	makeButton(parent, "", 484, 362, 28, 28, IDC_COPY)

	// Провайдер — в правом верхнем углу, справа от названия
	ctrlProvBtn = makeButton(parent, providerName(cfg.Provider), 316, 46, 220, 34, IDC_PROV_BTN)
	updateSelectors()

	// Перевод выполняется автоматически при вводе текста
	if tv := tvLookup(ctrlOriginal); tv != nil {
		tv.onChange = scheduleAutoTranslate
	}

	// Статус больше не показываем: ошибки выводятся в поле перевода
	ctrlStatus = makeStatus(parent, "", 24, 536, 512, 40, colMuted, brBg)
	showWindow(ctrlStatus, SW_HIDE)
}

const (
	autoTransTimerID = 78
	autoTransDelayMs = 700
)

var mainTransSeq atomic.Int64

// scheduleAutoTranslate запускает перевод через короткую паузу после последнего ввода.
func scheduleAutoTranslate() {
	if mainHWND != 0 {
		SetTimer(mainHWND, autoTransTimerID, autoTransDelayMs)
	}
}

// runAutoTranslate переводит текст из поля ввода (без показа окна).
func runAutoTranslate() {
	text := strings.TrimSpace(getEditText(ctrlOriginal))
	if text == "" {
		mainTransSeq.Add(1)
		setEditText(ctrlTranslation, "")
		return
	}
	translateMainText(text)
}

func mainWndProc(hwnd HWND, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case WM_CREATE:
		buildMainControls(hwnd)
		return 0
	case WM_PAINT:
		paintPage(hwnd, "NanoLingo", "Выделите текст мышкой или нажмите Ctrl+Alt+T", mainCards, mainInputs)
		return 0
	case WM_TIMER:
		if wParam == uiTimerID {
			uiTick()
		}
		if wParam == autoTransTimerID {
			KillTimer(hwnd, autoTransTimerID)
			runAutoTranslate()
		}
		return 0
	case WM_LBUTTONDOWN:
		if titleGearClick(hwnd, lParam, showSettingsWindow) {
			return 0
		}
		titleBarClick(hwnd, lParam, hideMainWindow)
		return 0
	case WM_CTLCOLORSTATIC, WM_CTLCOLORBTN:
		return ctlColorStatic(wParam, lParam)
	case WM_CTLCOLOREDIT:
		return ctlColorEdit(wParam)
	case WM_DRAWITEM:
		drawButton((*DRAWITEMSTRUCT)(unsafe.Pointer(lParam)))
		return 1
	case WM_COMMAND:
		id := int(uint16(wParam & 0xFFFF))
		switch id {
		case IDC_TRANSLATE:
			text := getEditText(ctrlOriginal)
			if text == "" {
				text = readClipboard()
				setEditText(ctrlOriginal, text)
			}
			if text != "" {
				translateAndShow(text)
			} else {
				setStatusErr("Введите текст или выделите его")
			}
		case IDC_COPY:
			text := getEditText(ctrlTranslation)
			if text != "" && writeClipboard(text) == nil {
				setStatus("Перевод скопирован в буфер обмена")
			}
		case IDC_SETTINGS:
			showSettingsWindow()
		case IDC_MAIN_SRC:
			items := append([]string{"Определить язык"}, langNames()...)
			sel := 0
			if mainSrc != "auto" {
				sel = LangIndex(mainSrc) + 1
			}
			toggleDropdown(ctrlSrcBtn, items, sel, func(i int) {
				if i == 0 {
					mainSrc = "auto"
				} else {
					mainSrc = Languages[i-1].Code
				}
				updateSelectors()
				mainRetranslate()
			})
		case IDC_MAIN_SWAP:
			mainSwap()
		case IDC_LANG_BTN:
			toggleDropdown(ctrlLangBtn, langNames(), LangIndex(cfg.TargetLang), func(i int) {
				cfg.TargetLang = Languages[i].Code
				_ = SaveConfig(cfg)
				updateSelectors()
				mainRetranslate()
			})
		case IDC_PROV_BTN:
			toggleDropdown(ctrlProvBtn, providerNames(), ProviderIndex(cfg.Provider), func(i int) {
				cfg.Provider = Providers[i].Code
				_ = SaveConfig(cfg)
				updateSelectors()
				mainRetranslate()
			})
		}
		return 0
	case WM_HOTKEY:
		if int(wParam) == ID_HOTKEY {
			onHotkey()
		} else if int(wParam) == ID_HOTKEY_OCR {
			startRegionOCR()
		}
		return 0
	case WM_APP_OCR:
		handleOCRResult()
		return 0
	case WM_APP_EXIT:
		exitApp()
		return 0
	case WM_APP_UPDATE_SHOW:
		openUpdateWindow()
		return 0
	case WM_APP_TRAY:
		mouseMsg := uint32(lParam & 0xFFFF)
		if mouseMsg == WM_LBUTTONDBLCLK || mouseMsg == WM_LBUTTONUP {
			showMainWindow()
		} else if mouseMsg == WM_RBUTTONUP {
			showTrayMenu()
		}
		return 0
	case WM_CLOSE:
		// «×» прячет окно в трей; приложение продолжает работать (выход — в меню трея)
		hideMainWindow()
		return 0
	case WM_DESTROY:
		PostQuitMessage(0)
		return 0
	}
	return DefWindowProc(hwnd, msg, wParam, lParam)
}

// --- Окно настроек ---

func createSettingsWindow() {
	settingsHWND = createAppWindow("TranslatorSettings", "Настройки — NanoLingo", NewCallback(settingsWndProc), setClientW, setClientH)
	if settingsHWND != 0 {
		showWindow(settingsHWND, SW_HIDE)
	}
}

func buildSettingsControls(parent HWND) {
	settingsLangCode = cfg.TargetLang
	settingsProvCode = cfg.Provider

	// Карточка 1 (116): язык и провайдер
	y := rowTop(116, 0)
	makeLabel(parent, "Язык перевода", 44, y, 160, 36, colText, fontUI, brCard)
	setLangBtn = makeButton(parent, langName(settingsLangCode), 216, y, 240, 36, IDC_SET_LANG_BTN)
	y = rowTop(116, 1)
	makeLabel(parent, "Провайдер", 44, y, 160, 36, colText, fontUI, brCard)
	setProvBtn = makeButton(parent, providerName(settingsProvCode), 216, y, 240, 36, IDC_SET_PROV_BTN)

	// Карточка 2 (240): ключи и серверы; поле ввода внутри рамки с отступом 10 px
	y = rowTop(240, 0)
	makeLabel(parent, "DeepL API-ключ", 44, y, 160, 36, colText, fontUI, brCard)
	setDeepL = makeEdit(parent, cfg.DeepLKey, 226, y+8, 220, 22, IDC_SET_DEEPL, 0, 6)
	y = rowTop(240, 1)
	makeLabel(parent, "Yandex API-ключ", 44, y, 160, 36, colText, fontUI, brCard)
	setYandex = makeEdit(parent, cfg.YandexKey, 226, y+8, 220, 22, IDC_SET_YANDEX, 0, 6)
	y = rowTop(240, 2)
	makeLabel(parent, "LibreTranslate URL", 44, y, 160, 36, colText, fontUI, brCard)
	setLibreURL = makeEdit(parent, cfg.LibreURL, 226, y+8, 220, 22, IDC_SET_LIBREURL, 0, 6)
	y = rowTop(240, 3)
	makeLabel(parent, "LibreTranslate ключ", 44, y, 160, 36, colText, fontUI, brCard)
	setLibreKey = makeEdit(parent, cfg.LibreKey, 226, y+8, 220, 22, IDC_SET_LIBREKEY, 0, 6)

	// Карточка 3 (452): поведение
	y = rowTop(452, 0)
	setRunChk = makeCheck(parent, "Запускать NanoLingo вместе с Windows", 44, y+7, 420, 22, IDC_SET_AUTOSTART)
	y = rowTop(452, 1)
	setAuto = makeCheck(parent, "Показывать плашку при выделении текста", 44, y+7, 420, 22, IDC_SET_AUTO)
	y = rowTop(452, 2)
	makeLabel(parent, "Ctrl+Alt+T — перевод выделения. DeepL из РФ недоступен (451).", 44, y, 420, 36, colMuted, fontSub, brCard)

	// Нижние кнопки: выровнены по правому краю карточек
	// Карточка версии: текущая версия и ручная проверка обновлений
	makeLabel(parent, "NanoLingo "+appVersion, 44, 634, 220, 36, colText, fontUI, brCard)
	makeButton(parent, "Проверить обновления", 276, 632, 180, 36, IDC_SET_UPDATE)

	makeButton(parent, "Отмена", 268, 730, 100, 36, IDC_SET_CANCEL)
	makeButton(parent, "Сохранить", 376, 730, 100, 36, IDC_SET_SAVE)
}

func settingsWndProc(hwnd HWND, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case WM_CREATE:
		buildSettingsControls(hwnd)
		return 0
	case WM_PAINT:
		paintPage(hwnd, "Настройки", "Язык, провайдер и ключи API", setCards, settingsInputs)
		return 0
	case WM_TIMER:
		if wParam == uiTimerID {
			uiTick()
		}
		return 0
	case WM_LBUTTONDOWN:
		titleBarClick(hwnd, lParam, hideSettings)
		return 0
	case WM_CTLCOLORSTATIC, WM_CTLCOLORBTN:
		return ctlColorStatic(wParam, lParam)
	case WM_CTLCOLOREDIT:
		return ctlColorEdit(wParam)
	case WM_DRAWITEM:
		drawButton((*DRAWITEMSTRUCT)(unsafe.Pointer(lParam)))
		return 1
	case WM_COMMAND:
		id := int(uint16(wParam & 0xFFFF))
		code := int(uint16(wParam >> 16))
		switch id {
		case IDC_SET_UPDATE:
			go checkForUpdates(true)
			return 0
		case IDC_SET_AUTO, IDC_SET_AUTOSTART:
			if code == BN_CLICKED {
				h := HWND(lParam)
				setCheck(h, !getCheck(h))
			}
		case IDC_SET_LANG_BTN:
			toggleDropdown(setLangBtn, langNames(), LangIndex(settingsLangCode), func(i int) {
				settingsLangCode = Languages[i].Code
				updateSelectors()
			})
		case IDC_SET_PROV_BTN:
			toggleDropdown(setProvBtn, providerNames(), ProviderIndex(settingsProvCode), func(i int) {
				settingsProvCode = Providers[i].Code
				updateSelectors()
			})
		case IDC_SET_SAVE:
			saveSettings()
			hideSettings()
			setStatus("Настройки сохранены")
		case IDC_SET_CANCEL:
			hideSettings()
		}
		return 0
	case WM_CLOSE:
		hideSettings()
		return 0
	}
	return DefWindowProc(hwnd, msg, wParam, lParam)
}

func saveSettings() {
	cfg.TargetLang = settingsLangCode
	cfg.Provider = settingsProvCode
	cfg.DeepLKey = getWindowText(setDeepL)
	cfg.YandexKey = getWindowText(setYandex)
	cfg.LibreURL = getWindowText(setLibreURL)
	cfg.LibreKey = getWindowText(setLibreKey)
	cfg.AutoTranslate = getCheck(setAuto)
	if want := getCheck(setRunChk); want != autostartEnabled() {
		if err := setAutostart(want); err != nil {
			dbg("автозапуск: %v", err)
		}
	}
	_ = SaveConfig(cfg)
	updateSelectors()
}

func showSettingsWindow() {
	if settingsHWND == 0 {
		return
	}
	settingsLangCode = cfg.TargetLang
	settingsProvCode = cfg.Provider
	setWindowText(setDeepL, cfg.DeepLKey)
	setWindowText(setYandex, cfg.YandexKey)
	setWindowText(setLibreURL, cfg.LibreURL)
	setWindowText(setLibreKey, cfg.LibreKey)
	setCheck(setAuto, cfg.AutoTranslate)
	setCheck(setRunChk, autostartEnabled())
	updateSelectors()
	setLayered(settingsHWND, 0)
	ShowWindow(settingsHWND, SW_SHOWNORMAL)
	SetForegroundWindow(settingsHWND)
	animWindow(settingsHWND, 0, 255, 180, false)
}

// hideMainWindow плавно прячет главное окно в трей.
func hideMainWindow() {
	ddHide()
	animWindow(mainHWND, 255, 0, 140, true)
}

func hideSettings() {
	ddHide()
	animWindow(settingsHWND, 255, 0, 140, true)
}

// --- Общие элементы ---

// paintPage рисует фон страницы, шапку, заголовок, карточки и рамки полей ввода.
func paintPage(hwnd HWND, title, sub string, cards []RECT, inputs []RECT) {
	var ps PAINTSTRUCT
	hdc := BeginPaint(hwnd, &ps)
	var client RECT
	GetClientRect(hwnd, &client)
	fillRect(hdc, &client, brBg)
	drawTitleBar(hdc, hwnd, client)
	drawHeader(hdc, title, sub, client.Right)
	for i := range cards {
		drawCard(hdc, cards[i])
	}
	for i := range inputs {
		drawPill(hdc, inputs[i], colInput, colFieldBorder, 12)
	}
	EndPaint(hwnd, &ps)
}

func ctlColorStatic(wParam, lParam uintptr) uintptr {
	hdc := HDC(wParam)
	ctl := HWND(lParam)
	info, ok := labelInfos[ctl]
	if !ok {
		info = labelInfo{colText, brBg}
	}
	color := info.color
	if ctl == ctrlStatus && statusErr.Load() {
		color = colDanger
	}
	SetTextColor(hdc, color)
	SetBkMode(hdc, TRANSPARENT)
	return uintptr(info.bg)
}

func ctlColorEdit(wParam uintptr) uintptr {
	hdc := HDC(wParam)
	SetTextColor(hdc, colText)
	SetBkColor(hdc, colInput)
	return uintptr(brInput)
}

// updateSelectors обновляет текст кнопок выбора языка и провайдера в обоих окнах.
func updateSelectors() {
	if ctrlSrcBtn != 0 {
		src := "Определить язык"
		if mainSrc != "auto" {
			src = langName(mainSrc)
		}
		setWindowText(ctrlSrcBtn, src)
		InvalidateWindow(ctrlSrcBtn)
	}
	if ctrlLangBtn != 0 {
		setWindowText(ctrlLangBtn, langName(cfg.TargetLang))
		InvalidateWindow(ctrlLangBtn)
	}
	if ctrlProvBtn != 0 {
		setWindowText(ctrlProvBtn, providerName(cfg.Provider))
		InvalidateWindow(ctrlProvBtn)
	}
	if setLangBtn != 0 {
		setWindowText(setLangBtn, langName(settingsLangCode))
		InvalidateWindow(setLangBtn)
	}
	if setProvBtn != 0 {
		setWindowText(setProvBtn, providerName(settingsProvCode))
		InvalidateWindow(setProvBtn)
	}
}

func setEditText(hwnd HWND, text string) {
	if tv := tvLookup(hwnd); tv != nil {
		tv.setText(text)
		return
	}
	sendText(hwnd, WM_SETTEXT, text)
}

func setStatus(text string) {
	statusErr.Store(false)
	if ctrlStatus != 0 {
		setWindowText(ctrlStatus, text)
		InvalidateWindow(ctrlStatus)
	}
}

func setStatusErr(text string) {
	statusErr.Store(true)
	if ctrlStatus != 0 {
		setWindowText(ctrlStatus, text)
		InvalidateWindow(ctrlStatus)
	}
}

// showMainWindow показывает главное окно плавным появлением (или восстанавливает из свёрнутого).
func showMainWindow() {
	if mainHWND == 0 {
		return
	}
	// Окно как раз прячется анимацией: отменяем скрытие и оставляем его видимым
	if a, ok := winAnims[mainHWND]; ok && a.hide {
		delete(winAnims, mainHWND)
		setLayered(mainHWND, 255)
		SetForegroundWindow(mainHWND)
		return
	}
	if IsWindowVisible(mainHWND) && !isIconic(mainHWND) {
		SetForegroundWindow(mainHWND)
		return
	}
	if isIconic(mainHWND) {
		ShowWindow(mainHWND, SW_RESTORE)
	} else {
		setLayered(mainHWND, 0)
		ShowWindow(mainHWND, SW_SHOWNORMAL)
		animWindow(mainHWND, 0, 255, 180, false)
	}
	SetForegroundWindow(mainHWND)
}

func retranslateCurrent() {
	if text := getEditText(ctrlOriginal); text != "" {
		translateAndShow(text)
	}
}

// translateAndShow показывает главное окно и переводит текст в фоне.
func translateAndShow(text string) {
	showMainWindow()
	KillTimer(mainHWND, autoTransTimerID)
	setEditText(ctrlOriginal, text)
	translateMainText(text)
}

// translateMainText переводит текст и выводит результат в поле перевода.
// Устаревшие ответы (пока пользователь печатал дальше) отбрасываются.
func translateMainText(text string) {
	id := mainTransSeq.Add(1)
	setEditText(ctrlTranslation, "")
	provider := cfg.Provider
	src := mainSrc
	target := cfg.TargetLang
	cfgCopy := *cfg
	mainLastOK = false

	go func() {
		res, err := Translate(provider, text, src, target, &cfgCopy)
		if mainTransSeq.Load() != id {
			return
		}
		if err != nil {
			setEditText(ctrlTranslation, err.Error())
			return
		}
		mainLastOK = true
		setEditText(ctrlTranslation, res.Text)
	}()
}

// mainRetranslate повторно переводит текст из поля ввода после смены языка или провайдера.
func mainRetranslate() {
	if text := strings.TrimSpace(getEditText(ctrlOriginal)); text != "" {
		translateMainText(text)
	}
}

// mainSwap меняет языки местами. Если перевод готов, он становится исходным текстом.
func mainSwap() {
	orig := getEditText(ctrlOriginal)
	trans := getEditText(ctrlTranslation)
	oldSrc, oldDst := mainSrc, cfg.TargetLang
	mainSrc = oldDst
	if oldSrc == "auto" {
		// Язык оригинала заранее неизвестен: новый перевод берём на противоположный язык
		if oldDst == "ru" {
			cfg.TargetLang = "en"
		} else {
			cfg.TargetLang = "ru"
		}
	} else {
		cfg.TargetLang = oldSrc
	}
	_ = SaveConfig(cfg)
	updateSelectors()

	text := orig
	if mainLastOK && trans != "" {
		text = trans
		setEditText(ctrlOriginal, trans)
	}
	if strings.TrimSpace(text) != "" {
		translateMainText(strings.TrimSpace(text))
	}
}

func providerName(code string) string {
	for _, p := range Providers {
		if p.Code == code {
			return p.Name
		}
	}
	return code
}

func langName(code string) string {
	for _, l := range Languages {
		if l.Code == code {
			return l.Name
		}
	}
	return code
}

func langNames() []string {
	out := make([]string, 0, len(Languages))
	for _, l := range Languages {
		out = append(out, l.Name)
	}
	return out
}

func providerNames() []string {
	out := make([]string, 0, len(Providers))
	for _, p := range Providers {
		out = append(out, p.Name)
	}
	return out
}
