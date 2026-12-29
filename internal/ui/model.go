package ui

import (
	"context"
	"fmt"
	"io"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/kranz-org/kranz/internal/app"
	"github.com/kranz-org/kranz/internal/config"
	kranzlog "github.com/kranz-org/kranz/internal/log"
	kranzruntime "github.com/kranz-org/kranz/internal/runtime"
	usersettings "github.com/kranz-org/kranz/internal/settings"
)

// ViewMode identifies the dashboard or modal currently rendered by the TUI.
type ViewMode int

const (
	ModeNormal ViewMode = iota
	ModeHealthHistory
	ModeNotifications
	ModeSearch
	ModeHelp
	ModeConfirmQuit
	ModePortConflict
	ModeConfirmRestart
	ModeConfirmConfigReload
	ModeConfirmClearLogs
	ModeConfirmAction
	ModeConfirmServiceStart
	ModeConfirmServiceStop
	ModeConfirmThemeSave
	ModeThemes
	ModeConfigMap
	ModeRunList
	ModeRunExport
	ModeConfirmDeleteRun
	ModeRuntimeSwitcher
	ModeRuntimeLost
	ModeRuntimeStop
	ModeParamEdit
	ModeParamForm
	ModeDependencies
	ModeTopology
	ModeResources
	modeShutdownProgress
)

type runViewMode uint8

const (
	runViewCombined runViewMode = iota
	runViewSingle
)

type runSelectionState struct {
	Mode          runViewMode
	Run           uint32
	FollowsLatest bool
}

type runViewportKey struct {
	Target app.RunTarget
	Mode   runViewMode
	Run    uint32
}

type runViewportState struct {
	Offset, Anchor int
	Follow, Paused bool
	Pattern        string
	SearchMode     logSearchMode
	CurrentMatch   int
}

type themeSaveScope uint8

const (
	themeSaveNone themeSaveScope = iota
	themeSaveGlobal
	themeSaveProject
)

type panelFocus int

const (
	panelServices panelFocus = iota + 1
	panelDetails
	panelLogs
	panelPinnedLogs
)

type listMode int

const (
	listServices listMode = iota
	listTags
)

type tagListRow struct {
	Tag     string
	Service *app.ServiceSnapshot
}

type actionListRowKind uint8

const (
	actionRowService actionListRowKind = iota
	actionRowComposeStack
	actionRowGroup
	actionRowAction
	actionRowParam
	actionRowParamValue
	actionRowPreview
)

type actionListRow struct {
	Kind         actionListRowKind
	Service      *app.ServiceSnapshot
	Stack        string
	ComposeChild bool
	Group        string
	Action       config.ActionID
	Param        string
	Value        string
	Preview      string
	// Continued marks a command row that carries on from the one above it,
	// so only the first of them wears the prompt.
	Continued bool
	// Blocked marks a command row showing the template of a command the
	// current values cannot build.
	Blocked bool
}

type logSearchMode int

const (
	searchFilter logSearchMode = iota
	searchHighlight
)

type operationKind string

const (
	operationStart        operationKind = "start"
	operationStartSet     operationKind = "start-selection"
	operationForceStart   operationKind = "force-start"
	operationForceStop    operationKind = "force-stop"
	operationStopAll      operationKind = "stop-all"
	operationStopSet      operationKind = "stop-selection"
	operationRestart      operationKind = "restart"
	operationRestartSet   operationKind = "restart-selection"
	operationForceRestart operationKind = "force-restart"
	operationRestartAll   operationKind = "restart-all"
)

type operationResultMsg struct {
	id         int
	kind       operationKind
	target     string
	err        error
	sessionGen uint64
}

type actionResultMsg struct {
	id         config.ActionID
	result     app.ActionResult
	err        error
	sessionGen uint64
}

type shutdownResultMsg struct {
	err              error
	chooseAfterClose bool
}
type shellFinishedMsg struct{ err error }
type runExportResultMsg struct {
	path string
	err  error
}
type backgroundColorMsg struct {
	dark bool
	err  error
}
type systemAppearanceMsg struct {
	dark      bool
	available bool
	// scheduled marks the message as coming from the backstop tick, which is
	// the only one that re-arms it. A probe triggered by regained focus must
	// not start a second tick chain.
	scheduled bool
}
type releasePortResultMsg struct {
	planID      int
	port        int
	pid         int
	alreadyFree bool
	err         error
	sessionGen  uint64
}
type tickMsg time.Time

