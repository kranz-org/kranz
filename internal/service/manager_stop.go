package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/kranz-org/kranz/internal/config"
)

// Stopping services and shutting the manager down, including the ordered stop
// of detached resources that declare their own stop command.

// StopService gracefully stops one service and releases its process group.
func (m *Manager) StopService(name string) error {
	svc, ok := m.GetService(name)
	if !ok {
		return fmt.Errorf("service %q not found", name)
	}
	svc.lifecycleMu.Lock()
	defer svc.lifecycleMu.Unlock()
	if svc.Config.IsDetached() {
		return m.stopDetachedService(svc)
	}
	svc.SetDesiredRunning(false)

	pm, monitorStop := svc.runtime()
	if svc.Status() == config.StatusStopped && pm == nil {
		return nil
	}

	svc.SetStatus(config.StatusStopping)
	svc.AppendLog("[Kranz] Stopping")

	if monitorStop != nil {
		close(monitorStop)
	}

	m.mu.RLock()
	hc := m.healthChecker
	m.mu.RUnlock()
	if hc != nil {
		hc.StopMonitoring(name)
	}

	var stopErr error
	if pm != nil {
		shutdown := svc.Config.Shutdown
		stopErr = pm.StopWithOptions(StopOptions{
			Command: shutdown.Command, Timeout: shutdown.Timeout, Signal: shutdown.Signal,
			ParentOnly: shutdown.ParentOnly, Dir: svc.Config.Dir, Env: svc.Config.Env, Shell: svc.Config.Shell,
		})
		m.drainProcessLogs(svc, pm)
		svc.clearRuntime(pm)
	}
	if stopErr != nil {
		svc.AppendLog(fmt.Sprintf("[Kranz] Failed to stop %s: %v", name, stopErr))
	}

	exitCode := 0
	if pm != nil {
		exitCode = pm.ExitCode()
	}
	svc.RecordExit(exitCode, stopErr)
	svc.SetPID(0)
	svc.SetStatus(config.StatusStopped)
	svc.AppendLog(fmt.Sprintf("[Kranz] Stopped · %s#%d", svc.Name, svc.Run()))
	return stopErr
}

func (m *Manager) stopDetachedService(svc *Service) error {
	if svc.Status() == config.StatusStopped {
		return nil
	}
	stop := svc.Config.Lifecycle.Stop
	if stop == nil {
		return fmt.Errorf("service %q has no stop capability", svc.Name)
	}
	svc.SetDesiredRunning(false)
	svc.SetStatus(config.StatusStopping)
	svc.AppendLog("[Kranz] Stopping detached service")
	m.stopDetachedLogs(svc.Name)
	m.mu.RLock()
	hc := m.healthChecker
	m.mu.RUnlock()
	if hc != nil {
		hc.StopMonitoring(svc.Name)
	}
	id := lifecycleActionID(svc.Name, "stop")
	result, err := m.actions.RunDefinition(context.Background(), id, *stop)
	m.appendLifecycleResult(svc, "stop", result)
	if err != nil {
		// The resource may still be running. Keep an unknown state eligible for
		// another explicit stop when there is no status probe to correct it.
		svc.SetDesiredRunning(true)
		svc.SetStatus(config.StatusUnknown)
		m.wakeStatusMonitor(svc.Name)
		return fmt.Errorf("stop detached service %q: %w", svc.Name, err)
	}
	svc.interruptedStart.Store(false)
	svc.RecordExit(result.ExitCode, nil)
	svc.SetPID(0)
	svc.SetStatus(config.StatusStopped)
	m.wakeStatusMonitor(svc.Name)
	return nil
}

func lifecycleActionID(serviceName, operation string) config.ActionID {
	return config.ActionID{OwnerKind: config.ActionOwnerLifecycle, Owner: serviceName, Name: operation}
}

