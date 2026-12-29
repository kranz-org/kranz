package app

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"time"

	"github.com/kranz-org/kranz/internal/config"
	"github.com/kranz-org/kranz/internal/health"
	"github.com/kranz-org/kranz/internal/port"
	"github.com/kranz-org/kranz/internal/service"
)

// Options configures the runtime a Local wires up. A zero value is the
// production default: real health and port checkers.
type Options struct {
	PortChecker     port.Checker
	HealthChecker   *health.Checker
	ListenerScanner port.ListenerScanner
	SessionID       string
	// LoadOptions preserves the composition request (not merely its expanded
	// file list) so reload can discover newly added and removed sources.
	LoadOptions *config.LoadOptions
}

// Local implements API directly over a service.Manager living in this
// process. It is the only place in Kranz that constructs a Manager, a
// health.Checker, and a port.Checker, and it owns the configuration
// hot-reload pipeline that used to live in the TUI.
type Local struct {
	manager       *service.Manager
	healthChecker *health.Checker
	sessionID     string

	confirmMu     sync.Mutex
	confirmations map[string]confirmationRecord
	// nextConfirmationSequence makes capacity eviction deterministic without
	// giving confirmation tokens a time-based expiry.
	nextConfirmationSequence uint64

	portMu      sync.RWMutex
	portChecker port.Checker

	// cfgMu guards every field a config reload replaces atomically: the
	// effective configuration, the reload bookkeeping, and the watched-file
	// stamps used to detect a change cheaply.
	cfgMu         sync.RWMutex
	cfg           *config.Config
	configPaths   []string
	watchPaths    []string
	watchPolicies map[string][]discoveryWatchPolicy
	generation    uint64
	loadedAt      time.Time
	lastReloadErr string
	reloadBusy    bool
	stamps        map[string]configStamp
	loadOptions   *config.LoadOptions
}

// NewLocal constructs the runtime for one project and starts it observing
// health and ports. configPaths is the set of files Reload re-reads; it
// defaults to cfg.Paths when empty, matching how Kranz discovered the
// configuration in the first place. When opts.LoadOptions is set it takes
// precedence and configPaths is ignored, because reloading must re-resolve the
// composition request — discovery, globs, and ordered overrides included — not
// merely re-read an expanded file list.
func NewLocal(cfg *config.Config, configPaths []string, opts Options) *Local {
	manager := service.NewManager(cfg)

	healthChecker := opts.HealthChecker
	if healthChecker == nil {
		healthChecker = health.NewChecker()
	}
	portChecker := opts.PortChecker
	if portChecker == nil {
		portChecker = port.NewChecker()
	}
	listenerScanner := opts.ListenerScanner
	if listenerScanner == nil {
		listenerScanner = port.NewListenerScanner()
	}
	manager.SetHealthChecker(healthChecker)
	manager.SetPortChecker(portChecker)
	manager.SetListenerScanner(listenerScanner)

	paths := append([]string(nil), configPaths...)
	if opts.LoadOptions != nil {
		paths = append([]string(nil), opts.LoadOptions.Sources...)
	} else if len(paths) == 0 {
		paths = append([]string(nil), cfg.Paths...)
	}
	watchPaths := watchedConfigPaths(cfg.Paths, cfg.WatchPaths)
	watchPolicies := discoveryWatchPolicies(cfg)
	stamps, stampErr := readConfigStampsWithPolicies(watchPaths, watchPolicies)
	initialReloadError := ""
	if stampErr != nil {
		// A watch-path scan that fails at construction is surfaced rather than
		// swallowed: change detection is degraded until the path is readable
		// again, and a silent failure would look like a project that never
		// changes.
		initialReloadError = "watch configuration: " + stampErr.Error()
	}

	loadOptions := cloneLoadOptions(opts.LoadOptions)
	if loadOptions != nil && loadOptions.Cache == nil {
		loadOptions.Cache = config.NewSourceCache()
	}
	return &Local{
		manager:       manager,
		healthChecker: healthChecker,
		portChecker:   portChecker,
		sessionID:     opts.SessionID,
		confirmations: make(map[string]confirmationRecord),
		cfg:           cfg,
		configPaths:   paths,
		watchPaths:    watchPaths,
		watchPolicies: watchPolicies,
		generation:    1,
		loadedAt:      time.Now(),
		lastReloadErr: initialReloadError,
		stamps:        stamps,
		loadOptions:   loadOptions,
	}
}

