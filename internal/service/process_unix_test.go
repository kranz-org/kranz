//go:build unix

package service

import (
	"context"
	"errors"
	"os"
	"syscall"
	"testing"
	"time"
)

func TestProcessManagerUsesUnixSignalExitConvention(t *testing.T) {
	pm := NewProcessManager(32)
	if _, err := pm.Start(context.Background(), "kill -TERM $$", ".", nil, "sh"); err != nil {
		t.Fatal(err)
	}
	_ = pm.Wait()
	if code := pm.ExitCode(); code != 143 {
		t.Fatalf("signal exit code = %d, want 143", code)
	}
}

func TestStopKillsDescendantAfterParentExits(t *testing.T) {
	pm := NewProcessManager(32)
	marker := t.TempDir() + "/heartbeat"
	command := `sh -c 'trap "" TERM; while :; do printf alive >> "$MARKER"; sleep 0.02; done' >/dev/null 2>&1 & wait`
	pid, err := pm.Start(context.Background(), command, ".", map[string]string{"MARKER": marker}, "sh")
	if err != nil {
		t.Fatal(err)
	}
	stopped := false
	t.Cleanup(func() {
		if !stopped {
			_ = syscall.Kill(-pid, syscall.SIGKILL)
		}
	})
	deadline := time.Now().Add(time.Second)
	for {
		if _, err := os.Stat(marker); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("descendant never started")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := pm.StopWithOptions(StopOptions{Timeout: 100 * time.Millisecond}); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(marker)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(150 * time.Millisecond)
	after, err := os.Stat(marker)
	if err != nil {
		t.Fatal(err)
	}
	if after.Size() != before.Size() {
		t.Fatal("descendant kept running after Stop")
	}
	stopped = true
}

func TestConfiguredShutdownSignalIsDelivered(t *testing.T) {
	pm := NewProcessManager(32)
	directory := t.TempDir()
	marker := directory + "/stopped"
	command := `trap 'printf stopped > "$MARKER"; exit 0' USR1; while :; do sleep 0.05; done`
	if _, err := pm.Start(context.Background(), command, ".", map[string]string{"MARKER": marker}, "sh"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if err := pm.StopWithOptions(StopOptions{Signal: int(syscall.SIGUSR1), Timeout: 2 * time.Second, ParentOnly: true}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(marker)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if string(data) != "stopped" {
		t.Fatalf("signal trap marker = %q", data)
	}
}
