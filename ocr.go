//go:build windows

package main

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// Перевод текста с экрана: горячая клавиша → выделение области → OCR Windows → перевод.

const (
	ID_HOTKEY_OCR = 2
	WM_APP_OCR    = WM_APP + 20
	ocrClassName  = "NanoLingoRegion"
	ocrMinSize    = 6
	ocrRgnXor     = 3
	ocrDimAlpha   = 120
	ocrVKEscape   = 0x1B
	WM_KEYDOWN    = 0x0100
)

var (
	procGetDC         = user32.NewProc("GetDC")
	procReleaseDC     = user32.NewProc("ReleaseDC")
	procCreateRectRgn = gdi32.NewProc("CreateRectRgn")
	procCombineRgn    = gdi32.NewProc("CombineRgn")
	procGetDIBits     = gdi32.NewProc("GetDIBits")

	ocrHWND      HWND
	ocrClassReg  bool
	ocrDragging  bool
	ocrBrush     HBRUSH
	ocrStartX    int32
	ocrStartY    int32
	ocrCurX      int32
	ocrCurY      int32
	ocrScreenW   int32
	ocrOriginX   int32
	ocrOriginY   int32
	ocrScreenH   int32
	ocrResultMu  sync.Mutex
	ocrResultMsg string
)

// ocrBitmapInfo — BITMAPINFOHEADER для GetDIBits.
type ocrBitmapInfo struct {
	Size, Width, Height    int32
	Planes, BitCount       uint16
	Compression, SizeImage uint32
	XPels, YPels           int32
	ClrUsed, ClrImportant  uint32
}

// registerRegionHotkey регистрирует Ctrl+Alt+S для режима выделения области.
func registerRegionHotkey() {
	if err := RegisterHotKey(mainHWND, ID_HOTKEY_OCR, MOD_CONTROL|MOD_ALT, 'S'); err != nil {
		dbg("горячая клавиша Ctrl+Alt+S не зарегистрирована: %v", err)
	}
}

func createRegionWindow() {
	if ocrClassReg {
		return
	}
	cls := mustUTF16(ocrClassName)
	wc := WNDCLASSEX{
		LpfnWndProc:   NewCallback(regionWndProc),
		HInstance:     hInstance,
		HCursor:       HCURSOR(mustLoadCursor(32515)), // IDC_CROSS
		LpszClassName: cls,
	}
	RegisterClassEx(&wc)
	ocrClassReg = true
	ocrBrush = createSolidBrush(0)
	hwnd, err := CreateWindowEx(WS_EX_TOPMOST|WS_EX_TOOLWINDOW|WS_EX_LAYERED, cls, mustUTF16("Выделение области"),
		WS_POPUP, 0, 0, 1, 1, 0, 0, hInstance, nil)
	if err != nil {
		dbg("окно выделения не создано: %v", err)
		return
	}
	ocrHWND = hwnd
	setLayered(hwnd, 0)
	showWindow(hwnd, SW_HIDE)
}

func mustLoadCursor(id uintptr) uintptr {
	c, _, _ := procLoadCursorW.Call(0, id)
	return c
}

// startRegionOCR показывает затемнение экрана; пользователь тянет мышью прямоугольник.
func startRegionOCR() {
	if ocrHWND == 0 {
		createRegionWindow()
		if ocrHWND == 0 {
			return
		}
	}
	// Затемняем весь виртуальный экран (все мониторы)
	ocrOriginX = GetSystemMetrics(SM_XVIRTUALSCREEN)
	ocrOriginY = GetSystemMetrics(SM_YVIRTUALSCREEN)
	ocrScreenW = GetSystemMetrics(SM_CXVIRTUALSCREEN)
	ocrScreenH = GetSystemMetrics(SM_CYVIRTUALSCREEN)
	ocrDragging = false
	setRegionHole(0, 0, 0, 0)
	setLayered(ocrHWND, ocrDimAlpha)
	SetWindowPos(ocrHWND, HWND_TOPMOST, ocrOriginX, ocrOriginY, ocrScreenW, ocrScreenH, SWP_SHOWWINDOW)
	SetForegroundWindow(ocrHWND)
	dbg("режим выделения области")
}

