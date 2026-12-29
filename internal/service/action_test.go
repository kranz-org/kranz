package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/kranz-org/kranz/internal/config"

	"github.com/kranz-org/kranz/internal/testutil"
)

func TestActionRunnerCapturesSuccessfulResultAndEnvironment(t *testing.T) {
	directory := t.TempDir()
	id := serviceActionID("app", "inspect")
	runner := newTestActionRunner(directory, map[string]config.Action{
		"inspect": {
			Command: testutil.Script(t, "env-streams", "value=", "ACTION_VALUE", "problem\n"),
			Dir:     directory,
			Env:     map[string]string{"ACTION_VALUE": "inherited"},
		},
	})

	ready, exists := runner.State(id)
	if !exists || ready.Status != ActionReady || ready.ExitCode != -1 {
		t.Fatalf("initial action state = %#v, %v", ready, exists)
	}
	result, err := runner.Run(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != ActionSucceeded || result.ExitCode != 0 || result.PID <= 0 || result.Duration <= 0 {
		t.Fatalf("successful result = %#v", result)
	}
	if strings.TrimSpace(strings.Join(result.Stdout, "\n")) != "value=inherited" || strings.TrimSpace(strings.Join(result.Stderr, "\n")) != "problem" {
		t.Fatalf("captured output = stdout %q stderr %q", result.Stdout, result.Stderr)
	}
	state, exists := runner.State(id)
	if !exists || state.Status != ActionSucceeded || state.FinishedAt.IsZero() {
		t.Fatalf("retained action state = %#v, %v", state, exists)
	}
	state.Stdout[0] = "mutated"
	again, _ := runner.State(id)
	if strings.TrimSpace(again.Stdout[0]) != "value=inherited" {
		t.Fatalf("state returned aliased output: %v", again.Stdout)
	}
}

func TestActionResultRunIdentityAndBoundedHistory(t *testing.T) {
	id := serviceActionID("app", "inspect")
	runner := newTestActionRunner(t.TempDir(), map[string]config.Action{"inspect": {Command: testutil.Script(t, "stdout", "ok")}})
	runner.historySize = 2
	for want := uint32(1); want <= 3; want++ {
		result, err := runner.Run(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		if result.Run != want {
			t.Fatalf("run = %d, want %d", result.Run, want)
		}
	}
	latest, err := runner.Result(id, -1)
	if err != nil || latest.Run != 3 {
		t.Fatalf("latest = %#v, %v", latest, err)
	}
	previous, err := runner.Result(id, -2)
	if err != nil || previous.Run != 2 {
		t.Fatalf("previous = %#v, %v", previous, err)
	}
	_, err = runner.Result(id, 1)
	var evicted *ActionRunEvictedError
	if !errors.As(err, &evicted) || evicted.Run != 1 || evicted.Oldest != 2 {
		t.Fatalf("evicted = %#v", err)
	}
	_, err = runner.Result(id, 4)
	if !errors.Is(err, ErrActionRunNotFound) {
		t.Fatalf("unknown run = %#v", err)
	}
	minimumInt := -int(^uint(0)>>1) - 1
	for _, requested := range []int{minimumInt, int(uint64(^uint32(0)) + 2)} {
		_, err = runner.Result(id, requested)
		if !errors.Is(err, ErrActionRunNotFound) {
			t.Fatalf("out-of-range run %d = %v", requested, err)
		}
	}
}

func TestActionRunnerExposesOutputWhileRunning(t *testing.T) {
	id := serviceActionID("app", "stream")
	runner := newTestActionRunner(t.TempDir(), map[string]config.Action{
		"stream": {Command: testutil.Script(t, "stdout-sleep", "first\n", "10s")},
	})
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = runner.Run(context.Background(), id)
	}()
	defer func() {
		_ = runner.Cancel(id)
		<-done
	}()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		state, _ := runner.State(id)
		if state.Status == ActionRunning && strings.Contains(strings.Join(state.Stdout, ""), "first") {
			if state.Duration <= 0 || !state.FinishedAt.IsZero() {
				t.Fatalf("running state timing = %#v", state)
			}
			return
		}
		time.Sleep(time.Millisecond)
	}
	state, _ := runner.State(id)
	t.Fatalf("running output was not exposed: %#v", state)
}

