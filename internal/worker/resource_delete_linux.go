package worker

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

// Never let recursive removal descend into a mounted dataset (including bind
// mounts). A mount above the resource is fine, as for a dataset on another disk.
func sourceIdentity(target string, info fs.FileInfo) (string, error) {
	mounts, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return "", err
	}
	unescape := strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, "\\")
	for line := range strings.SplitSeq(string(mounts), "\n") {
		if line == "" {
			continue
		}
		fields := strings.SplitN(line, " ", 6)
		if len(fields) < 6 {
			return "", fmt.Errorf("cannot verify mount boundaries")
		}
		rel, err := filepath.Rel(target, unescape.Replace(fields[4]))
		if err == nil && filepath.IsLocal(rel) {
			return "", fmt.Errorf("%w: source is or contains a mount point", model.ErrConflict)
		}
	}
	stat := info.Sys().(*syscall.Stat_t)
	return fmt.Sprintf("%d:%d:%d:%d", stat.Dev, stat.Ino, stat.Ctim.Sec, stat.Ctim.Nsec), nil
}
