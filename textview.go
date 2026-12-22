//go:build windows

package main

import (
	"math"
	"strings"
	"sync"
	"unicode"
	"unicode/utf16"
	"unsafe"
)

// Собственный виджет текста: перенос строк, пиксельно-плавная прокрутка,
// выделение, копирование, вставка и (для исходного текста) редактирование.

const (
	tvClassName = "NanoLingoText"

	tvPadX       = 12
	tvPadY       = 10
	tvScrollW    = 10
	tvWheelLines = 3
	tvBlinkMs    = 500

	tvMsgChar      = 0x0102
	tvMsgKeyDown   = 0x0100
	tvMsgSetFocus  = 0x0007
	tvMsgKillFocus = 0x0008
	tvMsgEraseBkg  = 0x0014
	tvSRCCOPY      = 0x00CC0020
	DT_NOPREFIX    = 0x0800

	tvVKBack   = 0x08
	tvVKReturn = 0x0D
	tvVKShift  = 0x10
	tvVKCtrl   = 0x11
	tvVKEnd    = 0x23
	tvVKHome   = 0x24
	tvVKLeft   = 0x25
	tvVKUp     = 0x26
	tvVKRight  = 0x27
	tvVKDown   = 0x28
	tvVKPrior  = 0x21
	tvVKNext   = 0x22
	tvVKDelete = 0x2E
)

var (
	procGetTextExtentPoint32W = gdi32.NewProc("GetTextExtentPoint32W")
	procCreateCompatibleDC    = gdi32.NewProc("CreateCompatibleDC")
	procCreateCompatibleBmp   = gdi32.NewProc("CreateCompatibleBitmap")
	procBitBlt                = gdi32.NewProc("BitBlt")
	procDeleteDC              = gdi32.NewProc("DeleteDC")
	procSetFocusW             = user32.NewProc("SetFocus")
	procSetCaptureW           = user32.NewProc("SetCapture")

	tvs            = map[HWND]*textView{}
	tvNextReadOnly bool
	tvClassReg     bool
	tvLH           int32 // высота строки в пикселях
	tvMeasureDC    uintptr
	tvBrSel        HBRUSH
	tvBrCaret      HBRUSH
	tvBrThumb      HBRUSH
)

type tvLine struct{ start, end int }

type tvSize struct{ cx, cy int32 }

type textView struct {
	hwnd     HWND
	mu       sync.Mutex
	runes    []rune
	readOnly bool
	caret    int
	anchor   int // при anchor == caret выделения нет
	desiredX int32
	surr     rune

	lines    []tvLine
	layoutW  int32
	dirty    bool
	width    int32
	height   int32
	scrollY  float64
	scrollT  float64 // целевая позиция прокрутки
	focused  bool
	blinkOn  bool
	dragging bool
	dragSB   bool
	dragOff  int32
	onChange func() // вызывается после изменения текста пользователем
}

// tvInit готовит измерения текста (один раз, после создания шрифта).
func tvInit() {
	if tvMeasureDC != 0 {
		return
	}
	r, _, _ := procCreateCompatibleDC.Call(0)
	tvMeasureDC = r
	selectObject(HDC(tvMeasureDC), uintptr(fontBody))
	var s tvSize
	u, _ := utf16Encode("Аy")
	procGetTextExtentPoint32W.Call(tvMeasureDC, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)), uintptr(unsafe.Pointer(&s)))
	tvLH = s.cy + 3
	tvBrSel = createSolidBrush(rgb(63, 63, 70))
	tvBrCaret = createSolidBrush(colText)
	tvBrThumb = createSolidBrush(rgb(70, 70, 76))
}

func utf16Encode(s string) ([]uint16, int) {
	u := utf16.Encode([]rune(s))
	return u, len(u)
}

// tvMeasure возвращает ширину фрагмента текста в пикселях.
func tvMeasure(rs []rune) int32 {
	if len(rs) == 0 {
		return 0
	}
	u := utf16.Encode(rs)
	var s tvSize
	procGetTextExtentPoint32W.Call(tvMeasureDC, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)), uintptr(unsafe.Pointer(&s)))
	return s.cx
}