type configReloadMsg struct {
	result   app.ReloadResult
	err      error
	external bool
	// generation is the *configuration* generation (app.ProjectSnapshot.
	// Generation), used to detect whether the project itself changed.
	generation uint64
	changed    bool
	// sessionGen is the runtime-session generation active when this reload
	// was dispatched, guarding against a reload begun before a switch being
	// applied to the dashboard of a different runtime after it.
	sessionGen uint64
}

type configReloadPreviewMsg struct {
	removed     []string
	fingerprint string
	sessionGen  uint64
}

type configChangedMsg struct {
	changed           bool
	err               error
	baseGeneration    uint64
	projectGeneration uint64
	sessionGen        uint64
}

type portDetailsMsg struct {
	id         int
	service    string
	details    map[int]*config.PortInfo
	err        error
	checked    time.Time
	sessionGen uint64
}

// Model owns Kranz's Bubble Tea state and runtime service integrations.
type Model struct {
	logViewerCleanup func()
	logCommands      [logSlotCount]*logCommandView
	logCommandBypass [logSlotCount]bool
	logCommandEpoch  uint64
	logClick         logClickState
	logSelection     *logSelection
	terminalOutput   io.Writer
	cfg              *config.Config
	version          string
	workingDirectory string

	app                   app.API
	services              []*app.ServiceSnapshot
	allServices           []*app.ServiceSnapshot
	runtimeServices       []*app.ServiceSnapshot
	runtimePending        []app.PendingChange
	runs                  []app.RunSummary
	actionStates          map[config.ActionID]app.ActionResult
	logEntries            map[app.RunTarget][]config.LogEntry
	actionLogLines        map[app.RunTarget][]cachedActionLogLine
	actionRunLogLines     map[app.RunTarget]map[uint32][]cachedActionLogLine
	logCursors            map[app.RunTarget]string
	logTailLimits         map[app.RunTarget]int
	focused               int
	selected              map[string]bool
	detailOffset          int
	logOffset             int
	logAnchor             int
	pinnedOffset          int
	pinnedAnchor          int
	panelFocus            panelFocus
	listMode              listMode
	focusedAction         *config.ActionID
	focusedActionGroup    string
	focusedComposeStack   string
	expandedActionOwner   map[string]bool
	expandedComposeStacks map[string]bool

	// Parameter tree state. Parameters and their values expand inline in the
	// action list, so a parameterized action is driven without a separate form
	// screen and the same render feeds the preview and the execution.
	expandedActionParams map[config.ActionID]bool
	actionParamValues    map[config.ActionID]map[string]paramUIValue
	expandedParamOptions map[string]bool
	focusedParam         *paramRowFocus
	paramEdit            *paramEditState
	paramInput           textinput.Model
	paramForm            *paramFormState

	portDetails  map[int]*config.PortInfo
	portError    error
	portService  string
	portScanKey  portScanKey
	portChecked  time.Time
	portScanID   int
	portScanBusy bool

	detailProcesses detailProcessRead

	logRowCache         [logSlotCount]*logRowMetrics
	focusReported       func()
	lastAppearanceProbe time.Time

	logSearcher          *kranzlog.Searcher
	pinnedSearcher       *kranzlog.Searcher
	searchInput          textinput.Model
	exportInput          textinput.Model
	searchNudge          time.Time
	currentMatch         int
	pinnedMatch          int
	searchMode           logSearchMode
	pinnedSearchMode     logSearchMode
	pinnedLog            string
	pinnedTarget         app.RunTarget
	pinnedRunMode        runViewMode
	pinnedRun            uint32
	runTarget            app.RunTarget
	runMode              runViewMode
	allServiceRunsSingle bool
	selectedRun          uint32
	runFollowsLatest     bool
	runListCursor        int
	runStatusFilter      string
	runSelections        map[app.RunTarget]runSelectionState
	runViewports         map[runViewportKey]runViewportState
	exportTarget         app.RunTarget
	exportRun            uint32
	deleteTarget         app.RunTarget
	deleteRun            uint32

	mode            ViewMode
	width           int
	height          int
	ready           bool
	help            helpState
	infoModalOffset int
	// configMapOffset and configMapView hold the read-only configuration
	// provenance modal's scroll position and reading direction. Opening it
	// resets both; nothing here is persisted.
	configMapOffset int
	configMapView   configMapView
	dependencyModal dependencyModal
	resources       resourceView

	followMode   bool
	pinnedFollow bool
	logPaused    bool
	wrapLogs     bool
	showLogTime  bool
	selectedTags []string
	tagCursor    int
	expandedTags map[string]bool

	notifMu       sync.RWMutex
	notifications []config.Notification
	toastMessage  string
	toastTimer    time.Time

	confirmAction     string
	confirmTarget     string
	confirmRestartAll bool
	forceRestartNames []string
	pendingAction     *config.ActionID
	pendingActionStop bool
	// pendingParamRequest and pendingParamToken keep the exact confirmed
	// parameterized invocation so the confirmation modal can execute the same
	// rendered plan the form previewed.
	pendingParamRequest      *app.PlanRequest
	pendingParamToken        string
	pendingStartNames        []string
	pendingStartTarget       string
	pendingStartForce        bool
	pendingStopNames         []string
	pendingStopTarget        string
	pendingStopForce         bool
	pendingStopAll           bool
	pendingReloadRemoved     []string
	pendingReloadFingerprint string
	themeSaveScope           themeSaveScope
	clearTarget              string
	clearAction              *config.ActionID
	clearPinned              bool

	conflictPlanID   int
	conflictService  string
	conflictPorts    map[int]*config.PortInfo
	conflictOwner    string
	conflictExternal bool

	operation           string
	operationKind       operationKind
	operationID         int
	operationCancel     context.CancelFunc
	operations          map[int]*activeOperation
	keys                KeyMap
	userSettings        usersettings.Settings
	settingsPath        string
	activeTheme         Theme
	terminalDark        bool
	backgroundProbeBusy bool
	lastBackgroundProbe time.Time
	configGeneration    uint64
	configChanged       bool
	configCheckError    string
	lastConfigCheck     time.Time
	configReloadBusy    atomic.Bool
	configReloading     bool // explicit apply only, excluding passive checks
	reloadRequested     bool
	mousePressSequence  uint64
	lastListClickOwner  string
	lastListClickSeq    uint64
	lastListClickAt     time.Time
	systemAppearanceSet bool
	systemDark          bool
	themeBeforeDark     bool
	themeBefore         Theme
	settingsBefore      usersettings.Settings
	themeCursor         int
	themeUseProject     bool
	themeColorMode      string
	// Accent and background are the same shape: one source field answering where
	// the colour comes from, plus a custom value that survives while another
	// source is active so Custom stays available as a position in the a/b cycle.
	// themeAccentChanged is a separate axis — whether the user touched the accent
	// this session — and decides whether to write the user settings.
	themeAccentSource     themeAccentSource
	themeCustomAccent     string
	themeAccentChanged    bool
	themeBackgroundSource themeBackgroundSource
	themeCustomBackground string
	// One hex editor serves both colours; themeColorTarget says which one is
	// being edited.
	themeColorTarget   themeColorTarget
	themeColorInput    textinput.Model
	themeColorEditing  bool
	themeColorReplace  bool
	themeColorError    string
	configPaths        []string
	projectExitHandled bool

	shutdownOnce sync.Once
	shutdownErr  error
	detachOnExit bool
	programReady func()

	// Runtime switching. rpcClient is the same value as app when the model is
	// attached to a real local supervisor over the wire; it is nil for tests
	// and embedders that pass another app.API implementation, which makes
	// every field and method below a no-op rather than a nil-pointer risk.
	rpcClient          *kranzruntime.Client
	registry           *kranzruntime.Registry
	sessionID          string
	sessionRecord      kranzruntime.SessionRecord
	sessionConfigPaths []string
	sessionGeneration  uint64
	uiStateCache       map[string]runtimeUIState
	restartRuntime     func(directory string, configPaths []string) error

	switcherRows        []runtimeRow
	switcherCursor      int
	switcherLoading     bool
	switcherErr         string
	switcherGeneration  uint64
	switcherRefreshBusy bool
	lastSwitcherRefresh time.Time
	switcherConnecting  string
	switchSeq           uint64
	runtimeStopRecord   kranzruntime.SessionRecord
	runtimeStopPlan     app.ShutdownPlan
	runtimeStopOwned    []string
	runtimeStopLoading  bool
	runtimeStopBusy     bool
	runtimeStopErr      string
	runtimeStopSeq      uint64
	exiting             bool
	shutdownProgress    *shutdownProgressView

	recoveryReason      string
	recoveryBusy        bool
	recoveryErr         string
	recoveryShowingList bool
	recoverySeq         uint64
}

