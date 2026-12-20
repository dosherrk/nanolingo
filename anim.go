//go:build windows

package main

import "math"

// Анимации интерфейса: появление и скрытие окон, плавное наведение на кнопки,
// выезд и прокрутка списков. Всё считается в одном таймере главного окна.

const (
	uiTimerID = 77
	uiTickMs  = 16
	hoverStep = 0.2
)

type winAnim struct {
	start, dur uint32
	a0, a1     float64
	move       bool
	x, w, h    int32
	y0, y1     int32
	hide       bool
}

var (
	winAnims     = map[HWND]*winAnim{}
	hoverTargets []HWND
	hoverT       = map[HWND]float64{}
	titleWindows []HWND
)

// animWindow плавно меняет прозрачность окна от a0 до a1; при hide окно скрывается в конце.
func animWindow(h HWND, a0, a1 float64, dur uint32, hide bool) {
	if h == 0 {
		return
	}
	setLayered(h, byte(a0))
	winAnims[h] = &winAnim{start: GetTickCount(), dur: dur, a0: a0, a1: a1, hide: hide}
}

// animMove показывает окно с выездом по вертикали от y0 к y1 и проявлением.
func animMove(h HWND, x, y0, y1, w, hh int32, dur uint32) {
	if h == 0 {
		return
	}
	setLayered(h, 0)
	winAnims[h] = &winAnim{start: GetTickCount(), dur: dur, a0: 0, a1: 255, move: true, x: x, y0: y0, y1: y1, w: w, h: hh}
}

// uiTick вызывается таймером примерно 33 раза в секунду.
func uiTick() {
	now := GetTickCount()
	var pt POINT
	GetCursorPos(&pt)

	// Плавная прокрутка и мигание курсора в полях текста
	tvTickAll()
	// Полоса прогресса обновления
	updateTick()

	// Наведение на кнопки
	for _, h := range hoverTargets {
		target := 0.0
		if IsWindowVisible(h) && hoveredAt(h, pt) {
			target = 1
		}
		cur := hoverT[h]
		if cur != target {
			if target > cur {
				cur = math.Min(cur+hoverStep, target)
			} else {
				cur = math.Max(cur-hoverStep, target)
			}
			hoverT[h] = cur
			InvalidateWindow(h)
		}
	}

	// Наведение на крестик окна перевода
	if miniHWND != 0 {
		hit := tbNone
		if miniCloseHit(pt) {
			hit = tbClose
		}
		if titleHover[miniHWND] != hit {
			titleHover[miniHWND] = hit
			InvalidateWindow(miniHWND)
		}
	}

	// Наведение на кнопки шапки окна
	for _, w := range titleWindows {
		hit := titleHitAt(w, pt)
		if titleHover[w] != hit {
			titleHover[w] = hit
			InvalidateWindow(w)
		}
	}

	// Появление и скрытие окон
	for h, a := range winAnims {
		t := 1.0
		if a.dur > 0 {
			t = float64(now-a.start) / float64(a.dur)
		}
		if t > 1 {
			t = 1
		}
		if t < 0 {
			t = 0
		}
		e := 1 - math.Pow(1-t, 3) // мягкое замедление в конце
		setLayered(h, byte(a.a0+(a.a1-a.a0)*e))
		if a.move {
			SetWindowPos(h, 0, a.x, a.y0+int32(float64(a.y1-a.y0)*e), a.w, a.h, SWP_NOACTIVATE|SWP_NOZORDER)
		}
		if t >= 1 {
			delete(winAnims, h)
			if a.hide {
				ShowWindow(h, SW_HIDE)
				setLayered(h, 255)
			}
		}
	}

	// Плавная прокрутка списка
	if ddVisible {
		target := float64(ddScroll)
		if math.Abs(target-ddScrollF) > 0.01 {
			ddScrollF += (target - ddScrollF) * 0.35
			InvalidateWindow(ddHWND)
		} else if ddScrollF != target {
			ddScrollF = target
			InvalidateWindow(ddHWND)
		}
	}
}

// lerpColor смешивает два цвета COLORREF (t от 0 до 1).
func lerpColor(a, b uint32, t float64) uint32 {
	mix := func(x, y uint32) uint32 {
		return uint32(float64(x) + (float64(y)-float64(x))*t)
	}
	return mix(a&0xFF, b&0xFF) | mix((a>>8)&0xFF, (b>>8)&0xFF)<<8 | mix((a>>16)&0xFF, (b>>16)&0xFF)<<16
}
