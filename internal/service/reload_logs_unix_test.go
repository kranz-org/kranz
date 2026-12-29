//go:build unix

package service

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/kranz-org/kranz/internal/config"
)

// Simulate an SSH master that outlives the log command's process group and
// retains a copy of its output descriptors until the test releases it.
func TestLogFollowerHelper(t *testing.T) {
	if os.Getenv("KRANZ_TEST_LOG_FOLLOWER") != "1" {
		return
	}
	holder := exec.Command("sh", "-c", "while test -f hold; do sleep 0.1; done")
	holder.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	holder.Stdout, holder.Stderr = os.Stdout, os.Stderr
	if err := holder.Start(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("ready", nil, 0600); err != nil {
		t.Fatal(err)
	}
	_ = holder.Wait()
}

func TestReloadWithInheritedLogPipes(t *testing.T) {
	dir := t.TempDir()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	logs := &config.Action{
		Dir: dir, Argv: []string{executable, "-test.run=^TestLogFollowerHelper$"},
		Env: map[string]string{"KRANZ_TEST_LOG_FOLLOWER": "1"},
	}
	def := config.Service{Supervision: config.SupervisionDetached, Lifecycle: config.LifecycleConfig{Logs: logs}}
	m := NewManager(&config.Config{Services: map[string]config.Service{"worker": def}})
	defer m.stopBackground()
	hold := filepath.Join(dir, "hold")
	if err := os.WriteFile(hold, nil, 0600); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(hold)
	svc, _ := m.GetService("worker")
	svc.SetStatus(config.StatusRunning)
	m.startDetachedLogs(svc)
	waitForCondition(t, func() bool {
		_, err := os.Stat(filepath.Join(dir, "ready"))
		return err == nil
	}, "log follower to open its pipes")

	def.Lifecycle.Logs = nil
	done := make(chan error, 1)
	go func() {
		_, err := m.ApplyConfig(&config.Config{Services: map[string]config.Service{"worker": def}})
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
		if worker, ok := m.GetService("worker"); !ok || worker.Status() != config.StatusRunning {
			t.Fatal("reload interrupted the service")
		}
	case <-time.After(3 * time.Second):
		_ = os.Remove(hold)
		<-done
		t.Fatal("reload stalled waiting for inherited log pipes")
	}
}
