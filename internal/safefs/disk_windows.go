//go:build windows

package safefs

import "golang.org/x/sys/windows"

// DiskFreeGB returns available disk space in GiB for dir.
func DiskFreeGB(dir string) (float64, error) {
	ptr, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, err
	}
	var freeBytes, totalBytes, availBytes uint64
	if err := windows.GetDiskFreeSpaceEx(ptr, &availBytes, &totalBytes, &freeBytes); err != nil {
		return 0, err
	}
	return float64(availBytes) / (1024 * 1024 * 1024), nil
}
