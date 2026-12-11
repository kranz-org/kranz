//go:build !windows

package ui

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const commandShellNotification = "Command shell opened; Ctrl+O returns to Kranz"

// commandShellInDirectory builds the interactive shell handed the terminal
// by Ctrl+O. An empty directory inherits the process's own working
// directory; the dashboard always passes the current runtime's project
// directory, which is not the process's own once the TUI has switched
// runtimes.
func commandShellInDirectory(directory string) (*exec.Cmd, func(), error) {
	shell := strings.TrimSpace(os.Getenv("SHELL"))
	if shell == "" {
		shell = "/bin/sh"
	}
	resolved, err := exec.LookPath(shell)
	if err != nil {
		return nil, func() {}, fmt.Errorf("find shell %q: %w", shell, err)
	}
	cleanup := func() {}
	name := filepath.Base(resolved)
	var command *exec.Cmd
	switch name {
	case "zsh":
		tempDir, err := os.MkdirTemp("", "kranz-shell-")
		if err != nil {
			return nil, cleanup, fmt.Errorf("prepare zsh handoff: %w", err)
		}
		cleanup = func() { _ = os.RemoveAll(tempDir) }
		userConfigDir := strings.TrimSpace(os.Getenv("ZDOTDIR"))
		if userConfigDir == "" {
			userConfigDir = os.Getenv("HOME")
		}
		rc := "ZDOTDIR=${KRANZ_ORIGINAL_ZDOTDIR:-$HOME}\n" +
			"[[ -r \"$KRANZ_USER_ZSHRC\" ]] && source \"$KRANZ_USER_ZSHRC\"\n" +
			"bindkey -s '^O' 'exit\\n'\n" +
			"PROMPT='%F{cyan}[Kranz shell]%f %~ %# '\n"
		if err := os.WriteFile(filepath.Join(tempDir, ".zshrc"), []byte(rc), 0o600); err != nil {
			cleanup()
			return nil, func() {}, fmt.Errorf("prepare zsh handoff: %w", err)
		}
		command = exec.Command(resolved, "-i")
		command.Env = commandEnvironment(
			"ZDOTDIR="+tempDir,
			"KRANZ_ORIGINAL_ZDOTDIR="+userConfigDir,
			"KRANZ_USER_ZSHRC="+filepath.Join(userConfigDir, ".zshrc"),
		)
	case "bash":
		tempDir, err := os.MkdirTemp("", "kranz-shell-")
		if err != nil {
			return nil, cleanup, fmt.Errorf("prepare bash handoff: %w", err)
		}
		cleanup = func() { _ = os.RemoveAll(tempDir) }
		rcPath := filepath.Join(tempDir, "bashrc")
		rc := "[[ -r \"$KRANZ_USER_BASHRC\" ]] && source \"$KRANZ_USER_BASHRC\"\n" +
			"bind -x '\"\\C-o\":exit'\n" +
			"PS1='[Kranz shell] \\w \\$ '\n"
		if err := os.WriteFile(rcPath, []byte(rc), 0o600); err != nil {
			cleanup()
			return nil, func() {}, fmt.Errorf("prepare bash handoff: %w", err)
		}
		command = exec.Command(resolved, "--rcfile", rcPath, "-i")
		command.Env = commandEnvironment("KRANZ_USER_BASHRC=" + filepath.Join(os.Getenv("HOME"), ".bashrc"))
	case "fish":
		command = exec.Command(resolved, "-C", "bind \\co exit", "-i")
	default:
		command = exec.Command(resolved, "-i")
	}
	if directory != "" {
		command.Dir = directory
	}
	return command, cleanup, nil
}

func commandEnvironmentKey(key string) string { return key }