// ModelOptions supplies user-level preferences and their persistence path.
type ModelOptions struct {
	TerminalOutput io.Writer
	Settings       usersettings.Settings
	SettingsPath   string
	ConfigPaths    []string
	// DarkBackground is detected by the executable. Nil keeps the historical
	// dark default for embedders and deterministic tests.
	DarkBackground *bool
	// App is the application-layer runtime the model drives. When nil, one
	// is constructed from cfg and ConfigPaths with production defaults —
	// the shape every existing caller and test relies on.
	App app.API
	// DetachOnExit makes q/Ctrl+C close only this delivery surface. The
	// background runtime remains owned by its supervisor process.
	DetachOnExit bool
	// ProgramReady runs from Init after Bubble Tea has initialized its renderer.
	// The executable uses it to start renderer-level recovery safely.
	ProgramReady func()
	// FocusReported runs the first time the terminal reports a focus change.
	// It tells the mouse watchdog that this terminal announces the moment mouse
	// mode needs restoring, so the frequent poll can stand down.
	FocusReported func()
	// SessionRecord is the registry record for the runtime App is attached to.
	// It seeds the switcher's "current" row and is what Restart runtime uses
	// after losing the connection. Zero for an App that is not a
	// runtime.Client (tests, embedders).
	SessionRecord kranzruntime.SessionRecord
	// Registry is used to discover other local runtimes for the switcher. Nil
	// disables the switcher and recovery screen entirely (no-op), which is
	// what every test using a fake App wants; production passes
	// runtime.DefaultRegistry().
	Registry *kranzruntime.Registry
	// RestartRuntime spawns a new background supervisor for the project at
	// directory using configPaths, the same way the executable's normal
	// bare-launch path does — argv only, never a shell string. Nil disables
	// "Restart runtime" in the recovery screen (tests, embedders).
	RestartRuntime func(directory string, configPaths []string) error
}