// tvLayout разбивает текст на строки по ширине maxW (перенос по пробелам).
func tvLayout(runes []rune, maxW int32) []tvLine {
	lines := []tvLine{}
	n := len(runes)
	pos := 0
	for {
		pEnd := pos
		for pEnd < n && runes[pEnd] != '\n' {
			pEnd++
		}
		start := pos
		if start == pEnd {
			lines = append(lines, tvLine{pos, pEnd})
		}
		for start < pEnd {
			end := start
			brk := -1
			for end < pEnd {
				if end > start && tvMeasure(runes[start:end+1]) > maxW {
					break
				}
				if runes[end] == ' ' {
					brk = end + 1
				}
				end++
			}
			if end < pEnd && brk > start {
				end = brk
			}
			lines = append(lines, tvLine{start, end})
			start = end
		}
		if pEnd >= n {
			break
		}
		pos = pEnd + 1
	}
	return lines
}

func (tv *textView) wrapWidth() int32 {
	w := tv.width - 2*tvPadX - tvScrollW
	if w < 40 {
		w = 40
	}
	return w
}

func (tv *textView) ensureLayout() {
	ww := tv.wrapWidth()
	if !tv.dirty && ww == tv.layoutW && tv.lines != nil {
		return
	}
	tv.lines = tvLayout(tv.runes, ww)
	tv.layoutW = ww
	tv.dirty = false
}

func (tv *textView) contentH() int32 { return int32(len(tv.lines))*tvLH + 2*tvPadY }

func (tv *textView) maxScroll() float64 {
	m := float64(tv.contentH() - tv.height)
	if m < 0 {
		return 0
	}
	return m
}

