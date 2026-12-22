//go:build windows

package main

import (
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

// Слежение плашки за выделенным текстом через UI Automation (системный интерфейс доступности).
// Запросы идут в отдельном потоке: зависшее приложение не блокирует окна NanoLingo.
// Если приложение не отдаёт координаты выделения, плашка остаётся на месте.

const (
	WM_APP_MOVE_POPUP   = WM_APP + 13
	uiaTextPatternID    = 10014
	coinitMultithreaded = 0x0
	clsctxInprocServer  = 0x1
)

var (
	ole32                     = syscall.NewLazyDLL("ole32.dll")
	oleaut32                  = syscall.NewLazyDLL("oleaut32.dll")
	procCoInitializeEx        = ole32.NewProc("CoInitializeEx")
	procCoCreateInstance      = ole32.NewProc("CoCreateInstance")
	procSafeArrayGetLBound    = oleaut32.NewProc("SafeArrayGetLBound")
	procSafeArrayGetUBound    = oleaut32.NewProc("SafeArrayGetUBound")
	procSafeArrayAccessData   = oleaut32.NewProc("SafeArrayAccessData")
	procSafeArrayUnaccessData = oleaut32.NewProc("SafeArrayUnaccessData")
	procSafeArrayDestroy      = oleaut32.NewProc("SafeArrayDestroy")
	procSysStringLen          = oleaut32.NewProc("SysStringLen")
	procSysFreeString         = oleaut32.NewProc("SysFreeString")
)

type comGUID struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

var (
	clsidUIAutomation = comGUID{0xFF48DBA4, 0x60EF, 0x4201, [8]byte{0xAA, 0x87, 0x54, 0x10, 0x3E, 0xEF, 0x59, 0x4E}}
	iidUIAutomation   = comGUID{0x30CBE57D, 0xD9D0, 0x452A, [8]byte{0xAB, 0x13, 0x7A, 0xC5, 0xAC, 0x48, 0x25, 0xEE}}
	iidTextPattern    = comGUID{0x32EBA289, 0x3583, 0x42C9, [8]byte{0x9C, 0x59, 0x3B, 0x6D, 0x9A, 0x1E, 0x9B, 0x6A}}

	uiaOnce  sync.Once
	uiaReqCh = make(chan chan RECT, 1)
	uiaBusy  int32
	trackGen int32
	// uiaReadyFlag = 1, когда объект UI Automation создан (иначе проверка выделения недоступна)
	uiaReadyFlag int32
)

func uiaReady() bool { return atomic.LoadInt32(&uiaReadyFlag) == 1 }

// comCall вызывает метод COM-объекта по индексу в таблице виртуальных методов.
func comCall(obj uintptr, index uintptr, args ...uintptr) uintptr {
	vtbl := *(*uintptr)(unsafe.Pointer(obj))
	fn := *(*uintptr)(unsafe.Pointer(vtbl + index*unsafe.Sizeof(uintptr(0))))
	all := append([]uintptr{obj}, args...)
	r, _, _ := syscall.SyscallN(fn, all...)
	return r
}

func comFailed(hr uintptr) bool { return int32(hr) < 0 }

func comRelease(obj uintptr) {
	if obj != 0 {
		comCall(obj, 2)
	}
}

// uiaWorker — единственный поток, который обращается к UI Automation.
func uiaWorker() {
	runtime.LockOSThread()
	procCoInitializeEx.Call(0, coinitMultithreaded)
	var uia uintptr
	hr, _, _ := procCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidUIAutomation)), 0, clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidUIAutomation)), uintptr(unsafe.Pointer(&uia)))
	uiaLog("создание UI Automation: hr=%08x объект=%x", uint32(hr), uia)
	if !comFailed(hr) && uia != 0 {
		atomic.StoreInt32(&uiaReadyFlag, 1)
	}
	for resp := range uiaReqCh {
		rc := selectionAtPointOrFocus(uia, uiaReqPt)
		resp <- rc
		atomic.StoreInt32(&uiaBusy, 0)
	}
}

