package runtime

import (
	"context"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kranz-org/kranz/internal/app"
	"github.com/kranz-org/kranz/internal/config"
	"github.com/kranz-org/kranz/internal/testutil"
)

func TestStagedShutdownAbortFinishesOnlyTheCurrentStop(t *testing.T) {
	client, peer, supervisor, dir := stagedShutdownFixture(t, 0)
	if err := client.StartShutdown(); err != nil {
		t.Fatal(err)
	}
	waitForShutdownMarker(t, dir, "worker-in-stop")
	progress, err := client.ShutdownProgress()
	if err != nil || progress != (app.ShutdownProgress{Remaining: 2}) {
		t.Fatalf("progress in first stop = %+v, error = %v", progress, err)
	}
	if err := peer.StartShutdown(); err == nil {
		t.Fatal("another connection started a concurrent shutdown")
	}
	if err := peer.AbortShutdown(); err == nil {
		t.Fatal("another connection canceled the shutdown")
	}
	if err := client.AbortShutdown(); err != nil {
		t.Fatal(err)
	}
	progress, err = client.ShutdownProgress()
	if err != nil || progress.Done {
		t.Fatalf("abort finished before the current service stopped: %+v, error = %v", progress, err)
	}
	if err := client.ForceStartServices([]string{"extra"}); err == nil {
		t.Fatal("started a service during shutdown")
	}
	releaseShutdownStop(t, dir)
	progress = waitForShutdownProgress(t, client)
	if progress != (app.ShutdownProgress{Remaining: 1, Done: true, Aborted: true}) {
		t.Fatalf("aborted progress = %+v", progress)
	}
	if _, err := os.Stat(filepath.Join(dir, "store-stopped")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("shutdown stopped a dependency after abort: %v", err)
	}
	assertShutdownServiceStatus(t, client, "worker", config.StatusStopped)
	assertShutdownServiceStatus(t, client, "store", config.StatusRunning)
	select {
	case <-supervisor.ShutdownRequested():
		t.Fatal("abort requested runtime teardown")
	default:
	}

	// The action runner and lifecycle remain available after an abort.
	if err := client.ForceStartServices([]string{"worker"}); err != nil {
		t.Fatalf("restart stopped worker: %v", err)
	}
	assertShutdownServiceStatus(t, client, "worker", config.StatusRunning)

	if err := peer.StartShutdown(); err != nil {
		t.Fatal(err)
	}
	stale, err := client.ShutdownProgress()
	if err != nil || stale != progress {
		t.Fatalf("original connection saw progress from the replacement: %+v, error = %v", stale, err)
	}
	if err := client.AbortShutdown(); err != nil {
		t.Fatalf("repeated abort of completed operation: %v", err)
	}
	if result := waitForShutdownProgress(t, peer); result != (app.ShutdownProgress{Done: true}) {
		t.Fatalf("replacement progress = %+v", result)
	}
	waitForShutdownRequest(t, supervisor)
	waitForShutdownMarker(t, dir, "store-stopped")
}

func TestStagedShutdownSurvivesInitiatorDisconnect(t *testing.T) {
	client, peer, supervisor, dir := stagedShutdownFixture(t, 0)
	if err := client.StartShutdown(); err != nil {
		t.Fatal(err)
	}
	waitForShutdownMarker(t, dir, "worker-in-stop")
	if err := client.Close(); err != nil {
		t.Fatal(err)
	}
	releaseShutdownStop(t, dir)
	waitForShutdownRequest(t, supervisor)
	waitForShutdownMarker(t, dir, "store-stopped")
	assertShutdownServiceStatus(t, peer, "worker", config.StatusStopped)
	assertShutdownServiceStatus(t, peer, "store", config.StatusStopped)
}

func TestStagedShutdownCollectsStopErrorsAndKeepsRuntimeUsable(t *testing.T) {
	client, _, supervisor, dir := stagedShutdownFixture(t, 7)
	if err := client.StartShutdown(); err != nil {
		t.Fatal(err)
	}
	waitForShutdownMarker(t, dir, "worker-in-stop")
	releaseShutdownStop(t, dir)
	progress := waitForShutdownProgress(t, client)
	if progress.Remaining != 0 || progress.Aborted || !strings.Contains(progress.Error, "worker") {
		t.Fatalf("failed progress = %+v", progress)
	}
	waitForShutdownMarker(t, dir, "store-stopped")
	select {
	case <-supervisor.ShutdownRequested():
		t.Fatal("stop failure requested runtime teardown")
	default:
	}
	if err := client.ForceStartServices([]string{"store"}); err != nil {
		t.Fatalf("restart stopped dependency: %v", err)
	}
	assertShutdownServiceStatus(t, client, "store", config.StatusRunning)
}

