package ui

import (
	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/kranz-org/kranz/internal/config"
)

// Key routing. Mode decides which handler sees a key first; within the
// dashboard the handlers are tried in order and the first to claim it wins.

func (m *Model) handleKeyMsg(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.shutdownProgress != nil {
		return m.handleShutdownProgressKey(normalizeShortcutKey(msg).String())
	}
	if m.exiting {
		return m, nil
	}
	if msg.String() == "ctrl+c" {
		if m.mode == ModeRuntimeLost {
			m.recoverySeq++
			m.cancelPendingRuntimeSwitch()
			return m.beginDetach()
		}
		return m.beginShutdown()
	}
	if m.logSelection != nil && m.logSelection.active {
		msg = normalizeShortcutKey(msg)
		return m.handleSelectionKey(msg)
	}
	if m.logSelection != nil {
		m.logSelection = nil
	}
	if key.Matches(msg, m.keys.Shell) {
		return m, m.openCommandShell()
	}
	// Search is a text-entry mode and must preserve the user's actual runes.
	// Everywhere else, shortcuts follow their documented physical Latin keys.
	if m.mode != ModeSearch && m.mode != ModeParamEdit && (m.mode != ModeHelp || m.help.page == helpTopic) {
		msg = normalizeShortcutKey(msg)
	}

	switch m.mode {
	case ModeNormal:
		return m.handleNormalKeys(msg)
	case ModeSearch:
		return m.handleSearchKeys(msg)
	case ModeHelp:
		return m.handleHelpKeys(msg)
	case ModeHealthHistory, ModeNotifications, ModeTopology:
		return m.handleInfoModalKeys(msg)
	case ModeConfirmQuit:
		return m.handleConfirmQuitKeys(msg)
	case ModeConfirmRestart:
		return m.handleConfirmRestartKeys(msg)
	case ModeConfirmConfigReload:
		return m.handleConfirmConfigReloadKeys(msg)
	case ModeConfirmClearLogs:
		return m.handleConfirmClearLogsKeys(msg)
	case ModeConfirmAction:
		return m.handleConfirmActionKeys(msg)
	case ModeConfirmServiceStart:
		return m.handleConfirmServiceStartKeys(msg)
	case ModeConfirmServiceStop:
		return m.handleConfirmServiceStopKeys(msg)
	case ModeConfirmThemeSave:
		return m.handleConfirmThemeSaveKeys(msg)
	case ModePortConflict:
		return m.handlePortConflictKeys(msg)
	case ModeThemes:
		return m.handleThemeKeys(msg)
	case ModeConfigMap:
		return m.handleConfigMapKeys(msg)
	case ModeResources:
		return m, m.handleResourceKeys(msg)
	case ModeDependencies:
		return m.handleDependencyKeys(msg)
	case ModeRunList:
		return m.handleRunListKeys(msg)
	case ModeRunExport:
		return m.handleRunExportKeys(msg)
	case ModeConfirmDeleteRun:
		return m.handleConfirmDeleteRunKeys(msg)
	case ModeRuntimeSwitcher:
		return m.handleRuntimeSwitcherKeys(msg)
	case ModeRuntimeStop:
		return m.handleRuntimeStopKeys(msg)
	case ModeRuntimeLost:
		return m.handleRuntimeLostKeys(msg)
	case ModeParamEdit:
		return m.handleParamEditKeys(msg)
	case ModeParamForm:
		return m.handleParamFormKeys(msg)
	default:
		if msg.String() == "esc" || msg.String() == "q" {
			m.mode = ModeNormal
		}
		return m, nil
	}
}