// setRegionHole делает прямоугольник прозрачным для мыши и без затемнения,
// чтобы выбранный фрагмент экрана был виден. Пустой прямоугольник = без выреза.
func setRegionHole(x1, y1, x2, y2 int32) {
	full, _, _ := procCreateRectRgn.Call(0, 0, uintptr(ocrScreenW), uintptr(ocrScreenH))
	if x2 <= x1 || y2 <= y1 {
		SetWindowRegion(ocrHWND, HRGN(full))
		return
	}
	hole, _, _ := procCreateRectRgn.Call(uintptr(x1), uintptr(y1), uintptr(x2), uintptr(y2))
	out, _, _ := procCreateRectRgn.Call(0, 0, 0, 0)
	procCombineRgn.Call(out, full, hole, ocrRgnXor)
	DeleteObject(full)
	DeleteObject(hole)
	SetWindowRegion(ocrHWND, HRGN(out)) // система забирает владение регионом
}

func selectionRect() (int32, int32, int32, int32) {
	x1, x2 := ocrStartX, ocrCurX
	y1, y2 := ocrStartY, ocrCurY
	if x2 < x1 {
		x1, x2 = x2, x1
	}
	if y2 < y1 {
		y1, y2 = y2, y1
	}
	return x1, y1, x2, y2
}

func regionWndProc(hwnd HWND, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case WM_PAINT:
		var ps PAINTSTRUCT
		hdc := BeginPaint(hwnd, &ps)
		var rc RECT
		GetClientRect(hwnd, &rc)
		fillRect(hdc, &rc, ocrBrush)
		EndPaint(hwnd, &ps)
		return 0
	case WM_LBUTTONDOWN:
		ocrStartX = int32(int16(lParam & 0xFFFF))
		ocrStartY = int32(int16((lParam >> 16) & 0xFFFF))
		ocrCurX, ocrCurY = ocrStartX, ocrStartY
		ocrDragging = true
		procSetCaptureW.Call(uintptr(hwnd))
		return 0
	case WM_MOUSEMOVE:
		if ocrDragging {
			ocrCurX = int32(int16(lParam & 0xFFFF))
			ocrCurY = int32(int16((lParam >> 16) & 0xFFFF))
			setRegionHole(selectionRect())
		}
		return 0
	case WM_LBUTTONUP:
		if !ocrDragging {
			return 0
		}
		ocrDragging = false
		procReleaseCapture.Call()
		x1, y1, x2, y2 := selectionRect()
		if x2-x1 < ocrMinSize || y2-y1 < ocrMinSize {
			cancelRegion()
			return 0
		}
		finishRegion(x1, y1, x2-x1, y2-y1)
		return 0
	case WM_RBUTTONUP:
		cancelRegion()
		return 0
	case WM_KEYDOWN:
		if wParam == ocrVKEscape {
			cancelRegion()
		}
		return 0
	}
	return DefWindowProc(hwnd, msg, wParam, lParam)
}

func cancelRegion() {
	ocrDragging = false
	procReleaseCapture.Call()
	showWindow(ocrHWND, SW_HIDE)
}

// finishRegion снимает выбранную область и запускает распознавание в фоне.
func finishRegion(x, y, w, h int32) {
	showWindow(ocrHWND, SW_HIDE)
	time.Sleep(120 * time.Millisecond)                     // даём системе убрать затемнение с экрана
	img := captureScreen(x+ocrOriginX, y+ocrOriginY, w, h) // координаты окна → экранные
	var buf bytes.Buffer
	if err := png.Encode(&buf, preprocessForOCR(img)); err != nil {
		dbg("снимок области: %v", err)
		return
	}
	go recognizeAndTranslate(buf.Bytes())
}

// captureScreen копирует прямоугольник экрана в изображение.
func captureScreen(x, y, w, h int32) *image.RGBA {
	screenDC, _, _ := procGetDC.Call(0)
	defer procReleaseDC.Call(0, screenDC)
	mem, _, _ := procCreateCompatibleDC.Call(screenDC)
	defer procDeleteDC.Call(mem)
	bmp, _, _ := procCreateCompatibleBmp.Call(screenDC, uintptr(w), uintptr(h))
	defer DeleteObject(bmp)
	old := selectObject(HDC(mem), bmp)
	procBitBlt.Call(mem, 0, 0, uintptr(w), uintptr(h), screenDC, uintptr(x), uintptr(y), tvSRCCOPY)
	selectObject(HDC(mem), old)

	bi := ocrBitmapInfo{Size: int32(unsafe.Sizeof(ocrBitmapInfo{})), Width: w, Height: -h, Planes: 1, BitCount: 32}
	buf := make([]byte, int(w)*int(h)*4)
	procGetDIBits.Call(mem, bmp, 0, uintptr(h), uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&bi)), 0)

	img := image.NewRGBA(image.Rect(0, 0, int(w), int(h)))
	for i := 0; i < int(w)*int(h); i++ {
		img.Pix[i*4+0] = buf[i*4+2]
		img.Pix[i*4+1] = buf[i*4+1]
		img.Pix[i*4+2] = buf[i*4+0]
		img.Pix[i*4+3] = 255
	}
	return img
}

