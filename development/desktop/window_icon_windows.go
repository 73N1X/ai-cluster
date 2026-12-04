package main

import (
	"log"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/sys/windows"
)

var (
	iconUser32   = windows.NewLazySystemDLL("user32.dll")
	iconShell32  = windows.NewLazySystemDLL("shell32.dll")
	iconKernel32 = windows.NewLazySystemDLL("kernel32.dll")

	iconSendMessage = iconUser32.NewProc("SendMessageW")
	iconExtract     = iconShell32.NewProc("ExtractIconExW")
	iconGetModule   = iconKernel32.NewProc("GetModuleFileNameW")

	nativeBigIcon   uintptr
	nativeSmallIcon uintptr
)

func applyNativeWindowIcon(window *application.WebviewWindow) {
	hwnd := uintptr(window.NativeWindow())

	if hwnd == 0 {
		return
	}

	if nativeBigIcon == 0 && nativeSmallIcon == 0 {
		var path [32768]uint16

		n, _, _ := iconGetModule.Call(
			0,
			uintptr(unsafe.Pointer(&path[0])),
			uintptr(len(path)),
		)

		if n == 0 || n >= uintptr(len(path)) {
			log.Print("Unable to resolve Desktop executable icon")
			return
		}

		count, _, _ := iconExtract.Call(
			uintptr(unsafe.Pointer(&path[0])),
			0,
			uintptr(unsafe.Pointer(&nativeBigIcon)),
			uintptr(unsafe.Pointer(&nativeSmallIcon)),
			1,
		)

		if count == 0 {
			log.Print("Desktop executable contains no extractable icon")
			return
		}
	}

	const wmSetIcon = 0x0080

	if nativeSmallIcon != 0 {
		iconSendMessage.Call(
			hwnd, wmSetIcon, 0, nativeSmallIcon,
		)
	}

	if nativeBigIcon != 0 {
		iconSendMessage.Call(
			hwnd, wmSetIcon, 1, nativeBigIcon,
		)
	}
}
