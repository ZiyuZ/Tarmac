//go:build linux

package worker

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"unsafe"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"golang.org/x/sys/unix"
)

// SandboxExecArg is the internal re-exec marker used to apply Linux Landlock
// write restrictions to a job subprocess without restricting the worker itself.
const SandboxExecArg = "__sandbox-exec"

func buildJobCmd(req model.WorkerExecRequest, writableDirs []string) (*exec.Cmd, error) {
	sub := buildSubprocessCmd(req.Command)
	if !req.RestrictWrites {
		return sub, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("resolve worker executable for write sandbox: %w", err)
	}
	targetBin := sub.Path
	if targetBin == "" && len(sub.Args) > 0 {
		targetBin = sub.Args[0]
	}
	if !filepath.IsAbs(targetBin) {
		resolved, lookErr := exec.LookPath(targetBin)
		if lookErr != nil {
			return nil, fmt.Errorf("resolve shell %q for write sandbox: %w", targetBin, lookErr)
		}
		targetBin = resolved
	}
	args := make([]string, 0, 1+len(writableDirs)*2+1+len(sub.Args))
	args = append(args, SandboxExecArg)
	for _, dir := range writableDirs {
		if dir != "" {
			args = append(args, "--rw", dir)
		}
	}
	args = append(args, "--", targetBin)
	if len(sub.Args) > 1 {
		args = append(args, sub.Args[1:]...)
	}
	return exec.Command(exe, args...), nil
}

// RunSandboxExec applies Landlock write restrictions from --rw flags and
// replaces the current process with the target command after "--".
func RunSandboxExec(args []string) error {
	// Landlock and NO_NEW_PRIVS are per-OS-thread credentials; pin this goroutine
	// to a single OS thread so unix.Exec runs on the exact thread we restricted.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	var rwDirs []string
	var cmdArgs []string
	for i := 0; i < len(args); i++ {
		if args[i] == "--" {
			cmdArgs = args[i+1:]
			break
		}
		if args[i] == "--rw" && i+1 < len(args) {
			i++
			rwDirs = append(rwDirs, args[i])
			continue
		}
		return fmt.Errorf("unexpected sandbox argument: %q", args[i])
	}
	if len(cmdArgs) == 0 {
		return errors.New("sandbox exec: missing target command")
	}

	if err := applyLandlock(rwDirs); err != nil {
		if errors.Is(err, errLandlockUnsupported) {
			fmt.Fprintln(os.Stderr, "[tarmac] warning: write restriction requested, but Linux Landlock is unavailable on this kernel; running unrestricted")
		} else {
			return fmt.Errorf("sandbox exec: %w", err)
		}
	}

	bin := cmdArgs[0]
	if !filepath.IsAbs(bin) {
		var err error
		bin, err = exec.LookPath(bin)
		if err != nil {
			return fmt.Errorf("sandbox exec: lookpath %q: %w", cmdArgs[0], err)
		}
	}
	return unix.Exec(bin, cmdArgs, os.Environ())
}

var errLandlockUnsupported = errors.New("landlock unsupported")

