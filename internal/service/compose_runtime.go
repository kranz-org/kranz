package service

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/kranz-org/kranz/internal/config"
	"github.com/kranz-org/kranz/internal/dockerengine"
	"github.com/kranz-org/kranz/internal/shell"
)

type composeProjectMonitor struct {
	cancel context.CancelFunc
	wake   chan struct{}
	done   chan struct{}
}

type composePSContainer struct {
	Image        string                       `json:"Image"`
	RestartCount int                          `json:"-"`
	ID           string                       `json:"ID"`
	Name         string                       `json:"Name"`
	Service      string                       `json:"Service"`
	State        string                       `json:"State"`
	Health       string                       `json:"Health"`
	Status       string                       `json:"Status"`
	StartedAt    time.Time                    `json:"-"`
	Ports        []dockerengine.ContainerPort `json:"-"`
	Publishers   []struct {
		URL           string
		PublishedPort int
		TargetPort    int
		Protocol      string
	} `json:"Publishers"`
}

// composeEngineClient abstracts Docker Engine API calls for testability.
type composeEngineClient interface {
	dockerLogClient
	containerInspector
	ListContainers(ctx context.Context, filters map[string][]string) ([]dockerengine.ContainerSummary, error)
	Events(ctx context.Context, filters map[string][]string, onEvent func(dockerengine.Event)) error
	Close()
}

// composeEngineFactory creates a Docker Engine API client for one Compose target.
// Tests can override this to mock Docker Engine API or force CLI fallback.
var composeEngineFactory = func(spec *config.ComposeRuntimeSpec) composeEngineClient {
	if spec == nil {
		return nil
	}
	return dockerengine.NewClient(dockerengine.Target{
		ConnectionName: spec.ConnectionName,
		SSH:            spec.SSH,
		WSL:            spec.WSL,
		Docker:         spec.Docker,
	})
}

// composeProbeRunner is swappable in tests so compose status polling can be
// verified without requiring Docker or SSH.
var composeProbeRunner = runComposeProbeCommand

func runComposeProbeCommand(ctx context.Context, command, dir string, timeout time.Duration) (string, string, int, error) {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	probeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	sh := shell.DefaultServiceShell()
	cmd := shell.CommandContext(probeCtx, sh, command)
	if dir != "" {
		cmd.Dir = dir
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	exitCode := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			exitCode = -1
		}
	}
	return stdout.String(), stderr.String(), exitCode, err
}

// parseComposePSJSON parses both JSON-array and newline-delimited JSON output
// from `docker compose ps -a --format json`.
func parseComposePSJSON(raw string) ([]composePSContainer, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	if strings.HasPrefix(trimmed, "[") {
		var list []composePSContainer
		if err := json.Unmarshal([]byte(trimmed), &list); err != nil {
			return nil, err
		}
		return list, nil
	}
	lines := strings.Split(trimmed, "\n")
	list := make([]composePSContainer, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var item composePSContainer
		if err := json.Unmarshal([]byte(line), &item); err != nil {
			return nil, err
		}
		list = append(list, item)
	}
	return list, nil
}

// parseComposePSRunningServices parses output from `docker compose ps --services --status running`.
func parseComposePSRunningServices(raw string) []composePSContainer {
	var list []composePSContainer
	for _, line := range strings.Split(raw, "\n") {
		svc := strings.TrimSpace(line)
		if svc == "" {
			continue
		}
		list = append(list, composePSContainer{
			Service: svc,
			State:   "running",
		})
	}
	return list
}