// preprocessForOCR готовит снимок для OCR: серый цвет, растяжка контраста,
// увеличение (мелкий текст распознаётся заметно лучше), белые поля и инверсия тёмного фона.
func preprocessForOCR(src *image.RGBA) *image.RGBA {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	total := w * h
	if total == 0 {
		return src
	}
	gray := make([]uint8, total)
	var hist [256]int
	sum := 0
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := y*src.Stride + x*4
			g := uint8((299*int(src.Pix[i]) + 587*int(src.Pix[i+1]) + 114*int(src.Pix[i+2])) / 1000)
			gray[y*w+x] = g
			hist[g]++
			sum += int(g)
		}
	}
	// Растяжка контраста по 1%–99% яркости
	lo, hi := 0, 255
	acc := 0
	for v := 0; v < 256; v++ {
		acc += hist[v]
		if acc*100 >= total {
			lo = v
			break
		}
	}
	acc = 0
	for v := 255; v >= 0; v-- {
		acc += hist[v]
		if acc*100 >= total {
			hi = v
			break
		}
	}
	if hi-lo < 32 {
		lo, hi = 0, 255
	}
	var lut [256]uint8
	for v := 0; v < 256; v++ {
		t := (v - lo) * 255 / (hi - lo)
		if t < 0 {
			t = 0
		}
		if t > 255 {
			t = 255
		}
		lut[v] = uint8(t)
	}
	// Тёмный фон со светлым текстом: инвертируем, OCR лучше читает тёмный текст на светлом
	if sum/total < 110 {
		for v := 0; v < 256; v++ {
			lut[v] = 255 - lut[v]
		}
	}
	// Масштаб: до 3x, но не больше ограничения OCR по размеру
	f := 3
	for f > 1 && (w*f > 4000 || h*f > 4000 || total*f*f > 12000000) {
		f--
	}
	const pad = 12
	nw, nh := w*f+2*pad, h*f+2*pad
	out := image.NewRGBA(image.Rect(0, 0, nw, nh))
	for i := range out.Pix {
		out.Pix[i] = 255
	}
	for y := 0; y < h*f; y++ {
		sy := (float64(y)+0.5)/float64(f) - 0.5
		y0 := int(sy)
		if sy < 0 {
			y0 = 0
		}
		y1 := y0 + 1
		if y1 >= h {
			y1 = h - 1
		}
		fy := sy - float64(y0)
		if fy < 0 {
			fy = 0
		}
		for x := 0; x < w*f; x++ {
			sx := (float64(x)+0.5)/float64(f) - 0.5
			x0 := int(sx)
			if sx < 0 {
				x0 = 0
			}
			x1 := x0 + 1
			if x1 >= w {
				x1 = w - 1
			}
			fx := sx - float64(x0)
			if fx < 0 {
				fx = 0
			}
			a := float64(gray[y0*w+x0])*(1-fx) + float64(gray[y0*w+x1])*fx
			b := float64(gray[y1*w+x0])*(1-fx) + float64(gray[y1*w+x1])*fx
			v := lut[uint8(a*(1-fy)+b*fy+0.5)]
			o := ((y+pad)*nw + x + pad) * 4
			out.Pix[o], out.Pix[o+1], out.Pix[o+2], out.Pix[o+3] = v, v, v, 255
		}
	}
	return out
}

