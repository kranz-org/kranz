//go:build unix

package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	kranzruntime "github.com/kranz-org/kranz/internal/runtime"
)

func stopLogFollower(process *exec.Cmd) error {
	if err := process.Process.Signal(os.Interrupt); err != nil {
		return err
	}
	return process.Wait()
}

func testRuntimeMetadataPath(_ *testing.T, name string) string {
	return filepath.Join(os.TempDir(), fmt.Sprintf("kranz-%d", os.Getuid()), name+".json")
}

func TestForceDownRecoversUnreachableBackgroundRuntime(t *testing.T) {
	directory := t.TempDir()
	name := fmt.Sprintf("test-force-down-%d", os.Getpid())
	configText := fmt.Sprintf("project: Test Force Down\nruntime:\n  name: %s\nservices:\n  sleeper:\n    command: sleep 60\n", name)
	if err := os.WriteFile(filepath.Join(directory, "kranz.yaml"), []byte(configText), 0o600); err != nil {
		t.Fatal(err)
	}
	previousFactory := newBackgroundCommand
	newBackgroundCommand = func(_ string, args ...string) *exec.Cmd {
		data, _ := json.Marshal(args)
		command := exec.Command(os.Args[0], "-test.run=^TestBackgroundHelperProcess$")
		command.Env = append(os.Environ(), "KRANZ_TEST_BACKGROUND_HELPER=1", "KRANZ_TEST_BACKGROUND_ARGS="+base64.StdEncoding.EncodeToString(data))
		return command
	}
	defer func() { newBackgroundCommand = previousFactory }()
	var stdout, stderr bytes.Buffer
	if code := execute([]string{"-C", directory, "up", "-d"}, &stdout, &stderr); code != 0 {
		t.Fatalf("up -d exit=%d stderr=%s", code, stderr.String())
	}
	registry, err := kranzruntime.DefaultRegistry()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	record, err := registry.Resolve(ctx, name, "test")
	cancel()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(record.Socket); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := execute([]string{"-p", name, "--output=json", "down", "--force"}, &stdout, &stderr); code != 0 {
		t.Fatalf("down --force exit=%d stderr=%s", code, stderr.String())
	}
	stopped := decodeJSONData[downCommandResult](t, stdout.Bytes())
	if stopped.Runtime != name || stopped.ID != record.ID || !stopped.Forced {
		t.Fatalf("forced down result = %#v", stopped)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		_, err = registry.Resolve(ctx, name, "test")
		cancel()
		var missing *kranzruntime.SessionNotFoundError
		if errors.As(err, &missing) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("forced runtime remained registered: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestForegroundSignalsPreserveSignalDeath(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		t.Run(sig.String(), func(t *testing.T) {
			directory := t.TempDir()
			name := fmt.Sprintf("test-signal-%d-%d", os.Getpid(), sig)
			configText := fmt.Sprintf("project: Test Signal\nruntime:\n  name: %s\nservices:\n  sleeper:\n    command: sleep 60\n", name)
			if err := os.WriteFile(filepath.Join(directory, "kranz.yaml"), []byte(configText), 0o600); err != nil {
				t.Fatal(err)
			}
			command := exec.Command(os.Args[0], "-test.run=^TestForegroundHelperProcess$")
			command.Env = append(os.Environ(), "KRANZ_TEST_FOREGROUND_HELPER=1", "KRANZ_TEST_PROJECT_DIR="+directory)
			command.Stdout, command.Stderr = io.Discard, io.Discard
			signal.Ignore(sig)
			if err := command.Start(); err != nil {
				signal.Reset(sig)
				t.Fatal(err)
			}
			signal.Reset(sig)
			t.Cleanup(func() {
				if command.ProcessState == nil {
					_ = command.Process.Kill()
				}
			})
			registry, err := kranzruntime.DefaultRegistry()
			if err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(5 * time.Second)
			for {
				ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
				_, err = registry.Resolve(ctx, name, "test")
				cancel()
				if err == nil {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("runtime did not appear: %v", err)
				}
				time.Sleep(20 * time.Millisecond)
			}
			if err := command.Process.Signal(sig); err != nil {
				t.Fatal(err)
			}
			err = command.Wait()
			exitError, ok := err.(*exec.ExitError)
			if !ok {
				t.Fatalf("Wait = %T %v, want signal exit", err, err)
			}
			status, ok := exitError.Sys().(syscall.WaitStatus)
			if !ok || !status.Signaled() || status.Signal() != sig {
				t.Fatalf("wait status = %#v, want %s", exitError.Sys(), sig)
			}
		})
	}
}
