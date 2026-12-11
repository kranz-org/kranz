package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/kranz-org/kranz/internal/config"
	"github.com/kranz-org/kranz/internal/health"

	"github.com/kranz-org/kranz/internal/testutil"
)

func TestManagerServiceRetainsMoreThanOneThousandLogLines(t *testing.T) {
	manager := NewManager(&config.Config{Services: map[string]config.Service{
		"service": {Command: "exit 0"},
	}})
	defer manager.Shutdown()
	svc, ok := manager.GetService("service")
	if !ok {
		t.Fatal("service missing")
	}
	for range 1001 {
		svc.AppendLog("output")
	}
	if got := len(svc.LogEntries()); got != 1001 {
		t.Fatalf("retained %d log lines, want 1001", got)
	}
}

func TestDependencyGatedStartExposesAndClearsQueuedIntent(t *testing.T) {
	manager := NewManager(&config.Config{Project: "Test", Services: map[string]config.Service{
		"server": {Command: testutil.Script(t, "sleep", "60s"), ReadyLogLine: "NEVER"},
		"api": {
			Command: testutil.Script(t, "sleep", "60s"), DependsOn: []string{"server"},
			DependencyConditions: map[string]config.DependencyConfig{
				"server": {Condition: config.DependencyLogReady},
			},
		},
	}})
	defer manager.Shutdown()

	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() { result <- manager.StartServicesContext(ctx, []string{"api"}) }()

	server, _ := manager.GetService("server")
	api, _ := manager.GetService("api")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if server.Status() == config.StatusRunning && api.Status() == config.StatusStopped && api.DesiredRunning() {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if server.Status() != config.StatusRunning || api.Status() != config.StatusStopped || !api.DesiredRunning() {
		t.Fatalf("gated start state: server=%s api=%s desired=%v", server.Status(), api.Status(), api.DesiredRunning())
	}

	for _, target := range manager.ResourceTargets() {
		if target.Name == "api" && !target.DesiredRunning {
			t.Fatal("resource sampler cannot see queued intent")
		}
	}

	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("StartServicesContext() error = %v, want context cancellation", err)
		}
	case <-time.After(time.Second):
		t.Fatal("canceled dependency-gated start did not return")
	}
	if api.DesiredRunning() {
		t.Fatal("canceled service remained queued")
	}
}

func TestDetachedLifecycleRunsStartAndStopDefinitions(t *testing.T) {
	directory := t.TempDir()
	marker := filepath.Join(directory, "running")
	serviceConfig := config.Service{
		Supervision: config.SupervisionDetached,
		Lifecycle: config.LifecycleConfig{
			Start: &config.Action{Command: testutil.Script(t, "write", marker, ""), Dir: directory},
			Stop:  &config.Action{Command: testutil.Script(t, "remove", marker), Dir: directory},
		},
	}
	manager := NewManager(&config.Config{Project: "Detached", Services: map[string]config.Service{"stack": serviceConfig}})
	defer manager.Shutdown()
	service, _ := manager.GetService("stack")
	if service.Status() != config.StatusUnknown {
		t.Fatalf("initial detached status = %s", service.Status())
	}
	if err := manager.StartService("stack"); err != nil {
		t.Fatal(err)
	}
	if service.Status() != config.StatusRunning || service.PID() != 0 {
		t.Fatalf("started detached state = %#v", service.GetState())
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("start marker: %v", err)
	}
	if err := manager.StopService("stack"); err != nil {
		t.Fatal(err)
	}
	if service.Status() != config.StatusStopped {
		t.Fatalf("stopped detached state = %#v", service.GetState())
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("stop marker still exists: %v", err)
	}
}

func TestDetachedStopFailureCanBeRetried(t *testing.T) {
	directory := t.TempDir()
	marker := filepath.Join(directory, "first-stop-failed")
	serviceConfig := config.Service{
		Supervision: config.SupervisionDetached,
		Lifecycle: config.LifecycleConfig{
			Start: &config.Action{Command: "exit 0", Dir: directory},
			Stop:  &config.Action{Command: testutil.Script(t, "fail-once", marker), Dir: directory},
		},
	}
	manager := NewManager(&config.Config{Project: "Detached", Services: map[string]config.Service{"stack": serviceConfig}})
	defer manager.Shutdown()
	if err := manager.StartService("stack"); err != nil {
		t.Fatal(err)
	}
	if err := manager.StopServices([]string{"stack"}); err == nil {
		t.Fatal("first stop unexpectedly succeeded")
	}
	service, _ := manager.GetService("stack")
	if service.Status() != config.StatusUnknown || !service.CanStop() {
		t.Fatalf("failed stop cannot be retried: %#v", service.GetState())
	}
	if err := manager.StopServices([]string{"stack"}); err != nil {
		t.Fatalf("retry failed: %v", err)
	}
	if service.Status() != config.StatusStopped {
		t.Fatalf("status after retry = %s", service.Status())
	}
}

func TestCancelDetachedStartLeavesUnknownAndAllowsCleanup(t *testing.T) {
	directory := t.TempDir()
	started := filepath.Join(directory, "start-began")
	finished := filepath.Join(directory, "start-finished")
	cleaned := filepath.Join(directory, "cleaned")
	manager := NewManager(&config.Config{Project: "Detached", Services: map[string]config.Service{
		"stack": {
			Supervision: config.SupervisionDetached,
			Lifecycle: config.LifecycleConfig{
				Start: &config.Action{
					Command: testutil.Sequence(t, []string{"write", "start-began", ""}, []string{"sleep", "30s"}, []string{"write", "start-finished", ""}),
					Dir:     directory,
				},
				Stop: &config.Action{Command: testutil.Script(t, "write", "cleaned", ""), Dir: directory},
			},
		},
	}})
	defer manager.Shutdown()

	ctx, cancel := context.WithCancel(context.Background())
	startResult := make(chan error, 1)
	go func() { startResult <- manager.StartServicesContext(ctx, []string{"stack"}) }()

	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, err := os.Stat(started); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("detached start command did not begin")
		}
		time.Sleep(10 * time.Millisecond)
	}

	cancel()
	if err := manager.StopService("stack"); err != nil {
		t.Fatalf("cleanup after canceled start: %v", err)
	}
	if err := <-startResult; !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled start error = %v, want context cancellation", err)
	}
	if _, err := os.Stat(cleaned); err != nil {
		t.Fatalf("stop command did not clean partial external state: %v", err)
	}
	if _, err := os.Stat(finished); !os.IsNotExist(err) {
		t.Fatalf("canceled start command reached completion: %v", err)
	}
	service, _ := manager.GetService("stack")
	if service.Status() != config.StatusStopped {
		t.Fatalf("status after cleanup = %s, want stopped", service.Status())
	}
}

func TestDetachedStartAttachesToAlreadyRunningObservedResource(t *testing.T) {
	directory := t.TempDir()
	running := filepath.Join(directory, "running")
	startInvoked := filepath.Join(directory, "start-invoked")
	if err := os.WriteFile(running, []byte("yes"), 0o600); err != nil {
		t.Fatal(err)
	}
	manager := NewManager(&config.Config{Project: "Detached", Services: map[string]config.Service{
		"stack": {
			Supervision: config.SupervisionDetached,
			Lifecycle: config.LifecycleConfig{
				Start: &config.Action{Command: testutil.Script(t, "write", startInvoked, ""), Dir: directory},
				Stop:  &config.Action{Command: "exit 0", Dir: directory},
				Status: &config.LifecycleStatusConfig{
					CheckConfig: config.CheckConfig{
						Type: config.CheckCommand, Command: testutil.Script(t, "exists", running),
						Interval: time.Hour, Timeout: time.Second,
					},
					StoppedInterval: time.Hour, RunningExitCodes: []int{0}, StoppedExitCodes: []int{1},
				},
			},
		},
	}})
	defer manager.Shutdown()

	if err := manager.StartService("stack"); err != nil {
		t.Fatal(err)
	}
	service, _ := manager.GetService("stack")
	if service.Status() != config.StatusRunning {
		t.Fatalf("attached status = %s, want running", service.Status())
	}
	if !service.LifecycleStatusObserved() {
		t.Fatal("status probe was not recorded")
	}
	if _, err := os.Stat(startInvoked); !os.IsNotExist(err) {
		t.Fatalf("start command ran for an already running resource: %v", err)
	}
}

