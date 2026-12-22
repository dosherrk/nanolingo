//go:build windows

package main

import (
	"strings"
	"time"
	"unsafe"
)

var (
	hookCallback         uintptr
	hookDownX, hookDownY int32
	hookLastUp           uint32
)

func installMouseHook() {
	hookCallback = NewCallback(hookProc)
	mouseHook = SetWindowsHookEx(WH_MOUSE_LL, hookCallback, hInstance)
	if mouseHook == 0 {
		dbg("ОШИБКА: не удалось установить хук мыши")
	} else {
		dbg("хук мыши установлен")
	}
}

func uninstallMouseHook() {
	if mouseHook != 0 {
		UnhookWindowsHookEx(mouseHook)
		mouseHook = 0
	}
}

// hookProc вызывается в главном потоке (тот же поток, что и цикл сообщений).
// Здесь только быстрые проверки; тяжёлая работа уходит в горутину.
func hookProc(code int32, wParam, lParam uintptr) uintptr {
	if code >= 0 && lParam != 0 {
		ms := (*MSLLHOOKSTRUCT)(unsafe.Pointer(lParam))
		switch uint32(wParam) {
		case WM_LBUTTONDOWN:
			hookDownX, hookDownY = ms.Pt.X, ms.Pt.Y
			// Клик мимо плашки или списка — закрываем их
			if popupVisible && !pointInWindow(popupHWND, ms.Pt) {
				PostMessage(popupHWND, WM_APP_HIDE_POPUP, 0, 0)
			}
			if ddVisible && !pointInWindow(ddHWND, ms.Pt) && !pointInRect(ddAnchor, ms.Pt) {
				PostMessage(ddHWND, WM_APP_DD_HIDE, 0, 0)
			}
		case WM_LBUTTONUP:
			// Клик по плашке или по списку обрабатывают их окна, не выделение
			own := ownWindowAt(ms.Pt)
			dragged := abs32(ms.Pt.X-hookDownX) > 3 || abs32(ms.Pt.Y-hookDownY) > 3
			if dragged {
				dbg("мышь: выделение отпущено, над своим окном=%v", own)
			}
			if own {
				break
			}
			now := GetTickCount()
			doubleClick := now-hookLastUp < 500
			hookLastUp = now
			if dragged || doubleClick {
				setSelectionAnchor(ms.Pt) // плашка закрепляется там, где отпустили мышь
				go func() {
					time.Sleep(100 * time.Millisecond)
					onSelectionChanged()
				}()
			}
		}
	}
	return CallNextHookEx(mouseHook, code, wParam, lParam)
}

func abs32(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}

// onSelectionChanged вызывается после выделения мышью.
// Буфер обмена не трогаем: плашка появляется у выделения, текст копируется только по клику на неё.
func onSelectionChanged() {
	if cfg == nil || !cfg.AutoTranslate {
		dbg("выделение: автоплашка выключена")
		return
	}
	dbg("выделение: активный процесс %s", foregroundProcessName())
	// Не вмешиваемся в скриншоты, оверлеи NVIDIA и горячие клавиши
	if !selectionAllowed() {
		dbg("выделение: пропущено (клавиша-модификатор или заблокированное окно)")
		return
	}
	// Плашка только если система видит выделенный текст (буфер не трогаем).
	// Если UI Automation недоступна, плашка показывается как раньше.
	// Запрос всегда отправляем: он же запускает рабочий поток UI Automation
	_, ok := selectionRectUIAAt(getSelectionAnchor(), 600*time.Millisecond)
	if !ok && uiaReady() {
		dbg("выделение: текста нет (UI Automation), плашка не показана")
		return
	}
	dbg("выделение: показываю плашку")
	PostMessage(popupHWND, WM_APP_SHOW_POPUP, 0, 0)
}

// copySelectionNow копирует выделение активного окна (Ctrl+C) и возвращает текст.
// Вызывается только по клику на плашку.
func copySelectionNow() string {
	seq := ClipboardSequence()
	simulateCtrlC()
	if !waitClipboardChange(seq) {
		dbg("копирование: буфер не изменился, повторяю Ctrl+C")
		simulateCtrlC()
		if !waitClipboardChange(seq) {
			dbg("копирование: выделения нет")
			return ""
		}
	}
	return readClipboardRetry()
}

// readClipboardRetry пробует открыть буфер несколько раз: его может держать другой процесс.
func readClipboardRetry() string {
	for i := 0; i < 8; i++ {
		if t := readClipboard(); t != "" {
			return t
		}
		time.Sleep(25 * time.Millisecond)
	}
	return ""
}

// onHotkey вызывается по Ctrl+Alt+T: копирует выделение и сразу переводит.
func onHotkey() {
	if foregroundBlocked() {
		dbg("горячая клавиша: заблокировано активное окно")
		return
	}
	dbg("горячая клавиша Ctrl+Alt+T")
	seq := ClipboardSequence()
	simulateCtrlC()
	for i := 0; i < 16; i++ {
		time.Sleep(50 * time.Millisecond)
		if ClipboardSequence() != seq {
			break
		}
	}
	text := readClipboardRetry()
	if strings.TrimSpace(text) == "" {
		showMainWindow()
		setStatusErr("Выделите текст и нажмите Ctrl+Alt+T")
		return
	}
	lastClipboard = text
	translateAndShow(text)
}

// waitClipboardChange ждёт, пока номер версии буфера обмена изменится (до ~1.2 с).
func waitClipboardChange(seq uint32) bool {
	for i := 0; i < 24; i++ {
		time.Sleep(50 * time.Millisecond)
		if ClipboardSequence() != seq {
			return true
		}
	}
	return false
}
