//go:build !windows

package controller

import (
	"math"
	"syscall"
)

func diskFreeGB(dir string) float64 {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(dir, &stat); err != nil {
		return 0
	}
	freeBytes := float64(stat.Bavail) * float64(stat.Bsize)
	return math.Round((freeBytes/(1024*1024*1024))*10) / 10
}