// NewModel creates a model with default user settings and terminal detection.
func NewModel(cfg *config.Config, version string) *Model {
	return NewModelWithOptions(cfg, version, ModelOptions{})
}

// NewModelWithOptions creates a model with resolved project/user appearance.
func NewModelWithOptions(cfg *config.Config, version string, options ModelOptions) *Model {
	workingDirectory, _ := os.Getwd()
	if options.SessionRecord.Directory != "" {
		workingDirectory = options.SessionRecord.Directory
	}
	terminalDark := true
	if options.DarkBackground != nil {
		terminalDark = *options.DarkBackground
	}
	themeName, accent, background, colorMode := effectiveAppearance(cfg.UI, options.Settings)
	activeTheme, themeErr := applyAppearance(themeName, accent, background, colorMode, terminalDark)
	if themeErr != nil {
		activeTheme, _ = applyAppearance(DefaultTheme, "", backgroundTerminal, colorModeAuto, terminalDark)
	}
	application := options.App
	if application == nil {
		application = app.NewLocal(cfg, options.ConfigPaths, app.Options{})
	}
	runtimeServices := application.Services()
	project := application.Project()
	services := visibleServices(runtimeServices, project.Pending)
	rpcClient, _ := application.(*kranzruntime.Client)

	model := &Model{
		terminalOutput:        options.TerminalOutput,
		cfg:                   application.Config(),
		version:               version,
		workingDirectory:      workingDirectory,
		app:                   application,
		detachOnExit:          options.DetachOnExit,
		programReady:          options.ProgramReady,
		focusReported:         options.FocusReported,
		services:              services,
		allServices:           services,
		runtimeServices:       runtimeServices,
		runtimePending:        project.Pending,
		runs:                  application.Runs(),
		actionStates:          make(map[config.ActionID]app.ActionResult),
		logEntries:            make(map[app.RunTarget][]config.LogEntry),
		actionLogLines:        make(map[app.RunTarget][]cachedActionLogLine),
		actionRunLogLines:     make(map[app.RunTarget]map[uint32][]cachedActionLogLine),
		logCursors:            make(map[app.RunTarget]string),
		logTailLimits:         make(map[app.RunTarget]int),
		portDetails:           make(map[int]*config.PortInfo),
		selected:              make(map[string]bool),
		expandedTags:          make(map[string]bool),
		expandedActionOwner:   make(map[string]bool),
		expandedComposeStacks: make(map[string]bool),
		expandedActionParams:  make(map[config.ActionID]bool),
		actionParamValues:     make(map[config.ActionID]map[string]paramUIValue),
		expandedParamOptions:  make(map[string]bool),
		panelFocus:            panelServices,
		listMode:              listServices,
		logSearcher:           kranzlog.NewSearcher(),
		pinnedSearcher:        kranzlog.NewSearcher(),
		runSelections:         make(map[app.RunTarget]runSelectionState),
		runViewports:          make(map[runViewportKey]runViewportState),
		searchInput:           newSearchInput(),
		paramInput:            newParamInput(),
		exportInput:           newRunExportInput(),
		themeColorInput:       newThemeColorInput(),
		currentMatch:          -1,
		pinnedMatch:           -1,
		searchMode:            searchFilter,
		mode:                  ModeNormal,
		followMode:            true,
		pinnedFollow:          true,
		keys:                  DefaultKeyMap(),
		userSettings:          options.Settings,
		settingsPath:          options.SettingsPath,
		activeTheme:           activeTheme,
		terminalDark:          terminalDark,
		// The executable already performed the initial detection. Suppress the
		// focus event emitted immediately after focus reporting is enabled.
		lastBackgroundProbe: time.Now(),
		configGeneration:    project.Generation,
		notifications:       make([]config.Notification, 0),
		conflictPorts:       make(map[int]*config.PortInfo),
		operations:          make(map[int]*activeOperation),
		configPaths:         append([]string(nil), options.ConfigPaths...),
		rpcClient:           rpcClient,
		registry:            options.Registry,
		sessionID:           project.SessionID,
		sessionRecord:       options.SessionRecord,
		sessionConfigPaths:  append([]string(nil), project.ConfigPaths...),
		uiStateCache:        make(map[string]runtimeUIState),
		restartRuntime:      options.RestartRuntime,
	}
	if len(model.configPaths) == 0 {
		model.configPaths = append([]string(nil), cfg.Paths...)
	}
	if themeErr != nil {
		model.addNotification("appearance", themeErr.Error()+"; using the Kranz theme", config.LogWarn)
	}
	for _, diagnostic := range cfg.Diagnostics {
		model.addNotification("config", diagnostic, config.LogWarn)
	}
	if len(model.services) == 0 && len(model.cfg.ActionGroups) > 0 {
		model.focusServiceListRow(0)
	}
	model.refreshActionStates()
	model.refreshVisibleLogCaches()
	return model
}

