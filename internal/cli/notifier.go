package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

// The controller runs this preset outside the submitting chat. Pin the Orca
// executable and host, but take the recipient only from the batch. A channel
// test must never turn into a chat message.
func orcaPreset(path string) (model.Notifier, error) {
	if !filepath.IsAbs(path) || strings.Contains(path, "{{") || strings.ContainsAny(path, "\x00\r\n") {
		return model.Notifier{}, errors.New("provide the absolute Orca CLI path on the controller with --cli or ORCA_CLI_COMMAND")
	}
	quoted := "'" + strings.ReplaceAll(path, "'", "'\\''") + "'"
	command := `cli=` + quoted + `
if [ "$TARMAC_NOTIFY_EVENT" = test ]; then
  exec "$cli" agent list --environment local --json >/dev/null
fi
id="${TARMAC_NOTIFY_TARGET#orca_session_id:}"
exec "$cli" agent send --environment local --id "orca_session_id:${id:?missing Orca session ID}" --text "Tarmac notification: $TARMAC_NOTIFY_MESSAGE" </dev/null`
	return model.Notifier{
		Name: "orca", Kind: model.NotifierKindCommand, Enabled: true,
		Config: model.NotifierConfig{RequireTarget: true, CommandTemplate: command},
	}, nil
}

func cmdNotifier(args []string, stdout, stderr io.Writer) error {
	const usage = "tarmac notifier install [--cli /absolute/path/to/orca] orca"
	if len(args) == 0 || args[0] != "install" {
		if len(args) == 1 && (args[0] == "-h" || args[0] == "--help" || args[0] == "help") {
			fmt.Fprintln(stdout, usage)
			return nil
		}
		return fmt.Errorf("usage: %s", usage)
	}
	fs := flag.NewFlagSet("notifier install", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprintln(stderr, usage)
		fmt.Fprintln(stderr, "Register a shared Orca chat channel and check connectivity without sending a message.")
		fs.PrintDefaults()
	}
	address := fs.String("address", "", "Controller URL")
	fs.StringVar(address, "a", "", "Shorthand for --address")
	path := fs.String("cli", "", "Orca CLI path on the controller (defaults to ORCA_CLI_COMMAND)")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() != 1 || fs.Arg(0) != "orca" {
		return fmt.Errorf("usage: %s", usage)
	}
	if *path == "" {
		*path = os.Getenv("ORCA_CLI_COMMAND")
	}
	preset, err := orcaPreset(*path)
	if err != nil {
		return err
	}
	ctx := context.Background()
	client := newAPIClient(*address)
	var list []model.Notifier
	if _, _, err := client.doJSON(ctx, http.MethodGet, "/api/notifiers", nil, &list); err != nil {
		return err
	}
	// POST is an upsert. Leave user-defined and disabled channels alone.
	found := false
	for _, n := range list {
		if n.Name != preset.Name {
			continue
		}
		if !n.Enabled || n.Kind != preset.Kind || !n.Config.RequireTarget || n.Config.CommandTemplate != preset.Config.CommandTemplate {
			return errors.New("the orca channel already exists with different settings. Review it in Notifications")
		}
		found = true
		break
	}
	if !found {
		if _, _, err := client.doJSON(ctx, http.MethodPost, "/api/notifiers", preset, nil); err != nil {
			return err
		}
	}
	var probe struct {
		OK bool `json:"ok"`
	}
	if _, _, err := client.doJSON(ctx, http.MethodPost, "/api/notifiers/orca/test", nil, &probe); err != nil {
		return err
	}
	if !probe.OK {
		return errors.New("orca channel registered but unreachable. Check the CLI path and local Orca runtime as the controller user")
	}
	return json.NewEncoder(stdout).Encode(map[string]any{"name": preset.Name, "created": !found, "ok": true})
}