// recognizeAndTranslate распознаёт текст на снимке (фоновый поток) и передаёт результат в окно перевода.
func recognizeAndTranslate(png []byte) {
	dir := os.TempDir()
	imgPath := filepath.Join(dir, "nanolingo_ocr.png")
	scriptPath := filepath.Join(dir, "nanolingo_ocr.ps1")
	outPath := filepath.Join(dir, "nanolingo_ocr.txt")
	_ = os.Remove(outPath)
	if err := os.WriteFile(imgPath, png, 0o644); err != nil {
		postOCRMessage("ERR:" + err.Error())
		return
	}
	if err := os.WriteFile(scriptPath, []byte(ocrScript), 0o644); err != nil {
		postOCRMessage("ERR:" + err.Error())
		return
	}
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-STA",
		"-ExecutionPolicy", "Bypass", "-File", scriptPath, imgPath, outPath)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	runErr := cmd.Run()
	data, readErr := os.ReadFile(outPath)
	if readErr != nil {
		dbg("OCR: нет результата (%v)", runErr)
		postOCRMessage("ERR:Распознавание не сработало")
		return
	}
	text := strings.TrimPrefix(string(data), "\ufeff")
	dbg("OCR: получено %d симв.", len([]rune(text)))
	postOCRMessage(text)
}

func postOCRMessage(s string) {
	ocrResultMu.Lock()
	ocrResultMsg = s
	ocrResultMu.Unlock()
	PostMessage(mainHWND, WM_APP_OCR, 0, 0)
}

// handleOCRResult вызывается в UI-потоке.
func handleOCRResult() {
	ocrResultMu.Lock()
	msg := ocrResultMsg
	ocrResultMsg = ""
	ocrResultMu.Unlock()
	switch {
	case strings.HasPrefix(msg, "ERR:"):
		showMainWindow()
		setStatusErr(strings.TrimPrefix(msg, "ERR:"))
	case strings.TrimSpace(msg) == "":
		showMainWindow()
		setStatusErr("На выделенной области текст не найден")
	default:
		openMini(strings.TrimSpace(msg))
	}
}

// ocrScript — PowerShell: распознавание через встроенный OCR Windows 10/11 (без внешних программ).
// Аргументы: путь к PNG и путь к файлу результата (UTF-8). Текст скрипта только ASCII.
const ocrScript = `param([string]$In, [string]$Out)
$utf8 = New-Object System.Text.UTF8Encoding $false
function Fail([string]$msg) {
  [System.IO.File]::WriteAllText($Out, "ERR:" + $msg, $utf8)
  exit 0
}
try {
  Add-Type -AssemblyName System.Runtime.WindowsRuntime
  $asTask = ([System.WindowsRuntimeSystemExtensions].GetMethods() | Where-Object {
    $_.Name -eq 'AsTask' -and $_.GetParameters().Count -eq 1 -and
    $_.GetParameters()[0].ParameterType.Name -eq 'IAsyncOperation` + "`" + `1'
  })[0]
  function Await($op, [Type]$t) {
    $task = $asTask.MakeGenericMethod($t).Invoke($null, @($op))
    $task.Wait(-1) | Out-Null
    return $task.Result
  }
  [void][Windows.Storage.StorageFile, Windows.Storage, ContentType = WindowsRuntime]
  [void][Windows.Graphics.Imaging.BitmapDecoder, Windows.Foundation, ContentType = WindowsRuntime]
  [void][Windows.Media.Ocr.OcrEngine, Windows.Foundation, ContentType = WindowsRuntime]
  $file = Await ([Windows.Storage.StorageFile]::GetFileFromPathAsync($In)) ([Windows.Storage.StorageFile])
  $stream = Await ($file.OpenAsync([Windows.Storage.FileAccessMode]::Read)) ([Windows.Storage.Streams.IRandomAccessStream])
  $decoder = Await ([Windows.Graphics.Imaging.BitmapDecoder]::CreateAsync($stream)) ([Windows.Graphics.Imaging.BitmapDecoder])
  $bitmap = Await ($decoder.GetSoftwareBitmapAsync()) ([Windows.Graphics.Imaging.SoftwareBitmap])
  if ($bitmap.BitmapPixelFormat -ne [Windows.Graphics.Imaging.BitmapPixelFormat]::Bgra8) {
    $bitmap = [Windows.Graphics.Imaging.SoftwareBitmap]::Convert($bitmap, [Windows.Graphics.Imaging.BitmapPixelFormat]::Bgra8)
  }
  $engine = [Windows.Media.Ocr.OcrEngine]::TryCreateFromUserProfileLanguages()
  if ($engine -eq $null) { Fail "Нет установленного языка для распознавания текста в Windows" }
  $result = Await ($engine.RecognizeAsync($bitmap)) ([Windows.Media.Ocr.OcrResult])
  $lines = @()
  foreach ($line in $result.Lines) { $lines += $line.Text }
  [System.IO.File]::WriteAllText($Out, ($lines -join "` + "`" + `n"), $utf8)
} catch {
  Fail $_.Exception.Message
}
`