func TestLifecycleResultHidesSuccessfulProgressButKeepsFailureOutput(t *testing.T) {
	manager := NewManager(&config.Config{Project: "Lifecycle", Services: map[string]config.Service{}})
	defer manager.Shutdown()
	service := NewService("stack", config.Service{}, 100)

	manager.appendLifecycleResult(service, "start", ActionResult{
		Status: ActionSucceeded, ExitCode: 0,
		Stdout: []string{"created"}, Stderr: []string{"Container api Running"},
	})
	logs := strings.Join(service.LogLines(), "\n")
	if strings.Contains(logs, "created") || strings.Contains(logs, "Container api Running") {
		t.Fatalf("successful lifecycle progress leaked into service logs:\n%s", logs)
	}
	if !strings.Contains(logs, "Lifecycle start succeeded") {
		t.Fatalf("successful lifecycle boundary missing:\n%s", logs)
	}

	manager.appendLifecycleResult(service, "stop", ActionResult{
		Status: ActionFailed, ExitCode: 1, Stderr: []string{"permission denied"},
	})
	logs = strings.Join(service.LogLines(), "\n")
	if !strings.Contains(logs, "[stderr] permission denied") {
		t.Fatalf("failed lifecycle diagnostics missing:\n%s", logs)
	}
}

func TestShutdownLeavesDetachedServiceRunningByDefault(t *testing.T) {
	directory := t.TempDir()
	marker := filepath.Join(directory, "running")
	serviceConfig := config.Service{
		Supervision: config.SupervisionDetached,
		Lifecycle: config.LifecycleConfig{
			Start: &config.Action{Command: testutil.Script(t, "write", marker, ""), Dir: directory},
			Stop:  &config.Action{Command: testutil.Script(t, "remove", marker), Dir: directory},
		},
	}
	manager := NewManager(&config.Config{Project: "Detached", Services: map[string]config.Service{"stack": serviceConfig}})
	if err := manager.StartService("stack"); err != nil {
		t.Fatal(err)
	}
	if err := manager.Shutdown(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("detached resource was stopped on exit: %v", err)
	}
}

func TestShutdownDoesNotStopDetachedDependencyExcludedByStopOnExit(t *testing.T) {
	directory := t.TempDir()
	marker := filepath.Join(directory, "running")
	manager := NewManager(&config.Config{Project: "Detached", Services: map[string]config.Service{
		"stack": {
			Supervision: config.SupervisionDetached,
			Lifecycle: config.LifecycleConfig{
				Start: &config.Action{Command: testutil.Script(t, "write", marker, ""), Dir: directory},
				Stop:  &config.Action{Command: testutil.Script(t, "remove", marker), Dir: directory},
			},
		},
		"api": {Command: testutil.Script(t, "sleep", "60s"), DependsOn: []string{"stack"}},
	}})
	if err := manager.StartAll(); err != nil {
		t.Fatal(err)
	}
	if err := manager.Shutdown(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("detached dependency was stopped on exit: %v", err)
	}
}

func TestDetachedStatusReconcilesExternalState(t *testing.T) {
	directory := t.TempDir()
	marker := filepath.Join(directory, "running")
	serviceConfig := config.Service{
		Supervision: config.SupervisionDetached,
		Lifecycle: config.LifecycleConfig{Status: &config.LifecycleStatusConfig{
			CheckConfig:      config.CheckConfig{Type: config.CheckCommand, Command: testutil.Script(t, "exists", marker), Interval: 10 * time.Millisecond, Timeout: time.Second, FailureThreshold: 1},
			StoppedInterval:  10 * time.Millisecond,
			RunningExitCodes: []int{0}, StoppedExitCodes: []int{1},
		}},
	}
	manager := NewManager(&config.Config{Project: "Observed", Services: map[string]config.Service{"stack": serviceConfig}})
	defer manager.Shutdown()
	service, _ := manager.GetService("stack")
	waitForServiceStatus(t, service, config.StatusStopped)
	if err := os.WriteFile(marker, []byte("yes"), 0o600); err != nil {
		t.Fatal(err)
	}
	waitForServiceStatus(t, service, config.StatusRunning)
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	waitForServiceStatus(t, service, config.StatusStopped)
}

func TestDetachedStatusCompletesRunAfterExternalStop(t *testing.T) {
	directory := t.TempDir()
	marker := filepath.Join(directory, "running")
	serviceConfig := config.Service{
		Supervision: config.SupervisionDetached,
		Lifecycle: config.LifecycleConfig{
			Start: &config.Action{Command: testutil.Script(t, "write", marker, ""), Dir: directory},
			Status: &config.LifecycleStatusConfig{CheckConfig: config.CheckConfig{
				Type: config.CheckCommand, Command: testutil.Script(t, "exists", marker), Interval: 10 * time.Millisecond, Timeout: time.Second,
			}, StoppedInterval: 10 * time.Millisecond},
		},
	}
	manager := NewManager(&config.Config{Project: "Observed", Services: map[string]config.Service{"stack": serviceConfig}})
	defer manager.Shutdown()
	if err := manager.StartService("stack"); err != nil {
		t.Fatal(err)
	}
	service, _ := manager.GetService("stack")
	waitForServiceStatus(t, service, config.StatusRunning)
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	waitForServiceStatus(t, service, config.StatusStopped)
	summaries := manager.runs.List(ServiceRunTarget("stack"))
	if len(summaries) != 1 || summaries[0].Live || summaries[0].FinishedAt.IsZero() {
		t.Fatalf("external stop left run live: %#v", summaries)
	}
}

func TestDetachedProcessHealthyWaitsForReadinessNotStatus(t *testing.T) {
	directory := t.TempDir()
	running := filepath.Join(directory, "running")
	ready := filepath.Join(directory, "ready")
	apiStarted := filepath.Join(directory, "api-started")
	if err := os.WriteFile(running, []byte("yes"), 0o600); err != nil {
		t.Fatal(err)
	}
	manager := NewManager(&config.Config{Project: "Dependencies", Services: map[string]config.Service{
		"stack": {
			Supervision: config.SupervisionDetached,
			Lifecycle: config.LifecycleConfig{Status: &config.LifecycleStatusConfig{
				CheckConfig:     config.CheckConfig{Type: config.CheckCommand, Command: testutil.Script(t, "exists", running), Interval: 10 * time.Millisecond, Timeout: time.Second},
				StoppedInterval: 10 * time.Millisecond, RunningExitCodes: []int{0}, StoppedExitCodes: []int{1},
			}},
			HealthCheck: &config.HealthCheckConfig{Readiness: &config.CheckConfig{Type: config.CheckCommand, Command: testutil.Script(t, "exists", ready), Interval: 10 * time.Millisecond, Timeout: time.Second}},
		},
		"api": {
			Command: testutil.Sequence(t, []string{"write", apiStarted, ""}, []string{"sleep", "10s"}), Dir: directory, DependsOn: []string{"stack"},
			DependencyConditions: map[string]config.DependencyConfig{"stack": {Condition: config.DependencyHealthy}},
		},
	}})
	checker := health.NewChecker()
	manager.SetHealthChecker(checker)
	defer manager.Shutdown()
	result := make(chan error, 1)
	go func() { result <- manager.StartServices([]string{"api"}) }()
	stack, _ := manager.GetService("stack")
	waitForServiceStatus(t, stack, config.StatusRunning)
	time.Sleep(50 * time.Millisecond)
	if _, err := os.Stat(apiStarted); !os.IsNotExist(err) {
		t.Fatalf("api started before readiness: %v", err)
	}
	if err := os.WriteFile(ready, []byte("yes"), 0o600); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-result:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("api did not start after detached readiness")
	}
}

