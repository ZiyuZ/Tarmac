package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
)

func cmdSettings(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("settings", flag.ContinueOnError)
	fs.SetOutput(stderr)
	address := fs.String("address", "", "Controller URL")
	fs.StringVar(address, "a", "", "Shorthand for --address")
	retries := fs.Int("default-max-retries", 0, "Default automatic retries for newly submitted jobs (0–10)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("usage: tarmac settings [--default-max-retries N]")
	}
	method := http.MethodGet
	var body any
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "default-max-retries" {
			method = http.MethodPut
			body = map[string]int{"default_max_retries": *retries}
		}
	})
	_, raw, err := newAPIClient(*address).doJSON(context.Background(), method, "/api/settings", body, nil)
	if err != nil {
		return err
	}
	_, err = stdout.Write(raw)
	return err
}
