//go:build unix

package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestZshCommandShellBindsCtrlOAndPreservesEnvironment(t *testing.T) {
	if _, err := os.Stat("/bin/zsh"); err != nil {
		t.Skip("zsh is unavailable")
	}
	t.Setenv("SHELL", "/bin/zsh")
	t.Setenv("ZDOTDIR", "/tmp/user-zdotdir")
	command, cleanup, err := commandShellInDirectory("")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if filepath.Base(command.Path) != "zsh" || !containsString(command.Args, "-i") {
		t.Fatalf("command = %#v", command.Args)
	}
	tempDir := environmentValue(command.Env, "ZDOTDIR")
	rc, err := os.ReadFile(filepath.Join(tempDir, ".zshrc"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rc), "bindkey -s '^O' 'exit\\n'") {
		t.Fatalf("Ctrl+O binding missing from zsh rc:\n%s", rc)
	}
	if got := environmentValue(command.Env, "KRANZ_ORIGINAL_ZDOTDIR"); got != "/tmp/user-zdotdir" {
		t.Fatalf("original ZDOTDIR = %q", got)
	}
	zdotdirCount := 0
	for _, value := range command.Env {
		if strings.HasPrefix(value, "ZDOTDIR=") {
			zdotdirCount++
		}
	}
	if zdotdirCount != 1 {
		t.Fatalf("ZDOTDIR occurs %d times in child environment", zdotdirCount)
	}
}
func environmentValue(environment []string, name string) string {
	prefix := name + "="
	for index := len(environment) - 1; index >= 0; index-- {
		if strings.HasPrefix(environment[index], prefix) {
			return strings.TrimPrefix(environment[index], prefix)
		}
	}
	return ""
}

func containsString(values []string, expected string) bool {
	for _, value := range values {
		if value == expected {
			return true
		}
	}
	return false
}
