//go:build !linux

package worker

// Log and report activity are still available without Linux procfs.
func readGroups(map[int]*groupSample) {}