func cloneLoadOptions(options *config.LoadOptions) *config.LoadOptions {
	if options == nil {
		return nil
	}
	clone := *options
	clone.Sources = append([]string(nil), options.Sources...)
	clone.Overrides = append([]string(nil), options.Overrides...)
	return &clone
}

var _ API = (*Local)(nil)

func (l *Local) Config() *config.Config {
	l.cfgMu.RLock()
	defer l.cfgMu.RUnlock()
	return l.cfg
}

func (l *Local) RedactedConfig() (*config.Config, error) { return config.RedactedCopy(l.Config()) }

func (l *Local) Project() ProjectSnapshot {
	l.cfgMu.RLock()
	defer l.cfgMu.RUnlock()
	return ProjectSnapshot{
		Name:            l.cfg.Project,
		SessionID:       l.sessionID,
		Source:          l.cfg.Source,
		ConfigPaths:     append([]string(nil), l.configPaths...),
		WatchPaths:      append([]string(nil), l.watchPaths...),
		Generation:      l.generation,
		LoadedAt:        l.loadedAt,
		LastReloadError: l.lastReloadErr,
		Sources:         append([]config.ConfigSource(nil), l.cfg.Sources...),
		Diagnostics:     append([]config.CompositionDiagnostic(nil), l.cfg.CompositionDiagnostics...),
		Pending:         l.manager.PendingChanges(),
		Composition:     l.compositionRequest(),
	}
}

// ProjectComposition returns the request the shared composer can replay, so a
// client or delivery surface can rebuild the same effective graph without
// guessing at discovery roots or override order. It is the cross-process
// counterpart of ProjectSnapshot.Composition, which JSON deliberately omits
// because the request names absolute paths.
func (l *Local) ProjectComposition() *CompositionRequest {
	l.cfgMu.RLock()
	defer l.cfgMu.RUnlock()
	return l.compositionRequest()
}

// compositionRequest reports a request the shared composer can replay, so a
// client or delivery surface can rebuild the same effective graph without
// guessing at discovery roots or override order. A runtime built from an
// already-resolved file list synthesizes {Directory, Sources} from those paths;
// the result is nil only when there is nothing to replay, meaning neither a
// load option nor a config path was recorded.
func (l *Local) compositionRequest() *CompositionRequest {
	request := CompositionRequest{}
	if l.loadOptions != nil {
		request = CompositionRequest{
			Directory:      l.loadOptions.Directory,
			Sources:        append([]string(nil), l.loadOptions.Sources...),
			Overrides:      append([]string(nil), l.loadOptions.Overrides...),
			FollowSymlinks: l.loadOptions.FollowSymlinks,
		}
	} else if len(l.configPaths) > 0 {
		request = CompositionRequest{
			Directory: filepath.Dir(l.configPaths[0]),
			Sources:   append([]string(nil), l.configPaths...),
		}
	}
	if !request.Configured() {
		return nil
	}
	return &request
}

