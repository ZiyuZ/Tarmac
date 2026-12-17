package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"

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
	const usage = `tarmac notifier <list|test|rm|install> [flags]
  tarmac notifier list [-t]
  tarmac notifier test <name>
  tarmac notifier rm <name>
  tarmac notifier install [--cli /absolute/path/to/orca] orca`
	if len(args) == 0 {
		return fmt.Errorf("usage: %s", usage)
	}
	sub := args[0]
	rest := args[1:]
	switch sub {
	case "-h", "--help", "help":
		fmt.Fprintln(stdout, "Usage:", usage)
		return nil
	case "list", "ls":
		fs := flag.NewFlagSet("notifier list", flag.ContinueOnError)
		fs.SetOutput(stderr)
		address := fs.String("address", "", "Controller URL")
		fs.StringVar(address, "a", "", "Shorthand for --address")
		textOut := fs.Bool("text", false, "Human-readable text output (default: JSON)")
		fs.BoolVar(textOut, "t", false, "Shorthand for --text")
		if _, err := parseFlagsInterleaved(fs, rest); err != nil {
			return err
		}
		var notifiers []*model.Notifier
		_, raw, err := newAPIClient(*address).doJSON(context.Background(), http.MethodGet, "/api/notifiers", nil, &notifiers)
		if err != nil {
			return err
		}
		if !*textOut {
			_, err = stdout.Write(raw)
			return err
		}
		tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "NAME\tKIND\tENABLED\tREQUIRE_TARGET")
		for _, n := range notifiers {
			fmt.Fprintf(tw, "%s\t%s\t%v\t%v\n", n.Name, n.Kind, n.Enabled, n.Config.RequireTarget)
		}
		return tw.Flush()
	case "test":
		fs := flag.NewFlagSet("notifier test", flag.ContinueOnError)
		fs.SetOutput(stderr)
		address := fs.String("address", "", "Controller URL")
		fs.StringVar(address, "a", "", "Shorthand for --address")
		pos, err := parseFlagsInterleaved(fs, rest)
		if err != nil {
			return err
		}
		if len(pos) != 1 || strings.TrimSpace(pos[0]) == "" {
			return fmt.Errorf("usage: tarmac notifier test <name>")
		}
		var res struct {
			OK    bool   `json:"ok"`
			Error string `json:"error"`
		}
		_, raw, err := newAPIClient(*address).doJSON(context.Background(), http.MethodPost, "/api/notifiers/"+url.PathEscape(pos[0])+"/test", nil, &res)
		if err != nil {
			return err
		}
		if !res.OK {
			return fmt.Errorf("notifier %q test failed: %s", pos[0], res.Error)
		}
		_, err = stdout.Write(raw)
		return err
	case "rm", "delete":
		fs := flag.NewFlagSet("notifier rm", flag.ContinueOnError)
		fs.SetOutput(stderr)
		address := fs.String("address", "", "Controller URL")
		fs.StringVar(address, "a", "", "Shorthand for --address")
		pos, err := parseFlagsInterleaved(fs, rest)
		if err != nil {
			return err
		}
		if len(pos) != 1 || strings.TrimSpace(pos[0]) == "" {
			return fmt.Errorf("usage: tarmac notifier rm <name>")
		}
		_, raw, err := newAPIClient(*address).doJSON(context.Background(), http.MethodDelete, "/api/notifiers/"+url.PathEscape(pos[0]), nil, nil)
		if err != nil {
			return err
		}
		_, err = stdout.Write(raw)
		return err
	case "install":
		// handled below
	default:
		return fmt.Errorf("usage: %s", usage)
	}
	const installUsage = "tarmac notifier install [--cli /absolute/path/to/orca] orca"
	fs := flag.NewFlagSet("notifier install", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprintln(stderr, installUsage)
		fmt.Fprintln(stderr, "Register a shared Orca chat channel and check connectivity without sending a message.")
		fs.PrintDefaults()
	}
	address := fs.String("address", "", "Controller URL")
	fs.StringVar(address, "a", "", "Shorthand for --address")
	path := fs.String("cli", "", "Orca CLI path on the controller (defaults to ORCA_CLI_COMMAND)")
	pos, err := parseFlagsInterleaved(fs, rest)
	if err != nil {
		return err
	}
	if len(pos) != 1 || pos[0] != "orca" {
		return fmt.Errorf("usage: %s", installUsage)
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