func (m *Manager) reconcileComposeMonitors(cfg *config.Config) {
	m.stopAllComposeMonitors()
	if m.shuttingDown.Load() || cfg == nil {
		return
	}
	groups := make(map[string][]*Service)
	for _, name := range cfg.ServiceNames() {
		svc, ok := m.GetService(name)
		if !ok || svc.Config.ComposeRuntime == nil {
			continue
		}
		key := svc.Config.ComposeRuntime.ProjectKey()
		groups[key] = append(groups[key], svc)
	}
	for key, services := range groups {
		ctx, cancel := context.WithCancel(context.Background())
		mon := &composeProjectMonitor{
			cancel: cancel,
			wake:   make(chan struct{}, 1),
			done:   make(chan struct{}),
		}
		m.composeMu.Lock()
		m.composeMonitors[key] = mon
		m.composeMu.Unlock()
		go m.runComposeProjectMonitor(ctx, services, mon)
	}
}

func (m *Manager) stopAllComposeMonitors() {
	m.composeMu.Lock()
	monitors := make([]*composeProjectMonitor, 0, len(m.composeMonitors))
	for key, mon := range m.composeMonitors {
		monitors = append(monitors, mon)
		delete(m.composeMonitors, key)
	}
	m.composeMu.Unlock()
	for _, mon := range monitors {
		mon.cancel()
	}
	for _, mon := range monitors {
		<-mon.done
	}
}

func (m *Manager) wakeComposeMonitorForService(svc *Service) {
	if svc == nil || svc.Config.ComposeRuntime == nil {
		return
	}
	key := svc.Config.ComposeRuntime.ProjectKey()
	m.composeMu.Lock()
	mon := m.composeMonitors[key]
	m.composeMu.Unlock()
	if mon != nil {
		select {
		case mon.wake <- struct{}{}:
		default:
		}
	}
}

func (m *Manager) runComposeProjectMonitor(ctx context.Context, services []*Service, mon *composeProjectMonitor) {
	defer close(mon.done)
	if len(services) == 0 || services[0].Config.ComposeRuntime == nil {
		return
	}
	spec := services[0].Config.ComposeRuntime
	client := composeEngineFactory(spec)
	var eventsWG sync.WaitGroup
	if client != nil {
		eventsCtx, cancelEvents := context.WithCancel(ctx)
		eventsWG.Add(1)
		go func() {
			defer eventsWG.Done()
			watchComposeDockerEvents(eventsCtx, client, spec, mon.wake)
		}()
		defer func() {
			cancelEvents()
			client.Close()
			eventsWG.Wait()
		}()
	}
	logs := make(composeProjectLogs)
	defer logs.stop()
	starts := make(composeStarts)
	lastContainerID := make(map[string]string, len(services))
	failures := 0
	for {
		interval := m.pollComposeProject(ctx, client, services, lastContainerID, &failures, logs, starts)
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-mon.wake:
			clear(starts)
			if !timer.Stop() {
				<-timer.C
			}
		case <-timer.C:
		}
	}
}