func TestDetachedLogFollowerStreamsAndStopsSeparately(t *testing.T) {
	directory := t.TempDir()
	serviceConfig := config.Service{
		Supervision: config.SupervisionDetached,
		Lifecycle: config.LifecycleConfig{
			Start: &config.Action{Command: "exit 0", Dir: directory},
			Stop:  &config.Action{Command: "exit 0", Dir: directory},
			Logs:  &config.Action{Command: testutil.Script(t, "stdout-sleep", "remote log\n", "10s"), Dir: directory},
		},
	}
	manager := NewManager(&config.Config{Project: "Logs", Services: map[string]config.Service{"stack": serviceConfig}})
	defer manager.Shutdown()
	if err := manager.StartService("stack"); err != nil {
		t.Fatal(err)
	}
	service, _ := manager.GetService("stack")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && !strings.Contains(strings.Join(service.LogLines(), ""), "remote log") {
		time.Sleep(10 * time.Millisecond)
	}
	if !strings.Contains(strings.Join(service.LogLines(), ""), "remote log") {
		t.Fatalf("detached logs were not streamed: %v", service.LogLines())
	}
	if err := manager.StopService("stack"); err != nil {
		t.Fatal(err)
	}
	if service.Status() != config.StatusStopped {
		t.Fatalf("status after stop = %s", service.Status())
	}
}

func TestDetachedLogFollowerKeepsOutputBeyondActionBuffer(t *testing.T) {
	var logLines strings.Builder
	for line := 1; line <= 20; line++ {
		fmt.Fprintf(&logLines, "line-%02d\n", line)
	}
	directory := t.TempDir()
	serviceConfig := config.Service{
		Supervision: config.SupervisionDetached,
		Lifecycle: config.LifecycleConfig{
			Start: &config.Action{Command: "exit 0", Dir: directory},
			Logs:  &config.Action{Command: testutil.Script(t, "stdout", logLines.String()), Dir: directory},
		},
	}
	manager := NewManager(&config.Config{Project: "Logs", Services: map[string]config.Service{"stack": serviceConfig}})
	manager.actions.logBufSize = 4
	defer manager.Shutdown()
	if err := manager.StartService("stack"); err != nil {
		t.Fatal(err)
	}
	service, _ := manager.GetService("stack")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && !strings.Contains(strings.Join(service.LogLines(), "\n"), "line-20") {
		time.Sleep(10 * time.Millisecond)
	}
	lines := strings.Join(service.LogLines(), "\n")
	if !strings.Contains(lines, "line-01") || !strings.Contains(lines, "line-20") {
		t.Fatalf("detached stream lost output: %q", lines)
	}
}

func waitForServiceStatus(t *testing.T, service *Service, expected config.ServiceStatus) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if service.Status() == expected {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("service status = %s, want %s", service.Status(), expected)
}

func TestForceStartServicesSkipsDependencyClosure(t *testing.T) {
	manager := NewManager(&config.Config{Project: "Test", Services: map[string]config.Service{
		"database": {Command: testutil.Script(t, "sleep", "60s")},
		"api":      {Command: testutil.Script(t, "sleep", "60s"), DependsOn: []string{"database"}},
	}})
	defer manager.Shutdown()

	if err := manager.ForceStartServices([]string{"api", "api"}); err != nil {
		t.Fatalf("ForceStartServices() error = %v", err)
	}
	api, _ := manager.GetService("api")
	database, _ := manager.GetService("database")
	if api.Status() != config.StatusRunning {
		t.Fatalf("api status = %s", api.Status())
	}
	if database.Status() != config.StatusStopped || database.DesiredRunning() {
		t.Fatalf("dependency was started: status=%s desired=%v", database.Status(), database.DesiredRunning())
	}
}

func TestStopServicesIncludesDependentsAndForceStopDoesNot(t *testing.T) {
	newManager := func(t *testing.T) *Manager {
		t.Helper()
		manager := NewManager(&config.Config{Project: "Test", Services: map[string]config.Service{
			"backend":  {Command: testutil.Script(t, "sleep", "60s")},
			"frontend": {Command: testutil.Script(t, "sleep", "60s"), DependsOn: []string{"backend"}},
			"browser":  {Command: testutil.Script(t, "sleep", "60s"), DependsOn: []string{"frontend"}},
			"worker":   {Command: testutil.Script(t, "sleep", "60s")},
		}})
		if err := manager.ForceStartServices([]string{"backend", "frontend", "browser", "worker"}); err != nil {
			manager.Shutdown()
			t.Fatal(err)
		}
		return manager
	}

	t.Run("normal stop includes transitive dependents", func(t *testing.T) {
		manager := newManager(t)
		defer manager.Shutdown()
		if err := manager.StopServices([]string{"backend"}); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"backend", "frontend", "browser"} {
			svc, _ := manager.GetService(name)
			if svc.Status() != config.StatusStopped {
				t.Errorf("%s status = %s, want stopped", name, svc.Status())
			}
		}
		worker, _ := manager.GetService("worker")
		if worker.Status() != config.StatusRunning {
			t.Fatalf("unrelated worker status = %s, want running", worker.Status())
		}
	})

	t.Run("force stop leaves dependents running", func(t *testing.T) {
		manager := newManager(t)
		defer manager.Shutdown()
		if err := manager.ForceStopServices([]string{"backend"}); err != nil {
			t.Fatal(err)
		}
		backend, _ := manager.GetService("backend")
		if backend.Status() != config.StatusStopped {
			t.Fatalf("backend status = %s, want stopped", backend.Status())
		}
		for _, name := range []string{"frontend", "browser", "worker"} {
			svc, _ := manager.GetService(name)
			if svc.Status() != config.StatusRunning {
				t.Errorf("%s status = %s, want running", name, svc.Status())
			}
		}
	})
}

func TestExpandWithDependenciesLimitsBatchStartToRequestedClosure(t *testing.T) {
	manager := NewManager(&config.Config{Project: "Test", Services: map[string]config.Service{
		"database": {Command: "run database"},
		"api":      {Command: "run api", DependsOn: []string{"database"}},
		"worker":   {Command: "run worker", DependsOn: []string{"api"}},
		"web":      {Command: "run web"},
	}})

	selected, err := manager.expandWithDependencies([]string{"worker"})
	if err != nil {
		t.Fatalf("expandWithDependencies failed: %v", err)
	}
	for _, expected := range []string{"database", "api", "worker"} {
		if !selected[expected] {
			t.Errorf("dependency closure does not contain %q", expected)
		}
	}
	if selected["web"] {
		t.Error("unrelated service was included in dependency closure")
	}
}

