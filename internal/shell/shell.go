// Package shell builds commands from scripts and a selected shell.
package shell

import (
	"context"
	"os/exec"
	"path"
	"strings"
)

// Args selects the executable and the script flag for a shell.
func Args(shellPath, script string) (executable string, args []string) {
	if shellPath == "" {
		shellPath = Default()
	}
	switch baseName(shellPath) {
	case "cmd":
		return shellPath, []string{"/C", script}
	case "powershell", "pwsh":
		return shellPath, []string{"-NoProfile", "-Command", script}
	default:
		return shellPath, []string{"-c", script}
	}
}

func baseName(shellPath string) string {
	// Recognize Windows paths even when called from a Unix host.
	base := path.Base(strings.ReplaceAll(shellPath, "\\", "/"))
	return strings.TrimSuffix(strings.ToLower(base), ".exe")
}

// Command builds a command to run a script.
func Command(shellPath, script string) *exec.Cmd {
	executable, args := Args(shellPath, script)
	cmd := exec.Command(executable, args...)
	configure(cmd, script)
	return cmd
}

// CommandContext builds a command to run a script with cancellation.
func CommandContext(ctx context.Context, shellPath, script string) *exec.Cmd {
	executable, args := Args(shellPath, script)
	cmd := exec.CommandContext(ctx, executable, args...)
	configure(cmd, script)
	return cmd
}