func applyLandlock(rwDirs []string) error {
	abi, _, errno := unix.Syscall(
		unix.SYS_LANDLOCK_CREATE_RULESET,
		0,
		0,
		uintptr(unix.LANDLOCK_CREATE_RULESET_VERSION),
	)
	if errno != 0 {
		if errno == unix.ENOSYS || errno == unix.EOPNOTSUPP {
			return errLandlockUnsupported
		}
		return fmt.Errorf("query landlock abi: %w", errno)
	}
	if abi < 1 {
		return errLandlockUnsupported
	}

	// Handle all filesystem read/write/create/delete rights up to ABI v3.
	// Deliberately omit IOCTL_DEV (ABI v5) so GPU/CUDA and tty ioctls keep working.
	var handled uint64 = unix.LANDLOCK_ACCESS_FS_EXECUTE |
		unix.LANDLOCK_ACCESS_FS_WRITE_FILE |
		unix.LANDLOCK_ACCESS_FS_READ_FILE |
		unix.LANDLOCK_ACCESS_FS_READ_DIR |
		unix.LANDLOCK_ACCESS_FS_REMOVE_DIR |
		unix.LANDLOCK_ACCESS_FS_REMOVE_FILE |
		unix.LANDLOCK_ACCESS_FS_MAKE_CHAR |
		unix.LANDLOCK_ACCESS_FS_MAKE_DIR |
		unix.LANDLOCK_ACCESS_FS_MAKE_REG |
		unix.LANDLOCK_ACCESS_FS_MAKE_SOCK |
		unix.LANDLOCK_ACCESS_FS_MAKE_FIFO |
		unix.LANDLOCK_ACCESS_FS_MAKE_BLOCK |
		unix.LANDLOCK_ACCESS_FS_MAKE_SYM
	if abi >= 2 {
		handled |= unix.LANDLOCK_ACCESS_FS_REFER
	}
	if abi >= 3 {
		handled |= unix.LANDLOCK_ACCESS_FS_TRUNCATE
	}

	readOnly := uint64(unix.LANDLOCK_ACCESS_FS_EXECUTE |
		unix.LANDLOCK_ACCESS_FS_READ_FILE |
		unix.LANDLOCK_ACCESS_FS_READ_DIR)
	deviceWrite := readOnly | unix.LANDLOCK_ACCESS_FS_WRITE_FILE
	if abi >= 3 {
		deviceWrite |= unix.LANDLOCK_ACCESS_FS_TRUNCATE
	}
	fileMask := uint64(unix.LANDLOCK_ACCESS_FS_EXECUTE |
		unix.LANDLOCK_ACCESS_FS_READ_FILE |
		unix.LANDLOCK_ACCESS_FS_WRITE_FILE)
	if abi >= 3 {
		fileMask |= unix.LANDLOCK_ACCESS_FS_TRUNCATE
	}

	attr := unix.LandlockRulesetAttr{
		Handled_access_fs: handled,
	}
	fd, _, errno := unix.Syscall(
		unix.SYS_LANDLOCK_CREATE_RULESET,
		uintptr(unsafe.Pointer(&attr)),
		unsafe.Sizeof(attr),
		0,
	)
	if errno != 0 {
		if errno == unix.ENOSYS || errno == unix.EOPNOTSUPP {
			return errLandlockUnsupported
		}
		return fmt.Errorf("create landlock ruleset: %w", errno)
	}
	rulesetFD := int(fd)
	defer unix.Close(rulesetFD)

	if err := addLandlockPath(rulesetFD, "/", readOnly, fileMask); err != nil {
		return fmt.Errorf("allow read-only /: %w", err)
	}
	// Allow writing to existing device/proc nodes (/dev/null, /dev/nvidia*, /dev/tty, /proc/self/*).
	_ = addLandlockPath(rulesetFD, "/dev", deviceWrite, fileMask)
	_ = addLandlockPath(rulesetFD, "/proc", deviceWrite, fileMask)
	// Allow creating/removing shared memory segments for PyTorch DataLoader workers.
	shmPath := "/dev/shm"
	if resolved, err := filepath.EvalSymlinks(shmPath); err == nil {
		shmPath = resolved
	}
	_ = addLandlockPath(rulesetFD, shmPath, handled, fileMask)

	seen := make(map[string]struct{}, len(rwDirs))
	for _, raw := range rwDirs {
		if raw == "" {
			continue
		}
		clean := filepath.Clean(raw)
		if _, dup := seen[clean]; dup {
			continue
		}
		seen[clean] = struct{}{}
		if err := addLandlockPath(rulesetFD, clean, handled, fileMask); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("allow rw %q: %w", clean, err)
		}
	}

	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return fmt.Errorf("prctl NO_NEW_PRIVS: %w", err)
	}
	if _, _, errno := unix.Syscall(unix.SYS_LANDLOCK_RESTRICT_SELF, uintptr(rulesetFD), 0, 0); errno != 0 {
		return fmt.Errorf("landlock_restrict_self: %w", errno)
	}
	return nil
}

func addLandlockPath(rulesetFD int, path string, dirAccess, fileMask uint64) error {
	fd, err := unix.Open(path, unix.O_PATH|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	defer unix.Close(fd)

	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return err
	}
	allowed := dirAccess
	if st.Mode&unix.S_IFMT != unix.S_IFDIR {
		allowed &= fileMask
	}
	rule := unix.LandlockPathBeneathAttr{
		Allowed_access: allowed,
		Parent_fd:      int32(fd),
	}
	_, _, errno := unix.Syscall6(
		unix.SYS_LANDLOCK_ADD_RULE,
		uintptr(rulesetFD),
		uintptr(unix.LANDLOCK_RULE_PATH_BENEATH),
		uintptr(unsafe.Pointer(&rule)),
		0, 0, 0,
	)
	if errno != 0 {
		return errno
	}
	return nil
}