const (
	backgroundTerminal = config.UIBackgroundTerminal
	backgroundTheme    = config.UIBackgroundTheme
	colorModeAuto      = config.UIColorModeAuto
	colorModeDark      = config.UIColorModeDark
	colorModeLight     = config.UIColorModeLight
)

// Init schedules runtime polling and the initial port inspection. Mouse-mode
// recovery is driven directly through tea.Program by the command package so
// its 250 ms watchdog never becomes a model event or a full render.
func (m *Model) Init() tea.Cmd {
	if m.programReady != nil {
		m.programReady()
	}
	// The tick is only the backstop; read the appearance once straight away so
	// startup does not wait a whole interval for the first answer.
	return tea.Batch(m.pollServices(), m.scanFocusedPorts(true), m.pollSystemAppearance(), m.probeSystemAppearance(),
		m.watchCurrentClientDone(), m.syncLogCommands(), m.refreshDetailProcesses())
}

func (m *Model) pollServices() tea.Cmd {
	return tea.Tick(m.runtimePollInterval(), func(t time.Time) tea.Msg { return tickMsg(t) })
}

// RequestedExitCode returns the exit code requested by an availability policy.
func (m *Model) RequestedExitCode() int {
	if m.shutdownProgress != nil {
		return 0
	}
	requested, code := m.app.ProjectExitRequested()
	if !requested {
		return 0
	}
	return code
}

// Update applies one Bubble Tea event and schedules any resulting operation.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	model, command := m.update(msg)
	return model, tea.Batch(command, m.syncLogCommands())
}

