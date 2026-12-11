package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// writeScript renders one shell's completion into a file the shell can read.
func writeScript(t *testing.T, shell, name string) string {
	t.Helper()
	script, err := Completion(DefaultTree(), shell)
	if err != nil {
		t.Fatalf("%s: %v", shell, err)
	}
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func lookShell(t *testing.T, name string) string {
	t.Helper()
	path, err := exec.LookPath(name)
	if err != nil {
		t.Skipf("%s is not installed", name)
	}
	return path
}
