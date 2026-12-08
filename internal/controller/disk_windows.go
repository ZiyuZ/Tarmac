//go:build windows

package controller

import (
	"math"
	"syscall"
	"unsafe"
)

var (
	kernel32                = syscall.NewLazyDLL("kernel32.dll")
	procGetDiskFreeSpaceExW = kernel32.NewProc("GetDiskFreeSpaceExW")
)

func diskFreeGB(dir string) float64 {
	if dir == "" {
		return 0
	}
	pathPtr, err := syscall.UTF16PtrFromString(dir)
	if err != nil {
		return 0
	}
	var freeAvail, total, totalFree uint64
	ret, _, _ := procGetDiskFreeSpaceExW.Call(
		uintptr(unsafe.Pointer(pathPtr)),
		uintptr(unsafe.Pointer(&freeAvail)),
		uintptr(unsafe.Pointer(&total)),
		uintptr(unsafe.Pointer(&totalFree)),
	)
	if ret == 0 {
		return 0
	}
	return math.Round((float64(freeAvail)/(1024*1024*1024))*10) / 10
}
