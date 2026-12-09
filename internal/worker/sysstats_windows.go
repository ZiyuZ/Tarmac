//go:build windows

package worker

import (
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"
)

var (
	kernel32                 = syscall.NewLazyDLL("kernel32.dll")
	procGetDiskFreeSpaceExW  = kernel32.NewProc("GetDiskFreeSpaceExW")
	procGlobalMemoryStatusEx = kernel32.NewProc("GlobalMemoryStatusEx")
	procGetSystemTimes       = kernel32.NewProc("GetSystemTimes")
)

type memoryStatusEx struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

type fileTime struct {
	LowDateTime  uint32
	HighDateTime uint32
}

func fileTimeToUint64(ft fileTime) uint64 {
	return (uint64(ft.HighDateTime) << 32) | uint64(ft.LowDateTime)
}

type cpuSampler struct {
	mu        sync.Mutex
	hasPrev   bool
	prevTotal uint64
	prevIdle  uint64
}

func (c *cpuSampler) Sample() float64 {
	var idleFT, kernelFT, userFT fileTime
	ret, _, _ := procGetSystemTimes.Call(
		uintptr(unsafe.Pointer(&idleFT)),
		uintptr(unsafe.Pointer(&kernelFT)),
		uintptr(unsafe.Pointer(&userFT)),
	)
	if ret == 0 {
		return 0
	}

	idle := fileTimeToUint64(idleFT)
	// kernelFT includes idle time on Windows.
	total := fileTimeToUint64(kernelFT) + fileTimeToUint64(userFT)

	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.hasPrev {
		c.hasPrev = true
		c.prevTotal = total
		c.prevIdle = idle
		return 0
	}

	totalDelta := total - c.prevTotal
	idleDelta := idle - c.prevIdle
	c.prevTotal = total
	c.prevIdle = idle

	if totalDelta == 0 {
		return 0
	}
	pct := float64(totalDelta-idleDelta) / float64(totalDelta) * 100.0
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	return math.Round(pct*10) / 10
}

func readMemInfoMB() (usedMB int, totalMB int) {
	var ms memoryStatusEx
	ms.Length = uint32(unsafe.Sizeof(ms))
	ret, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&ms)))
	if ret == 0 || ms.TotalPhys == 0 {
		return 0, 0
	}
	const mb = 1024 * 1024
	total := ms.TotalPhys / mb
	var used uint64
	if ms.TotalPhys >= ms.AvailPhys {
		used = (ms.TotalPhys - ms.AvailPhys) / mb
	}
	return int(used), int(total)
}

func queryDiskSpaceBytes(dir string) (freeBytes uint64, totalBytes uint64, ok bool) {
	if dir == "" {
		return 0, 0, false
	}
	pathPtr, err := syscall.UTF16PtrFromString(dir)
	if err != nil {
		return 0, 0, false
	}
	var freeAvail, total, totalFree uint64
	ret, _, _ := procGetDiskFreeSpaceExW.Call(
		uintptr(unsafe.Pointer(pathPtr)),
		uintptr(unsafe.Pointer(&freeAvail)),
		uintptr(unsafe.Pointer(&total)),
		uintptr(unsafe.Pointer(&totalFree)),
	)
	if ret == 0 {
		return 0, 0, false
	}
	return freeAvail, total, true
}

func readDiskGB(dir string) (freeGB float64, totalGB float64) {
	if strings.HasPrefix(dir, "~/") || dir == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			if dir == "~" {
				dir = home
			} else {
				dir = home + dir[1:]
			}
		}
	}
	probe := filepath.Clean(dir)
	for probe != "" && probe != "." {
		if _, err := os.Stat(probe); err == nil {
			break
		}
		parent := filepath.Dir(probe)
		if parent == probe {
			break
		}
		probe = parent
	}
	freeBytes, totalBytes, ok := queryDiskSpaceBytes(probe)
	if !ok {
		if home, err := os.UserHomeDir(); err == nil {
			freeBytes, totalBytes, ok = queryDiskSpaceBytes(home)
		}
	}
	if !ok {
		freeBytes, totalBytes, ok = queryDiskSpaceBytes(`C:\`)
	}
	if !ok {
		return 0, 0
	}
	const gb = 1024 * 1024 * 1024
	return math.Round((float64(freeBytes)/gb)*10) / 10, math.Round((float64(totalBytes)/gb)*10) / 10
}

func diskFreeGB(dir string) float64 {
	freeBytes, _, ok := queryDiskSpaceBytes(dir)
	if !ok {
		return 0
	}
	return float64(freeBytes) / (1024 * 1024 * 1024)
}

func readOSInfo() string {
	return "Windows · " + runtime.GOARCH
}
