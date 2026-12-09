package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/ZiyuZ/Tarmac/skills"
)

func cmdSkill(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		_, err := io.WriteString(stdout, skills.TarmacSkill)
		return err
	}

	switch args[0] {
	case "-h", "--help", "help":
		printSkillUsage(stdout)
		return nil
	case "install":
		return cmdSkillInstall(args[1:], stdout, stderr)
	default:
		return fmt.Errorf("unknown skill subcommand: %s (usage: tarmac skill [install [-d dir] [-j]])", args[0])
	}
}

func printSkillUsage(w io.Writer) {
	fmt.Fprintln(w, `Usage:
  tarmac skill                    Print the bundled Agent Skill (SKILL.md)
  tarmac skill install [flags]    Install SKILL.md to a local skills directory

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

	if err := os.WriteFile(targetFile, []byte(skills.TarmacSkill), 0o644); err != nil {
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
