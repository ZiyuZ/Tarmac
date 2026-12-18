package model

import (
	"io/fs"
	"path"
	"strings"
	"unicode"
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

func ValidExternalName(name string) bool {
	return ValidResourcePath(name) && !strings.Contains(name, "/") && strings.IndexFunc(name, unicode.IsControl) < 0
}

// A reference names a path on the execution node. Never resolve it on the
// controller or interpret it as shell input.
func ValidExternalPath(value string) bool {
	return path.IsAbs(value) && path.Clean(value) != "/" && strings.IndexFunc(value, unicode.IsControl) < 0 &&
		!strings.Contains(value+"/", "/../")
}

// ExternalResource is a reference to an existing node path. A blank project
// denotes node-wide sharing. Token guards edits against a stale listing.
type ExternalResource struct {
	Project string `json:"project"`
	Name    string `json:"name"`
	Path    string `json:"path"`
	Token   string `json:"token,omitempty"`
}

type ResourceEntry struct {
	Path    string `json:"path"`
	Name    string `json:"name"`
	IsDir   bool   `json:"is_dir"`
	Size    int64  `json:"size"`
	ModTime int64  `json:"mod_time"`
	Token   string `json:"token,omitempty"`
}

type ResourceList struct {
	Entries []ResourceEntry `json:"entries"`
}

// ResolvedResource describes one visible top-level name. References are
// supplied as paths only. No stat or network access to the target is implied.
type ResolvedResource struct {
	ResourceEntry
	Project string `json:"project"`
	Kind    string `json:"kind"`
}

type ResourceResolution struct {
	Entries []ResolvedResource `json:"entries"`
}

type ResolveResourcesRequest struct {
	StorageID    string             `json:"storage_id"`
	ResourceRoot string             `json:"resource_root"`
	Project      string             `json:"project"`
	References   []ExternalResource `json:"references,omitempty"`
	Sizes        bool               `json:"sizes,omitempty"`
}

type DeleteSourceRequest struct {
	StorageID    string           `json:"storage_id"`
	ResourceRoot string           `json:"resource_root"`
	Reference    ExternalResource `json:"reference"`
	Protected    []string         `json:"protected"`
	SourceToken  string           `json:"source_token,omitempty"`
}

type DeleteSourceResponse struct {
	SourceToken string `json:"source_token,omitempty"`
	IsDir       bool   `json:"is_dir"`
	Removed     bool   `json:"removed,omitempty"`
}

type PromoteResourceRequest struct {
	StorageID    string `json:"storage_id"`
	ResourceRoot string `json:"resource_root,omitempty"`
	Scope        string `json:"scope"`
	Project      string `json:"project,omitempty"`
	OutputDir    string `json:"output_dir"`
	SourcePath   string `json:"source_path"`
	DestPath     string `json:"dest_path"`
}

type PromoteResourceResponse struct {
	Node      string `json:"node,omitempty"`
	Scope     string `json:"scope"`
	Project   string `json:"project,omitempty"`
	Name      string `json:"name"`
	Path      string `json:"path"`
	IsDir     bool   `json:"is_dir"`
	SizeBytes int64  `json:"size_bytes"`
}
