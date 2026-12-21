//go:build windows

package main

import (
	_ "embed"
	"os"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

//go:embed assets/icon_32.png
var icon32PNG []byte

//go:embed assets/icon_64.png
var icon64PNG []byte

const (
	wmSetIcon  = 0x0080
	iconSmall  = 0
	iconBig    = 1
	smCXIcon   = 11
	smCYIcon   = 12
	smCXSMIcon = 49
	smCYSMIcon = 50
)

var (
	user32                       = syscall.NewLazyDLL("user32.dll")
	procEnumWindows              = user32.NewProc("EnumWindows")
	procIsWindowVisible          = user32.NewProc("IsWindowVisible")
	procGetWindowThreadProcessId = user32.NewProc("GetWindowThreadProcessId")
	procSetWindowTextW           = user32.NewProc("SetWindowTextW")
	procSendMessageW             = user32.NewProc("SendMessageW")
	procCreateIconFromResourceEx = user32.NewProc("CreateIconFromResourceEx")
	procGetSystemMetrics         = user32.NewProc("GetSystemMetrics")
)

func createPNGIcon(pngData []byte, cx, cy int) uintptr {
	if len(pngData) == 0 {
		return 0
	}
	h, _, _ := procCreateIconFromResourceEx.Call(
		uintptr(unsafe.Pointer(&pngData[0])),
		uintptr(len(pngData)),
		1,
		0x00030000,
		uintptr(cx),
		uintptr(cy),
		0,
	)
	runtime.KeepAlive(pngData)
	return h
}

func getSystemMetrics(index int) int {
	v, _, _ := procGetSystemMetrics.Call(uintptr(index))
	return int(v)
}

func setWindowTitle(hwnd uintptr, title string) {
	ptr, err := syscall.UTF16PtrFromString(title)
	if err != nil {
		return
	}
	_, _, _ = procSetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(ptr)))
	runtime.KeepAlive(ptr)
}

// applyWindowBranding updates the native Win32 window title and taskbar/titlebar
// icon once NSGo creates the process window.
func applyWindowBranding(title string) {
	go func() {
		smallW, smallH := getSystemMetrics(smCXSMIcon), getSystemMetrics(smCYSMIcon)
		bigW, bigH := getSystemMetrics(smCXIcon), getSystemMetrics(smCYIcon)
		smallIcon := createPNGIcon(icon32PNG, smallW, smallH)
		bigIcon := createPNGIcon(icon64PNG, bigW, bigH)

		selfPID := uint32(os.Getpid())
		var found []uintptr
		cb := syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
			vis, _, _ := procIsWindowVisible.Call(hwnd)
			if vis == 0 {
				return 1
			}
			var pid uint32
			_, _, _ = procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
			if pid == selfPID {
				found = append(found, hwnd)
			}
			return 1
		})

		applied := false
		deadline := time.Now().Add(4 * time.Second)
		for time.Now().Before(deadline) {
			found = found[:0]
			_, _, _ = procEnumWindows.Call(cb, 0)
			if len(found) > 0 {
				for _, hwnd := range found {
					setWindowTitle(hwnd, title)
					if smallIcon != 0 {
						_, _, _ = procSendMessageW.Call(hwnd, wmSetIcon, iconSmall, smallIcon)
					}
					if bigIcon != 0 {
						_, _, _ = procSendMessageW.Call(hwnd, wmSetIcon, iconBig, bigIcon)
					}
				}
				if applied {
					return
				}
				applied = true
				time.Sleep(350 * time.Millisecond)
				continue
			}
			time.Sleep(40 * time.Millisecond)
		}
	}()
}
