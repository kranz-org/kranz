package processid

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/kranz-org/kranz/internal/testutil"
	"golang.org/x/sys/windows"
)

func TestWindowsCurrentProcessIdentity(t *testing.T) {
	pid := os.Getpid()
	group, fingerprint, err := Identity(pid)
	if err != nil || group != pid || !strings.HasPrefix(fingerprint, "win:") {
		t.Fatalf("Identity = %d, %q, %v", group, fingerprint, err)
	}
	started, err := StartedAt(pid)
	if err != nil || started.IsZero() || started.After(time.Now()) {
		t.Fatalf("StartedAt = %v, %v", started, err)
	}
	if parent, err := Parent(pid); err != nil || parent != os.Getppid() {
		t.Fatalf("Parent = %d, %v, want %d", parent, err, os.Getppid())
	}
	if _, _, err := Identity(1); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing process identity returned %v", err)
	}
}

func TestWindowsIdentityRejectsExitedProcessWithStillActiveExitCode(t *testing.T) {
	args := testutil.Argv(t, "exit", "259")
	child := exec.Command(args[0], args[1:]...)
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	var handle windows.Handle
	var err error
	if withErr := child.Process.WithHandle(func(raw uintptr) {
		self := windows.CurrentProcess()
		err = windows.DuplicateHandle(self, windows.Handle(raw), self, &handle, 0, false, windows.DUPLICATE_SAME_ACCESS)
	}); withErr != nil {
		err = withErr
	}
	_ = child.Wait()
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(handle)
	if _, _, err := IdentityFromHandle(child.Process.Pid, handle); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("exited process identity returned %v", err)
	}
}

func TestKranzHelperProcess(t *testing.T) { testutil.RunHelper() }