// selectionRectUIA возвращает прямоугольник последней строки выделения (экранные координаты).
// Если запрос не успел за timeout, возвращает ok=false.
func selectionRectUIA(timeout time.Duration) (RECT, bool) {
	var pt POINT
	GetCursorPos(&pt)
	return selectionRectUIAAt(pt, timeout)
}

// selectionRectUIAAt проверяет выделение у элемента под точкой pt (там, где отпустили мышь).
func selectionRectUIAAt(pt POINT, timeout time.Duration) (RECT, bool) {
	uiaOnce.Do(func() { go uiaWorker() })
	if !atomic.CompareAndSwapInt32(&uiaBusy, 0, 1) {
		return RECT{}, false // предыдущий запрос ещё выполняется
	}
	uiaReqPt = pt
	resp := make(chan RECT, 1)
	uiaReqCh <- resp
	select {
	case rc := <-resp:
		return rc, rc.Right > rc.Left && rc.Bottom > rc.Top
	case <-time.After(timeout):
		return RECT{}, false
	}
}

// Статусы проверки элемента
const (
	uiaNoPattern = 0 // у элемента нет текстового шаблона
	uiaNoSel     = 1 // текст есть, выделения нет
	uiaSel       = 2 // выделение есть
)

var uiaReqPt POINT // точка последнего запроса (читается рабочим потоком)

// selectionAtPointOrFocus: сначала элемент под курсором (в браузерах фокус часто не на тексте),
// затем элемент с фокусом — только если под курсором нет текстового шаблона.
func selectionAtPointOrFocus(uia uintptr, pt POINT) RECT {
	if uia == 0 {
		return RECT{}
	}
	rc, st := selectionAtPoint(uia, pt)
	if st == uiaNoPattern {
		rc, st = selectionInFocus(uia)
	}
	if st == uiaSel {
		uiaLog("выделение: %d,%d - %d,%d", rc.Left, rc.Top, rc.Right, rc.Bottom)
		return rc
	}
	return RECT{}
}

// selectionAtPoint — элемент под точкой (ElementFromPoint, индекс 7).
func selectionAtPoint(uia uintptr, pt POINT) (RECT, int) {
	var elem uintptr
	packed := uintptr(uint32(pt.X)) | uintptr(uint32(pt.Y))<<32 // POINT передаётся по значению
	if hr := comCall(uia, 7, packed, uintptr(unsafe.Pointer(&elem))); comFailed(hr) || elem == 0 {
		uiaLog("ElementFromPoint: hr=%08x", uint32(hr))
		return RECT{}, uiaNoPattern
	}
	defer comRelease(elem)
	return selectionOfElement(elem)
}

// selectionInFocus — элемент с фокусом (GetFocusedElement, индекс 8).
func selectionInFocus(uia uintptr) (RECT, int) {
	var elem uintptr
	if hr := comCall(uia, 8, uintptr(unsafe.Pointer(&elem))); comFailed(hr) || elem == 0 {
		uiaLog("GetFocusedElement: hr=%08x", uint32(hr))
		return RECT{}, uiaNoPattern
	}
	defer comRelease(elem)
	return selectionOfElement(elem)
}