func (m *Model) handleNormalKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if key.Matches(msg, m.keys.Resources) {
		return m, m.openResources()
	}
	if key.Matches(msg, m.keys.ServiceUsage) {
		if svc := m.serviceInDetails(); svc != nil {
			return m, m.openResourceView(resourceLocation{group: "service", service: svc.Name}, nil)
		}
		return m, nil
	}
	if key.Matches(msg, m.keys.LogTool) {
		return m, m.toggleLogCommand()
	}

	if msg.String() == "y" && (m.panelFocus == panelLogs || m.panelFocus == panelPinnedLogs) {
		m.beginLogSelection()
		return m, nil
	}
	if key.Matches(msg, m.keys.Reload) {
		return m, tea.Batch(m.reloadConfig(true), m.probeTerminalBackground(true))
	}
	if key.Matches(msg, m.keys.Runtimes) {
		return m, m.openRuntimeSwitcher()
	}
	if key.Matches(msg, m.keys.Open) && m.panelFocus == panelServices {
		if m.listMode == listTags {
			m.toggleFocusedTagExpansion()
			return m, nil
		}
		if command, handled := m.openFocusedListItem(); handled {
			return m, command
		}
	}
	if m.handleNavigationKey(msg) {
		return m, nil
	}
	if model, command, handled := m.handleLifecycleKey(msg); handled {
		return model, command
	}
	if m.handleSearchNavigationKey(msg) {
		return m, nil
	}
	if m.handleViewKey(msg) {
		return m, nil
	}
	if key.Matches(msg, m.keys.Search) {
		return m, m.openSearchEditor()
	}
	if msg.String() == "e" {
		return m, m.copySelectedRun()
	}
	if msg.String() == "ctrl+e" {
		return m, m.openRunExport()
	}
	if m.handleLogKey(msg) {
		return m, nil
	}
	if key.Matches(msg, m.keys.Quit) {
		m.mode = ModeConfirmQuit
		return m, nil
	}
	return m, nil
}

func (m *Model) handleNavigationKey(msg tea.KeyMsg) bool {
	switch {
	case key.Matches(msg, m.keys.FocusList):
		if m.panelFocus == panelServices {
			m.toggleListMode()
		} else {
			m.panelFocus = panelServices
		}
		return true
	case key.Matches(msg, m.keys.FocusDetails):
		m.panelFocus = panelDetails
		return true
	case key.Matches(msg, m.keys.FocusLogs):
		if m.hasPinnedRunView() && m.panelFocus == panelLogs {
			m.panelFocus = panelPinnedLogs
		} else {
			m.panelFocus = panelLogs
		}
		return true
	case key.Matches(msg, m.keys.NextPanel):
		m.cyclePanelFocus(1)
		return true
	case key.Matches(msg, m.keys.PreviousPanel):
		m.cyclePanelFocus(-1)
		return true
	case key.Matches(msg, m.keys.Up):
		m.movePanelCursor(-1)
		return true
	case key.Matches(msg, m.keys.Down):
		m.movePanelCursor(1)
		return true
	case key.Matches(msg, m.keys.Left), key.Matches(msg, m.keys.Right), msg.String() == "shift+left", msg.String() == "shift+right":
		if m.panelFocus != panelServices {
			return false
		}
		// Standing on a setting, left and right belong to its values, and a
		// setting with nothing to step through simply stays put: leaving for
		// the tag list would strand the cursor on a row it no longer drives.
		if m.paramRowFocused() {
			step := 1
			if key.Matches(msg, m.keys.Left) || msg.String() == "shift+left" {
				step = -1
			}
			m.stepFocusedParamValue(step, msg.String() == "shift+left" || msg.String() == "shift+right")
			return true
		}
		if msg.String() == "shift+left" || msg.String() == "shift+right" {
			return false
		}
		m.toggleListMode()
		return true
	default:
		return false
	}
}

func (m *Model) handleViewKey(msg tea.KeyMsg) bool {
	switch {
	case key.Matches(msg, m.keys.Tags):
		m.toggleListMode()
		m.panelFocus = panelServices
		return true
	case key.Matches(msg, m.keys.ResetTags):
		m.selectedTags = nil
		return true
	case key.Matches(msg, m.keys.Health):
		m.infoModalOffset = 0
		m.mode = ModeHealthHistory
		return true
	case key.Matches(msg, m.keys.Notifs):
		m.infoModalOffset = 0
		m.mode = ModeNotifications
		return true
	case key.Matches(msg, m.keys.Help):
		m.openHelp()
		return true
	case key.Matches(msg, m.keys.ConfigMap):
		m.openConfigMap()
		return true
	case key.Matches(msg, m.keys.Topology):
		m.openTopology()
		return true
	case key.Matches(msg, m.keys.Dependencies):
		m.openDependencies()
		return true
	case key.Matches(msg, m.keys.PinLogs):
		m.togglePinnedLog()
		return true
	case msg.String() == "ctrl+t":
		m.openThemePicker()
		return true
	default:
		return false
	}
}