func (m *Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {

	switch msg := msg.(type) {
	case detailProcessesMsg:
		m.detailProcesses.busy = false
		if msg.key.session == m.sessionGeneration {
			m.detailProcesses.result = msg
		}
		return m, nil
	case resourceResultMsg:
		return m, m.handleResourceResult(msg)
	case resourceRefreshMsg:
		if m.resourceMessageCurrent(msg.generation, msg.session, false) {
			return m, m.queryResources(false)
		}
		return m, nil
	case logCommandChangedMsg:
		m.handleLogCommandChanged(msg)
		return m, nil
	case logViewerFinishedMsg:
		if msg.err != nil {
			m.addNotification("logs", "Log viewer closed: "+readableLog(msg.err.Error()), config.LogWarn)
		}
		return m, tea.Batch(tea.ClearScreen, m.probeTerminalBackground(true))

	case tea.WindowSizeMsg:
		if m.logSelection != nil {
			m.logSelection.dragging = false
			if !m.logSelection.active {
				m.logSelection = nil
			}
		}
		m.width, m.height, m.ready = msg.Width, msg.Height, true
		if m.mode == ModeResources {
			m.clampResourceTableViewport()
		}
		m.syncSearchInputWidth()
		return m, m.scanFocusedPorts(false)
	case tea.BlurMsg:
		if m.logSelection != nil {
			m.logSelection.dragging = false
			if !m.logSelection.active {
				m.logSelection = nil
			}
		}
		return m, nil
	case tea.FocusMsg:
		if m.logSelection != nil {
			m.logSelection.dragging = false
			if !m.logSelection.active {
				m.logSelection = nil
			}
		}
		// Some terminals (observed with Zed's integrated terminal) drop mouse
		// tracking mode when a tab or macOS workspace loses and regains focus.
		// Re-assert it immediately; the tick watchdog below also recovers when
		// the terminal drops the focus event itself.
		var searchCommand tea.Cmd
		if m.mode == ModeSearch {
			m.searchInput, searchCommand = m.searchInput.Update(msg)
		} else if m.mode == ModeThemes && m.themeColorEditing {
			m.themeColorInput, searchCommand = m.themeColorInput.Update(msg)
		} else if m.mode == ModeRunExport {
			m.exportInput, searchCommand = m.exportInput.Update(msg)
		} else if m.mode == ModeParamEdit {
			m.paramInput, searchCommand = m.paramInput.Update(msg)
		}
		if m.focusReported != nil {
			m.focusReported()
		}
		return m, tea.Batch(tea.EnableMouseCellMotion, searchCommand, m.probeSystemAppearance())
	case tea.KeyMsg:
		return m.handleKeyMsg(msg)
	case tea.MouseMsg:
		return m.handleMouseMsg(msg)
	case operationResultMsg:
		if msg.sessionGen != m.sessionGeneration {
			return m, nil
		}
		return m.handleOperationResult(msg)
	case actionResultMsg:
		if msg.sessionGen != m.sessionGeneration {
			return m, nil
		}
		return m.handleActionResult(msg)
	case actionPlanMsg:
		if msg.sessionGen != m.sessionGeneration {
			return m, nil
		}
		return m.handleActionPlan(msg)
	case releasePortResultMsg:
		if msg.sessionGen != m.sessionGeneration {
			return m, nil
		}
		if msg.err != nil {
			m.addNotification("port", msg.err.Error(), config.LogError)
			return m, nil
		}
		message := fmt.Sprintf("Stopped external PID %d on port %d", msg.pid, msg.port)
		if msg.alreadyFree {
			message = fmt.Sprintf("Port %d is now free", msg.port)
		}
		if msg.planID != 0 && (m.mode != ModePortConflict || msg.planID != m.conflictPlanID) {
			m.addNotification("port", message, config.LogInfo)
			return m, nil
		}
		m.addNotification("port", message+"; retrying", config.LogInfo)
		return m.retryPortConflict()
	case shutdownStartedMsg:
		return m.handleShutdownStarted(msg)
	case shutdownProgressMsg:
		return m.handleShutdownProgress(msg)
	case shutdownAbortMsg:
		return m.handleShutdownAbort(msg)
	case shutdownResultMsg:
		if m.shutdownProgress != nil && m.shutdownProgress.legacy {
			m.shutdownErr = msg.err
		}
		if msg.chooseAfterClose {
			return m.handleCloseAndChooseResult(msg.err)
		}
		if msg.err != nil {
			m.addNotification("system", "Shutdown failed: "+msg.err.Error(), config.LogError)
		}
		return m, tea.Quit
	case shellFinishedMsg:
		if msg.err != nil {
			m.addNotification("shell", "Command shell closed: "+msg.err.Error(), config.LogError)
		} else {
			m.addNotification("shell", "Returned to Kranz", config.LogInfo)
		}
		return m, tea.Batch(tea.ClearScreen, m.probeTerminalBackground(true))
	case selectionScrollMsg:
		return m.handleSelectionScroll(msg)
	case clipboardResultMsg:
		if msg.err != nil {
			m.addNotification(msg.source, "Clipboard output failed; check terminal clipboard permissions and retry", config.LogError)
		} else {
			m.addNotification(msg.source, fmt.Sprintf("Sent %d lines / %d bytes to clipboard", msg.lines, msg.bytes), config.LogInfo)
		}
		return m, nil
	case runExportResultMsg:
		if msg.err != nil {
			m.addNotification("export", "Run export failed: "+msg.err.Error(), config.LogError)
		} else {
			m.addNotification("export", "Run exported to "+msg.path, config.LogInfo)
		}
		m.mode = ModeNormal
		return m, nil
	case backgroundColorMsg:
		m.backgroundProbeBusy = false
		m.lastBackgroundProbe = time.Now()
		if msg.err != nil {
			return m, nil
		}
		return m, m.applyDetectedBackground(msg.dark, "Terminal")
	case systemAppearanceMsg:
		var poll tea.Cmd
		if msg.scheduled {
			poll = m.pollSystemAppearance()
		}
		if !msg.available {
			return m, poll
		}
		if !m.systemAppearanceSet {
			m.systemAppearanceSet = true
			m.systemDark = msg.dark
			return m, poll
		}
		if msg.dark == m.systemDark {
			return m, poll
		}
		m.systemDark = msg.dark
		return m, tea.Batch(poll, m.applyDetectedBackground(msg.dark, "System"))
	case portDetailsMsg:
		if msg.id != m.portScanID || msg.sessionGen != m.sessionGeneration {
			return m, nil
		}
		m.portScanBusy = false
		if svc := m.FocusedService(); svc != nil && svc.Name == msg.service {
			m.portService = msg.service
			m.portDetails = msg.details
			m.portError = msg.err
			m.portChecked = msg.checked
		}
		return m, nil
	case tickMsg:
		m.expireToast()
		if m.mode == ModeRuntimeLost {
			// The current connection is dead: do not poll it, but keep the
			// tick chain alive and keep the switcher list fresh if the user
			// opened "Choose running runtime" from recovery.
			return m, tea.Batch(m.pollServices(), m.refreshRuntimeListIfVisible())
		}
		m.refreshServices()
		if m.shutdownProgress != nil {
			return m, tea.Batch(m.pollServices(), m.scanFocusedPorts(false))
		}
		if requested, _ := m.app.ProjectExitRequested(); requested && !m.projectExitHandled {
			if m.logSelection != nil && m.logSelection.active {
				m.logSelection.disconnected = true
				m.logSelection.dragging = false
				m.mode = ModeRuntimeLost
				return m, m.pollServices()
			}
			m.projectExitHandled = true
			return m.beginLegacyShutdown()
		}
		return m, tea.Batch(
			m.pollServices(),
			m.scanFocusedPorts(false),
			m.refreshDetailProcesses(),
			m.checkConfigChanges(),
			m.refreshRuntimeListIfVisible(),
		)
	case searchNudgeMsg:
		// Ignore a chain left over from an earlier click.
		if !time.Time(msg).Equal(m.searchNudge) {
			return m, nil
		}
		if time.Since(m.searchNudge) >= searchNudgeDuration {
			m.searchNudge = time.Time{}
			return m, nil
		}
		return m, m.scheduleSearchNudge(m.searchNudge)
	case configReloadMsg:
		if msg.sessionGen != m.sessionGeneration {
			return m, nil
		}
		_, command := m.handleConfigReload(msg)
		return m, tea.Batch(command, m.resumeQueuedConfigReload())
	case configReloadPreviewMsg:
		if msg.sessionGen != m.sessionGeneration {
			return m, nil
		}
		return m.handleConfigReloadPreview(msg)
	case configChangedMsg:
		if msg.sessionGen != m.sessionGeneration || msg.baseGeneration != m.configGeneration {
			return m, m.resumeQueuedConfigReload()
		}
		var command tea.Cmd
		if msg.projectGeneration != m.configGeneration {
			_, command = m.handleConfigReload(configReloadMsg{generation: msg.projectGeneration, changed: true,
				external: true, sessionGen: msg.sessionGen})
		}
		if msg.err != nil {
			if message := msg.err.Error(); message != m.configCheckError {
				m.configCheckError = message
				m.addNotification("config", "Cannot check config changes: "+message, config.LogWarn)
			}
			return m, tea.Batch(command, m.resumeQueuedConfigReload())
		}
		m.configCheckError = ""
		m.configChanged = msg.changed
		return m, tea.Batch(command, m.resumeQueuedConfigReload())
	case appearanceReloadMsg:
		if msg.sessionGen != m.sessionGeneration {
			return m, nil
		}
		m.applyReloadedAppearance(msg)
		return m, nil
	case runtimeListMsg:
		return m.handleRuntimeListMsg(msg)
	case switchTargetMsg:
		return m.handleSwitchTargetMsg(msg)
	case runtimeStopPlanMsg:
		return m.handleRuntimeStopPlanMsg(msg)
	case runtimeStopResultMsg:
		return m.handleRuntimeStopResultMsg(msg)
	case currentRuntimeLostMsg:
		return m.handleCurrentRuntimeLostMsg(msg)
	case restartRuntimeMsg:
		return m.handleRestartRuntimeMsg(msg)
	default:
		// textinput emits private follow-up messages for clipboard paste and
		// cursor blinking. Feed them back to the component while the editor is
		// open instead of dropping them at the application boundary.
		if m.mode == ModeSearch {
			var command tea.Cmd
			m.searchInput, command = m.searchInput.Update(msg)
			return m, command
		}
		if m.mode == ModeThemes && m.themeColorEditing {
			var command tea.Cmd
			m.themeColorInput, command = m.themeColorInput.Update(msg)
			m.sanitizeThemeColorInput()
			return m, command
		}
		if m.mode == ModeParamEdit {
			var command tea.Cmd
			m.paramInput, command = m.paramInput.Update(msg)
			return m, command
		}
		if m.mode == ModeHelp && m.help.page != helpTopic {
			return m, m.updateHelpSearch(msg)
		}
		return m, nil
	}
}

func (m *Model) refreshServices() {
	m.setServiceSnapshots(m.app.Services(), m.app.Project().Pending)
	visible := make(map[string]bool, len(m.allServices))
	for _, svc := range m.allServices {
		visible[svc.Name] = true
	}
	for name := range m.selected {
		if !visible[name] {
			delete(m.selected, name)
		}
	}
	m.refreshRunSummaries()
	m.refreshActionStates()
	m.refreshVisibleLogCaches()
	rows := m.tagRows()
	m.tagCursor = min(max(0, len(rows)-1), max(0, m.tagCursor))
	if len(m.services) == 0 {
		m.focused = 0
	} else if m.focused >= len(m.services) {
		m.focused = len(m.services) - 1
	}
	m.markFocusedRead()
}

func (m *Model) setServiceSnapshots(services []*app.ServiceSnapshot, pending []app.PendingChange) {
	m.runtimeServices, m.runtimePending = services, pending
	m.allServices = visibleServices(services, pending)
	m.services = m.allServices
}

// A running service removed from the configuration remains in the supervisor
// until it stops, but it no longer belongs in the configured service list.
func visibleServices(services []*app.ServiceSnapshot, pending []app.PendingChange) []*app.ServiceSnapshot {
	removed := make(map[string]bool)
	for _, change := range pending {
		if change.Kind == "remove" {
			removed[change.Name] = true
		}
	}
	if len(removed) == 0 {
		return services
	}
	visible := make([]*app.ServiceSnapshot, 0, len(services))
	for _, svc := range services {
		if !removed[svc.Name] {
			visible = append(visible, svc)
		}
	}
	return visible
}

func (m *Model) expireToast() {
	m.notifMu.RLock()
	expired := m.toastMessage != "" && time.Since(m.toastTimer) > 5*time.Second
	m.notifMu.RUnlock()
	if expired {
		m.notifMu.Lock()
		m.toastMessage = ""
		m.notifMu.Unlock()
	}
}

const (
	// The filtered log panel blinks after a click the search editor could not
	// act on. A short phase and several pulses read as "you are still in here",
	// where a single long highlight would read as a state change.
	searchNudgeBlink  = 90 * time.Millisecond
	searchNudgePulses = 5
	// Phases alternate lit and dark starting lit, so the window closes on the
	// trailing edge of the last pulse.
	searchNudgeDuration = time.Duration(searchNudgePulses*2-1) * searchNudgeBlink
)

// searchNudgeMsg drives one blink phase. It carries the click it belongs to so
// a later click's chain supersedes an earlier one instead of stacking with it.
type searchNudgeMsg time.Time

// FocusedService returns the service selected by the list cursor.
func (m *Model) FocusedService() *app.ServiceSnapshot {
	if m.focused < 0 || m.focused >= len(m.services) {
		return nil
	}
	return m.services[m.focused]
}

func (m *Model) addNotification(serviceName, message string, level config.LogLevel) {
	notification := config.Notification{
		Time: time.Now(), Level: level, Service: serviceName, Message: message,
	}
	m.notifMu.Lock()
	m.notifications = append([]config.Notification{notification}, m.notifications...)
	if len(m.notifications) > 100 {
		m.notifications = m.notifications[:100]
	}
	m.toastMessage, m.toastTimer = message, time.Now()
	m.notifMu.Unlock()
}

// PinnedService returns the service shown in the fixed upper log panel.
func (m *Model) PinnedService() *app.ServiceSnapshot {
	target, ok := m.pinnedRunTarget()
	if !ok || target.Kind != app.RunKindService {
		return nil
	}
	// Look up within this tick's already-fetched snapshots rather than
	// querying app fresh, so PinnedService and FocusedService return the
	// same pointer for the same service within one render — some callers
	// compare them by identity.
	for _, svc := range m.allServices {
		if svc.Name == target.Name {
			return svc
		}
	}
	return nil
}

func (m *Model) pinnedRunTarget() (app.RunTarget, bool) {
	if m.pinnedTarget.Kind != "" {
		return m.pinnedTarget, true
	}
	if m.pinnedLog != "" {
		return app.ServiceRunTarget(m.pinnedLog), true
	}
	return app.RunTarget{}, false
}

func (m *Model) hasPinnedRunView() bool {
	_, ok := m.pinnedRunTarget()
	return ok
}
