package model

import (
	"io/fs"
	"strings"
)

// Resource paths use slash separators on all platforms. The empty path
// identifies a scope root and is handled separately from mutable entries.
func ValidResourcePath(name string) bool {
	if !fs.ValidPath(name) || name == "." {
		return false
	}
	for part := range strings.SplitSeq(name, "/") {
		if !ValidPathComponent(part) || strings.ContainsAny(part, "\r\n") || strings.HasPrefix(part, ".tarmac-upload-") {
			return false
		}
	}
	return true
}

// ValidResourceSubtree excludes storage managed by workspace resets and job
// cleanup. The path is relative to the worker (or enrolled owner's) data dir.
func ValidResourceSubtree(name string) bool {
	if !ValidResourcePath(name) || strings.HasPrefix(name, "~") {
		return false
	}
	first, _, _ := strings.Cut(name, "/")
	if first == "owners" || first == "workspaces" {
		return false
	}
	for part := range strings.SplitSeq(name, "/") {
		if part == "jobs" || part == "artifacts" {
			return false
		}
	}
	return true
}

func ValidProjectName(name string) bool {
	if !ValidResourcePath(name) || strings.Trim(name, "-") != name {
		return false
	}
	for _, r := range name {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '.' || r == '_') {
			return false
		}
	}
	return true
}

type ResourceEntry struct {
	Name    string `json:"name"`
	IsDir   bool   `json:"is_dir"`
	Size    int64  `json:"size"`
	ModTime int64  `json:"mod_time"`
	Token   string `json:"token,omitempty"`
}

type ResourceList struct {
	Entries []ResourceEntry `json:"entries"`
}