func (l *Local) snapshotOf(svc *service.Service) *ServiceSnapshot {
	identity := l.manager.ServiceIdentity(svc.Name)
	sourcePath := ""
	effective := l.manager.Config()
	for _, source := range effective.Sources {
		if source.ID == identity.SourceID {
			sourcePath = source.DisplayPath
			break
		}
	}
	l.cfgMu.RLock()
	generationNumber := l.generation
	l.cfgMu.RUnlock()
	generation := fmt.Sprintf("%d", generationNumber)
	runtimeRevision, reloadState := generation, "current"
	reloadReason := ""
	if change, pending := l.manager.PendingChangeFor(svc.Name); pending {
		reloadState = "pending_restart"
		reloadReason = change.Reason
		if generationNumber > 1 {
			runtimeRevision = fmt.Sprintf("%d", generationNumber-1)
		}
	}
	visibleConfig := svc.Config
	visibleConfig.Ports, visibleConfig.DetectPorts = svc.PortConfig()
	if owner, ok := effective.Services[svc.Name]; ok {
		visibleConfig.Actions, visibleConfig.ActionOrder = owner.Actions, owner.ActionOrder
	}
	snapshot := &ServiceSnapshot{
		ID:              identity.ID,
		Name:            svc.Name,
		SourceName:      identity.SourceName,
		SourceID:        identity.SourceID,
		SourcePath:      sourcePath,
		RuntimeRevision: runtimeRevision,
		DesiredRevision: generation,
		ReloadState:     reloadState,
		ReloadReason:    reloadReason,
		Config:          visibleConfig,
		State:           svc.GetState(),
		DetectedPorts:   svc.DetectedPorts(),
		DesiredRunning:  svc.DesiredRunning(),
		StatusObserved:  svc.LifecycleStatusObserved(),
		CanStart:        svc.CanStart(),
		CanStop:         svc.CanStop(),
	}
	// Keep the internal operation clock for dependency and restart bookkeeping.
	// Docker uptime is only known once the engine reports the actual start.
	if snapshot.State.Docker != nil {
		snapshot.State.StartedAt = snapshot.State.Docker.StartedAt
	} else if visibleConfig.ComposeRuntime != nil || visibleConfig.ContainerRuntime != nil {
		snapshot.State.StartedAt = time.Time{}
	}
	if l.healthChecker != nil {
		if h := l.healthChecker.GetHealth(svc.Name); h != nil {
			readiness, liveness := h.Probes()
			snapshot.Health = HealthSnapshot{
				Observed:   true,
				Ready:      h.IsReady(),
				Alive:      h.IsAlive(),
				ReadySince: h.GetReadySince(),
				LastCheck:  h.GetLastCheck(),
				Readiness:  readiness,
				Liveness:   liveness,
			}
		}
	}
	// The checker assumes success for absent probes. Do not report that
	// assumption as an observed Docker health check.
	if visibleConfig.HealthCheck == nil {
		if d := snapshot.State.Docker; d != nil {
			snapshot.Health = HealthSnapshot{Observed: d.Health != "", Ready: d.Health == "healthy", Alive: d.Health == "healthy"}
		} else if visibleConfig.ComposeRuntime != nil || visibleConfig.ContainerRuntime != nil {
			snapshot.Health = HealthSnapshot{}
		}
	}
	if snapshot.State.Cause == nil {
		snapshot.State.Cause = l.dependencyCause(snapshot)
	}
	return snapshot
}

// dependencyCause explains a service that wants to run but is stopped because
// something it depends on terminated unsuccessfully. It is derived rather than
// recorded: the dependency can fail at any time after this service gave up, so
// the fact is only true relative to the moment it is read.
func (l *Local) dependencyCause(snapshot *ServiceSnapshot) *config.StateCause {
	if !snapshot.DesiredRunning || snapshot.State.Status != config.StatusStopped {
		return nil
	}
	for _, dependency := range snapshot.Config.DependsOn {
		svc, ok := l.manager.GetService(dependency)
		if !ok {
			continue
		}
		state := svc.GetState()
		if !state.Completed || state.ExitCode == 0 {
			continue
		}
		exit := state.ExitCode
		return &config.StateCause{
			Type:       "dependency_failed",
			Dependency: dependency,
			ExitCode:   &exit,
			Message:    fmt.Sprintf("dependency %s exited with code %d", dependency, state.ExitCode),
		}
	}
	return nil
}

func (l *Local) Services() []*ServiceSnapshot {
	services := l.manager.Services()
	snapshots := make([]*ServiceSnapshot, len(services))
	for i, svc := range services {
		snapshots[i] = l.snapshotOf(svc)
	}
	return snapshots
}