func watchComposeDockerEvents(ctx context.Context, client composeEngineClient, spec *config.ComposeRuntimeSpec, wake chan struct{}) {
	backoff := 2 * time.Second
	filters := map[string][]string{"type": {"container"}}
	for {
		if ctx.Err() != nil {
			return
		}
		err := client.Events(ctx, filters, func(ev dockerengine.Event) {
			if !matchesComposeEvent(spec, ev) {
				return
			}
			switch ev.Action {
			case "start", "stop", "die", "kill", "restart", "destroy", "health_status", "health_status: starting", "health_status: healthy", "health_status: unhealthy":
				select {
				case wake <- struct{}{}:
				default:
				}
			}
		})
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			backoff = 2 * time.Second
		} else if backoff < 30*time.Second {
			backoff *= 2
		}
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func matchesComposeEvent(spec *config.ComposeRuntimeSpec, ev dockerengine.Event) bool {
	if spec == nil {
		return false
	}
	attrs := ev.Actor.Attributes
	if len(attrs) == 0 {
		return false
	}
	return matchesComposeLabels(spec, attrs)
}

func matchesComposeLabels(spec *config.ComposeRuntimeSpec, labels map[string]string) bool {
	if spec == nil {
		return false
	}
	if labels["com.docker.compose.service"] == "" {
		return false
	}
	if spec.Project != "" {
		return labels["com.docker.compose.project"] == spec.Project
	}
	specDir := strings.TrimRight(strings.ReplaceAll(spec.Dir, `\`, "/"), "/")
	if workDir := strings.TrimRight(strings.ReplaceAll(labels["com.docker.compose.project.working_dir"], `\`, "/"), "/"); workDir != "" && specDir != "" {
		if workDir == specDir || strings.HasSuffix(workDir, "/"+specDir) {
			return true
		}
		// When both working_dir and an absolute spec.Dir are known and disagree,
		// do not fall back to path.Base(specDir) which would match unrelated stacks
		// sharing the same directory basename.
		if path.IsAbs(specDir) || (len(specDir) >= 3 && specDir[1] == ':' && specDir[2] == '/') {
			return false
		}
	}
	if base := strings.ToLower(path.Base(specDir)); base != "" && base != "." && base != "/" {
		if strings.EqualFold(labels["com.docker.compose.project"], base) {
			return true
		}
	}
	return false
}

func containersFromEngine(ctx context.Context, client composeEngineClient, spec *config.ComposeRuntimeSpec) ([]composePSContainer, error) {
	if client == nil {
		return nil, errors.New("no docker engine client")
	}
	raw, err := client.ListContainers(ctx, nil)
	if err != nil {
		return nil, err
	}
	out := make([]composePSContainer, 0, len(raw))
	for _, c := range raw {
		if !matchesComposeLabels(spec, c.Labels) {
			continue
		}
		name := ""
		if len(c.Names) > 0 {
			name = strings.TrimPrefix(c.Names[0], "/")
		}
		out = append(out, composePSContainer{
			ID:      c.ID,
			Image:   c.Image,
			Name:    name,
			Service: c.Labels["com.docker.compose.service"],
			State:   c.State,
			Health:  c.HealthStatus(),
			Status:  c.Status,
			Ports:   c.Ports,
		})
	}
	return out, nil
}

func (m *Manager) pollComposeProject(ctx context.Context, client composeEngineClient, services []*Service, lastContainerID map[string]string, failures *int, logs composeProjectLogs, starts composeStarts) time.Duration {
	if len(services) == 0 {
		return time.Minute
	}
	spec := services[0].Config.ComposeRuntime
	if spec == nil {
		return time.Minute
	}

	// Snapshot lifecycle generations so an in-flight start/stop isn't overwritten.
	generations := make(map[string]uint64, len(services))
	anyTransitioning := false
	for _, svc := range services {
		st := svc.Status()
		if st == config.StatusStarting || st == config.StatusStopping {
			anyTransitioning = true
		}
		generations[svc.Name] = svc.LifecycleGeneration()
	}
	if anyTransitioning {
		return 250 * time.Millisecond
	}

	var containers []composePSContainer
	var probeErr error
	var stderr string

	// Primary path: native Docker Engine HTTP API (socket / named pipe / dial-stdio).
	if engineContainers, err := containersFromEngine(ctx, client, spec); err == nil {
		containers = engineContainers
		starts.enrich(ctx, client, containers)
		if ctx.Err() != nil {
			return composePollInterval(services)
		}
	} else {
		if ctx.Err() != nil {
			return composePollInterval(services)
		}
		// Automatic fallback: Compose CLI (`ps -a --format json` -> `ps --services --status running`).
		probeDir := ""
		if spec.SSH == nil && spec.WSL == nil {
			probeDir = services[0].Config.Dir
		}
		psJSONCmd := config.BuildComposeCommandFor(spec, []string{"ps", "-a", "--format", "json"}, true)
		stdout, psStderr, exitCode, runErr := composeProbeRunner(ctx, psJSONCmd, probeDir, 15*time.Second)
		stderr = psStderr
		if ctx.Err() != nil {
			return composePollInterval(services)
		}
		var parseErr error
		if exitCode == 0 && runErr == nil {
			containers, parseErr = parseComposePSJSON(stdout)
		}
		if exitCode != 0 || runErr != nil || parseErr != nil {
			fallbackCmd := config.BuildComposeCommandFor(spec, []string{"ps", "--services", "--status", "running"}, true)
			fbOut, fbErr, fbCode, fbRunErr := composeProbeRunner(ctx, fallbackCmd, probeDir, 15*time.Second)
			if ctx.Err() != nil {
				return composePollInterval(services)
			}
			if fbCode == 0 && fbRunErr == nil {
				containers = parseComposePSRunningServices(fbOut)
				probeErr = nil
			} else {
				if stderr == "" {
					stderr = fbErr
				}
				if runErr != nil {
					probeErr = runErr
				} else if parseErr != nil {
					probeErr = parseErr
				} else {
					probeErr = fmt.Errorf("exit code %d", exitCode)
				}
			}
		}
	}

	if probeErr != nil {
		*failures++
		if *failures >= 2 {
			msg := strings.TrimSpace(stderr)
			if msg == "" {
				msg = probeErr.Error()
			}
			for _, svc := range services {
				if svc.LifecycleGeneration() != generations[svc.Name] {
					continue
				}
				st := svc.Status()
				if st == config.StatusStarting || st == config.StatusStopping {
					continue
				}
				if st != config.StatusUnknown {
					svc.AppendLog("[Kranz] Compose status unavailable: " + msg)
				}
				svc.SetStatus(config.StatusUnknown)
				m.stopServiceHealth(svc.Name)
			}
		}
		return composePollInterval(services)
	}

	*failures = 0
	byService := make(map[string][]composePSContainer, len(containers))
	for _, c := range containers {
		if c.Service != "" {
			byService[c.Service] = append(byService[c.Service], c)
		}
	}

	for _, svc := range services {
		if svc.LifecycleGeneration() != generations[svc.Name] {
			continue
		}
		st := svc.Status()
		if st == config.StatusStarting || st == config.StatusStopping {
			continue
		}
		svcSpec := svc.Config.ComposeRuntime
		if svcSpec == nil {
			continue
		}
		svc.markLifecycleStatusObserved()
		observed := evaluateComposeServiceStatus(svcSpec, byService)
		matched := byService[svcSpec.ServiceName]
		if svcSpec.IsStackRow {
			matched = nil
			if len(svcSpec.StackServices) == 0 {
				matched = containers
			} else {
				for _, name := range svcSpec.StackServices {
					matched = append(matched, byService[name]...)
				}
			}
		} else if alreadyRunning(observed) {
			if cid := primaryRunningContainerID(matched); cid != "" {
				if prev := lastContainerID[svc.Name]; prev != "" && !sameContainerID(prev, cid) && alreadyRunning(svc.Status()) {
					// Container was recreated under the same service name: open a new run.
					svc.SetStatus(config.StatusStarting)
					svc.AppendLog(fmt.Sprintf("[Kranz] Container recreated · %s#%d", svc.Name, svc.Run()))
				}
				lastContainerID[svc.Name] = cid
			}
		}
		m.applyObservedStatus(svc, observed)
		svc.setDockerContainers(matched)
	}

	logs.reconcile(ctx, m, client, services, byService)
	return composePollInterval(services)
}

// Compose ps can return a short ID for the same container the Engine
// identifies with the full ID. A probe fallback must not start a new run.
func sameContainerID(a, b string) bool {
	return a == b || (len(a) >= 12 && len(b) >= 12 && (strings.HasPrefix(a, b) || strings.HasPrefix(b, a)))
}

func primaryRunningContainerID(containers []composePSContainer) string {
	for _, c := range containers {
		if strings.EqualFold(c.State, "running") && c.ID != "" {
			return c.ID
		}
	}
	return ""
}

func evaluateComposeServiceStatus(spec *config.ComposeRuntimeSpec, byService map[string][]composePSContainer) config.ServiceStatus {
	if !spec.IsStackRow {
		return evaluateSingleComposeContainer(byService[spec.ServiceName])
	}
	if len(spec.StackServices) == 0 {
		running := 0
		unhealthy := false
		for _, list := range byService {
			switch evaluateSingleComposeContainer(list) {
			case config.StatusRunning:
				running++
			case config.StatusUnhealthy:
				running++
				unhealthy = true
			}
		}
		if running == 0 {
			return config.StatusStopped
		}
		if unhealthy {
			return config.StatusUnhealthy
		}
		return config.StatusRunning
	}
	running := 0
	unhealthy := false
	for _, name := range spec.StackServices {
		switch evaluateSingleComposeContainer(byService[name]) {
		case config.StatusRunning:
			running++
		case config.StatusUnhealthy:
			running++
			unhealthy = true
		}
	}
	if running == len(spec.StackServices) {
		if unhealthy {
			return config.StatusUnhealthy
		}
		return config.StatusRunning
	}
	if running == 0 {
		return config.StatusStopped
	}
	return config.StatusUnknown
}

func evaluateSingleComposeContainer(containers []composePSContainer) config.ServiceStatus {
	if len(containers) == 0 {
		return config.StatusStopped
	}
	anyRunning := false
	anyUnhealthy := false

	for _, c := range containers {
		state := strings.ToLower(strings.TrimSpace(c.State))
		health := strings.ToLower(strings.TrimSpace(c.Health))
		switch state {
		case "running":
			anyRunning = true
			if health == "unhealthy" {
				anyUnhealthy = true
			}
		case "restarting":
			// Docker is still managing this container. StatusStarting is
			// reserved for a Kranz operation and would suspend project polling.
			anyUnhealthy = true
		}
	}
	if anyUnhealthy {
		return config.StatusUnhealthy
	}
	if anyRunning {
		return config.StatusRunning
	}

	return config.StatusStopped
}

func composePollInterval(services []*Service) time.Duration {
	anyActive := false
	activeInt := config.DefaultComposeInterval
	stoppedInt := config.DefaultComposeStoppedInt
	for _, svc := range services {
		st := svc.Status()
		if st == config.StatusRunning || st == config.StatusUnhealthy {
			anyActive = true
		}
		if spec := svc.Config.ComposeRuntime; spec != nil {
			if spec.StatusInterval > 0 && spec.StatusInterval < activeInt {
				activeInt = spec.StatusInterval
			}
			if spec.StoppedInterval > 0 && spec.StoppedInterval < stoppedInt {
				stoppedInt = spec.StoppedInterval
			}
		}
	}
	if anyActive {
		return activeInt
	}
	return stoppedInt
}

// routeComposeLogLine matches `service_name | line` or `project-service-1 | line`
// produced by `docker compose logs` and returns the target Service and cleaned line.
func routeComposeLogLine(line string, byComposeName map[string]*Service) (*Service, string) {
	sep := strings.Index(line, "|")
	if sep <= 0 {
		return nil, line
	}
	prefix := strings.TrimSpace(line[:sep])
	body := strings.TrimPrefix(line[sep+1:], " ")
	if svc, ok := byComposeName[prefix]; ok {
		return svc, body
	}
	// Sort candidate names longest-first (tie-breaking lexicographically) so
	// `api-worker` always wins over `api` deterministically.
	names := make([]string, 0, len(byComposeName))
	for name := range byComposeName {
		names = append(names, name)
	}
	slices.SortFunc(names, func(a, b string) int {
		if c := cmp.Compare(len(b), len(a)); c != 0 {
			return c
		}
		return cmp.Compare(a, b)
	})
	// First pass: match standard Compose container names (`<project>-<service>-<replica>`
	// or `<project>_<service>_<replica>` or `<service>-<replica>`).
	for _, name := range names {
		if matchesComposeContainerPrefix(prefix, name) {
			return byComposeName[name], body
		}
	}
	// Second pass: looser fallback when custom container_name omits replica suffix.
	for _, name := range names {
		if strings.HasPrefix(prefix, name+"-") ||
			strings.HasPrefix(prefix, name+"_") ||
			strings.Contains(prefix, "-"+name+"-") ||
			strings.Contains(prefix, "_"+name+"_") {
			return byComposeName[name], body
		}
	}
	return nil, line
}

func matchesComposeContainerPrefix(prefix, name string) bool {
	for _, sep := range []string{"-", "_"} {
		if strings.HasPrefix(prefix, name+sep) && isDigits(prefix[len(name)+1:]) {
			return true
		}
		needle := sep + name + sep
		for idx := strings.Index(prefix, needle); idx >= 0; {
			rest := prefix[idx+len(needle):]
			if isDigits(rest) {
				return true
			}
			next := strings.Index(rest, needle)
			if next < 0 {
				break
			}
			idx += len(needle) + next
		}
	}
	return false
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func sortServicesByName(services []*Service) []*Service {
	sorted := append([]*Service(nil), services...)
	slices.SortFunc(sorted, func(a, b *Service) int {
		return cmp.Compare(a.Name, b.Name)
	})
	return sorted
}

// --- Batched Compose Start & Stop ---

func (m *Manager) startComposeBatch(ctx context.Context, services []*Service) error {
	if len(services) == 0 {
		return nil
	}
	if len(services) == 1 {
		return m.startService(ctx, services[0].Name, false)
	}
	if !m.shutdownGate.TryRLock() {
		return errors.New("application is shutting down; new processes are disabled")
	}
	defer m.shutdownGate.RUnlock()
	if m.shuttingDown.Load() {
		return errors.New("application is shutting down; new processes are disabled")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	// Lock all services in deterministic name order to avoid AB-BA deadlocks
	// between concurrent start and stop batches.
	locked := sortServicesByName(services)
	for _, svc := range locked {
		svc.lifecycleMu.Lock()
	}
	defer func() {
		for i := len(locked) - 1; i >= 0; i-- {
			locked[i].lifecycleMu.Unlock()
		}
	}()

	var toStart []*Service
	var composeNames []string
	provenance := RunProvenanceFromContext(ctx)
	for _, svc := range services {
		if alreadyRunning(svc.Status()) {
			continue
		}
		if err := m.runPrerequisites(ctx, svc); err != nil {
			return fmt.Errorf("%s: %w", svc.Name, err)
		}
		p := provenance
		if p.StartReason == "" {
			if svc.stream.LastRun() == 0 {
				p.StartReason = "first_start"
			} else {
				p.StartReason = "manual_start"
			}
		}
		svc.SetNextRunProvenance(p)
		toStart = append(toStart, svc)
		if svc.Config.ComposeRuntime != nil && svc.Config.ComposeRuntime.ServiceName != "" {
			composeNames = append(composeNames, svc.Config.ComposeRuntime.ServiceName)
		}
	}
	if len(toStart) == 0 {
		return nil
	}

	spec := toStart[0].Config.ComposeRuntime
	for _, svc := range toStart {
		svc.SetDesiredRunning(true)
		svc.SetStatus(config.StatusStarting)
		svc.AppendLog(fmt.Sprintf("[Kranz] Starting compose batch (%d services) · %s#%d", len(toStart), svc.Name, svc.Run()))
	}

	args := append([]string{"up", "-d"}, composeNames...)
	cmd := config.BuildComposeCommandFor(spec, args, true)
	action := config.Action{
		Command: cmd,
		Dir:     toStart[0].Config.Dir,
		Shell:   toStart[0].Config.Shell,
		Timeout: spec.StartTimeout,
	}
	id := lifecycleActionID(spec.StackName, "start")
	result, err := m.actions.RunDefinition(ctx, id, action)
	for _, svc := range toStart {
		m.appendLifecycleResult(svc, "start", result)
	}
	if err != nil {
		var resultErr error
		if result.Error != "" {
			resultErr = errors.New(result.Error)
		}
		for _, svc := range toStart {
			svc.RecordExit(result.ExitCode, resultErr)
			svc.SetDesiredRunning(false)
			if ctx.Err() != nil {
				svc.interruptedStart.Store(true)
			}
			svc.SetStatus(config.StatusUnknown)
		}
		m.wakeComposeMonitorForService(toStart[0])
		return fmt.Errorf("start compose stack %q: %w", spec.StackName, err)
	}

	m.mu.RLock()
	hc := m.healthChecker
	m.mu.RUnlock()
	for _, svc := range toStart {
		svc.SetPID(0)
		svc.SetStatus(config.StatusRunning)
		if hc != nil {
			hc.StartMonitoring(svc.Name, svc.Config.HealthCheck)
		}
	}
	m.wakeComposeMonitorForService(toStart[0])
	return nil
}

func (m *Manager) stopComposeBatch(services []*Service) error {
	if len(services) == 0 {
		return nil
	}
	if len(services) == 1 {
		return m.stopTrackedService(services[0].Name)
	}

	locked := sortServicesByName(services)
	for _, svc := range locked {
		svc.lifecycleMu.Lock()
	}
	defer func() {
		for i := len(locked) - 1; i >= 0; i-- {
			locked[i].lifecycleMu.Unlock()
		}
	}()

	var toStop []*Service
	var composeNames []string
	for _, svc := range services {
		if svc.Status() == config.StatusStopped {
			continue
		}
		toStop = append(toStop, svc)
		if svc.Config.ComposeRuntime != nil && svc.Config.ComposeRuntime.ServiceName != "" {
			composeNames = append(composeNames, svc.Config.ComposeRuntime.ServiceName)
		}
	}
	if len(toStop) == 0 {
		return nil
	}

	spec := toStop[0].Config.ComposeRuntime
	m.mu.RLock()
	hc := m.healthChecker
	m.mu.RUnlock()
	for _, svc := range toStop {
		svc.SetDesiredRunning(false)
		svc.SetStatus(config.StatusStopping)
		svc.AppendLog(fmt.Sprintf("[Kranz] Stopping compose batch (%d services)", len(toStop)))
		if hc != nil {
			hc.StopMonitoring(svc.Name)
		}
	}

	var args []string
	if spec.StopMode == "down" && len(composeNames) >= len(spec.StackServices) {
		args = []string{"down"}
	} else {
		args = append([]string{"stop"}, composeNames...)
	}
	cmd := config.BuildComposeCommandFor(spec, args, true)
	action := config.Action{
		Command: cmd,
		Dir:     toStop[0].Config.Dir,
		Shell:   toStop[0].Config.Shell,
		Timeout: spec.StopTimeout,
	}
	id := lifecycleActionID(spec.StackName, "stop")
	result, err := m.actions.RunDefinition(context.Background(), id, action)
	for _, svc := range toStop {
		m.appendLifecycleResult(svc, "stop", result)
	}
	if err != nil {
		for _, svc := range toStop {
			svc.SetDesiredRunning(true)
			svc.SetStatus(config.StatusUnknown)
		}
		m.wakeComposeMonitorForService(toStop[0])
		return fmt.Errorf("stop compose stack %q: %w", spec.StackName, err)
	}

	for _, svc := range toStop {
		svc.interruptedStart.Store(false)
		svc.RecordExit(result.ExitCode, nil)
		svc.SetPID(0)
		svc.SetStatus(config.StatusStopped)
	}
	m.wakeComposeMonitorForService(toStop[0])
	return nil
}
