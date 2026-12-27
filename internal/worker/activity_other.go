//go:build !linux

package worker

import "os"

func missingDriveMount(string, os.FileInfo) bool { return false }

// Log and report activity are still available without Linux procfs.
func readGroups(map[int]*groupSample) {}