func (m *Model) handleInfoModalKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	var delta int
	switch {
	case key.Matches(msg, m.keys.Up):
		delta = -1
	case key.Matches(msg, m.keys.Down):
		delta = 1
	case msg.String() == "pgup":
		delta = -m.infoModalVisibleHeight()
	case msg.String() == "pgdown":
		delta = m.infoModalVisibleHeight()
	case msg.String() == "home":
		m.infoModalOffset = 0
	case msg.String() == "end":
		m.infoModalOffset = m.maxInfoModalOffset()
	case msg.String() == "esc", msg.String() == "q", m.mode == ModeTopology && key.Matches(msg, m.keys.Topology):
		m.mode = ModeNormal
	}
	if delta != 0 {
		last := m.maxInfoModalOffset()
		m.infoModalOffset = min(last, max(0, min(last, m.infoModalOffset)+delta))
	}
	return m, nil
}

func (m *Model) handleLogKey(msg tea.KeyMsg) bool {
	switch {
	case msg.String() == "v":
		m.openRunList()
		return true
	case msg.String() == "x":
		m.toggleRunView()
		return true
	case msg.String() == "X":
		m.toggleAllServiceRunViews()
		return true
	case msg.String() == "[":
		m.moveRun(-1, false)
		return true
	case msg.String() == "]":
		m.moveRun(1, false)
		return true
	case msg.String() == "F":
		m.moveRun(-1, true)
		return true
	case msg.String() == "l":
		m.selectLatestRun()
		return true
	case key.Matches(msg, m.keys.ClearSearch):
		// Esc is the second step out of search: the editor exit keeps the
		// filter, and this drops it. Without a pattern the key stays inert.
		if m.activeLogSearcher() == nil || !m.activeLogSearcher().HasPattern() {
			return false
		}
		m.clearSearch()
		return true
	case key.Matches(msg, m.keys.WrapLogs):
		m.wrapLogs = !m.wrapLogs
		m.logOffset = 0
		m.logAnchor = 0
		m.followMode = true
		m.pinnedOffset = 0
		m.pinnedAnchor = 0
		m.pinnedFollow = true
		m.logPaused = false
		state := "disabled"
		if m.wrapLogs {
			state = "enabled"
		}
		m.addNotification("logs", "Line wrapping "+state, config.LogInfo)
		return true
	case key.Matches(msg, m.keys.LogTime):
		m.showLogTime = !m.showLogTime
		m.logOffset = 0
		m.logAnchor = 0
		m.followMode = true
		m.pinnedOffset = 0
		m.pinnedAnchor = 0
		m.pinnedFollow = true
		m.logPaused = false
		state := "hidden"
		if m.showLogTime {
			state = "shown"
		}
		m.addNotification("logs", "Log timestamps "+state, config.LogInfo)
		return true
	case key.Matches(msg, m.keys.Freeze):
		if !m.followMode {
			m.followMode = true
			m.logPaused = false
			m.logOffset = 0
			m.logAnchor = 0
		} else {
			m.followMode = false
			m.logPaused = true
			m.logAnchor = m.displayedLogLineCount()
		}
		return true
	case key.Matches(msg, m.keys.Clear):
		return m.beginClearLogs()
	default:
		return false
	}
}

func (m *Model) triggerAction(action string) (tea.Model, tea.Cmd) {
	actionOwnerFocused := m.listMode == listServices && (m.focusedAction != nil || m.focusedActionGroup != "")
	switch action {
	case "toggle":
		if m.focusedAction != nil {
			if command, handled := m.toggleFocusedAction(); handled {
				return m, command
			}
		}
		if actionOwnerFocused {
			return m, nil
		}
		return m.toggleSelectedServices()
	case "force":
		if actionOwnerFocused {
			return m, nil
		}
		return m.forceToggleSelectedServices()
	case "select":
		if actionOwnerFocused {
			return m, nil
		}
		m.toggleFocusedSelection()
		return m, nil
	case "restart":
		if actionOwnerFocused {
			return m, nil
		}
		return m.restartSelectedService()
	case "all":
		m.toggleAllSelection()
		return m, nil
	case "clear-logs":
		m.beginClearLogs()
		return m, nil
	case "quit":
		m.mode = ModeConfirmQuit
		return m, nil
	default:
		return m, nil
	}
}