// selectionOfElement ищет выделение текстового шаблона элемента.
func selectionOfElement(elem uintptr) (RECT, int) {
	var patUnk uintptr
	if hr := comCall(elem, 16, uiaTextPatternID, uintptr(unsafe.Pointer(&patUnk))); comFailed(hr) || patUnk == 0 { // GetCurrentPattern
		return RECT{}, uiaNoPattern
	}
	defer comRelease(patUnk)

	var tp uintptr
	if hr := comCall(patUnk, 0, uintptr(unsafe.Pointer(&iidTextPattern)), uintptr(unsafe.Pointer(&tp))); comFailed(hr) || tp == 0 { // QueryInterface
		return RECT{}, uiaNoPattern
	}
	defer comRelease(tp)

	var ranges uintptr
	if hr := comCall(tp, 5, uintptr(unsafe.Pointer(&ranges))); comFailed(hr) || ranges == 0 { // GetSelection (индекс 5)
		uiaLog("GetSelection: hr=%08x", uint32(hr))
		return RECT{}, uiaNoSel
	}
	defer comRelease(ranges)

	var n int32
	if hr := comCall(ranges, 3, uintptr(unsafe.Pointer(&n))); comFailed(hr) || n <= 0 { // Length
		return RECT{}, uiaNoSel
	}
	var rng uintptr
	if hr := comCall(ranges, 4, 0, uintptr(unsafe.Pointer(&rng))); comFailed(hr) || rng == 0 { // GetElement
		return RECT{}, uiaNoSel
	}
	defer comRelease(rng)

	// Каретка без выделения тоже даёт диапазон нулевой длины — проверяем текст
	var bstr uintptr
	if hr := comCall(rng, 12, uintptr(0xFFFFFFFF), uintptr(unsafe.Pointer(&bstr))); comFailed(hr) || bstr == 0 { // GetText(-1)
		return RECT{}, uiaNoSel
	}
	textLen, _, _ := procSysStringLen.Call(bstr)
	procSysFreeString.Call(bstr)
	if textLen == 0 {
		return RECT{}, uiaNoSel
	}

	var psa uintptr
	if hr := comCall(rng, 10, uintptr(unsafe.Pointer(&psa))); comFailed(hr) || psa == 0 { // GetBoundingRectangles
		return RECT{}, uiaNoSel
	}
	defer procSafeArrayDestroy.Call(psa)

	var lb, ub int32
	procSafeArrayGetLBound.Call(psa, 1, uintptr(unsafe.Pointer(&lb)))
	procSafeArrayGetUBound.Call(psa, 1, uintptr(unsafe.Pointer(&ub)))
	count := int(ub - lb + 1)
	if count < 4 {
		return RECT{}, uiaNoSel
	}
	var data uintptr
	if hr, _, _ := procSafeArrayAccessData.Call(psa, uintptr(unsafe.Pointer(&data))); int32(hr) < 0 || data == 0 {
		return RECT{}, uiaNoSel
	}
	vals := unsafe.Slice((*float64)(unsafe.Pointer(data)), count)
	last := (count/4 - 1) * 4 // последний прямоугольник — конец выделения: left, top, width, height
	rc := RECT{
		Left:   int32(vals[last]),
		Top:    int32(vals[last+1]),
		Right:  int32(vals[last] + vals[last+2]),
		Bottom: int32(vals[last+1] + vals[last+3]),
	}
	procSafeArrayUnaccessData.Call(psa)
	return rc, uiaSel
}

// uiaLog пишет в журнал первые строки о работе UI Automation (чтобы не раздувать журнал).
var uiaLogCount int32

func uiaLog(format string, args ...interface{}) {
	if atomic.AddInt32(&uiaLogCount, 1) <= 60 {
		dbg("UIA: "+format, args...)
	}
}

// startSelectionTracking пока плашка видна, двигает её за концом выделения.
// uiaFollowEnabled — включает слежение плашки за выделением. Выключено: плашка закреплена в точке.
const uiaFollowEnabled = false

func startSelectionTracking() {
	if !uiaFollowEnabled {
		return
	}
	gen := atomic.AddInt32(&trackGen, 1)
	go func() {
		time.Sleep(250 * time.Millisecond)
		for atomic.LoadInt32(&trackGen) == gen && popupVisible {
			rc, ok := selectionRectUIA(400 * time.Millisecond)
			if !ok {
				uiaLog("слежение: координат выделения нет (таймаут или не поддерживается)")
			}
			if ok && popupHWND != 0 {
				x := rc.Right + 4
				y := rc.Bottom + 6
				packed := uintptr(uint32(x)) | uintptr(uint32(y))<<32
				PostMessage(popupHWND, WM_APP_MOVE_POPUP, packed, 0)
			}
			time.Sleep(150 * time.Millisecond)
		}
	}()
}