func TestActionRunnerReportsFailureAndExitCode(t *testing.T) {
	id := serviceActionID("app", "fail")
	runner := newTestActionRunner(t.TempDir(), map[string]config.Action{
		"fail": {Command: testutil.Script(t, "streams", "", "broken\n", "7")},
	})
	result, err := runner.Run(context.Background(), id)
	var exitErr *ActionExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode != 7 {
		t.Fatalf("run error = %v", err)
	}
	if result.Status != ActionFailed || result.ExitCode != 7 || strings.TrimSpace(strings.Join(result.Stderr, "\n")) != "broken" || result.Error == "" {
		t.Fatalf("failed result = %#v", result)
	}
}

func TestActionRunnerTimesOutAndCancelsProcessGroup(t *testing.T) {
	id := serviceActionID("app", "slow")
	runner := newTestActionRunner(t.TempDir(), map[string]config.Action{
		"slow": {Command: testutil.Script(t, "sleep", "10s"), Timeout: 50 * time.Millisecond},
	})
	started := time.Now()
	result, err := runner.Run(context.Background(), id)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("timeout error = %v", err)
	}
	if result.Status != ActionTimedOut || result.Duration < 40*time.Millisecond || time.Since(started) > 2*time.Second {
		t.Fatalf("timed-out result = %#v after %s", result, time.Since(started))
	}
}

func TestActionRunnerSerializesOwnerAndAllowsIndependentOwners(t *testing.T) {
	directory := t.TempDir()
	serviceID := serviceActionID("app", "slow")
	secondID := serviceActionID("app", "second")
	groupID := config.ActionID{OwnerKind: config.ActionOwnerGroup, Owner: "tools", Name: "quick"}
	cfg := &config.Config{
		Project: "Actions",
		Services: map[string]config.Service{"app": {Command: "run", Actions: map[string]config.Action{
			"slow":   {Command: testutil.Script(t, "sleep", "10s"), Dir: directory},
			"second": {Command: "exit 0", Dir: directory},
		}}},
		ActionGroups: map[string]config.ActionGroup{"tools": {Actions: map[string]config.Action{
			"quick": {Command: testutil.Script(t, "echo", "quick"), Dir: directory},
		}}},
	}
	runner := NewActionRunner(cfg, 20)
	type runOutcome struct {
		result ActionResult
		err    error
	}
	slowDone := make(chan runOutcome, 1)
	go func() {
		result, err := runner.Run(context.Background(), serviceID)
		slowDone <- runOutcome{result: result, err: err}
	}()
	waitForActionStatus(t, runner, serviceID, ActionRunning)

	_, err := runner.Run(context.Background(), secondID)
	var busyErr *ActionBusyError
	if !errors.As(err, &busyErr) || busyErr.Running != serviceID || busyErr.Requested != secondID {
		t.Fatalf("same-owner run error = %#v", err)
	}
	groupResult, err := runner.Run(context.Background(), groupID)
	if err != nil || groupResult.Status != ActionSucceeded {
		t.Fatalf("independent group result = %#v, %v", groupResult, err)
	}
	if !runner.Cancel(serviceID) {
		t.Fatal("running action was not cancelled")
	}
	slow := <-slowDone
	if !errors.Is(slow.err, context.Canceled) || slow.result.Status != ActionCancelled {
		t.Fatalf("cancelled action = %#v, %v", slow.result, slow.err)
	}
}

func TestLifecycleLogsAllowStackStop(t *testing.T) {
	runner := newTestActionRunner(t.TempDir(), nil)
	t.Cleanup(runner.Shutdown)
	logs := lifecycleActionID("shop", "logs")
	follower := config.Action{Command: testutil.Script(t, "sleep", "10s")}
	done := make(chan error, 1)
	go func() {
		_, err := runner.RunDefinition(context.Background(), logs, follower)
		done <- err
	}()
	waitForActionStatus(t, runner, logs, ActionRunning)

	stop := lifecycleActionID("shop", "stop")
	command := config.Action{Command: testutil.Script(t, "exit", "0")}
	result, err := runner.RunDefinition(context.Background(), stop, command)
	if err != nil || result.Status != ActionSucceeded {
		t.Fatalf("stop with live logs: %s, %v", result.Status, err)
	}
	_, err = runner.RunDefinition(context.Background(), logs, command)
	var busy *ActionBusyError
	if !errors.As(err, &busy) || busy.Running != logs {
		t.Fatalf("expected duplicate log follower to be rejected, got %v", err)
	}
	if !runner.Cancel(logs) || !errors.Is(<-done, context.Canceled) {
		t.Fatal("log follower did not remain cancellable after stop")
	}
}

