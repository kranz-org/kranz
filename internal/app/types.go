// Package app is the shared application layer between Kranz's delivery
// surfaces. It owns the runtime (service.Manager, health.Checker, and
// port.Checker) and exposes it as value snapshots and plain operations, so a
// TUI, a CLI, and a future MCP adapter can drive the same lifecycle, action,
// and configuration contracts without any of them reaching into the runtime
// packages directly.
package app

import (
	"fmt"
	"os"
	"os/exec"
	"time"

	"github.com/kranz-org/kranz/internal/config"
	"github.com/kranz-org/kranz/internal/health"
	"github.com/kranz-org/kranz/internal/service"
)

// ResolveCheckTarget re-exports health.ResolveCheckTarget: it resolves a
// dynamic-port health check against a service's currently detected ports. It
// is a pure function over config values, not runtime state, but a delivery
// surface still reaches it through app rather than importing internal/health
// itself, to keep the boundary a single, checkable rule.
var ResolveCheckTarget = health.ResolveCheckTarget

// ActionResult, ActionStatus, ReloadResult, and PortConflictError are already
// plain value types in internal/service. Aliasing them here (rather than
// redeclaring the type) keeps their behaviour, including ActionStatus's
// String method, while letting every other package reference them through
// app instead of importing internal/service itself.
type (
	ActionResult          = service.ActionResult
	ActionStatus          = service.ActionStatus
	ReloadResult          = service.ReloadResult
	PendingChange         = service.PendingChange
	PortConflictError     = service.PortConflictError
	ActionBusyError       = service.ActionBusyError
	ActionExitError       = service.ActionExitError
	ActionRunEvictedError = service.ActionRunEvictedError
	RunKind               = service.RunKind
	RunTarget             = service.RunTarget
	RunOutputState        = service.RunOutputState
	RunOutputSummary      = service.RunOutputSummary
	RunSummary            = service.RunSummary
	RunRetentionBoundary  = service.RunRetentionBoundary
)

const (
	RunKindService = service.RunKindService
	RunKindAction  = service.RunKindAction
)

var (
	ServiceRunTarget = service.ServiceRunTarget
	ActionRunTarget  = service.ActionRunTarget
)

// Re-exported so a caller never has to import internal/service for a
// constant it needs to compare an ActionResult.Status against.
const (
	ActionReady     = service.ActionReady
	ActionRunning   = service.ActionRunning
	ActionSucceeded = service.ActionSucceeded
	ActionFailed    = service.ActionFailed
	ActionTimedOut  = service.ActionTimedOut
	ActionCancelled = service.ActionCancelled
)

var (
	ErrActionNotFound       = service.ErrActionNotFound
	ErrActionRunNotFound    = service.ErrActionRunNotFound
	ErrActionRunnerStopping = service.ErrActionRunnerStopping
	ErrInteractiveAction    = service.ErrInteractiveAction
)

// HealthSnapshot is a value copy of a service's readiness/liveness state.
// Observed is false until health monitoring has produced a first result for
// the service, mirroring health.Checker.GetHealth returning nil.
type HealthSnapshot struct {
	Observed   bool      `json:"observed"`
	Ready      bool      `json:"ready"`
	Alive      bool      `json:"alive"`
	ReadySince time.Time `json:"ready_since,omitempty"`
	LastCheck  time.Time `json:"last_check,omitempty"`
	// Readiness and Liveness carry the probe target and its last error. Ready
	// and Alive say whether a probe passes; these say what it contacted and
	// what came back, which is the part a reader otherwise reconstructs from
	// health history text.
	Readiness health.ProbeState `json:"readiness"`
	Liveness  health.ProbeState `json:"liveness"`
}

// ServiceSnapshot is a point-in-time, concurrency-safe copy of one service's
// configuration and runtime state. It intentionally carries no live pointer
// back into the runtime: every field is a value, so the same type can later
// travel across the IPC boundary a future stream adds without redesign.
type ServiceSnapshot struct {
	ID              string              `json:"id"`
	Name            string              `json:"name"`
	SourceName      string              `json:"source_name,omitempty"`
	SourceID        string              `json:"source_id,omitempty"`
	SourcePath      string              `json:"source_path,omitempty"`
	RuntimeRevision string              `json:"runtime_revision,omitempty"`
	DesiredRevision string              `json:"desired_revision,omitempty"`
	ReloadState     string              `json:"reload_state"`
	ReloadReason    string              `json:"reload_reason,omitempty"`
	Config          config.Service      `json:"config"`
	State           config.ServiceState `json:"state"`
	DetectedPorts   []int               `json:"detected_ports"`
	DesiredRunning  bool                `json:"desired_running"`
	StatusObserved  bool                `json:"status_observed"`
	CanStart        bool                `json:"can_start"`
	CanStop         bool                `json:"can_stop"`
	Health          HealthSnapshot      `json:"health"`
}

