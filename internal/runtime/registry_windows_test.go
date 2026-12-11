package runtime

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/kranz-org/kranz/internal/app"
	"github.com/kranz-org/kranz/internal/config"
	"github.com/kranz-org/kranz/internal/testutil"
	"golang.org/x/sys/windows"
)

const windowsRegistryName = "registry-test"
const windowsRegistryDirEnv = "KRANZ_TEST_REGISTRY_DIR"

func TestWindowsRegistryConflictPipeAndForceDown(t *testing.T) {
	root := t.TempDir()
	registry, err := NewRegistry(root)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	owner := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestWindowsRegistryOwnerProcess$")
	owner.Env = append(os.Environ(), windowsRegistryDirEnv+"="+root)
	owner.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.DETACHED_PROCESS | windows.CREATE_NEW_PROCESS_GROUP}
	owner.Stderr = os.Stderr
	input, err := owner.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	output, err := owner.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := owner.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = input.Close()
		if owner.ProcessState == nil {
			_ = owner.Wait()
		}
	}()

	decoder := json.NewDecoder(output)
	var workerPID int
	if err := decoder.Decode(&workerPID); err != nil {
		t.Fatalf("read the running registry owner's reply: %v", err)
	}
	worker, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_TERMINATE, false, uint32(workerPID))
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(worker)
	defer windows.TerminateProcess(worker, 1)
	record, err := registry.Resolve(ctx, windowsRegistryName, "test")
	if err != nil {
		t.Fatal(err)
	}
	if record.State != SessionRunning || record.PID != owner.Process.Pid {
		t.Fatalf("runtime record = %+v", record)
	}
	if duplicate, err := registry.Acquire(windowsRegistryName); err == nil {
		_ = duplicate.Close()
		t.Fatal("duplicate runtime acquired a lock held by another process")
	} else {
		var conflict *SessionConflictError
		if !errors.As(err, &conflict) {
			t.Fatalf("duplicate runtime = %v, want conflict", err)
		}
	}
	// Recovery must read the descriptor even while the owner holds the lock.
	if err := os.Remove(registry.metadataPath(windowsRegistryName)); err != nil {
		t.Fatal(err)
	}
	repaired, err := registry.Resolve(ctx, windowsRegistryName, "test")
	if err != nil || repaired.ID != record.ID || repaired.State != SessionRunning {
		t.Fatalf("repaired registration = %+v, error = %v", repaired, err)
	}

	if _, err := fmt.Fprintln(input, "close endpoint"); err != nil {
		t.Fatal(err)
	}
	var closed bool
	if err := decoder.Decode(&closed); err != nil || !closed {
		t.Fatalf("close endpoint acknowledgement = %t, error = %v", closed, err)
	}
	unreachable, err := registry.Resolve(ctx, windowsRegistryName, "test")
	if err != nil || unreachable.State != SessionUnreachable {
		t.Fatalf("unreachable runtime = %+v, error = %v", unreachable, err)
	}
	services, err := registry.ForceDownPreview(unreachable)
	if err != nil || len(services) != 1 || services[0] != "worker" {
		t.Fatalf("force-down preview = %v, error = %v", services, err)
	}
	if err := registry.ForceDown(ctx, unreachable); err != nil {
		t.Fatal(err)
	}
	var stopped *exec.ExitError
	if err := owner.Wait(); !errors.As(err, &stopped) || ctx.Err() != nil {
		t.Fatalf("registry owner wait = %v, context = %v", err, ctx.Err())
	}
	if status, err := windows.WaitForSingleObject(worker, 2000); err != nil || status != windows.WAIT_OBJECT_0 {
		t.Fatalf("owned worker remains running: status %d, error %v", status, err)
	}
	next, err := registry.Acquire(windowsRegistryName)
	if err != nil {
		t.Fatalf("name not reusable after force-down: %v", err)
	}
	if err := next.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, windowsRegistryName+".lock")); err != nil {
		t.Fatalf("stable lock file disappeared: %v", err)
	}
}

func TestWindowsRegistryOwnerProcess(t *testing.T) {
	root := os.Getenv(windowsRegistryDirEnv)
	if root == "" {
		return
	}
	registry, err := NewRegistry(root)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := registry.Acquire(windowsRegistryName)
	if err != nil {
		t.Fatal(err)
	}
	defer handle.Close()
	metadata, err := handle.Prepare("Registry test", "test", "background", root)
	if err != nil {
		t.Fatal(err)
	}
	local := app.NewLocal(&config.Config{Project: metadata.Project}, nil, app.Options{})
	defer local.Shutdown()
	supervisor := NewSupervisor(local)
	if err := supervisor.Listen(metadata.Socket); err != nil {
		t.Fatal(err)
	}
	defer supervisor.Close()
	go func() { _ = supervisor.Serve() }()
	if err := handle.Publish(); err != nil {
		t.Fatal(err)
	}
	args := testutil.Argv(t, "sleep", "1m")
	worker := exec.Command(args[0], args[1:]...)
	if err := worker.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = worker.Process.Kill(); _ = worker.Wait() }()
	if err := handle.UpdateOwnership([]*app.ServiceSnapshot{
		{Name: "worker", State: config.ServiceState{PID: worker.Process.Pid}},
	}); err != nil {
		t.Fatal(err)
	}
	encoder := json.NewEncoder(os.Stdout)
	if err := encoder.Encode(worker.Process.Pid); err != nil {
		t.Fatal(err)
	}
	input := bufio.NewReader(os.Stdin)
	if _, err := input.ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	if err := supervisor.Close(); err != nil {
		t.Fatal(err)
	}
	if err := encoder.Encode(true); err != nil {
		t.Fatal(err)
	}
	// Keep the owning process and worker alive after dropping IPC.
	_, _ = io.Copy(io.Discard, input)
}