func TestActionRunnerRejectsInteractiveAndUnknownActions(t *testing.T) {
	interactive := true
	runner := newTestActionRunner(t.TempDir(), map[string]config.Action{
		"console": {Command: "sh", Interactive: &interactive},
	})
	if _, err := runner.Run(context.Background(), serviceActionID("app", "console")); !errors.Is(err, ErrInteractiveAction) {
		t.Fatalf("interactive action error = %v", err)
	}
	if _, err := runner.Run(context.Background(), serviceActionID("app", "missing")); !errors.Is(err, ErrActionNotFound) {
		t.Fatalf("missing action error = %v", err)
	}
}

func TestActionRunnerApplyConfigPreservesOrResetsResults(t *testing.T) {
	directory := t.TempDir()
	id := serviceActionID("app", "version")
	action := config.Action{Command: testutil.Script(t, "echo", "v1"), Dir: directory}
	runner := newTestActionRunner(directory, map[string]config.Action{"version": action})
	if _, err := runner.Run(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	same := newActionConfig(map[string]config.Action{"version": action})
	runner.ApplyConfig(same)
	state, _ := runner.State(id)
	if state.Status != ActionSucceeded {
		t.Fatalf("unchanged action state = %#v", state)
	}
	changed := action
	changed.Command = testutil.Script(t, "echo", "v2")
	runner.ApplyConfig(newActionConfig(map[string]config.Action{"version": changed}))
	state, _ = runner.State(id)
	if state.Status != ActionReady {
		t.Fatalf("changed action state = %#v", state)
	}
}

func TestActionRunnerShutdownCancelsRunsAndRejectsNewOnes(t *testing.T) {
	id := serviceActionID("app", "slow")
	runner := newTestActionRunner(t.TempDir(), map[string]config.Action{
		"slow": {Command: testutil.Script(t, "sleep", "10s")},
	})
	done := make(chan error, 1)
	go func() {
		_, err := runner.Run(context.Background(), id)
		done <- err
	}()
	waitForActionStatus(t, runner, id, ActionRunning)
	runner.Shutdown()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("shutdown run error = %v", err)
	}
	if _, err := runner.Run(context.Background(), id); !errors.Is(err, ErrActionRunnerStopping) {
		t.Fatalf("post-shutdown run error = %v", err)
	}
}

func TestManagerReloadUpdatesActionRunnerWithoutRestartingService(t *testing.T) {
	directory := t.TempDir()
	id := serviceActionID("app", "version")
	manager := NewManager(&config.Config{Project: "Actions", Services: map[string]config.Service{
		"app": {Command: testutil.Script(t, "sleep", "10s"), Actions: map[string]config.Action{
			"version": {Command: testutil.Script(t, "echo", "v1"), Dir: directory},
		}},
	}})
	defer manager.Shutdown()
	if err := manager.StartService("app"); err != nil {
		t.Fatal(err)
	}
	serviceBefore, _ := manager.GetService("app")
	pidBefore := serviceBefore.PID()
	if pidBefore <= 0 {
		t.Fatalf("started service PID = %d", pidBefore)
	}
	result, err := manager.RunAction(context.Background(), id)
	if err != nil || strings.TrimSpace(strings.Join(result.Stdout, "\n")) != "v1" {
		t.Fatalf("first action = %#v, %v", result, err)
	}
	if _, err := manager.ApplyConfig(&config.Config{Project: "Actions", Services: map[string]config.Service{
		"app": {Command: testutil.Script(t, "sleep", "10s"), Actions: map[string]config.Action{
			"version": {Command: testutil.Script(t, "echo", "v2"), Dir: directory},
		}},
	}}); err != nil {
		t.Fatal(err)
	}
	state, _ := manager.ActionState(id)
	if state.Status != ActionReady {
		t.Fatalf("reloaded action state = %#v", state)
	}
	serviceAfter, _ := manager.GetService("app")
	if serviceAfter != serviceBefore || serviceAfter.PID() != pidBefore {
		t.Fatalf("action-only reload replaced service: before PID %d, after PID %d", pidBefore, serviceAfter.PID())
	}
	result, err = manager.RunAction(context.Background(), id)
	if err != nil || strings.TrimSpace(strings.Join(result.Stdout, "\n")) != "v2" {
		t.Fatalf("reloaded action = %#v, %v", result, err)
	}
}

