package main

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

//go:embed workflow.txt
var workflow string

// installAgent puts a stable binary path in the agent's user-level skill.
func installAgent(client, home, executable string) error {
	var skills string
	switch client {
	case "codex":
		skills = filepath.Join(home, ".agents", "skills")
	case "claude":
		config := os.Getenv("CLAUDE_CONFIG_DIR")
		if config == "" {
			config = filepath.Join(home, ".claude")
		}
		skills = filepath.Join(config, "skills")
	default:
		return fmt.Errorf("usage: syms install codex|claude")
	}
	name := "syms"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	bin := filepath.Join(home, ".local", "share", "syms", "bin", name)
	skill := filepath.Join(skills, "syms-first", "SKILL.md")
	const header = "---\nname: syms-first\ndescription: For code exploration, reference lookups, dependency analysis and change impact, use syms first and escalate unresolved questions to GitNexus when available.\n---\n\n"
	content := []byte(header + workflow + "\nUse the syms MCP tools when configured. Otherwise run this installed executable in the project working directory:\n\n    " + bin + "\n")
	old, skillErr := os.ReadFile(skill)
	if skillErr != nil && !errors.Is(skillErr, os.ErrNotExist) {
		return skillErr
	}
	if skillErr == nil && !bytes.HasPrefix(old, []byte(header)) {
		return fmt.Errorf("existing skill at %s has different content", skill)
	}
	data, err := os.ReadFile(executable)
	if err != nil {
		return err
	}
	if err := installFile(bin, data, 0755); err != nil {
		return err
	}
	if skillErr == nil && !bytes.Equal(old, content) {
		fmt.Printf("Kept existing skill %s\n", skill)
	} else {
		if err := installFile(skill, content, 0644); err != nil {
			return err
		}
		fmt.Printf("Installed %s\n", skill)
	}
	fmt.Printf("Installed %s\nStart a new %s session to load the skill.\n", bin, client)
	return nil
}

func installFile(path string, data []byte, mode os.FileMode) error {
	current, err := os.ReadFile(path)
	if err == nil && bytes.Equal(data, current) {
		return nil
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	return replaceFile(path, data, mode)
}

func replaceFile(path string, data []byte, mode os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".syms-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Chmod(mode)
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}