func (l *Local) Service(name string) (*ServiceSnapshot, bool) {
	svc, ok := l.manager.GetService(name)
	if !ok {
		return nil, false
	}
	return l.snapshotOf(svc), true
}

func (l *Local) Tags() []string {
	return l.Config().GetAllTags()
}

func (l *Local) ManagedServiceForPID(pid int) string {
	return l.manager.ManagedServiceForPID(pid)
}

// StartConfirmationNames mirrors the dependency walk the dashboard used to
// perform itself: it visits names (and, when includeDependencies is true,
// their transitive config.Service.DependsOn) depth-first, collecting every
// startable service whose start action requires confirmation in the order
// its dependencies are visited before it.
func (l *Local) StartConfirmationNames(names []string, includeDependencies bool) []string {
	cfg := l.Config()
	selected := make(map[string]bool)
	confirmed := make([]string, 0, len(names))
	var visit func(string)
	visit = func(name string) {
		if selected[name] {
			return
		}
		selected[name] = true
		if includeDependencies {
			for _, dependency := range cfg.Services[name].DependsOn {
				visit(dependency)
			}
		}
		snapshot, ok := l.Service(name)
		if !ok || !snapshot.CanStart {
			return
		}
		if start := snapshot.Config.StartAction(); start != nil && start.ConfirmationRequired() {
			confirmed = append(confirmed, name)
		}
	}
	for _, name := range names {
		visit(name)
	}
	return confirmed
}

func (l *Local) RequiresStopConfirmation(names []string) bool {
	for _, name := range names {
		if snapshot, ok := l.Service(name); ok && snapshot.CanStop {
			return true
		}
	}
	return false
}

func (l *Local) AffectedServices(name string) []string {
	return l.manager.GetAffectedServices(name)
}

func (l *Local) ShutdownPlan() ShutdownPlan {
	var plan ShutdownPlan
	for _, svc := range l.Services() {
		if !ServiceStartPlanned(svc) {
			continue
		}
		switch {
		case !svc.Config.IsDetached():
			plan.Managed = append(plan.Managed, svc.Name)
		case svc.Config.StopOnExitEnabled():
			plan.DetachedStop = append(plan.DetachedStop, svc.Name)
		default:
			plan.DetachedKeep = append(plan.DetachedKeep, svc.Name)
		}
	}
	return plan
}

func (l *Local) StartServicesContext(ctx context.Context, names []string) error {
	return l.manager.StartServicesContext(ctx, names)
}

func (l *Local) StopServices(names []string) error {
	return l.manager.StopServices(names)
}

func (l *Local) ForceStopServices(names []string) error {
	return l.manager.ForceStopServices(names)
}

func (l *Local) ForceStartServices(names []string) error {
	return l.manager.ForceStartServices(names)
}

func (l *Local) ForceStartServicesContext(ctx context.Context, names []string) error {
	return l.manager.ForceStartServicesContext(ctx, names)
}

func (l *Local) StopAll() error {
	return l.manager.StopAll()
}

func (l *Local) RestartAll() error {
	err := l.manager.RestartAll()
	l.syncAcceptedConfig()
	return err
}

func (l *Local) RestartAllContext(ctx context.Context) error {
	err := l.manager.RestartAllContext(ctx)
	l.syncAcceptedConfig()
	return err
}

func (l *Local) RestartService(name string) error {
	err := l.manager.RestartService(name)
	l.syncAcceptedConfig()
	return err
}

func (l *Local) RestartServices(names []string) error {
	err := l.manager.RestartServices(names)
	l.syncAcceptedConfig()
	return err
}

func (l *Local) RestartServicesContext(ctx context.Context, names []string) error {
	err := l.manager.RestartServicesContext(ctx, names)
	l.syncAcceptedConfig()
	return err
}

func (l *Local) ForceRestartServices(names []string) error {
	return l.ForceRestartServicesContext(context.Background(), names)
}