func newTestActionRunner(directory string, actions map[string]config.Action) *ActionRunner {
	for name, action := range actions {
		if action.Dir == "" {
			action.Dir = directory
		}
		actions[name] = action
	}
	return NewActionRunner(newActionConfig(actions), 20)
}

func newActionConfig(actions map[string]config.Action) *config.Config {
	return &config.Config{Project: "Actions", Services: map[string]config.Service{
		"app": {Command: "run", Actions: actions},
	}}
}

func serviceActionID(owner, name string) config.ActionID {
	return config.ActionID{OwnerKind: config.ActionOwnerService, Owner: owner, Name: name}
}

func waitForActionStatus(t *testing.T, runner *ActionRunner, id config.ActionID, status ActionStatus) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		state, exists := runner.State(id)
		if exists && state.Status == status && (status != ActionRunning || state.PID > 0) {
			return
		}
		time.Sleep(time.Millisecond)
	}
	state, exists := runner.State(id)
	t.Fatalf("action state = %#v, %v; want %s", state, exists, status)
}

// The whole point of the action log stream: output survives the run that
// produced it, so it can be read again without running the action a second
// time. Each run is numbered and framed so a later one stays distinguishable.
func TestActionRunnerRetainsNumberedRunsInItsLogStream(t *testing.T) {
	directory := t.TempDir()
	id := serviceActionID("app", "report")
	runner := newTestActionRunner(directory, map[string]config.Action{
		"report": {Command: testutil.Script(t, "streams", "counted\n", "noticed\n"), Dir: directory},
	})

	for range 2 {
		if _, err := runner.Run(context.Background(), id); err != nil {
			t.Fatal(err)
		}
	}

	entries := runner.ActionLogEntries(id)
	if len(entries) == 0 {
		t.Fatal("the finished action left no log stream behind")
	}
	byRun := map[uint32][]config.LogEntry{}
	for _, entry := range entries {
		byRun[entry.Run] = append(byRun[entry.Run], entry)
	}
	if len(byRun) != 2 {
		t.Fatalf("runs = %d, want 2", len(byRun))
	}
	for run := uint32(1); run <= 2; run++ {
		text := ""
		sources := map[string]bool{}
		for _, entry := range byRun[run] {
			text += entry.Raw + "\n"
			sources[entry.Source] = true
		}
		if !strings.Contains(text, "counted") || !strings.Contains(text, "noticed") {
			t.Errorf("run %d lost process output: %s", run, text)
		}
		if !sources["stdout"] || !sources["stderr"] {
			t.Errorf("run %d lost stream identity: %v", run, sources)
		}
		if !strings.Contains(text, "#"+string(rune('0'+run))+" started") {
			t.Errorf("run %d is not framed: %s", run, text)
		}
	}

	runner.ClearActionLogs(id)
	if remaining := runner.ActionLogEntries(id); len(remaining) != 0 {
		t.Errorf("cleared stream still holds %d entries", len(remaining))
	}
	if _, err := runner.Result(id, 1); err == nil {
		t.Fatal("cleared action result history still resolves run 1")
	} else {
		var evicted *ActionRunEvictedError
		if !errors.As(err, &evicted) {
			t.Fatalf("cleared run error = %T %v", err, err)
		}
	}
	// Clearing reclaims the buffer without reusing run numbers: an address must
	// never come to mean a different execution than it did before.
	if _, err := runner.Run(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	for _, entry := range runner.ActionLogEntries(id) {
		if entry.Run != 3 {
			t.Fatalf("run numbering restarted at %d after a clear", entry.Run)
		}
	}
}

// A lifecycle hook's output belongs to the service it acts on, which already
// records it. Giving it a second, unaddressable stream would only duplicate it.
func TestActionRunnerKeepsNoStreamForLifecycleActions(t *testing.T) {
	directory := t.TempDir()
	runner := newTestActionRunner(directory, nil)
	id := config.ActionID{OwnerKind: config.ActionOwnerLifecycle, Owner: "app", Name: "prestart"}
	action := config.Action{Command: testutil.Script(t, "echo", "hooked"), Dir: directory}
	if _, err := runner.RunDefinition(context.Background(), id, action); err != nil {
		t.Fatal(err)
	}
	if entries := runner.ActionLogEntries(id); len(entries) != 0 {
		t.Errorf("lifecycle action opened its own stream: %v", entries)
	}
}
