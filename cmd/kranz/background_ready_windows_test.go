package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/kranz-org/kranz/internal/winipc"
)

func TestBackgroundReadinessNamedPipe(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestReadinessPipeHelperProcess$")
	command.Env = append(os.Environ(), "KRANZ_TEST_READY_PIPE_HELPER=1")
	command.Stderr = os.Stderr
	command.SysProcAttr = backgroundProcessAttributes()
	reader, afterStart, err := prepareBackgroundReadiness(command)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	err = command.Start()
	afterStart()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if command.ProcessState == nil {
			_ = command.Process.Kill()
			_ = command.Wait()
		}
	})
	stopWatching := watchBackgroundReadiness(command.Process, reader)
	defer stopWatching()
	var ready backgroundReady
	if err := json.NewDecoder(reader).Decode(&ready); err != nil {
		t.Fatal(err)
	}
	if !ready.OK || ready.Name != "readiness-test" || ready.PID != command.Process.Pid {
		t.Fatalf("unexpected readiness reply: %+v", ready)
	}
	if err := command.Wait(); err != nil {
		t.Fatal(err)
	}
}

func TestReadinessPipeHelperProcess(t *testing.T) {
	if os.Getenv("KRANZ_TEST_READY_PIPE_HELPER") != "1" {
		return
	}
	writer, err := openBackgroundReadinessWriter()
	if err != nil {
		t.Fatal(err)
	}
	if err := json.NewEncoder(writer).Encode(backgroundReady{OK: true, Name: "readiness-test", PID: os.Getpid()}); err != nil {
		_ = writer.Close()
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
}

func stopLogFollower(process *exec.Cmd) error {
	// os.Process.Signal does not deliver os.Interrupt on Windows. The
	// fixture can still verify log delivery and runtime ownership.
	if err := process.Process.Kill(); err != nil {
		return err
	}
	err := process.Wait()
	var stopped *exec.ExitError
	if !errors.As(err, &stopped) {
		return fmt.Errorf("expected the follower to exit after termination, got %v", err)
	}
	return nil
}

func testRuntimeMetadataPath(t *testing.T, name string) string {
	t.Helper()
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	hash, err := winipc.CurrentUserHash()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(cache, "kranz", "run", hash, name+".json")
}