func (m *Manager) appendLifecycleResult(svc *Service, operation string, result ActionResult) {
	// Compose and similar tools render progress to stderr even on success. A
	// successful lifecycle operation only needs its concise boundary; keep
	// command output for failures where it is diagnostic.
	if result.Status != ActionSucceeded {
		var lines []string
		for _, chunk := range result.Stdout {
			lines = append(lines, splitCapturedLines(chunk)...)
		}
		for _, chunk := range result.Stderr {
			for _, line := range splitCapturedLines(chunk) {
				lines = append(lines, "[stderr] "+line)
			}
		}
		const maxLifecycleFailureLines = 40
		if omitted := len(lines) - maxLifecycleFailureLines; omitted > 0 {
			svc.AppendLog(fmt.Sprintf("[Kranz] %d earlier lifecycle output lines omitted", omitted))
			lines = lines[omitted:]
		}
		for _, line := range lines {
			svc.AppendLog(line)
		}
	}
	svc.AppendLog(fmt.Sprintf("[Kranz] Lifecycle %s %s · exit %d", operation, result.Status.String(), result.ExitCode))
}

// StopAll stops every service in reverse dependency order.
func (m *Manager) StopAll() error {
	return m.stopServices(m.configSnapshot().ServiceNames(), false)
}

// StopServices stops the requested services and every transitive dependent, in
// reverse dependency order.
func (m *Manager) StopServices(names []string) error {
	return m.stopServices(names, true)
}

// ForceStopServices stops exactly the requested services without expanding
// dependents. It is the shutdown counterpart to ForceStartServices.
func (m *Manager) ForceStopServices(names []string) error {
	return m.stopServices(names, false)
}

func (m *Manager) stopServices(names []string, includeDependents bool) error {
	if !m.shutdownGate.TryRLock() {
		return errors.New("application is shutting down")
	}
	defer m.shutdownGate.RUnlock()
	if m.shuttingDown.Load() {
		return errors.New("application is shutting down")
	}
	return m.stopSelectedServices(names, includeDependents)
}

func (m *Manager) stopSelectedServices(names []string, includeDependents bool) error {
	order, err := m.topologicalSort()
	if err != nil {
		order = m.configSnapshot().ServiceNames()
	}
	selected := make(map[string]bool, len(names))
	for _, name := range names {
		if _, ok := m.GetService(name); !ok {
			return fmt.Errorf("service %q not found", name)
		}
		selected[name] = true
	}
	if includeDependents {
		for _, name := range names {
			for _, dependent := range m.findDependents(name) {
				selected[dependent] = true
			}
		}
	}

	var stopErrors []error
	stopped := make(map[string]bool, len(selected))
	for i := len(order) - 1; i >= 0; i-- {
		name := order[i]
		if !selected[name] || stopped[name] {
			continue
		}
		svc, ok := m.GetService(name)
		if ok && svc.Config.IsDetached() && !svc.CanStop() {
			stopped[name] = true
			continue
		}
		if ok && svc.Config.ComposeRuntime != nil && !svc.Config.ComposeRuntime.IsStackRow {
			stackKey := svc.Config.ComposeRuntime.StackKey()
			// Collect selected services from this compose stack that can be stopped
			// now without violating reverse dependency order (no unstopped non-batch
			// service depends on them).
			var batch []*Service
			batchSet := make(map[string]bool)
			var intervening []string
			for j := i; j >= 0; j-- {
				otherName := order[j]
				if !selected[otherName] || stopped[otherName] {
					continue
				}
				otherSvc, exists := m.GetService(otherName)
				if !exists {
					continue
				}
				if otherSvc.Config.ComposeRuntime == nil || otherSvc.Config.ComposeRuntime.IsStackRow || otherSvc.Config.ComposeRuntime.StackKey() != stackKey {
					intervening = append(intervening, otherName)
					continue
				}
				if !otherSvc.CanStop() {
					continue
				}
				// Do not pull otherName ahead of an unstopped non-stack service that
				// depends on otherName (directly or transitively via intervening).
				blocked := false
				for _, mid := range intervening {
					if m.serviceDependsOn(mid, otherName) {
						blocked = true
						break
					}
				}
				if blocked {
					break
				}
				batch = append(batch, otherSvc)
				batchSet[otherName] = true
			}
			for bName := range batchSet {
				stopped[bName] = true
			}
			if err := m.stopComposeBatch(batch); err != nil {
				stopErrors = append(stopErrors, err)
			}
			continue
		}
		stopped[name] = true
		if err := m.stopTrackedService(name); err != nil {
			stopErrors = append(stopErrors, err)
		}
	}

	return errors.Join(stopErrors...)
}

