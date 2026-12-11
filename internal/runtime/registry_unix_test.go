//go:build unix

package runtime

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/kranz-org/kranz/internal/app"
	"github.com/kranz-org/kranz/internal/config"
	"golang.org/x/sys/unix"
)

func TestRegistrySessionLifecycleAndPermissions(t *testing.T) {
	root := filepath.Join(t.TempDir(), "registry")
	registry, err := NewRegistry(root)
	if err != nil {
		t.Fatal(err)
	}
	assertMode(t, root, 0o700)
	handle, err := registry.Acquire("shop-dev")
	if err != nil {
		t.Fatal(err)
	}
	lockPath := registry.lockPath("shop-dev")
	assertMode(t, lockPath, 0o600)
	flags, err := unix.FcntlInt(handle.lock.Fd(), unix.F_GETFD, 0)
	if err != nil {
		t.Fatal(err)
	}
	if flags&unix.FD_CLOEXEC == 0 {
		t.Fatal("runtime lock is inherited across exec")
	}
	metadata, err := handle.Prepare("Shop", "dev", "tui", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "darwin" && len(metadata.Socket) >= 104 {
		t.Fatalf("socket path is %d bytes", len(metadata.Socket))
	}
	listener, err := listenUnix(metadata.Socket)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	assertMode(t, metadata.Socket, 0o600)
	if err := handle.Publish(); err != nil {
		t.Fatal(err)
	}
	assertMode(t, registry.metadataPath("shop-dev"), 0o600)
	assertMode(t, registry.ownershipPath("shop-dev"), 0o600)
	services := []*app.ServiceSnapshot{{Name: "web", State: config.ServiceState{PID: os.Getpid()}}}
	if err := handle.UpdateOwnership(services); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(registry.ownershipPath("shop-dev"))
	if err != nil {
		t.Fatal(err)
	}
	var ownership OwnershipSnapshot
	if err := json.Unmarshal(data, &ownership); err != nil {
		t.Fatal(err)
	}
	if ownership.SessionID != metadata.ID || len(ownership.Processes) != 1 || ownership.Processes[0].PID != os.Getpid() || ownership.Processes[0].Fingerprint == "" {
		t.Fatalf("ownership snapshot = %+v", ownership)
	}
	if _, err := registry.Acquire("shop-dev"); err == nil {
		t.Fatal("duplicate runtime acquired")
	} else {
		var conflict *SessionConflictError
		if !errors.As(err, &conflict) {
			t.Fatalf("duplicate error = %T: %v", err, err)
		}
	}
	if err := handle.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(lockPath); err != nil {
		t.Fatalf("stable lock path disappeared: %v", err)
	}
	if _, err := os.Stat(metadata.Socket); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("socket remains after close: %v", err)
	}
}

func TestAcquireRetriesWhenLockPathIsReplaced(t *testing.T) {
	registry, err := NewRegistry(filepath.Join(t.TempDir(), "registry"))
	if err != nil {
		t.Fatal(err)
	}
	var replacement *os.File
	_, err = registry.acquire("race", func() {
		if removeErr := os.Remove(registry.lockPath("race")); removeErr != nil {
			t.Fatal(removeErr)
		}
		replacement, err = os.OpenFile(registry.lockPath("race"), os.O_CREATE|os.O_RDWR, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		if err = unix.Flock(int(replacement.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
			t.Fatal(err)
		}
	})
	if replacement != nil {
		defer func() { _ = unix.Flock(int(replacement.Fd()), unix.LOCK_UN); _ = replacement.Close() }()
	}
	var conflict *SessionConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("Acquire after replacement = %T %v, want conflict", err, err)
	}
}

func TestAcquireDoesNotReplaceLiveSessionAfterLockPathReplacement(t *testing.T) {
	registry, err := NewRegistry(filepath.Join(t.TempDir(), "registry"))
	if err != nil {
		t.Fatal(err)
	}
	owner, err := registry.Acquire("live")
	if err != nil {
		t.Fatal(err)
	}
	metadata, err := owner.Prepare("Live", "dev", "tui", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	listener, err := listenUnix(metadata.Socket)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	if err := owner.Publish(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(registry.lockPath("live")); err != nil {
		t.Fatal(err)
	}
	replacement, err := os.OpenFile(registry.lockPath("live"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if err := replacement.Close(); err != nil {
		t.Fatal(err)
	}
	_, err = registry.Acquire("live")
	var conflict *SessionConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("Acquire = %T %v, want conflict", err, err)
	}
	if _, err := os.Stat(metadata.Socket); err != nil {
		t.Fatalf("live socket was removed: %v", err)
	}
	if _, err := os.Stat(registry.metadataPath("live")); err != nil {
		t.Fatalf("live metadata was removed: %v", err)
	}
	if err := owner.Close(); err != nil {
		t.Fatal(err)
	}
}