func (l *Local) ForceRestartServicesContext(ctx context.Context, names []string) error {
	err := l.manager.ForceRestartServicesContext(ctx, names)
	l.syncAcceptedConfig()
	return err
}

func (l *Local) syncAcceptedConfig() {
	l.cfgMu.Lock()
	l.cfg = l.manager.Config()
	l.cfgMu.Unlock()
}

func (l *Local) HasRunningServices() bool {
	return l.manager.HasRunningServices()
}

func (l *Local) ProjectExitRequested() (bool, int) {
	return l.manager.ProjectExitRequested()
}

func (l *Local) Shutdown() error {
	l.healthChecker.StopAll()
	return l.manager.Shutdown()
}

// ShutdownRemaining estimates the number of services eligible for shutdown
// before the staged worker acquires the manager's lifecycle locks.
func (l *Local) ShutdownRemaining() int {
	return l.manager.ShutdownRemaining()
}

// ShutdownInStages lets the supervisor review each stop and the final
// application shutdown before they begin.
func (l *Local) ShutdownInStages(proceed func(remaining int, final bool) bool) (aborted bool, err error) {
	aborted, err = l.manager.ShutdownInStages(proceed)
	if !aborted && err == nil {
		l.healthChecker.StopAll()
	}
	return aborted, err
}

func (l *Local) RunAction(ctx context.Context, id config.ActionID) (ActionResult, error) {
	return l.manager.RunAction(ctx, id)
}

// RunActionDefinition executes an immutable, plan-bound action definition.
func (l *Local) RunActionDefinition(ctx context.Context, id config.ActionID, action config.Action) (ActionResult, error) {
	return l.manager.RunActionDefinition(ctx, id, action)
}

func (l *Local) ActionState(id config.ActionID) (ActionResult, bool) {
	return l.manager.ActionState(id)
}

func (l *Local) ActionStates() []ActionResult {
	return l.manager.ActionStates()
}

func (l *Local) ActionResult(id config.ActionID, run int) (ActionResult, error) {
	return l.manager.ActionResult(id, run)
}

func (l *Local) CancelAction(id config.ActionID) bool {
	return l.manager.CancelAction(id)
}

func (l *Local) AcquireInteractiveAction(id config.ActionID) (config.Action, string, error) {
	return l.manager.AcquireInteractiveAction(id)
}

func (l *Local) AcquireInteractiveActionContext(ctx context.Context, id config.ActionID) (config.Action, string, error) {
	return l.manager.AcquireInteractiveActionContext(ctx, id)
}

func (l *Local) AcquireInteractivePlan(ctx context.Context, request PlanRequest, token string) (OperationPlan, config.Action, string, error) {
	plan, resolved, err := l.resolvePlan(request)
	if err != nil {
		return plan, config.Action{}, "", err
	}
	if request.Operation != "action" || resolved == nil || !resolved.definition.InteractiveEnabled() {
		return plan, config.Action{}, "", fmt.Errorf("%w: %s/%s", ErrInteractiveAction, request.Action.Owner, request.Action.Name)
	}
	// Terminal handoff always needs an explicit, plan-bound confirmation even
	// when the rendered values themselves are safe.
	if !plan.RequiresConfirmation {
		plan.RequiresConfirmation = true
		plan.Fingerprint = operationFingerprint(plan)
	}
	if token != "" {
		if err := l.consumeConfirmation(token, plan); err != nil {
			return plan, config.Action{}, "", err
		}
	} else {
		plan.ConfirmationToken = l.issueConfirmation(plan, confirmationExecution)
		return plan, config.Action{}, "", &ConfirmationRequiredError{Plan: plan}
	}
	action, lease, err := l.manager.AcquireInteractiveActionDefinitionContext(ctx, request.Action, resolved.definition)
	return plan, action, lease, err
}

func (l *Local) CompleteInteractiveAction(id config.ActionID, lease string, execErr error, exitCode, pid int) (ActionResult, error) {
	return l.manager.CompleteInteractiveAction(id, lease, exitCode, pid, execErr)
}

