//go:build unix

package config

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
)

func TestNewConfigHonorsUmask(t *testing.T) {
	// Umask is process-wide. Never change it in the main test process.
	if os.Getenv("KRANZ_TEST_UMASK") != "1" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestNewConfigHonorsUmask$")
		cmd.Env = append(os.Environ(), "KRANZ_TEST_UMASK=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return
	}
	path := filepath.Join(t.TempDir(), "kranz.yaml")
	for mask, want := range map[int]os.FileMode{0o077: 0o600, 0o022: 0o644} {
		syscall.Umask(mask)
		if err := WriteFileAtomically(path, []byte("project: example")); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != want {
			t.Fatalf("mask %o: got %o, want %o", mask, got, want)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
}