func TestStagedShutdownReportsAbortAndInFlightStopError(t *testing.T) {
	client, _, _, dir := stagedShutdownFixture(t, 7)
	if err := client.StartShutdown(); err != nil {
		t.Fatal(err)
	}
	waitForShutdownMarker(t, dir, "worker-in-stop")
	if err := client.AbortShutdown(); err != nil {
		t.Fatal(err)
	}
	releaseShutdownStop(t, dir)
	progress := waitForShutdownProgress(t, client)
	if progress.Remaining != 1 || !progress.Aborted || !strings.Contains(progress.Error, "worker") {
		t.Fatalf("aborted progress = %+v", progress)
	}
	assertShutdownServiceStatus(t, client, "store", config.StatusRunning)
}

func stagedShutdownFixture(t *testing.T, workerResult int) (*Client, *Client, *Supervisor, string) {
	t.Helper()
	dir := t.TempDir()
	stopOnExit := true
	service := func(stop []string) config.Service {
		return config.Service{
			Supervision: config.SupervisionDetached,
			StopOnExit:  &stopOnExit,
			Lifecycle: config.LifecycleConfig{
				Start: &config.Action{Argv: testutil.Argv(t, "exit", "0"), Dir: dir},
				Stop:  &config.Action{Argv: stop, Dir: dir, Timeout: 4 * time.Second},
			},
		}
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	worker := service([]string{executable, "-test.run=^TestStagedShutdownWorkerProcess$", "--", "kranz-stop-worker", strconv.Itoa(workerResult)})
	worker.DependsOn = []string{"store"}
	cfg := &config.Config{
		Project:      "Test shop",
		ServiceOrder: []string{"store", "worker", "extra"},
		Services: map[string]config.Service{
			"store":  service(testutil.Argv(t, "write", "store-stopped", "")),
			"worker": worker,
			"extra":  service(testutil.Argv(t, "exit", "0")),
		},
	}
	local := app.NewLocal(cfg, nil, app.Options{})
	t.Cleanup(func() { _ = local.Shutdown() })
	supervisor := NewSupervisor(local)
	_, socket, cleanupDir, err := NewSocketDir()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cleanupDir)
	if err := supervisor.Listen(socket); err != nil {
		t.Fatal(err)
	}
	serveErr := make(chan error, 1)
	go func() { serveErr <- supervisor.Serve() }()
	t.Cleanup(func() {
		_ = supervisor.Close()
		if err := <-serveErr; err != nil {
			t.Errorf("serve: %v", err)
		}
		// Keep the fixture teardown from running alongside a staged stop
		// even if the test failed before releasing it.
		supervisor.shutdownMu.Lock()
		op := supervisor.stagedShutdown
		supervisor.shutdownMu.Unlock()
		if op != nil {
			_ = os.WriteFile(filepath.Join(dir, "release"), nil, 0600)
			<-op.done
		}
	})
	dial := func() *Client {
		client, err := Dial(socket, "test")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = client.Close() })
		return client
	}
	client := dial()
	if err := client.StartServicesContext(context.Background(), []string{"worker"}); err != nil {
		t.Fatal(err)
	}
	return client, dial(), supervisor, dir
}

func releaseShutdownStop(t *testing.T, dir string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "release"), nil, 0600); err != nil {
		t.Fatal(err)
	}
}

func waitForShutdownMarker(t *testing.T, dir, name string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("shutdown marker %q did not appear", name)
}

func waitForShutdownProgress(t *testing.T, client *Client) app.ShutdownProgress {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		progress, err := client.ShutdownProgress()
		if err != nil {
			t.Fatal(err)
		}
		if progress.Done {
			return progress
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("shutdown never reported terminal progress")
	return app.ShutdownProgress{}
}

func waitForShutdownRequest(t *testing.T, supervisor *Supervisor) {
	t.Helper()
	select {
	case <-supervisor.ShutdownRequested():
	case <-time.After(3 * time.Second):
		t.Fatal("supervisor never requested runtime teardown")
	}
}

func assertShutdownServiceStatus(t *testing.T, client *Client, name string, expected config.ServiceStatus) {
	t.Helper()
	svc, ok := client.Service(name)
	if !ok {
		t.Fatalf("service %q disappeared", name)
	}
	if svc.State.Status != expected {
		t.Fatalf("service %q status = %s, want %s", name, svc.State.Status, expected)
	}
}

// TestStagedShutdownWorkerProcess is the worker's stop command. The controlling
// test observes the marker and releases this subprocess when assertions finish.
func TestStagedShutdownWorkerProcess(t *testing.T) {
	args := flag.Args()
	if len(args) != 2 || args[0] != "kranz-stop-worker" {
		return
	}
	code, err := strconv.Atoi(args[1])
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("worker-in-stop", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat("release"); err == nil {
			os.Exit(code)
		} else if !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		if time.Now().After(deadline) {
			t.Fatal("test did not release the stop command")
		}
		time.Sleep(20 * time.Millisecond)
	}
}