func (l *Local) Runs() []RunSummary { return l.manager.AllRunSummaries() }

func (l *Local) RunRetention() []RunRetentionBoundary { return l.manager.RunRetentionBoundaries() }

func (l *Local) Logs(name string) []config.LogEntry {
	svc, ok := l.manager.GetService(name)
	if !ok {
		return nil
	}
	return svc.LogEntries()
}

func (l *Local) ActionLogs(id config.ActionID) []config.LogEntry {
	return l.manager.ActionLogs(id)
}

func (l *Local) logSnapshot(target logTarget) ([]config.LogEntry, uint64) {
	if target.isAction() {
		return l.manager.ActionLogSnapshot(target.action)
	}
	svc, ok := l.manager.GetService(target.service)
	if !ok {
		return nil, 0
	}
	return svc.LogSnapshot()
}

func (l *Local) QueryLogs(query LogQuery) (LogResult, error) {
	return queryLogs(l, query)
}

func (l *Local) ClearActionLogs(id config.ActionID) { l.manager.ClearActionLogs(id) }

func (l *Local) ClearLogs(name string) {
	svc, ok := l.manager.GetService(name)
	if !ok {
		return
	}
	svc.ClearLogs()
	svc.ResetNewLogCount()
}

func (l *Local) MarkLogsRead(name string) {
	svc, ok := l.manager.GetService(name)
	if !ok {
		return
	}
	svc.ResetNewLogCount()
}

func (l *Local) HealthHistory(name string) []string {
	if l.healthChecker == nil {
		return nil
	}
	h := l.healthChecker.GetHealth(name)
	if h == nil {
		return nil
	}
	return h.History.Lines()
}

func (l *Local) InspectPorts(ports []int) (map[int]*config.PortInfo, error) {
	l.portMu.RLock()
	checker := l.portChecker
	l.portMu.RUnlock()
	return checker.CheckPorts(ports)
}

func (l *Local) ReleaseExternalPort(portNumber, expectedPID int) (bool, error) {
	l.portMu.RLock()
	checker := l.portChecker
	l.portMu.RUnlock()
	info, err := checker.CheckPort(portNumber)
	if err != nil {
		return false, err
	}
	if info == nil {
		return true, nil
	}
	if info.PID != expectedPID {
		return false, fmt.Errorf("port %d owner changed from PID %d to PID %d; refusing to stop it", portNumber, expectedPID, info.PID)
	}
	if owner := l.manager.ManagedServiceForPID(info.PID); owner != "" {
		return false, fmt.Errorf("port %d is now owned by Kranz service %s; refusing to stop it as external", portNumber, owner)
	}
	return false, port.TerminateExternalPID(expectedPID, 3*time.Second)
}

func (l *Local) SetPortChecker(checker port.Checker) {
	l.portMu.Lock()
	l.portChecker = checker
	l.portMu.Unlock()
	l.manager.SetPortChecker(checker)
}

func (l *Local) SetServiceStatusForTest(name string, status config.ServiceStatus) {
	if svc, ok := l.manager.GetService(name); ok {
		svc.SetStatus(status)
	}
}

func (l *Local) SetServiceStateForTest(name string, state config.ServiceState) {
	if svc, ok := l.manager.GetService(name); ok {
		svc.SetState(state)
	}
}

func (l *Local) SetServiceDesiredRunningForTest(name string, desiredRunning bool) {
	if svc, ok := l.manager.GetService(name); ok {
		svc.SetDesiredRunning(desiredRunning)
	}
}

func (l *Local) AppendLogForTest(name, line string) {
	if svc, ok := l.manager.GetService(name); ok {
		svc.AppendLog(line)
	}
}

func (l *Local) AppendLogAtForTest(name string, timestamp time.Time, line string) {
	if svc, ok := l.manager.GetService(name); ok {
		svc.AppendLogAt(timestamp, line)
	}
}
