//go:build windows

package main

import "unsafe"

// Работа с несколькими мониторами: окна ограничиваются рабочей областью того монитора,
// на котором находится курсор, а не основным экраном.

const (
	SM_XVIRTUALSCREEN  = 76
	SM_YVIRTUALSCREEN  = 77
	SM_CXVIRTUALSCREEN = 78
	SM_CYVIRTUALSCREEN = 79

	monitorDefaultToNearest = 2
)

var (
	procMonitorFromPoint = user32.NewProc("MonitorFromPoint")
	procGetMonitorInfoW  = user32.NewProc("GetMonitorInfoW")
)

type monitorInfoEx struct {
	CbSize    uint32
	RcMonitor RECT
	RcWork    RECT
	DwFlags   uint32
}

// workAreaAt возвращает рабочую область монитора, содержащего точку pt (экранные координаты).
func workAreaAt(pt POINT) RECT {
	// POINT (два int32) передаётся в одном регистре: на x64 это 8 байт
	packed := uintptr(uint32(pt.X)) | uintptr(uint32(pt.Y))<<32
	mon, _, _ := procMonitorFromPoint.Call(packed, monitorDefaultToNearest)
	if mon != 0 {
		var mi monitorInfoEx
		mi.CbSize = uint32(unsafe.Sizeof(mi))
		if r, _, _ := procGetMonitorInfoW.Call(mon, uintptr(unsafe.Pointer(&mi))); r != 0 {
			return mi.RcWork
		}
	}
	return RECT{0, 0, GetSystemMetrics(SM_CXSCREEN), GetSystemMetrics(SM_CYSCREEN)}
}

// clampToWork двигает прямоугольник (x, y, w, h) внутрь рабочей области монитора под курсором.
func clampToWork(pt POINT, x, y, w, h int32) (int32, int32) {
	wa := workAreaAt(pt)
	if x+w > wa.Right {
		x = wa.Right - w - 4
	}
	if y+h > wa.Bottom {
		y = pt.Y - h - 10
	}
	if x < wa.Left {
		x = wa.Left
	}
	if y < wa.Top {
		y = wa.Top
	}
	return x, y
}
