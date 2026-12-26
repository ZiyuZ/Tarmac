//go:build !windows

package safefs

import "golang.org/x/sys/unix"

// DiskFreeGB returns available disk space in GiB for dir.
func DiskFreeGB(dir string) (float64, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		return 0, err
	}
	return float64(st.Bavail) * float64(st.Bsize) / (1024 * 1024 * 1024), nil
}
