package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

type callbackFlags struct {
	self   bool
	ref    string
	policy string
}

func addCallbackFlags(fs *flag.FlagSet) *callbackFlags {
	var flags callbackFlags
	fs.BoolVar(&flags.self, "notify-self", false, "Notify TARMAC_NOTIFY_REF or this Kettu, Orca or Paseo session")
	fs.StringVar(&flags.ref, "notify", "", "Registered notification channel, optionally with a target (name:target)")
	fs.StringVar(&flags.policy, "notify-on", "", "Notification policy (smart|batch_only|every_job|failure_only|none)")
	return &flags
}

func addSubmissionCallbacks(fs *flag.FlagSet, usage, example string) *callbackFlags {
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "Usage: %s\nExample: %s\n--notify-self defaults to batch_only on submission.\n\n", usage, example)
		fs.PrintDefaults()
	}
	return addCallbackFlags(fs)
}

// Only read the caller's environment when explicitly requested.
func (flags callbackFlags) destination() (string, error) {
	if !flags.self {
		return strings.TrimSpace(flags.ref), nil
	}
	if flags.ref != "" {
		return "", fmt.Errorf("use either --notify-self or --notify")
	}
	return selfRef()
}

func (flags callbackFlags) resolve(fileRef, filePolicy string) (string, string, error) {
	ref, err := flags.destination()
	if err != nil {
		return "", "", err
	}
	policy := strings.TrimSpace(flags.policy)
	if ref != "" && fileRef != "" {
		name, target := model.ParseNotifierRef(ref)
		fileName, fileTarget := model.ParseNotifierRef(fileRef)
		if name != fileName || target != fileTarget {
			return "", "", fmt.Errorf("notification destination conflicts with notifier_ref in the batch file")
		}
	}
	if policy != "" && filePolicy != "" && policy != filePolicy {
		return "", "", fmt.Errorf("--notify-on conflicts with notify_on in the batch file")
	}
	if ref == "" {
		ref = fileRef
	}
	if policy == "" {
		policy = filePolicy
	}
	if flags.self {
		if policy == string(model.NotifyNone) {
			return "", "", fmt.Errorf("--notify-self conflicts with notify_on=none")
		}
		if policy == "" {
			policy = string(model.NotifyBatchOnly)
		}
	}
	return ref, policy, nil
}

func selfRef() (string, error) {
	if ref := strings.TrimSpace(os.Getenv("TARMAC_NOTIFY_REF")); ref != "" {
		if name, target := model.ParseNotifierRef(ref); name == "" || target == "" {
			return "", fmt.Errorf("TARMAC_NOTIFY_REF must be a registered name:target")
		}
		return ref, nil
	}
	orca := strings.TrimSpace(os.Getenv("ORCA_AGENT_SESSION_ID"))
	paseo := strings.TrimSpace(os.Getenv("PASEO_AGENT_ID"))
	kettu := os.Getenv("KETTU_MCP_SESSION") != ""
	switch {
	case (orca != "" && paseo != "") || (kettu && (orca != "" || paseo != "")):
		return "", fmt.Errorf("multiple agent identities are present. Set TARMAC_NOTIFY_REF=name:target to choose the receiver")
	case kettu:
		return kettuRef()
	case orca != "":
		id := strings.TrimPrefix(orca, "orca_session_id:")
		if id == "" || strings.ContainsAny(id, ": \t\r\n") {
			return "", fmt.Errorf("invalid ORCA_AGENT_SESSION_ID")
		}
		return "orca:" + id, nil
	case paseo != "" && !strings.ContainsAny(paseo, " \t\r\n"):
		return "paseo:" + paseo, nil
	default:
		return "", fmt.Errorf("--notify-self requires TARMAC_NOTIFY_REF=name:target, ORCA_AGENT_SESSION_ID or PASEO_AGENT_ID. Alternatively use --notify name:target")
	}
}

// KETTU_MCP_SESSION is a marker. The desktop session ID differs from the Codex thread ID.
func kettuRef() (string, error) {
	thread := os.Getenv("CODEX_THREAD_ID")
	dir := os.Getenv("XDG_DATA_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(home, ".local", "share")
	}
	var state struct {
		Sessions []struct {
			ID           string
			ACPSessionID string
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, "kettu", "state", "sessions.json"))
	if thread != "" && err == nil && json.Unmarshal(data, &state) == nil {
		id := ""
		for _, s := range state.Sessions {
			if s.ACPSessionID == thread {
				if id != "" {
					return "", fmt.Errorf("multiple Kettu sessions match. Use --notify kettu:<session-id>")
				}
				id = s.ID
			}
		}
		if id != "" && !strings.ContainsAny(id, ": \t\r\n") {
			return "kettu:" + id, nil
		}
	}
	return "", fmt.Errorf("cannot identify this Kettu session. Use --notify kettu:<session-id> or set TARMAC_NOTIFY_REF")
}
