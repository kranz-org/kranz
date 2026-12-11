package ui

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/kranz-org/kranz/internal/shell"
)

const commandShellNotification = "Command shell opened. Type exit to return to Kranz"

func commandShellInDirectory(directory string) (*exec.Cmd, func(), error) {
	cleanup := func() {}
	name := strings.TrimSpace(os.Getenv("SHELL"))
	var resolved string
	if name != "" {
		resolved, _ = exec.LookPath(name)
	}
	if resolved == "" {
		name = shell.Default()
		var err error
		resolved, err = exec.LookPath(name)
		if err != nil {
			return nil, cleanup, fmt.Errorf("find shell %q: %w", name, err)
		}
	}

	var args []string
	switch strings.TrimSuffix(strings.ToLower(filepath.Base(resolved)), ".exe") {
	case "pwsh", "powershell":
		args = []string{"-NoLogo"}
	case "cmd":
	default:
		args = []string{"-i"}
	}
	command := exec.Command(resolved, args...)
	command.Dir = directory
	return command, cleanup, nil
}

func commandEnvironmentKey(key string) string { return strings.ToUpper(key) }
