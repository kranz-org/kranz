//go:build windows

package shell

import (
	"os"
	"os/exec"
	"sync"
	"syscall"

	"golang.org/x/sys/windows"
)

var defaultShell = sync.OnceValue(func() string {
	return findDefaultShell(exec.LookPath, os.Getenv)
})

func Default() string             { return defaultShell() }
func DefaultServiceShell() string { return Default() }
func DefaultLogShell() string     { return Default() }

func findDefaultShell(lookPath func(string) (string, error), getenv func(string) string) string {
	for _, candidate := range []string{"pwsh.exe", "powershell.exe"} {
		if _, err := lookPath(candidate); err == nil {
			return candidate
		}
	}
	if comspec := getenv("COMSPEC"); comspec != "" {
		return comspec
	}
	return "cmd.exe"
}

func configure(cmd *exec.Cmd, script string) {
	if baseName(cmd.Args[0]) != "cmd" {
		return
	}
	// cmd.exe parses its own command line. /S removes the enclosing quotes
	// and lets cmd interpret the script's quotes and metacharacters.
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CmdLine: windows.EscapeArg(cmd.Args[0]) + " /S /C \"" + script + "\"",
	}
}