func TestCompletionAndLogReadyDependencyConditions(t *testing.T) {
	t.Run("completed successfully", func(t *testing.T) {
		manager := NewManager(&config.Config{Project: "Test", Services: map[string]config.Service{
			"migration": {Command: testutil.Sequence(t, []string{"sleep", "50ms"}, []string{"exit", "7"}), SuccessExitCodes: []int{7}},
			"api": {
				Command: testutil.Script(t, "sleep", "60s"), DependsOn: []string{"migration"},
				DependencyConditions: map[string]config.DependencyConfig{"migration": {Condition: config.DependencyCompletedSuccessfully}},
			},
		}})
		defer manager.Shutdown()
		if err := manager.StartServices([]string{"api"}); err != nil {
			t.Fatalf("StartServices() error = %v", err)
		}
		migration, _ := manager.GetService("migration")
		api, _ := manager.GetService("api")
		if state := migration.GetState(); !state.Completed || state.ExitCode != 7 {
			t.Fatalf("migration state = %#v", state)
		}
		if migration.DesiredRunning() {
			t.Fatal("completed one-shot dependency remained queued for restart")
		}
		if api.Status() != config.StatusRunning {
			t.Fatalf("api status = %s", api.Status())
		}
	})

	t.Run("failed completion skips dependent", func(t *testing.T) {
		manager := NewManager(&config.Config{Project: "Test", Services: map[string]config.Service{
			"migration": {Command: "exit 2"},
			"api": {
				Command: testutil.Script(t, "sleep", "60s"), DependsOn: []string{"migration"},
				DependencyConditions: map[string]config.DependencyConfig{"migration": {Condition: config.DependencyCompletedSuccessfully}},
			},
		}})
		defer manager.Shutdown()
		err := manager.StartServices([]string{"api"})
		if err == nil || !strings.Contains(err.Error(), "exit code 2") {
			t.Fatalf("completion error = %v", err)
		}
		api, _ := manager.GetService("api")
		if api.Status() != config.StatusStopped {
			t.Fatalf("skipped api status = %s", api.Status())
		}
	})

	t.Run("log ready", func(t *testing.T) {
		manager := NewManager(&config.Config{Project: "Test", Services: map[string]config.Service{
			"server": {Command: testutil.Sequence(t, []string{"echo", "booting"}, []string{"sleep", "50ms"}, []string{"echo", "READY on 9000"}, []string{"sleep", "60s"}), ReadyLogLine: `READY on \d+`},
			"api": {
				Command: testutil.Script(t, "sleep", "60s"), DependsOn: []string{"server"},
				DependencyConditions: map[string]config.DependencyConfig{"server": {Condition: config.DependencyLogReady}},
			},
		}})
		defer manager.Shutdown()
		if err := manager.StartServices([]string{"api"}); err != nil {
			t.Fatalf("StartServices() error = %v", err)
		}
		api, _ := manager.GetService("api")
		if api.Status() != config.StatusRunning {
			t.Fatalf("api status = %s", api.Status())
		}
	})

	t.Run("log ready without newline", func(t *testing.T) {
		manager := NewManager(&config.Config{Project: "Test", Services: map[string]config.Service{
			"server": {Command: testutil.Script(t, "stdout-sleep", "READY", "60s"), ReadyLogLine: "READY"},
		}})
		defer manager.Shutdown()
		if err := manager.StartService("server"); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if err := manager.waitForDependencyCondition(ctx, "server", config.DependencyLogReady); err != nil {
			t.Fatalf("partial readiness marker was missed: %v", err)
		}
	})

	t.Run("log ready ignores previous run", func(t *testing.T) {
		manager := NewManager(&config.Config{Project: "Test", Services: map[string]config.Service{
			"server": {Command: testutil.Script(t, "sleep", "60s"), ReadyLogLine: "READY"},
		}})
		defer manager.Shutdown()
		service, _ := manager.GetService("server")
		service.SetStatus(config.StatusStarting)
		service.AppendLog("READY")
		service.RecordExit(0, nil)
		service.SetStatus(config.StatusStopped)
		service.SetStatus(config.StatusStarting)
		service.SetStatus(config.StatusRunning)
		ctx, cancel := context.WithTimeout(t.Context(), 150*time.Millisecond)
		defer cancel()
		if err := manager.waitForDependencyCondition(ctx, "server", config.DependencyLogReady); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("previous run released readiness gate: %v", err)
		}
		service.AppendLog("READY")
		if err := manager.waitForDependencyCondition(t.Context(), "server", config.DependencyLogReady); err != nil {
			t.Fatalf("current run did not satisfy readiness: %v", err)
		}
	})
}