func (m *Manager) serviceDependsOn(dependent, target string) bool {
	visited := make(map[string]bool)
	var walk func(name string) bool
	walk = func(name string) bool {
		if visited[name] {
			return false
		}
		visited[name] = true
		svc, ok := m.GetService(name)
		if !ok {
			return false
		}
		for _, dep := range svc.Config.DependsOn {
			if dep == target || walk(dep) {
				return true
			}
		}
		return false
	}
	return walk(dependent)
}

func (m *Manager) stopTrackedService(name string) error {
	if err := m.StopService(name); err != nil {
		if svc, ok := m.GetService(name); ok {
			svc.AppendLog(fmt.Sprintf("[Kranz] Stop failed: %v", err))
		}
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

func (m *Manager) shutdownStopOrder() []string {
	order, err := m.topologicalSort()
	if err != nil {
		order = m.configSnapshot().ServiceNames()
	}
	names := make([]string, 0, len(order))
	for i := len(order) - 1; i >= 0; i-- {
		name := order[i]
		svc, ok := m.GetService(name)
		if !ok || !svc.Config.StopOnExitEnabled() {
			continue
		}
		if svc.Config.IsDetached() {
			status := svc.Status()
			// An interrupted detached start may have created a resource before
			// its command was canceled. Honor the configured stop in that case.
			mayHaveStarted := svc.Config.Lifecycle.Stop != nil &&
				(status == config.StatusStarting || (status == config.StatusUnknown && svc.interruptedStart.Load()))
			if !svc.CanStop() && !mayHaveStarted {
				continue
			}
		} else if svc.Status() == config.StatusStopped && !svc.DesiredRunning() {
			if process, _ := svc.runtime(); process == nil {
				continue
			}
		}
		names = append(names, name)
	}
	return names
}

// ShutdownRemaining reports the current number of services eligible to stop
// on exit. The worker recalculates the order once lifecycle operations settle.
func (m *Manager) ShutdownRemaining() int {
	return len(m.shutdownStopOrder())
}

// ShutdownInStages stops services in reverse dependency order. The caller can
// decline the next stop or finalization by returning false from proceed.
func (m *Manager) ShutdownInStages(proceed func(remaining int, final bool) bool) (aborted bool, err error) {
	// Restarts hold reloadMu while entering the shutdown gate to start
	// services. Wait for those operations and take the locks in that order.
	m.reloadMu.Lock()
	defer m.reloadMu.Unlock()
	m.shutdownGate.Lock()
	defer m.shutdownGate.Unlock()
	names := m.shutdownStopOrder()
	var stopErrors []error
	for index, name := range names {
		if !proceed(len(names)-index, false) {
			return true, errors.Join(stopErrors...)
		}
		if err := m.stopTrackedService(name); err != nil {
			stopErrors = append(stopErrors, err)
		}
	}
	if !proceed(0, len(stopErrors) == 0) {
		return true, errors.Join(stopErrors...)
	}
	if len(stopErrors) > 0 {
		return false, errors.Join(stopErrors...)
	}
	m.shuttingDown.Store(true)
	m.stopBackground()
	m.actions.Shutdown()
	return false, nil
}

func (m *Manager) stopBackground() {
	m.stopListenerDiscovery()
	m.stopAllStatusMonitors()
	m.stopAllDetachedLogs()
}

// Shutdown rejects new starts and stops every child process exactly once, then
// shuts down the action runner.
func (m *Manager) Shutdown() error {
	m.shuttingDown.Store(true)
	m.stopBackground()
	m.actions.CancelActive()
	names := make([]string, 0)
	for _, svc := range m.Services() {
		if svc.Config.StopOnExitEnabled() {
			names = append(names, svc.Name)
		}
	}
	err := m.stopSelectedServices(names, false)
	m.actions.Shutdown()
	return err
}