func clampF(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// lineOfIndex — номер строки, на которой стоит курсор в позиции idx.
func (tv *textView) lineOfIndex(idx int) int {
	li := 0
	for i, l := range tv.lines {
		if l.start <= idx {
			li = i
		} else {
			break
		}
	}
	return li
}

// indexAt — позиция символа в строке li, ближайшая к координате x (от левого края текста).
func (tv *textView) indexAt(li int, x int32) int {
	l := tv.lines[li]
	if x <= 0 {
		return l.start
	}
	prev := int32(0)
	for i := l.start + 1; i <= l.end; i++ {
		w := tvMeasure(tv.runes[l.start:i])
		if w > x {
			if x-prev < w-x {
				return i - 1
			}
			return i
		}
		prev = w
	}
	return l.end
}

// lineAt — номер строки под координатой y окна.
func (tv *textView) lineAt(y int32) int {
	yy := float64(y) - tvPadY + tv.scrollY
	li := int(math.Floor(yy / float64(tvLH)))
	if li < 0 {
		li = 0
	}
	if li >= len(tv.lines) {
		li = len(tv.lines) - 1
	}
	return li
}

func (tv *textView) caretX() int32 {
	li := tv.lineOfIndex(tv.caret)
	return tvPadX + tvMeasure(tv.runes[tv.lines[li].start:tv.caret])
}

func (tv *textView) ensureCaretVisible() {
	tv.ensureLayout()
	li := tv.lineOfIndex(tv.caret)
	top := float64(tvPadY + int32(li)*tvLH)
	bottom := top + float64(tvLH)
	view := float64(tv.height)
	if top < tv.scrollT {
		tv.scrollT = top - tvPadY
	}
	if bottom > tv.scrollT+view-tvPadY {
		tv.scrollT = bottom - view + tvPadY
	}
	tv.scrollT = clampF(tv.scrollT, 0, tv.maxScroll())
}

func (tv *textView) selRange() (int, int) {
	a, b := tv.anchor, tv.caret
	if a > b {
		a, b = b, a
	}
	return a, b
}

func (tv *textView) hasSel() bool { return tv.anchor != tv.caret }

func (tv *textView) selectedText() string {
	a, b := tv.selRange()
	return string(tv.runes[a:b])
}

func (tv *textView) deleteSel() bool {
	if !tv.hasSel() {
		return false
	}
	a, b := tv.selRange()
	tv.runes = append(tv.runes[:a:a], tv.runes[b:]...)
	tv.caret, tv.anchor = a, a
	tv.dirty = true
	tv.changed()
	return true
}

func (tv *textView) insertRunes(rs []rune) {
	if tv.readOnly {
		return
	}
	tv.deleteSel()
	out := make([]rune, 0, len(tv.runes)+len(rs))
	out = append(out, tv.runes[:tv.caret]...)
	out = append(out, rs...)
	out = append(out, tv.runes[tv.caret:]...)
	tv.runes = out
	tv.caret += len(rs)
	tv.anchor = tv.caret
	tv.dirty = true
	tv.desiredX = -1
	tv.ensureCaretVisible()
	tv.changed()
}

func (tv *textView) changed() {
	if tv.onChange != nil {
		tv.onChange()
	}
}

func (tv *textView) backspace() {
	if tv.readOnly {
		return
	}
	if tv.deleteSel() {
		tv.ensureCaretVisible()
		return
	}
	if tv.caret > 0 {
		tv.runes = append(tv.runes[:tv.caret-1:tv.caret-1], tv.runes[tv.caret:]...)
		tv.caret--
		tv.anchor = tv.caret
		tv.dirty = true
		tv.ensureCaretVisible()
		tv.changed()
	}
}

func (tv *textView) deleteForward() {
	if tv.readOnly {
		return
	}
	if tv.deleteSel() {
		tv.ensureCaretVisible()
		return
	}
	if tv.caret < len(tv.runes) {
		tv.runes = append(tv.runes[:tv.caret:tv.caret], tv.runes[tv.caret+1:]...)
		tv.dirty = true
		tv.ensureCaretVisible()
		tv.changed()
	}
}

func (tv *textView) moveTo(idx int, extend bool) {
	tv.caret = idx
	if !extend {
		tv.anchor = idx
	}
	tv.desiredX = -1
	tv.ensureCaretVisible()
}

func (tv *textView) moveVertical(delta int, extend bool) {
	tv.ensureLayout()
	li := tv.lineOfIndex(tv.caret)
	target := li + delta
	if target < 0 {
		target = 0
	}
	if target >= len(tv.lines) {
		target = len(tv.lines) - 1
	}
	if tv.desiredX < 0 {
		tv.desiredX = tv.caretX() - tvPadX
	}
	idx := tv.indexAt(target, tv.desiredX)
	keep := tv.desiredX
	tv.caret = idx
	if !extend {
		tv.anchor = idx
	}
	tv.ensureCaretVisible()
	tv.desiredX = keep
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
}

func (tv *textView) selectWord() {
	a := tv.caret
	for a > 0 && isWordRune(tv.runes[a-1]) {
		a--
	}
	b := tv.caret
	for b < len(tv.runes) && isWordRune(tv.runes[b]) {
		b++
	}
	tv.anchor, tv.caret = a, b
}

// onKey обрабатывает клавиши навигации, редактирования и буфера обмена.
func (tv *textView) onKey(vk uintptr, shift, ctrl bool) {
	tv.ensureLayout()
	n := len(tv.runes)
	switch vk {
	case tvVKLeft:
		idx := tv.caret
		if !shift && tv.hasSel() {
			a, _ := tv.selRange()
			idx = a
		} else if idx > 0 {
			idx--
		}
		tv.moveTo(idx, shift)
	case tvVKRight:
		idx := tv.caret
		if !shift && tv.hasSel() {
			_, b := tv.selRange()
			idx = b
		} else if idx < n {
			idx++
		}
		tv.moveTo(idx, shift)
	case tvVKUp:
		tv.moveVertical(-1, shift)
	case tvVKDown:
		tv.moveVertical(1, shift)
	case tvVKPrior, tvVKNext:
		step := int(float64(tv.height)/float64(tvLH)) - 1
		if step < 1 {
			step = 1
		}
		if vk == tvVKPrior {
			step = -step
		}
		tv.moveVertical(step, shift)
	case tvVKHome:
		if ctrl {
			tv.moveTo(0, shift)
		} else {
			tv.moveTo(tv.lines[tv.lineOfIndex(tv.caret)].start, shift)
		}
	case tvVKEnd:
		if ctrl {
			tv.moveTo(n, shift)
		} else {
			tv.moveTo(tv.lines[tv.lineOfIndex(tv.caret)].end, shift)
		}
	case tvVKBack:
		tv.backspace()
	case tvVKDelete:
		tv.deleteForward()
	case tvVKReturn:
		tv.insertRunes([]rune{'\n'})
	default:
		if !ctrl {
			return
		}
		switch vk {
		case 'A':
			tv.anchor, tv.caret = 0, n
		case 'C':
			if tv.hasSel() {
				writeClipboard(tv.selectedText())
			}
		case 'X':
			if tv.hasSel() && !tv.readOnly {
				writeClipboard(tv.selectedText())
				tv.deleteSel()
				tv.ensureCaretVisible()
			}
		case 'V':
			if !tv.readOnly {
				text := readClipboard()
				text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
				tv.insertRunes([]rune(text))
			}
		}
	}
}

// onChar вводит печатаемые символы.
func (tv *textView) onChar(c rune) {
	if tv.readOnly {
		return
	}
	if c < 32 || c == 127 {
		return
	}
	if c >= 0xD800 && c <= 0xDBFF {
		tv.surr = c
		return
	}
	if c >= 0xDC00 && c <= 0xDFFF && tv.surr != 0 {
		r := utf16.DecodeRune(tv.surr, c)
		tv.surr = 0
		tv.insertRunes([]rune{r})
		return
	}
	tv.insertRunes([]rune{c})
}

// --- Прокрутка и полоса прокрутки ---

func (tv *textView) thumbRect() RECT {
	trackTop := int32(4)
	trackH := tv.height - 8
	contentH := tv.contentH()
	thumbH := int32(float64(trackH) * float64(tv.height) / float64(contentH))
	if thumbH < 28 {
		thumbH = 28
	}
	if thumbH > trackH {
		thumbH = trackH
	}
	ms := tv.maxScroll()
	top := trackTop
	if ms > 0 {
		top = trackTop + int32(float64(trackH-thumbH)*tv.scrollY/ms)
	}
	return RECT{tv.width - tvScrollW + 2, top, tv.width - 3, top + thumbH}
}

func (tv *textView) scrollFromThumbTop(top, thumbH int32) {
	trackH := tv.height - 8
	span := trackH - thumbH
	if span <= 0 {
		return
	}
	frac := clampF(float64(top-4)/float64(span), 0, 1)
	tv.scrollT = frac * tv.maxScroll()
	tv.scrollY = tv.scrollT
}

// --- Отрисовка ---

func (tv *textView) paint(hwnd HWND) {
	var ps PAINTSTRUCT
	hdc := BeginPaint(hwnd, &ps)
	var rc RECT
	GetClientRect(hwnd, &rc)
	w := rc.Right
	h := rc.Bottom

	// Рисуем в памяти и копируем на экран: без мерцания при прокрутке
	mem, _, _ := procCreateCompatibleDC.Call(uintptr(hdc))
	bmp, _, _ := procCreateCompatibleBmp.Call(uintptr(hdc), uintptr(w), uintptr(h))
	oldBmp := selectObject(HDC(mem), bmp)

	tv.mu.Lock()
	tv.ensureLayout()
	fillRect(HDC(mem), &rc, brInput)
	selectObject(HDC(mem), uintptr(fontBody))
	SetBkMode(HDC(mem), TRANSPARENT)
	SetTextColor(HDC(mem), colText)

	sy := int32(math.Round(tv.scrollY))
	first := int(math.Floor(tv.scrollY / float64(tvLH)))
	rows := int(h/tvLH) + 2
	a, b := tv.selRange()
	hasSel := tv.hasSel()
	for i := first; i < first+rows && i < len(tv.lines); i++ {
		if i < 0 {
			continue
		}
		l := tv.lines[i]
		y := tvPadY + int32(i)*tvLH - sy
		if hasSel {
			sa, sb := a, b
			if sa < l.start {
				sa = l.start
			}
			if sb > l.end {
				sb = l.end
			}
			if sa < sb {
				x1 := tvPadX + tvMeasure(tv.runes[l.start:sa])
				x2 := tvPadX + tvMeasure(tv.runes[l.start:sb])
				fillRect(HDC(mem), &RECT{x1, y, x2, y + tvLH}, tvBrSel)
			}
		}
		tr := RECT{tvPadX, y, w - tvScrollW, y + tvLH}
		drawText(HDC(mem), string(tv.runes[l.start:l.end]), &tr, DT_LEFT|DT_SINGLELINE|DT_NOPREFIX)
	}

	// Курсор (мигает) только в редактируемом поле с фокусом
	if tv.focused && !tv.readOnly && tv.blinkOn && !hasSel {
		li := tv.lineOfIndex(tv.caret)
		cx := tv.caretX()
		cy := tvPadY + int32(li)*tvLH - sy
		fillRect(HDC(mem), &RECT{cx, cy + 3, cx + 1, cy + tvLH - 3}, tvBrCaret)
	}

	// Полоса прокрутки
	if tv.maxScroll() > 0 {
		th := tv.thumbRect()
		drawPill(HDC(mem), th, rgb(70, 70, 76), 0, 6)
	}
	tv.mu.Unlock()

	procBitBlt.Call(uintptr(hdc), 0, 0, uintptr(w), uintptr(h), mem, 0, 0, tvSRCCOPY)
	selectObject(HDC(mem), oldBmp)
	DeleteObject(bmp)
	procDeleteDC.Call(mem)
	EndPaint(hwnd, &ps)
}

// --- Оконная процедура и события мыши ---

func tvRegisterClass() {
	if tvClassReg {
		return
	}
	cursor, _, _ := procLoadCursorW.Call(0, 32513) // IDC_IBEAM
	cls := mustUTF16(tvClassName)
	wc := WNDCLASSEX{
		LpfnWndProc:   NewCallback(tvWndProc),
		HInstance:     hInstance,
		HCursor:       HCURSOR(cursor),
		LpszClassName: cls,
	}
	RegisterClassEx(&wc)
	tvClassReg = true
}

// makeTextView создаёт поле текста. readOnly — поле только для чтения (перевод).
func makeTextView(parent HWND, text string, x, y, w, h int32, id uintptr, readOnly bool) HWND {
	tvRegisterClass()
	tvInit()
	tvNextReadOnly = readOnly
	hwnd := createControl(tvClassName, "", WS_CHILD|WS_VISIBLE|WS_TABSTOP, x, y, w, h, parent, id)
	if tv := tvs[hwnd]; tv != nil && text != "" {
		tv.setText(text)
	}
	return hwnd
}

func tvWndProc(hwnd HWND, msg uint32, wParam, lParam uintptr) uintptr {
	if msg == WM_CREATE {
		tvs[hwnd] = &textView{hwnd: hwnd, readOnly: tvNextReadOnly, dirty: true, layoutW: -1, desiredX: -1, blinkOn: true}
		return 0
	}
	tv := tvs[hwnd]
	if tv == nil {
		return DefWindowProc(hwnd, msg, wParam, lParam)
	}
	x := int32(int16(lParam & 0xFFFF))
	y := int32(int16((lParam >> 16) & 0xFFFF))
	switch msg {
	case WM_DESTROY:
		delete(tvs, hwnd)
		return 0
	case tvMsgEraseBkg:
		return 1
	case WM_SIZE:
		tv.mu.Lock()
		tv.width = int32(lParam & 0xFFFF)
		tv.height = int32((lParam >> 16) & 0xFFFF)
		tv.dirty = true
		tv.scrollT = clampF(tv.scrollT, 0, tv.maxScroll())
		tv.mu.Unlock()
		InvalidateWindow(hwnd)
		return 0
	case WM_PAINT:
		tv.paint(hwnd)
		return 0
	case tvMsgSetFocus:
		tv.focused = true
		InvalidateWindow(hwnd)
		return 0
	case tvMsgKillFocus:
		tv.focused = false
		InvalidateWindow(hwnd)
		return 0
	case WM_LBUTTONDOWN:
		procSetFocusW.Call(uintptr(hwnd))
		procSetCaptureW.Call(uintptr(hwnd))
		tv.mouseDown(x, y, keyDown(tvVKShift))
		return 0
	case WM_LBUTTONDBLCLK:
		tv.mu.Lock()
		tv.ensureLayout()
		tv.caret = tv.indexAt(tv.lineAt(y), x-tvPadX)
		tv.selectWord()
		tv.mu.Unlock()
		InvalidateWindow(hwnd)
		return 0
	case WM_MOUSEMOVE:
		tv.mouseMove(x, y)
		return 0
	case WM_LBUTTONUP:
		tv.mu.Lock()
		tv.dragging = false
		tv.dragSB = false
		tv.mu.Unlock()
		procReleaseCapture.Call()
		return 0
	case WM_MOUSEWHEEL:
		delta := float64(int16(wParam >> 16))
		tv.mu.Lock()
		tv.scrollT = clampF(tv.scrollT-delta/120*tvWheelLines*float64(tvLH), 0, tv.maxScroll())
		tv.mu.Unlock()
		return 0
	case tvMsgKeyDown:
		tv.mu.Lock()
		tv.onKey(wParam, keyDown(tvVKShift), keyDown(tvVKCtrl))
		tv.mu.Unlock()
		InvalidateWindow(hwnd)
		return 0
	case tvMsgChar:
		tv.mu.Lock()
		tv.onChar(rune(wParam))
		tv.mu.Unlock()
		InvalidateWindow(hwnd)
		return 0
	}
	return DefWindowProc(hwnd, msg, wParam, lParam)
}

func (tv *textView) mouseDown(x, y int32, shift bool) {
	tv.mu.Lock()
	defer tv.mu.Unlock()
	tv.ensureLayout()
	if x >= tv.width-tvScrollW && tv.maxScroll() > 0 {
		th := tv.thumbRect()
		if y >= th.Top && y <= th.Bottom {
			tv.dragSB = true
			tv.dragOff = y - th.Top
		} else {
			// Клик по полосе: переносим ползунок к точке
			tv.dragSB = true
			tv.dragOff = (th.Bottom - th.Top) / 2
			tv.scrollFromThumbTop(y-tv.dragOff, th.Bottom-th.Top)
		}
		InvalidateWindow(tv.hwnd)
		return
	}
	idx := tv.indexAt(tv.lineAt(y), x-tvPadX)
	if shift {
		tv.caret = idx
	} else {
		tv.caret, tv.anchor = idx, idx
	}
	tv.desiredX = -1
	tv.dragging = true
	InvalidateWindow(tv.hwnd)
}

func (tv *textView) mouseMove(x, y int32) {
	tv.mu.Lock()
	defer tv.mu.Unlock()
	if tv.dragSB {
		th := tv.thumbRect()
		tv.scrollFromThumbTop(y-tv.dragOff, th.Bottom-th.Top)
		InvalidateWindow(tv.hwnd)
		return
	}
	if !tv.dragging {
		return
	}
	tv.ensureLayout()
	tv.caret = tv.indexAt(tv.lineAt(y), x-tvPadX)
	tv.desiredX = -1
	InvalidateWindow(tv.hwnd)
}

// tvTickAll двигает прокрутку и мигание курсора; вызывается таймером (около 60 раз в секунду).
func tvTickAll() {
	for h, tv := range tvs {
		tv.mu.Lock()
		changed := false
		blink := (GetTickCount()/tvBlinkMs)%2 == 0
		if blink != tv.blinkOn {
			tv.blinkOn = blink
			changed = true
		}
		diff := tv.scrollT - tv.scrollY
		old := tv.scrollY
		if math.Abs(diff) > 0.5 {
			tv.scrollY += diff * 0.22 // плавное замедление к цели
		} else {
			tv.scrollY = tv.scrollT
		}
		if tv.scrollY != old {
			changed = true
		}
		tv.mu.Unlock()
		if changed {
			InvalidateWindow(h)
		}
	}
}

// Доступ к тексту из других частей программы (в том числе из фоновых потоков).

func tvLookup(h HWND) *textView { return tvs[h] }

func (tv *textView) setText(s string) {
	tv.mu.Lock()
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	tv.runes = []rune(s)
	tv.caret = len(tv.runes)
	tv.anchor = tv.caret
	tv.dirty = true
	tv.desiredX = -1
	tv.scrollT = 0
	tv.mu.Unlock()
	InvalidateWindow(tv.hwnd)
}

func (tv *textView) getText() string {
	tv.mu.Lock()
	defer tv.mu.Unlock()
	return string(tv.runes)
}