// RunExport is a detached, explicit snapshot suitable for clipboard or file
// export. It includes identity/provenance and retention metadata beside the
// exact canonical entries that remain available.
type RunExport struct {
	Summary   RunSummary           `json:"summary"`
	Retention RunRetentionBoundary `json:"retention"`
	Entries   []config.LogEntry    `json:"entries"`
}

// ServiceStartPlanned reports whether a service is running, starting, or
// queued to start — the same "counts as active for toggle purposes" test the
// dashboard's start/stop button and quit plan both need.
func ServiceStartPlanned(svc *ServiceSnapshot) bool {
	if svc == nil {
		return false
	}
	if svc.State.Status == config.StatusUnknown {
		return svc.DesiredRunning
	}
	return svc.State.Status != config.StatusStopped || svc.DesiredRunning
}

// PrimaryServiceAction is the single start/stop decision used by the TUI and
// structured adapters. An empty result means neither mutation is currently
// available; callers must execute the returned explicit operation, never a
// stateful toggle RPC.
func PrimaryServiceAction(svc *ServiceSnapshot) string {
	if svc == nil {
		return ""
	}
	if ServiceStartPlanned(svc) {
		if svc.CanStop {
			return "stop"
		}
		return ""
	}
	if svc.CanStart {
		return "start"
	}
	return ""
}

// BuildInteractiveCommand constructs the *exec.Cmd for an interactive action,
// deterministically from its resolved configuration. Every delivery surface
// that acquires an interactive lease builds and runs this command itself —
// the runtime cannot own the process, since only the caller holding the
// terminal can hand it over. It mirrors
// internal/service/action_interactive.go's interactiveCommand exactly,
// including setting no process group, so Ctrl+C reaches the command the user
// is looking at.
func BuildInteractiveCommand(action config.Action) *exec.Cmd {
	var command *exec.Cmd
	if len(action.Argv) > 0 {
		command = exec.Command(action.Argv[0], action.Argv[1:]...)
	} else {
		shell := action.Shell
		if shell == "" {
			shell = "sh"
		}
		command = exec.Command(shell, "-c", action.Command)
	}
	command.Dir = action.Dir
	command.Env = os.Environ()
	for name, value := range action.Env {
		command.Env = append(command.Env, fmt.Sprintf("%s=%s", name, value))
	}
	return command
}

// CompositionRequest is the request that produced the effective configuration.
// A delivery surface that needs the same effective graph — a TUI reloading
// saved appearance, for example — replays it through the shared composer
// instead of implementing its own discovery, name resolution, or merge. It
// carries only the inputs, never a cache: a recomposition starts from disk.
// Every path is absolute, so the fields stay out of JSON; the runtime carries
// the request through its own explicit wire shape instead of a snapshot.
type CompositionRequest struct {
	Directory      string   `json:"-"`
	Sources        []string `json:"-"`
	Overrides      []string `json:"-"`
	FollowSymlinks bool     `json:"-"`
}

// Configured reports whether the request names anything the composer can use.
// A nil or zero request means there is nothing to replay: the runtime recorded
// neither load options nor config paths.
func (r *CompositionRequest) Configured() bool {
	return r != nil && (r.Directory != "" || len(r.Sources) > 0 || len(r.Overrides) > 0 || r.FollowSymlinks)
}

// ProjectSnapshot describes the currently loaded configuration and the
// health of its hot-reload pipeline.
type ProjectSnapshot struct {
	SessionID       string                         `json:"session_id"`
	Name            string                         `json:"name"`
	Version         string                         `json:"version,omitempty"`
	Source          config.SourceFormat            `json:"source"`
	ConfigPaths     []string                       `json:"config_paths"`
	WatchPaths      []string                       `json:"watch_paths"`
	Generation      uint64                         `json:"generation"`
	LoadedAt        time.Time                      `json:"loaded_at"`
	LastReloadError string                         `json:"last_reload_error,omitempty"`
	Sources         []config.ConfigSource          `json:"sources,omitempty"`
	Diagnostics     []config.CompositionDiagnostic `json:"diagnostics,omitempty"`
	Pending         []service.PendingChange        `json:"pending,omitempty"`
	// Composition lets an in-process caller rebuild the exact effective graph
	// this snapshot describes without guessing at discovery roots or override
	// order. It is nil only when there is nothing to replay. It is excluded from
	// the snapshot's JSON because it names absolute paths; wire clients fetch it
	// explicitly through the API's ProjectComposition accessor.
	Composition *CompositionRequest `json:"-"`
}

// ShutdownPlan describes what a full shutdown will do to every active
// service: which managed processes stop, which detached resources run their
// configured stop command, and which detached resources are left running
// because Kranz never owned their lifecycle.
type ShutdownPlan struct {
	Managed      []string
	DetachedStop []string
	DetachedKeep []string
}

// ShutdownProgress describes a supervisor-owned shutdown. Preparing means an
// earlier lifecycle operation is still settling. Remaining then includes the
// service currently stopping. Done means shutdown completed, aborted, or failed.
type ShutdownProgress struct {
	Preparing bool
	Remaining int
	Done      bool
	Aborted   bool
	Error     string
}
