package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/ZiyuZ/Tarmac/skills"
)

// Only render links to bundled guides. Installed Markdown keeps its relative
// links so file-based readers can navigate without invoking the CLI.
var skillTopicLink = regexp.MustCompile(`\[[^\]\n]+\]\((?:references/)?([a-z0-9_-]+)\.md\)`)

func printSkill(w io.Writer, markdown string) error {
	text := skillTopicLink.ReplaceAllString(markdown, "`tarmac skill ${1}`")
	_, err := io.WriteString(w, text)
	return err
}

func cmdSkill(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return printSkill(stdout, skills.TarmacSkill)
	}

	switch args[0] {
	case "-h", "--help", "help":
		printSkillUsage(stdout)
		return nil
	case "install":
		return cmdSkillInstall(args[1:], stdout, stderr)
	default:
		if len(args) != 1 || strings.Contains(args[0], "/") {
			return fmt.Errorf("usage: tarmac skill <topic>")
		}
		data, err := skills.References.ReadFile("tarmac/references/" + args[0] + ".md")
		if err != nil {
			return fmt.Errorf("unknown skill topic %q (see tarmac skill --help)", args[0])
		}
		return printSkill(stdout, string(data))
	}
}

func printSkillUsage(w io.Writer) {
	fmt.Fprintln(w, `Usage:
  tarmac skill                    Print the agent guide with commands for each topic
  tarmac skill <topic>            Print submit, resources, callbacks, results, reporting or operations
  tarmac skill install [flags]    Install SKILL.md and its references

Flags for install:
  -d, --dir <path>   Target skills directory (default ~/.agents/skills)
  -j, --json         Output JSON`)
}

func defaultSkillDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", fmt.Errorf("cannot determine home directory: %w", err)
	}
	return filepath.Join(home, ".agents", "skills"), nil
}

func cmdSkillInstall(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("skill install", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var dir string
	var jsonOut bool
	fs.StringVar(&dir, "dir", "", "Target skills directory (default ~/.agents/skills)")
	fs.StringVar(&dir, "d", "", "Shorthand for --dir")
	fs.BoolVar(&jsonOut, "json", false, "Output JSON")
	fs.BoolVar(&jsonOut, "j", false, "Shorthand for --json")
	if err := fs.Parse(args); err != nil {
		return err
	}

	if strings.TrimSpace(dir) == "" {
		var err error
		dir, err = defaultSkillDir()
		if err != nil {
			return err
		}
	} else if dir == "~" || strings.HasPrefix(dir, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		if dir == "~" {
			dir = home
		} else {
			dir = filepath.Join(home, dir[2:])
		}
	}

	cleanDir := filepath.Clean(dir)
	targetDir := cleanDir
	if filepath.Base(cleanDir) != "tarmac" {
		targetDir = filepath.Join(cleanDir, "tarmac")
	}
	targetFile := filepath.Join(targetDir, "SKILL.md")

	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return err
	}

	_, statErr := os.Stat(targetFile)
	existed := statErr == nil

	root, err := os.OpenRoot(targetDir)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.MkdirAll("references", 0o755); err != nil {
		return err
	}
	entries, err := skills.References.ReadDir("tarmac/references")
	if err != nil {
		return err
	}
	for _, entry := range entries {
		data, err := skills.References.ReadFile("tarmac/references/" + entry.Name())
		if err != nil {
			return err
		}
		if err := root.WriteFile(filepath.Join("references", entry.Name()), data, 0o644); err != nil {
			return err
		}
	}
	if err := root.WriteFile("SKILL.md", []byte(skills.TarmacSkill), 0o644); err != nil {
		return err
	}

	if jsonOut {
		b, _ := json.MarshalIndent(map[string]any{
			"path":    targetFile,
			"updated": existed,
		}, "", "  ")
		fmt.Fprintln(stdout, string(b))
		return nil
	}
	if existed {
		fmt.Fprintf(stdout, "Updated %s\n", targetFile)
	} else {
		fmt.Fprintf(stdout, "Installed %s\n", targetFile)
	}
	return nil
}
