//go:build windows

package main

import (
	"unsafe"
)

// readClipboard читает Unicode-текст из буфера обмена.
func readClipboard() string {
	if err := OpenClipboard(0); err != nil {
		return ""
	}
	defer CloseClipboard()

	if !IsClipboardFormatAvailable(CF_UNICODETEXT) {
		return ""
	}
	h, err := GetClipboardData(CF_UNICODETEXT)
	if err != nil {
		return ""
	}
	ptr, err := GlobalLock(h)
	if err != nil {
		return ""
	}
	defer GlobalUnlock(h)

	var buf []uint16
	p := (*uint16)(ptr)
	for i := 0; i < 65536; i++ {
		c := *(*uint16)(unsafe.Pointer(uintptr(unsafe.Pointer(p)) + uintptr(i*2)))
		if c == 0 {
			break
		}
		buf = append(buf, c)
	}
	return UTF16ToString(buf)
}

// writeClipboard пишет текст в буфер обмена.
func writeClipboard(text string) error {
	if err := OpenClipboard(0); err != nil {
		return err
	}
	defer CloseClipboard()

	if err := EmptyClipboard(); err != nil {
		return err
	}
	u16, err := UTF16FromString(text)
	if err != nil {
		return err
	}
	size := uintptr(len(u16) * 2)
	h, err := GlobalAlloc(GMEM_MOVEABLE, size)
	if err != nil {
		return err
	}
	ptr, err := GlobalLock(h)
	if err != nil {
		GlobalFree(h)
		return err
	}
	dst := (*uint16)(ptr)
	for i, c := range u16 {
		*(*uint16)(unsafe.Pointer(uintptr(unsafe.Pointer(dst)) + uintptr(i*2))) = c
	}
	GlobalUnlock(h)

	if err := SetClipboardData(CF_UNICODETEXT, h); err != nil {
		GlobalFree(h)
		return err
	}
	return nil
}