func TestOnFailureRecoveryHonorsRestartLimit(t *testing.T) {
	directory := t.TempDir()
	countPath := filepath.Join(directory, "count")
	manager := NewManager(&config.Config{Project: "Test", Services: map[string]config.Service{
		"worker": {
			Command: testutil.Sequence(t, []string{"append", countPath, "x"}, []string{"exit", "1"}), Env: map[string]string{"COUNT_FILE": countPath},
			Availability: config.AvailabilityConfig{Restart: "on_failure", Backoff: 10 * time.Millisecond, MaxRestarts: 2},
		},
	}})
	defer manager.Shutdown()
	if err := manager.StartService("worker"); err != nil {
		t.Fatal(err)
	}
	worker, _ := manager.GetService("worker")
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		state := worker.GetState()
		data, _ := os.ReadFile(countPath)
		if len(data) == 3 && state.Completed && state.RestartCount == 2 && worker.Status() == config.StatusStopped {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	state := worker.GetState()
	if !state.Completed || state.RestartCount != 2 || worker.Status() != config.StatusStopped {
		t.Fatalf("final worker state = %#v, status %s", state, worker.Status())
	}
	data, err := os.ReadFile(countPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "xxx" {
		t.Fatalf("process ran %d times, want 3", len(data))
	}
}

func TestStartAndStopAppendLifecycleBoundaries(t *testing.T) {
	manager := NewManager(&config.Config{Project: "Test", Services: map[string]config.Service{
		"api": {Command: testutil.Script(t, "sleep", "60s")},
	}})
	defer manager.Shutdown()
	if err := manager.StartService("api"); err != nil {
		t.Fatal(err)
	}
	if err := manager.StopService("api"); err != nil {
		t.Fatal(err)
	}

	api, _ := manager.GetService("api")
	logs := strings.Join(api.LogLines(), "\n")
	for _, expected := range []string{
		"[Kranz] Starting",
		"[Kranz] Started · PID ",
		"[Kranz] Stopping",
		"[Kranz] Stopped",
	} {
		if !strings.Contains(logs, expected) {
			t.Errorf("lifecycle logs do not contain %q:\n%s", expected, logs)
		}
	}
}

func TestApplyConfigPreservesUnchangedProcessesAndReconcilesChanges(t *testing.T) {
	manager := NewManager(&config.Config{Project: "Test", Services: map[string]config.Service{
		"stable":  {Command: testutil.Script(t, "sleep", "60s")},
		"changed": {Command: testutil.Script(t, "sleep", "60s")},
		"removed": {Command: testutil.Script(t, "sleep", "60s")},
	}})
	defer manager.Shutdown()
	if err := manager.StartAll(); err != nil {
		t.Fatal(err)
	}
	stableBefore, _ := manager.GetService("stable")
	changedBefore, _ := manager.GetService("changed")
	stablePID, changedPID := stableBefore.PID(), changedBefore.PID()

	result, err := manager.ApplyConfig(&config.Config{Project: "Test", Services: map[string]config.Service{
		"stable":  {Command: testutil.Script(t, "sleep", "60s")},
		"changed": {Command: testutil.Script(t, "sleep", "61s")},
		"added":   {Command: testutil.Script(t, "sleep", "60s")},
	}})
	if err != nil {
		t.Fatal(err)
	}
	stableAfter, _ := manager.GetService("stable")
	changedAfter, _ := manager.GetService("changed")
	added, _ := manager.GetService("added")
	if stableAfter != stableBefore || stableAfter.PID() != stablePID {
		t.Fatalf("unchanged service restarted: before PID %d after PID %d", stablePID, stableAfter.PID())
	}
	if changedAfter != changedBefore || changedAfter.PID() != changedPID {
		t.Fatalf("changed running service did not keep its snapshot: before PID %d after PID %d", changedPID, changedAfter.PID())
	}
	if _, exists := manager.GetService("removed"); !exists || added.Status() != config.StatusStopped {
		t.Fatalf("pending removal/safe addition reconciliation failed; result %#v", result)
	}
	if len(result.Pending) != 2 {
		t.Fatalf("reload result = %#v", result)
	}
	if err := manager.RestartServices([]string{"changed", "removed"}); err != nil {
		t.Fatal(err)
	}
	changedAfter, _ = manager.GetService("changed")
	if changedAfter == changedBefore || changedAfter.PID() == 0 || changedAfter.PID() == changedPID {
		t.Fatalf("explicit restart did not adopt desired config: before PID %d after PID %d", changedPID, changedAfter.PID())
	}
	if _, exists := manager.GetService("removed"); exists {
		t.Fatal("explicit restart did not confirm pending removal")
	}
}

func TestApplyConfigDoesNotTransferProcessToNewStableIdentity(t *testing.T) {
	current := &config.Config{Project: "Test", Services: map[string]config.Service{
		"api": {Command: testutil.Script(t, "sleep", "60s")},
	}, ServiceMetadata: map[string]config.EffectiveService{
		"api": {ID: "svc_old", SourceID: "src_old", SourceName: "api", DisplayName: "api"},
	}}
	manager := NewManager(current)
	defer manager.Shutdown()
	if err := manager.StartService("api"); err != nil {
		t.Fatal(err)
	}
	before, _ := manager.GetService("api")
	pid := before.PID()
	next := &config.Config{Project: "Test", Services: map[string]config.Service{
		"api": {Command: testutil.Script(t, "sleep", "60s")},
	}, ServiceMetadata: map[string]config.EffectiveService{
		"api": {ID: "svc_new", SourceID: "src_new", SourceName: "api", DisplayName: "api"},
	}}
	result, err := manager.ApplyConfig(next)
	if err != nil {
		t.Fatal(err)
	}
	after, _ := manager.GetService("api")
	if after != before || after.PID() != pid || len(result.Pending) != 2 {
		t.Fatalf("process ownership changed during reload: pid=%d result=%#v", after.PID(), result)
	}
	if got := manager.ServiceIdentity("api").ID; got != "svc_old" {
		t.Fatalf("accepted identity = %q, want svc_old", got)
	}
	if err := manager.RestartService("api"); err != nil {
		t.Fatal(err)
	}
	if got := manager.ServiceIdentity("api").ID; got != "svc_new" {
		t.Fatalf("confirmed restart identity = %q, want svc_new", got)
	}
}

func TestPendingRestartRollsBackAcceptedSnapshotWhenStartFails(t *testing.T) {
	current := &config.Config{Project: "Test", Services: map[string]config.Service{
		"api": {Command: testutil.Script(t, "sleep", "60s")},
	}, ServiceMetadata: map[string]config.EffectiveService{
		"api": {ID: "svc_api", SourceID: "src_api", SourceName: "api", DisplayName: "api"},
	}}
	manager := NewManager(current)
	defer manager.Shutdown()
	if err := manager.StartService("api"); err != nil {
		t.Fatal(err)
	}
	next := &config.Config{Project: "Test", Services: map[string]config.Service{
		"api": {},
	}, ServiceMetadata: current.ServiceMetadata}
	if _, err := manager.ApplyConfig(next); err != nil {
		t.Fatal(err)
	}
	if err := manager.RestartService("api"); err == nil {
		t.Fatal("restart with no start capability unexpectedly succeeded")
	}
	if got := manager.Config().Services["api"].Command; got != current.Services["api"].Command {
		t.Fatalf("accepted snapshot was not rolled back: command=%q", got)
	}
	if len(manager.PendingChanges()) != 1 {
		t.Fatalf("pending change was lost after rollback: %#v", manager.PendingChanges())
	}
}

func TestApplyConfigDoesNotRestartServiceForActionOnlyChanges(t *testing.T) {
	manager := NewManager(&config.Config{Project: "Test", Services: map[string]config.Service{
		"api": {Command: testutil.Script(t, "sleep", "60s"), Actions: map[string]config.Action{
			"migrate": {Command: "migrate-v1"},
		}},
	}})
	defer manager.Shutdown()
	if err := manager.StartService("api"); err != nil {
		t.Fatal(err)
	}
	before, _ := manager.GetService("api")
	pid := before.PID()

	result, err := manager.ApplyConfig(&config.Config{Project: "Test", Services: map[string]config.Service{
		"api": {Command: testutil.Script(t, "sleep", "60s"), Actions: map[string]config.Action{
			"migrate": {Command: "migrate-v2"},
		}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	after, _ := manager.GetService("api")
	if after != before || after.PID() != pid {
		t.Fatalf("action-only reload restarted service: before PID %d after PID %d", pid, after.PID())
	}
	if len(result.Updated) != 0 {
		t.Fatalf("action-only reload result = %#v", result)
	}
	if got := manager.cfg.Services["api"].Actions["migrate"].Command; got != "migrate-v2" {
		t.Fatalf("manager action config = %q", got)
	}
}

func TestApplyConfigHotReloadsYAMLActionOrder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kranz.yaml")
	load := func(names []string) *config.Config {
		t.Helper()
		content := "project: Test\nservices:\n  api:\n    command: " + testutil.YAMLScalar(testutil.Script(t, "sleep", "60s")) + "\n    actions:\n"
		for _, name := range names {
			content += "      " + name + ":\n        command: exit 0\n"
		}
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		cfg, err := config.Load(path)
		if err != nil {
			t.Fatal(err)
		}
		return cfg
	}
	initial := []string{"lint", "version"}
	for _, tc := range []struct {
		name  string
		order []string
	}{
		{"add", []string{"lint", "test", "version"}},
		{"reorder", []string{"version", "lint"}},
		{"remove", []string{"version"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			manager := NewManager(load(initial))
			defer manager.Shutdown()
			if err := manager.StartService("api"); err != nil {
				t.Fatal(err)
			}
			before, _ := manager.GetService("api")
			pid := before.PID()
			result, err := manager.ApplyConfig(load(tc.order))
			if err != nil {
				t.Fatal(err)
			}
			if len(result.Pending) != 0 || len(manager.PendingChanges()) != 0 {
				t.Fatalf("action-only reload requires restart: %#v", result)
			}
			after, _ := manager.GetService("api")
			if after != before || after.PID() != pid {
				t.Fatal("action-only reload replaced the running service")
			}
			if got := manager.Config().Services["api"].ActionNames(); !reflect.DeepEqual(got, tc.order) {
				t.Fatalf("action order = %v, want %v", got, tc.order)
			}
			id := config.ActionID{OwnerKind: config.ActionOwnerService, Owner: "api", Name: tc.order[0]}
			if tc.name == "add" {
				id.Name = "test"
			}
			if _, err := manager.RunAction(t.Context(), id); err != nil {
				t.Fatalf("reloaded action cannot run: %v", err)
			}
			removed := config.ActionID{OwnerKind: config.ActionOwnerService, Owner: "api", Name: "lint"}
			if tc.name == "remove" {
				if _, err := manager.RunAction(t.Context(), removed); err == nil {
					t.Fatal("removed action is still executable")
				}
			}
		})
	}
}

func TestApplyConfigUpdatesDetachedDefinitionWithoutCyclingResource(t *testing.T) {
	directory := t.TempDir()
	marker := filepath.Join(directory, "running")
	start := &config.Action{Command: testutil.Script(t, "write", marker, ""), Dir: directory}
	manager := NewManager(&config.Config{Project: "Detached", Services: map[string]config.Service{
		"stack": {Supervision: config.SupervisionDetached, Lifecycle: config.LifecycleConfig{Start: start, Stop: &config.Action{Command: testutil.Script(t, "remove", marker)}}},
	}})
	defer manager.Shutdown()
	if err := manager.StartService("stack"); err != nil {
		t.Fatal(err)
	}
	before, _ := manager.GetService("stack")
	result, err := manager.ApplyConfig(&config.Config{Project: "Detached", Services: map[string]config.Service{
		"stack": {Supervision: config.SupervisionDetached, Lifecycle: config.LifecycleConfig{Start: start, Stop: &config.Action{Command: testutil.Script(t, "stdout", "stopped")}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	after, _ := manager.GetService("stack")
	if after != before || after.Status() != config.StatusRunning || len(result.Pending) != 1 {
		t.Fatalf("detached reload state = %s, result = %#v", after.Status(), result)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("detached resource was cycled during reload: %v", err)
	}
	if err := manager.RestartService("stack"); err != nil {
		t.Fatal(err)
	}
	after, _ = manager.GetService("stack")
	if after == before || after.Config.Lifecycle.Stop.Command != testutil.Script(t, "stdout", "stopped") {
		t.Fatal("explicit restart did not adopt detached definition")
	}
}

func TestApplyConfigUpdatesRunningPortPolicyWithoutRestart(t *testing.T) {
	initial := config.Service{Command: testutil.Script(t, "sleep", "60s"), Ports: []int{45000}}
	manager := NewManager(&config.Config{Project: "Test", Services: map[string]config.Service{"api": initial}})
	defer manager.Shutdown()
	if err := manager.StartService("api"); err != nil {
		t.Fatal(err)
	}
	before, _ := manager.GetService("api")
	pid := before.PID()
	next := initial
	next.Ports = nil
	result, err := manager.ApplyConfig(&config.Config{Project: "Test", Services: map[string]config.Service{"api": next}})
	if err != nil {
		t.Fatal(err)
	}
	after, _ := manager.GetService("api")
	ports, _ := after.PortConfig()
	if after != before || after.PID() != pid || len(ports) != 0 || !after.PortDiscoveryEnabled() || len(result.Pending) != 0 {
		t.Fatalf("port-only reload replaced process or kept stale hints: ports=%v pending=%#v", ports, result.Pending)
	}
}

func TestDisablingPortDiscoveryClearsPortsAndRejectsInFlightScan(t *testing.T) {
	enabled, disabled := true, false
	initial := config.Service{Command: testutil.Script(t, "sleep", "60s"), DetectPorts: &enabled}
	manager := NewManager(&config.Config{Project: "Test", Services: map[string]config.Service{"api": initial}})
	defer manager.Shutdown()
	if err := manager.StartService("api"); err != nil {
		t.Fatal(err)
	}
	svc, _ := manager.GetService("api")
	_, generation, running := svc.discoveryTarget()
	if !running || !svc.updateDetectedPortsJournalled(generation, []int{41234}) {
		t.Fatal("failed to seed detected ports")
	}
	_, _, before, _ := manager.journal.Since(0, 0)
	next := initial
	next.DetectPorts = &disabled
	if _, err := manager.ApplyConfig(&config.Config{Project: "Test", Services: map[string]config.Service{"api": next}}); err != nil {
		t.Fatal(err)
	}
	if svc.updateDetectedPortsJournalled(generation, []int{41234}) || len(svc.DetectedPorts()) != 0 {
		t.Fatal("in-flight scan restored disabled detected ports")
	}
	changes, _, _, _ := manager.journal.Since(before, 0)
	foundRemoval := false
	for _, change := range changes {
		if change.Kind == TransitionServicePorts && change.Service == "api" && change.From == "41234" && change.To == "none" {
			foundRemoval = true
		}
	}
	if !foundRemoval {
		t.Fatalf("port removal transition missing: %#v", changes)
	}
}

func TestApplyConfigCanRemoveObserveOnlyDetachedService(t *testing.T) {
	manager := NewManager(&config.Config{Project: "Observed", Services: map[string]config.Service{
		"stack": {Supervision: config.SupervisionDetached, Lifecycle: config.LifecycleConfig{Status: &config.LifecycleStatusConfig{
			CheckConfig: config.CheckConfig{Type: config.CheckCommand, Command: "exit 0", Interval: time.Hour, Timeout: time.Second},
		}}},
	}})
	defer manager.Shutdown()
	result, err := manager.ApplyConfig(&config.Config{Project: "Observed", Services: map[string]config.Service{
		"placeholder": {Command: "exit 0"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := manager.GetService("stack"); !exists || len(result.Pending) != 1 || result.Pending[0].Kind != "remove" {
		t.Fatalf("observe-only removal result = %#v", result)
	}
	if err := manager.RestartService("stack"); err != nil {
		t.Fatal(err)
	}
	if _, exists := manager.GetService("stack"); exists {
		t.Fatal("explicit restart did not detach removed observe-only service")
	}
}

func TestRestartAdoptsRenameAndAddNameCollision(t *testing.T) {
	current := &config.Config{Project: "Test", Services: map[string]config.Service{
		"api": {Command: testutil.Script(t, "sleep", "60s")},
	}, ServiceMetadata: map[string]config.EffectiveService{
		"api": {ID: "svc_old", SourceID: "src_old", SourceName: "api", DisplayName: "api"},
	}}
	manager := NewManager(current)
	defer manager.Shutdown()
	if err := manager.StartService("api"); err != nil {
		t.Fatal(err)
	}
	before, _ := manager.GetService("api")
	oldPID := before.PID()

	// A reload moves the running api to web/api while a different service takes
	// the freed api name. Both pending changes share the display name api.
	next := &config.Config{Project: "Test", Services: map[string]config.Service{
		"web/api": {Command: testutil.Script(t, "sleep", "60s")},
		"api":     {Command: testutil.Script(t, "sleep", "60s")},
	}, ServiceMetadata: map[string]config.EffectiveService{
		"web/api": {ID: "svc_old", SourceID: "src_old", SourceName: "api", DisplayName: "web/api"},
		"api":     {ID: "svc_new", SourceID: "src_new", SourceName: "api", DisplayName: "api"},
	}}
	result, err := manager.ApplyConfig(next)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Pending) != 2 {
		t.Fatalf("collision pending = %#v", result.Pending)
	}
	if err := manager.RestartService("api"); err != nil {
		t.Fatal(err)
	}
	renamed, ok := manager.GetService("web/api")
	if !ok || renamed.Status() != config.StatusRunning || renamed.PID() == 0 || renamed.PID() == oldPID {
		t.Fatalf("renamed service lost: %#v", renamed)
	}
	if got := manager.ServiceIdentity("web/api").ID; got != "svc_old" {
		t.Fatalf("renamed identity = %q, want svc_old", got)
	}
	added, ok := manager.GetService("api")
	if !ok || added.Status() != config.StatusRunning || added.PID() == 0 || added.PID() == oldPID {
		t.Fatalf("new service did not take the freed name: %#v", added)
	}
	if got := manager.ServiceIdentity("api").ID; got != "svc_new" {
		t.Fatalf("added identity = %q, want svc_new", got)
	}
	if len(manager.PendingChanges()) != 0 {
		t.Fatalf("collision adoption left pending changes: %#v", manager.PendingChanges())
	}
}

func TestReloadKeepsRunningServiceWhenStoppedRenameTakesItsName(t *testing.T) {
	current := &config.Config{Project: "Test", Services: map[string]config.Service{
		"former": {Command: "exit 0"},
		"active": {Command: testutil.Script(t, "sleep", "60s")},
	}, ServiceMetadata: map[string]config.EffectiveService{
		"former": {ID: "svc_former", SourceID: "source_a", SourceName: "former", DisplayName: "former"},
		"active": {ID: "svc_active", SourceID: "source_b", SourceName: "active", DisplayName: "active"},
	}}
	manager := NewManager(current)
	defer manager.Shutdown()
	if err := manager.StartService("active"); err != nil {
		t.Fatal(err)
	}
	active, _ := manager.GetService("active")
	pid := active.PID()
	next := &config.Config{Project: "Test", Services: map[string]config.Service{
		"active": {Command: "exit 0"},
	}, ServiceMetadata: map[string]config.EffectiveService{
		"active": {ID: "svc_former", SourceID: "source_a", SourceName: "former", DisplayName: "active"},
	}}
	if _, err := manager.ApplyConfig(next); err != nil {
		t.Fatal(err)
	}
	stillActive, ok := manager.GetService("active")
	if !ok || stillActive != active || stillActive.PID() != pid || stillActive.Status() != config.StatusRunning {
		t.Fatalf("running service was replaced during reload: %#v", stillActive)
	}
	if _, ok := manager.GetService("former"); !ok {
		t.Fatal("pending rename lost its original service")
	}
	if err := manager.RestartService("former"); err != nil {
		t.Fatal(err)
	}
	stillActive, ok = manager.GetService("active")
	if !ok || stillActive != active || stillActive.PID() != pid || stillActive.Status() != config.StatusRunning {
		t.Fatalf("pending rename adoption replaced the running service: %#v", stillActive)
	}
	if _, ok := manager.GetService("former"); !ok {
		t.Fatal("pending rename adoption lost the original service")
	}
	if len(manager.PendingChanges()) == 0 {
		t.Fatal("blocked rename was marked as adopted")
	}
	if err := manager.StopService("active"); err != nil {
		t.Fatal(err)
	}
	if err := manager.RestartService("former"); err != nil {
		t.Fatal(err)
	}
	stillActive, ok = manager.GetService("active")
	if !ok || stillActive != active {
		t.Fatal("pending rename adoption replaced the stopped occupant")
	}
}

func TestApplyConfigHotAppliesDetachedDefinitionWithoutStopCommand(t *testing.T) {
	directory := t.TempDir()
	marker := filepath.Join(directory, "running")
	// The updated start appends a byte to counter instead of touching marker.
	// Creating the file is idempotent, so a recycled resource would leave the marker check
	// passing; a counter line is evidence the start command actually ran.
	counter := filepath.Join(directory, "start-ran")
	manager := NewManager(&config.Config{Project: "Detached", Services: map[string]config.Service{
		"stack": {Supervision: config.SupervisionDetached, Lifecycle: config.LifecycleConfig{
			Start: &config.Action{Command: testutil.Script(t, "write", marker, ""), Dir: directory},
		}},
	}})
	defer manager.Shutdown()
	if err := manager.StartService("stack"); err != nil {
		t.Fatal(err)
	}
	before, _ := manager.GetService("stack")

	result, err := manager.ApplyConfig(&config.Config{Project: "Detached", Services: map[string]config.Service{
		"stack": {Supervision: config.SupervisionDetached, Lifecycle: config.LifecycleConfig{
			Start: &config.Action{Command: testutil.Script(t, "append", counter, "x"), Dir: directory},
		}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	after, _ := manager.GetService("stack")
	if after == before || after.Status() != config.StatusRunning {
		t.Fatalf("detached no-stop reload state = %s", after.Status())
	}
	if len(result.Pending) != 0 || len(result.Updated) != 1 || result.Updated[0] != "stack" {
		t.Fatalf("detached no-stop reload result = %#v", result)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("detached resource disappeared during reload: %v", err)
	}
	if data, err := os.ReadFile(counter); err == nil && len(data) > 0 {
		t.Fatalf("detached resource was cycled during reload: start command ran %d times", len(data))
	}
	if after.Config.Lifecycle.Start.Command != testutil.Script(t, "append", counter, "x") {
		t.Fatalf("detached definition was not updated: %q", after.Config.Lifecycle.Start.Command)
	}
}

func TestDetachedRenamePreservesRunCatalog(t *testing.T) {
	directory := t.TempDir()
	definition := config.Service{Supervision: config.SupervisionDetached, Lifecycle: config.LifecycleConfig{
		Start: &config.Action{Command: "exit 0", Dir: directory},
	}}
	current := &config.Config{Project: "Detached", Services: map[string]config.Service{"old": definition},
		ServiceMetadata: map[string]config.EffectiveService{"old": {ID: "svc_1", SourceID: "source_1", SourceName: "old", DisplayName: "old"}}}
	manager := NewManager(current)
	defer manager.Shutdown()
	if err := manager.StartService("old"); err != nil {
		t.Fatal(err)
	}
	before, _ := manager.GetService("old")
	before.AppendLog("retained output")
	next := &config.Config{Project: "Detached", Services: map[string]config.Service{"new": definition},
		ServiceMetadata: map[string]config.EffectiveService{"new": {ID: "svc_1", SourceID: "source_1", SourceName: "old", DisplayName: "new"}}}
	if _, err := manager.ApplyConfig(next); err != nil {
		t.Fatal(err)
	}
	after, ok := manager.GetService("new")
	if !ok || after.Run() != 1 || len(after.LogLines()) == 0 {
		t.Fatalf("renamed service lost its run or output: %#v", after)
	}
	summaries := manager.runs.List(ServiceRunTarget("new"))
	if len(summaries) != 1 || summaries[0].Run != 1 || summaries[0].Target.Name != "new" || summaries[0].Output.CapturedLines == 0 {
		t.Fatalf("renamed run catalog = %#v", summaries)
	}
}

// RestartAll must apply the same pending-removal skip as RestartServices.
// Without it, a running detached resource that declares no stop command aborts
// the whole restart on "has no stop capability" before its removal is adopted.
func TestRestartAllSkipsPendingRemovalOfUnstoppableDetachedService(t *testing.T) {
	directory := t.TempDir()
	marker := filepath.Join(directory, "running")
	manager := NewManager(&config.Config{Project: "Detached", Services: map[string]config.Service{
		"stack": {Supervision: config.SupervisionDetached, Lifecycle: config.LifecycleConfig{
			Start: &config.Action{Command: testutil.Script(t, "write", marker, ""), Dir: directory},
		}},
		"worker": {Command: testutil.Script(t, "sleep", "60s")},
	}})
	defer manager.Shutdown()
	if err := manager.StartService("stack"); err != nil {
		t.Fatal(err)
	}
	if err := manager.StartService("worker"); err != nil {
		t.Fatal(err)
	}

	// The reload drops the unstoppable detached resource: it stays running and
	// becomes a pending removal until an explicit restart adopts it.
	result, err := manager.ApplyConfig(&config.Config{Project: "Detached", Services: map[string]config.Service{
		"worker": {Command: testutil.Script(t, "sleep", "60s")},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Pending) != 1 || result.Pending[0].Kind != "remove" {
		t.Fatalf("pending = %#v", result.Pending)
	}
	if err := manager.RestartAll(); err != nil {
		t.Fatalf("RestartAll aborted on an unstoppable pending removal: %v", err)
	}
	if _, exists := manager.GetService("stack"); exists {
		t.Fatal("RestartAll did not adopt the pending removal")
	}
	if len(manager.PendingChanges()) != 0 {
		t.Fatalf("pending changes left after RestartAll: %#v", manager.PendingChanges())
	}
	worker, ok := manager.GetService("worker")
	if !ok || worker.Status() != config.StatusRunning {
		t.Fatalf("worker was not restarted: %#v", worker)
	}
}

func TestApplyConfigPendingAdoptionDoesNotAliasProvenance(t *testing.T) {
	current := &config.Config{
		Project:  "Test",
		Services: map[string]config.Service{"api": {Command: testutil.Script(t, "sleep", "60s")}},
		ServiceMetadata: map[string]config.EffectiveService{
			"api": {ID: "svc_api", SourceID: "src_api", SourceName: "api", DisplayName: "api"},
		},
		Provenance: []config.FieldProvenance{
			{ServiceID: "svc_api", FieldPath: "command", ValueSourceID: "src_api"},
			{ServiceID: "svc_other", FieldPath: "ports", ValueSourceID: "src_other"},
		},
	}
	manager := NewManager(current)
	defer manager.Shutdown()
	if err := manager.StartService("api"); err != nil {
		t.Fatal(err)
	}

	next := &config.Config{
		Project:         "Test",
		Services:        map[string]config.Service{"api": {Command: testutil.Script(t, "sleep", "61s")}},
		ServiceMetadata: current.ServiceMetadata,
		Provenance: []config.FieldProvenance{
			{ServiceID: "svc_api", FieldPath: "command", ValueSourceID: "src_api"},
			{ServiceID: "svc_api", FieldPath: "ports", ValueSourceID: "src_api"},
			{ServiceID: "svc_next", FieldPath: "env", ValueSourceID: "src_next"},
		},
	}
	before := append([]config.FieldProvenance(nil), next.Provenance...)
	if _, err := manager.ApplyConfig(next); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(next.Provenance, before) {
		t.Fatalf("ApplyConfig rewrote the desired provenance: %#v", next.Provenance)
	}
	if err := manager.RestartService("api"); err != nil {
		t.Fatal(err)
	}
	seen := make(map[string]bool)
	for _, entry := range manager.Config().Provenance {
		key := entry.ServiceID + "/" + entry.FieldPath
		if seen[key] {
			t.Fatalf("duplicate provenance after adoption: %q in %#v", key, manager.Config().Provenance)
		}
		seen[key] = true
	}
}

func TestPendingRestartForgetsChangedPrerequisite(t *testing.T) {
	directory := t.TempDir()
	counter := filepath.Join(directory, "runs")
	serviceConfig := func(serviceCommand, prepareCommand string) config.Service {
		return config.Service{
			Command: serviceCommand,
			Actions: map[string]config.Action{
				"prepare": {Command: prepareCommand, Dir: directory},
			},
			BeforeStart: []config.Prerequisite{{Action: "prepare"}},
		}
	}
	manager := NewManager(&config.Config{Project: "Test", Services: map[string]config.Service{
		"api": serviceConfig(testutil.Script(t, "sleep", "60s"), testutil.Script(t, "append", counter, "a\n")),
	}})
	defer manager.Shutdown()
	if err := manager.StartService("api"); err != nil {
		t.Fatal(err)
	}
	if got := countFileLines(t, counter); got != 1 {
		t.Fatalf("prerequisite runs after first start = %d, want 1", got)
	}

	next := &config.Config{Project: "Test", Services: map[string]config.Service{
		"api": serviceConfig(testutil.Script(t, "sleep", "61s"), testutil.Script(t, "append", counter, "b\n")),
	}}
	if _, err := manager.ApplyConfig(next); err != nil {
		t.Fatal(err)
	}
	if err := manager.RestartService("api"); err != nil {
		t.Fatal(err)
	}
	if got := countFileLines(t, counter); got != 2 {
		t.Fatalf("changed prerequisite did not run again after adoption: %d runs", got)
	}
}

func countFileLines(t *testing.T, path string) int {
	t.Helper()
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return strings.Count(string(contents), "\n")
}

func TestExitOnEndRequestsProjectTerminationAndStopsPeers(t *testing.T) {
	manager := NewManager(&config.Config{Project: "Test", Services: map[string]config.Service{
		"peer": {Command: testutil.Script(t, "sleep", "60s")},
		"task": {Command: testutil.Sequence(t, []string{"sleep", "50ms"}, []string{"exit", "3"}), Availability: config.AvailabilityConfig{ExitOnEnd: true}},
	}})
	defer manager.Shutdown()
	if err := manager.StartAll(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		requested, code := manager.ProjectExitRequested()
		peer, _ := manager.GetService("peer")
		if requested && code == 3 && peer.Status() == config.StatusStopped {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	requested, code := manager.ProjectExitRequested()
	peer, _ := manager.GetService("peer")
	t.Fatalf("project exit = %v/%d, peer status = %s", requested, code, peer.Status())
}

func TestPortConflictIdentifiesExternalOwner(t *testing.T) {
	manager := NewManager(&config.Config{Project: "Test", Services: map[string]config.Service{
		"api": {Command: "exit 0", Ports: []int{8080}},
	}})
	manager.SetPortChecker(staticPortChecker{details: map[int]*config.PortInfo{
		8080: {Port: 8080, PID: 999999, Process: "outside", Command: "outside --serve"},
	}})

	err := manager.StartService("api")
	var conflict *PortConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("StartService error = %v, want PortConflictError", err)
	}
	if !conflict.External || conflict.OwnerService != "" || conflict.Service != "api" || conflict.Command != "outside --serve" {
		t.Fatalf("external conflict = %#v", conflict)
	}
}

func TestPortConflictIdentifiesKranzOwner(t *testing.T) {
	manager := NewManager(&config.Config{Project: "Test", Services: map[string]config.Service{
		"api": {Command: "exit 0"},
		"web": {Command: "exit 0", Ports: []int{8080}},
	}})
	api, _ := manager.GetService("api")
	api.SetPID(os.Getpid())
	api.SetStatus(config.StatusRunning)
	manager.SetPortChecker(staticPortChecker{details: map[int]*config.PortInfo{
		8080: {Port: 8080, PID: os.Getpid(), Process: "kranz-child"},
	}})

	err := manager.StartService("web")
	var conflict *PortConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("StartService error = %v, want PortConflictError", err)
	}
	if conflict.External || conflict.OwnerService != "api" {
		t.Fatalf("managed conflict = %#v", conflict)
	}
}

type staticPortChecker struct {
	details map[int]*config.PortInfo
}

func (checker staticPortChecker) CheckPort(portNumber int) (*config.PortInfo, error) {
	return checker.details[portNumber], nil
}

func (checker staticPortChecker) CheckPorts([]int) (map[int]*config.PortInfo, error) {
	return checker.details, nil
}

func TestStagedShutdownCanAbortAfterTheFinalServiceStops(t *testing.T) {
	stopOnExit := true
	serviceConfig := config.Service{
		Supervision: config.SupervisionDetached,
		StopOnExit:  &stopOnExit,
		Lifecycle: config.LifecycleConfig{
			Start: &config.Action{Command: "exit 0"},
			Stop:  &config.Action{Command: "exit 0"},
		},
	}
	manager := NewManager(&config.Config{Services: map[string]config.Service{"worker": serviceConfig}})
	t.Cleanup(func() { _ = manager.Shutdown() })
	if err := manager.StartService("worker"); err != nil {
		t.Fatal(err)
	}
	worker, _ := manager.GetService("worker")
	aborted, err := manager.ShutdownInStages(func(remaining int, final bool) bool {
		if final {
			if remaining != 0 || worker.Status() != config.StatusStopped {
				t.Fatalf("finalization began before the worker stopped: remaining=%d status=%s", remaining, worker.Status())
			}
			return false
		}
		if remaining != 1 {
			t.Fatalf("remaining before the stop = %d", remaining)
		}
		return true
	})
	if !aborted || err != nil {
		t.Fatalf("shutdown abort = %v, error = %v", aborted, err)
	}
	if err := manager.StartService("worker"); err != nil {
		t.Fatalf("start after aborted finalization: %v", err)
	}
}

func TestStagedShutdownStopsAnInterruptedDetachedStart(t *testing.T) {
	dir := t.TempDir()
	stopOnExit := true
	cfg := config.Service{
		Supervision: config.SupervisionDetached,
		StopOnExit:  &stopOnExit,
		Lifecycle: config.LifecycleConfig{
			Start: &config.Action{Command: testutil.Sequence(t, []string{"write", "created", ""}, []string{"sleep", "60s"}), Dir: dir},
			Stop:  &config.Action{Command: testutil.Script(t, "remove", "created"), Dir: dir},
		},
	}
	manager := NewManager(&config.Config{Services: map[string]config.Service{"worker": cfg}})
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(func() { _ = manager.Shutdown() })
	defer cancel()
	started := make(chan error, 1)
	go func() { started <- manager.StartServicesContext(ctx, []string{"worker"}) }()
	marker := filepath.Join(dir, "created")
	deadline := time.Now().Add(3 * time.Second)
	for {
		if _, err := os.Stat(marker); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("detached start did not create the resource")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	if err := <-started; err == nil {
		t.Fatal("interrupted lifecycle command succeeded")
	}
	worker, _ := manager.GetService("worker")
	if worker.Status() != config.StatusUnknown {
		t.Fatalf("status after interrupted start = %s", worker.Status())
	}
	if remaining := manager.ShutdownRemaining(); remaining != 1 {
		t.Fatalf("remaining after interrupted start = %d", remaining)
	}
	aborted, err := manager.ShutdownInStages(func(int, bool) bool { return true })
	if err != nil || aborted {
		t.Fatalf("shutdown aborted = %v, error = %v", aborted, err)
	}
	if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("detached resource survived shutdown: %v", err)
	}
}
