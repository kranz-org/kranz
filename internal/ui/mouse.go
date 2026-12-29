package ui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/kranz-org/kranz/internal/config"
)

const (
	dashboardHeaderRows = 1
	dashboardFooterRows = 1
	listFirstItemRow    = 2
	checkboxMinColumn   = 3
	checkboxMaxColumn   = 5
	doubleClickInterval = 500 * time.Millisecond
)

type mouseKeyBinding struct {
	label string
	key   string
}

// renderedTextHit maps a terminal cell back to a styled control label. Widths
// are measured after stripping ANSI because byte offsets and terminal cells
// differ for styled and wide Unicode text.
func renderedTextHit(rendered string, x, y int, label string) bool {
	lines := strings.Split(ansi.Strip(rendered), "\n")
	if y < 0 || y >= len(lines) || label == "" {
		return false
	}
	line := lines[y]
	for searchFrom := 0; searchFrom <= len(line); {
		relative := strings.Index(line[searchFrom:], label)
		if relative < 0 {
			return false
		}
		startByte := searchFrom + relative
		startCell := lipgloss.Width(line[:startByte])
		endCell := startCell + lipgloss.Width(label)
		if x >= startCell && x < endCell {
			return true
		}
		searchFrom = startByte + len(label)
	}
	return false
}

// renderedTextRegionHit expands a text control's hit target by terminal cells
// while still keeping the clickable area scoped to that control's row.
func renderedTextRegionHit(rendered string, x, y int, label string, leftCells, rightCells int) bool {
	lines := strings.Split(ansi.Strip(rendered), "\n")
	if y < 0 || y >= len(lines) || label == "" {
		return false
	}
	line := lines[y]
	startByte := strings.Index(line, label)
	if startByte < 0 {
		return false
	}
	left := lipgloss.Width(line[:startByte]) - leftCells
	right := lipgloss.Width(line[:startByte+len(label)]) + rightCells
	return x >= left && x < right
}

// handleMouseMsg routes mouse input through the same state transitions used by
// keyboard input. Keeping both paths aligned prevents click-only behavior from
// drifting away from documented shortcuts.
func (m *Model) handleMouseMsg(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if m.shutdownProgress != nil {
		return m.handleShutdownProgressMouse(msg)
	}
	if m.exiting {
		return m, nil
	}
	if m.mode == ModeResources {
		return m, m.handleResourceMouse(msg)
	}
	if model, cmd, handled := m.handleLogSelectionMouse(msg); handled {
		return model, cmd
	}
	if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft {
		m.mousePressSequence++
	}
	if m.mode != ModeNormal {
		return m.handleOverlayMouse(msg)
	}
	return m.handleDashboardMouse(msg)
}

func (m *Model) handleDashboardMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	m.focusDashboardPanelAt(msg.X, msg.Y)
	if model, command, handled := m.handleDashboardWheel(msg); handled {
		return model, command
	}
	if msg.Action != tea.MouseActionPress || msg.Button != tea.MouseButtonLeft {
		return m, nil
	}
	rendered := m.View()
	if model, command, handled := m.handleDashboardTextControl(rendered, msg); handled {
		return model, command
	}
	if msg.Y == m.height-dashboardFooterRows {
		if renderedTextHit(rendered, msg.X, msg.Y, "[/] regex") {
			return m, m.openSearchEditor()
		}
		if m.actionAt(msg.X) == "select-logs" {
			m.beginLogSelection()
			return m, nil
		}
		return m.triggerAction(m.actionAt(msg.X))
	}
	if msg.Y < dashboardHeaderRows || msg.Y >= m.height-dashboardFooterRows {
		return m, nil
	}

	if msg.X < m.dashboardLeftWidth() {
		return m.handleLeftColumnClick(msg)
	}
	m.panelFocus = m.logPanelFocusAt(msg.Y)
	return m, nil
}

func (m *Model) focusDashboardPanelAt(x, y int) {
	if y < dashboardHeaderRows || y >= m.height-dashboardFooterRows {
		return
	}
	if x >= 0 && x < m.dashboardLeftWidth() {
		listHeight, _ := m.serviceColumnLayout(m.height - dashboardHeaderRows - dashboardFooterRows)
		if y < dashboardHeaderRows+listHeight {
			m.panelFocus = panelServices
		} else {
			m.panelFocus = panelDetails
		}
		return
	}
	if x >= m.dashboardLeftWidth() && x < m.width {
		m.panelFocus = m.logPanelFocusAt(y)
	}
}

func (m *Model) handleDashboardWheel(msg tea.MouseMsg) (tea.Model, tea.Cmd, bool) {
	if msg.X >= 0 && msg.X < m.dashboardLeftWidth() && msg.Y >= dashboardHeaderRows {
		listHeight, _ := m.serviceColumnLayout(m.height - dashboardHeaderRows - dashboardFooterRows)
		if msg.Y < dashboardHeaderRows+listHeight {
			m.panelFocus = panelServices
			switch msg.Button {
			case tea.MouseButtonWheelUp:
				m.movePanelCursor(-1)
				return m, nil, true
			case tea.MouseButtonWheelDown:
				m.movePanelCursor(1)
				return m, nil, true
			}
		}
	}
	if m.mouseInDetails(msg.X, msg.Y) {
		m.panelFocus = panelDetails
		switch msg.Button {
		case tea.MouseButtonWheelUp:
			m.scrollDetails(-1)
			return m, nil, true
		case tea.MouseButtonWheelDown:
			m.scrollDetails(1)
			return m, nil, true
		}
	}
	if msg.X >= m.dashboardLeftWidth() && msg.Y > 0 && msg.Y < m.height-dashboardFooterRows {
		m.panelFocus = m.logPanelFocusAt(msg.Y)
		switch msg.Button {
		case tea.MouseButtonWheelUp:
			m.scrollLogs(-1)
			return m, nil, true
		case tea.MouseButtonWheelDown:
			m.scrollLogs(1)
			return m, nil, true
		}
	}
	return m, nil, false
}

func (m *Model) handleDashboardTextControl(rendered string, msg tea.MouseMsg) (tea.Model, tea.Cmd, bool) {
	switch {
	case msg.Y == 0 && renderedTextHit(rendered, msg.X, msg.Y, topologyShortcut):
		m.openTopology()
	case renderedTextHit(rendered, msg.X, msg.Y, "[?] help"):
		m.openHelp()
	case renderedTextHit(rendered, msg.X, msg.Y, "[1]"):
		if m.panelFocus == panelServices {
			m.toggleListMode()
		} else {
			m.panelFocus = panelServices
		}
	case renderedTextHit(rendered, msg.X, msg.Y, "[2]"):
		m.panelFocus = panelDetails
	case renderedTextHit(rendered, msg.X, msg.Y, "[3]"):
		m.panelFocus = m.logPanelFocusAt(msg.Y)
	default:
		return m, nil, false
	}
	return m, nil, true
}

func (m *Model) logPanelFocusAt(y int) panelFocus {
	if !m.hasPinnedRunView() {
		return panelLogs
	}
	topHeight, _ := m.logColumnLayout(m.height - dashboardHeaderRows - m.dashboardFooterHeight())
	if y < dashboardHeaderRows+topHeight {
		return panelPinnedLogs
	}
	return panelLogs
}

func (m *Model) handleLeftColumnClick(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	listHeight, _ := m.serviceColumnLayout(m.height - dashboardHeaderRows - dashboardFooterRows)
	if msg.Y >= dashboardHeaderRows+listHeight {
		m.panelFocus = panelDetails
		return m, nil
	}
	m.panelFocus = panelServices
	row := msg.Y - listFirstItemRow
	if row < 0 {
		return m, nil
	}
	if m.listMode == listTags {
		m.handleTagRowClick(row, listHeight, msg.X)
	} else {
		return m, m.handleServiceRowClick(row, listHeight, msg.X)
	}
	return m, nil
}

func (m *Model) handleServiceRowClick(row, listHeight, column int) tea.Cmd {
	start, end := m.visibleServiceRange(listHeight)
	index := start + row
	if index < start || index >= end {
		return nil
	}
	rows := m.serviceListRows()
	if index >= len(rows) {
		return nil
	}
	m.focusServiceListRow(index)
	owner := ""
	switch rows[index].Kind {
	case actionRowService, actionRowComposeStack:
		indent := 0
		if rows[index].ComposeChild {
			indent = 4
		}
		if column >= checkboxMinColumn+indent && column <= checkboxMaxColumn+indent {
			m.toggleFocusedSelection()
			return nil
		}
		m.selectedTags = nil
		m.selected = make(map[string]bool)
		if rows[index].Kind == actionRowComposeStack {
			owner = "stack:" + rows[index].Stack
		} else {
			owner = actionOwnerKey(config.ActionOwnerService, rows[index].Service.Name)
		}
	case actionRowGroup:
		owner = actionOwnerKey(config.ActionOwnerGroup, rows[index].Group)
	case actionRowAction:
		owner = "action:" + actionIDKey(rows[index].Action)
	case actionRowParam, actionRowParamValue:
		owner = fmt.Sprintf("param:%q:%q:%t:%q", actionIDKey(rows[index].Action), rows[index].Param, rows[index].Kind == actionRowParamValue, rows[index].Value)
	default:
		return nil
	}
	return m.openListOwnerOnDoubleClick(owner, time.Now())
}

func (m *Model) openListOwnerOnDoubleClick(owner string, now time.Time) tea.Cmd {
	elapsed := now.Sub(m.lastListClickAt)
	isDoubleClick := owner == m.lastListClickOwner &&
		m.lastListClickSeq+1 == m.mousePressSequence &&
		!m.lastListClickAt.IsZero() &&
		elapsed >= 0 && elapsed <= doubleClickInterval
	if isDoubleClick {
		m.lastListClickOwner = ""
		m.lastListClickSeq = 0
		m.lastListClickAt = time.Time{}
		command, _ := m.openFocusedListItem()
		return command
	}
	m.lastListClickOwner = owner
	m.lastListClickSeq = m.mousePressSequence
	m.lastListClickAt = now
	return nil
}

func (m *Model) handleTagRowClick(row, listHeight, column int) {
	start, end := m.visibleTagRange(listHeight)
	index := start + row
	if index < start || index >= end {
		return
	}
	m.focusTagRow(index)
	tagRow, ok := m.focusedTagRow()
	if !ok {
		return
	}
	checkboxStart, checkboxEnd := checkboxMinColumn, checkboxMaxColumn
	if tagRow.Service != nil {
		checkboxStart += 2
		checkboxEnd += 2
	}
	if column >= checkboxStart && column <= checkboxEnd {
		m.toggleCurrentSelection()
		return
	}
	m.selectedTags = nil
	m.selected = make(map[string]bool)
}

func (m *Model) handleOverlayMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if model, command, handled := m.handleOverlayWheel(msg); handled {
		return model, command
	}
	if msg.Action != tea.MouseActionPress || msg.Button != tea.MouseButtonLeft {
		return m, nil
	}
	if m.mode == ModeDependencies {
		return m.handleDependencyMouse(msg)
	}

	rendered := m.View()
	switch m.mode {
	case ModeRunList:
		runs := m.filteredRunList()
		// "#1" is a prefix of "#12", and renderedTextHit matches any occurrence
		// covering the clicked cell. Ascending order therefore let run #1 claim
		// a click on run #12 as soon as a target had ten runs. Testing the
		// longest label first makes the most specific row win its own cells.
		order := make([]int, len(runs))
		for index := range order {
			order[index] = index
		}
		sort.SliceStable(order, func(i, j int) bool { return runs[order[i]].Run > runs[order[j]].Run })
		for _, index := range order {
			run := runs[index]
			if renderedTextHit(rendered, msg.X, msg.Y, fmt.Sprintf("#%d", run.Run)) {
				m.runListCursor = index
				m.saveRunViewport()
				m.selectedRun, m.runMode, m.mode = run.Run, runViewSingle, ModeNormal
				m.runFollowsLatest = run.Run == latestRun(m.runsForTarget(m.runTarget))
				m.restoreRunViewport()
				return m, nil
			}
		}
		if renderedTextHit(rendered, msg.X, msg.Y, "[Tab] Filter") {
			return m.handleRunListKeys(tea.KeyMsg{Type: tea.KeyTab})
		}
		if renderedTextHit(rendered, msg.X, msg.Y, "[d] Delete") {
			return m.handleRunListKeys(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}})
		}
		return m.closeOverlayOnClick(rendered, msg)
	case ModeThemes:
		return m.handleThemeMouseClick(rendered, msg)
	case ModeRuntimeSwitcher:
		if renderedTextHit(rendered, msg.X, msg.Y, "[s] Stop") {
			return m.openRuntimeStop()
		}
		return m.handleRuntimeRowClick(rendered, msg, m.closeRuntimeSwitcher)
	case ModeRuntimeStop:
		if renderedTextHit(rendered, msg.X, msg.Y, "[Enter/s] Stop runtime") {
			return m.confirmRuntimeStop()
		}
		if renderedTextHit(rendered, msg.X, msg.Y, "[Esc/n]   Return to runtime list") {
			return m.handleRuntimeStopKeys(keyMessage("esc"))
		}
		return m, nil
	case ModeRuntimeLost:
		if m.recoveryShowingList {
			if renderedTextHit(rendered, msg.X, msg.Y, "[q] Quit TUI") {
				return m.handleRuntimeLostKeys(keyMessage("q"))
			}
			return m.handleRuntimeRowClick(rendered, msg, func() {
				m.cancelPendingRuntimeSwitch()
				m.recoveryShowingList = false
			})
		}
		if renderedTextHit(rendered, msg.X, msg.Y, "[r/Enter] Restart runtime") {
			return m, m.beginRuntimeRestart()
		}
		if renderedTextHit(rendered, msg.X, msg.Y, "[c] Choose running runtime") {
			return m.handleRuntimeLostKeys(keyMessage("c"))
		}
		if renderedTextHit(rendered, msg.X, msg.Y, "[q] Quit TUI") {
			return m.handleRuntimeLostKeys(keyMessage("q"))
		}
		return m, nil
	case ModeSearch:
		model, command, handled := m.handleMouseKeyBindingsHandled(rendered, msg, []mouseKeyBinding{
			{label: "[Tab]", key: "tab"},
			{label: "[Enter] apply", key: "enter"},
			{label: "[Esc] done", key: "esc"},
			{label: "[Ctrl+U] erase", key: "ctrl+u"},
		}, m.handleSearchKeys)
		if !handled {
			// Anywhere else is not a focus change while the editor is open, so
			// point back at it rather than letting the click vanish.
			return model, m.nudgeSearchFocus()
		}
		return model, command
	case ModeHelp:
		if model, cmd, handled := m.handleMouseKeyBindingsHandled(rendered, msg, m.helpFooterBindings(), m.handleHelpKeys); handled {
			return model, cmd
		}
		if m.help.page == helpContents {
			for index, section := range helpSections() {
				row := ansi.Strip(renderHelpSectionRow(section, m.helpWidth(), index == m.help.selection))
				left := len(row) - len(strings.TrimLeft(row, " "))
				right := len(row) - len(strings.TrimRight(row, " "))
				if renderedTextRegionHit(rendered, msg.X, msg.Y, strings.TrimSpace(row), left, right) {
					m.showHelpTopic(index)
					break
				}
			}
		}
		return m, nil
	case ModeConfigMap:
		if model, command, handled := m.handleMouseKeyBindingsHandled(rendered, msg, []mouseKeyBinding{
			{label: "[↑/↓ · j/k] Scroll", key: "up"},
			{label: "[↑/↓ · j/k] Scroll", key: "down"},
			{label: "[Tab] By service", key: "tab"},
			{label: "[Tab] By source", key: "tab"},
		}, m.handleConfigMapKeys); handled {
			return model, command
		}
		return m.closeOverlayOnClick(rendered, msg)
	case ModeTopology:
		if renderedTextHit(rendered, msg.X, msg.Y, m.topologyCloseLabel()) {
			return m.handleInfoModalKeys(keyMessage("esc"))
		}
		return m.closeOverlayOnClick(rendered, msg)
	case ModeHealthHistory, ModeNotifications:
		return m.closeOverlayOnClick(rendered, msg)
	case ModeConfirmQuit:
		if renderedTextHit(rendered, msg.X, msg.Y, "[Enter/y] Stop runtime and quit") {
			return m.beginShutdown()
		}
		if renderedTextHit(rendered, msg.X, msg.Y, "[d]       Detach and keep runtime running") {
			return m.beginDetach()
		}
		if renderedTextHit(rendered, msg.X, msg.Y, "[c]       Close & choose another runtime") {
			return m.beginCloseAndChoose()
		}
		if renderedTextHit(rendered, msg.X, msg.Y, "[Esc/n]   Stay here") {
			m.mode = ModeNormal
		}
	case ModeConfirmRestart:
		if renderedTextHit(rendered, msg.X, msg.Y, "[Enter/y] Continue") {
			return m.confirmRestart()
		}
		if renderedTextHit(rendered, msg.X, msg.Y, "[Esc/n] Cancel") {
			m.cancelRestartConfirmation()
		}
	case ModeConfirmClearLogs:
		if renderedTextHit(rendered, msg.X, msg.Y, "[Enter] Clear") {
			m.clearConfirmedLogs()
		}
		if renderedTextHit(rendered, msg.X, msg.Y, "[Esc] Cancel") {
			m.clearTarget = ""
			m.clearPinned = false
			m.mode = ModeNormal
		}
	case ModeConfirmDeleteRun:
		if renderedTextHit(rendered, msg.X, msg.Y, "[Enter] Delete") {
			m.confirmDeleteRun()
		}
		if renderedTextHit(rendered, msg.X, msg.Y, "[Esc] Cancel") {
			m.cancelDeleteRun()
		}
	case ModeConfirmAction:
		if renderedTextHit(rendered, msg.X, msg.Y, "[Enter/y] Run") || renderedTextHit(rendered, msg.X, msg.Y, "[Enter/y] Stop") {
			return m, m.confirmPendingAction()
		}
		if renderedTextHit(rendered, msg.X, msg.Y, "[Esc/n] Cancel") {
			m.cancelPendingAction()
		}
	case ModeConfirmServiceStart:
		if renderedTextHit(rendered, msg.X, msg.Y, "[Enter/y] Start") {
			return m.confirmServiceStart()
		}
		if renderedTextHit(rendered, msg.X, msg.Y, "[Esc/n] Cancel") {
			m.cancelServiceStartConfirmation()
		}
	case ModeConfirmServiceStop:
		if renderedTextHit(rendered, msg.X, msg.Y, "[Enter/y] Stop") {
			return m.confirmServiceStop()
		}
		if renderedTextHit(rendered, msg.X, msg.Y, "[Esc/n] Cancel") {
			m.cancelServiceStopConfirmation()
		}
	case ModeConfirmThemeSave:
		if renderedTextHit(rendered, msg.X, msg.Y, "[Enter/y] Save") {
			return m.handleConfirmThemeSaveKeys(keyMessage("enter"))
		}
		if renderedTextHit(rendered, msg.X, msg.Y, "[Esc/n] Cancel") {
			return m.handleConfirmThemeSaveKeys(keyMessage("esc"))
		}
	case ModePortConflict:
		return m.handleMouseKeyBindings(rendered, msg, []mouseKeyBinding{
			{label: "[k] Stop this external process and retry", key: "k"},
			{label: "[r/Enter] Retry", key: "r"},
			{label: "[s/Esc] Close", key: "s"},
		}, m.handlePortConflictKeys)
	}
	return m, nil
}

func (m *Model) handleOverlayWheel(msg tea.MouseMsg) (tea.Model, tea.Cmd, bool) {
	if m.mode == ModeThemes {
		switch msg.Button {
		case tea.MouseButtonWheelUp:
			model, command := m.handleThemeKeys(keyMessage("up"))
			return model, command, true
		case tea.MouseButtonWheelDown:
			model, command := m.handleThemeKeys(keyMessage("down"))
			return model, command, true
		}
	}
	if m.mode == ModeTopology || m.mode == ModeHealthHistory || m.mode == ModeNotifications {
		switch msg.Button {
		case tea.MouseButtonWheelUp:
			model, command := m.handleInfoModalKeys(keyMessage("up"))
			return model, command, true
		case tea.MouseButtonWheelDown:
			model, command := m.handleInfoModalKeys(keyMessage("down"))
			return model, command, true
		}
	}
	if m.mode == ModeHelp {
		switch msg.Button {
		case tea.MouseButtonWheelUp:
			m.scrollHelp(-1)
			return m, nil, true
		case tea.MouseButtonWheelDown:
			m.scrollHelp(1)
			return m, nil, true
		}
	}
	if m.mode == ModeConfigMap {
		switch msg.Button {
		case tea.MouseButtonWheelUp:
			m.configMapOffset = max(0, m.configMapOffset-1)
			return m, nil, true
		case tea.MouseButtonWheelDown:
			m.configMapOffset = min(m.maxConfigMapOffset(), m.configMapOffset+1)
			return m, nil, true
		}
	}
	if m.mode == ModeDependencies {
		switch msg.Button {
		case tea.MouseButtonWheelUp:
			m.scrollDependencies(-1)
			return m, nil, true
		case tea.MouseButtonWheelDown:
			m.scrollDependencies(1)
			return m, nil, true
		}
	}
	if m.mode == ModeRuntimeSwitcher || (m.mode == ModeRuntimeLost && m.recoveryShowingList) {
		switch msg.Button {
		case tea.MouseButtonWheelUp:
			m.moveSwitcherCursor(-1)
			return m, nil, true
		case tea.MouseButtonWheelDown:
			m.moveSwitcherCursor(1)
			return m, nil, true
		}
	}
	return m, nil, false
}

func (m *Model) handleThemeMouseClick(rendered string, msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if m.themeColorEditing {
		return m, nil
	}
	// Clicking either colour row opens that row's editor, the same as its
	// Shift-key shortcut.
	for _, setting := range []struct {
		row string
		key string
	}{
		{ansi.Strip(m.renderThemePickerAccentSetting()), "A"},
		{ansi.Strip(m.renderThemePickerBackgroundSetting()), "B"},
	} {
		if renderedTextRegionHit(rendered, msg.X, msg.Y, setting.row, 0, 0) {
			return m.handleThemeKeys(keyMessage(setting.key))
		}
	}
	for index, name := range ThemeNames() {
		theme, _ := LookupTheme(name)
		// Extend the hit target across the whole row that renderThemeView draws:
		// the marker on the left, then the padding and the palette on the right.
		rightCells := themeRowNamePadding(theme) + lipgloss.Width(themePalettePreview(theme, m.activeTheme.SurfaceAlt))
		if renderedTextRegionHit(rendered, msg.X, msg.Y, theme.DisplayName, themeRowMarkerWidth, rightCells) {
			m.themeCursor = index
			m.themeUseProject = false
			m.previewThemePicker()
			return m, nil
		}
	}
	// The cycle labels grow a Custom position at runtime, so they are taken from
	// the same helpers the footer renders rather than repeated as literals.
	accentLabel := m.themeAccentControlLabel()
	accentKey := "a"
	if !strings.HasPrefix(accentLabel, "[a]") {
		accentKey = "A"
	}
	bindings := []mouseKeyBinding{
		{label: "[p] Theme: Project / Selected", key: "p"},
		{label: accentLabel, key: accentKey},
		{label: "[Shift+A] Edit color", key: "A"},
		{label: m.themeBackgroundControlLabel(), key: "b"},
		{label: "[Shift+B] Edit color", key: "B"},
	}
	bindings = append(bindings,
		mouseKeyBinding{label: "[m] Mode: Auto / Dark / Light", key: "m"},
		mouseKeyBinding{label: "[Enter] Apply", key: "enter"},
		mouseKeyBinding{label: "[r] Reload saved", key: "r"},
		mouseKeyBinding{label: "[g] Global", key: "g"},
		mouseKeyBinding{label: "[c] Project", key: "c"},
		mouseKeyBinding{label: "[Esc] Cancel", key: "esc"},
	)
	return m.handleMouseKeyBindings(rendered, msg, bindings, m.handleThemeKeys)
}

// handleRuntimeRowClick gives the runtime switcher (and the recovery
// screen's embedded copy of it) the same click/double-click behavior as
// every other Kranz list: a single click moves the cursor, and a second
// click on the same row within doubleClickInterval activates it, matching
// openListOwnerOnDoubleClick's dashboard behavior (PRD 3.2).
func (m *Model) handleRuntimeRowClick(rendered string, msg tea.MouseMsg, onClose func()) (tea.Model, tea.Cmd) {
	for index, row := range m.switcherRows {
		name := runtimeRowHitLabel(row)
		if !renderedTextRegionHit(rendered, msg.X, msg.Y, name, 2, m.width) {
			continue
		}
		m.switcherCursor = index
		owner := "runtime:" + row.Record.ID
		now := time.Now()
		isDoubleClick := owner == m.lastListClickOwner &&
			m.lastListClickSeq+1 == m.mousePressSequence &&
			!m.lastListClickAt.IsZero() &&
			now.Sub(m.lastListClickAt) >= 0 && now.Sub(m.lastListClickAt) <= doubleClickInterval
		if isDoubleClick {
			m.lastListClickOwner, m.lastListClickSeq, m.lastListClickAt = "", 0, time.Time{}
			return m.connectToSwitcherSelection()
		}
		m.lastListClickOwner = owner
		m.lastListClickSeq = m.mousePressSequence
		m.lastListClickAt = now
		return m, nil
	}
	if renderedTextHit(rendered, msg.X, msg.Y, "[Esc]") {
		onClose()
	}
	return m, nil
}

func (m *Model) closeOverlayOnClick(rendered string, msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if renderedTextHit(rendered, msg.X, msg.Y, "[Esc] Close") {
		m.mode = ModeNormal
	}
	return m, nil
}

type mouseKeyHandler func(tea.KeyMsg) (tea.Model, tea.Cmd)

func (m *Model) handleMouseKeyBindings(
	rendered string,
	msg tea.MouseMsg,
	bindings []mouseKeyBinding,
	handler mouseKeyHandler,
) (tea.Model, tea.Cmd) {
	model, command, _ := m.handleMouseKeyBindingsHandled(rendered, msg, bindings, handler)
	return model, command
}

func (m *Model) handleMouseKeyBindingsHandled(
	rendered string,
	msg tea.MouseMsg,
	bindings []mouseKeyBinding,
	handler mouseKeyHandler,
) (tea.Model, tea.Cmd, bool) {
	for _, binding := range bindings {
		if renderedTextHit(rendered, msg.X, msg.Y, binding.label) {
			model, command := handler(keyMessage(binding.key))
			return model, command, true
		}
	}
	return m, nil, false
}

func keyMessage(name string) tea.KeyMsg {
	switch name {
	case "up":
		return tea.KeyMsg{Type: tea.KeyUp}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "tab":
		return tea.KeyMsg{Type: tea.KeyTab}
	case "ctrl+s":
		return tea.KeyMsg{Type: tea.KeyCtrlS}
	case "ctrl+u":
		return tea.KeyMsg{Type: tea.KeyCtrlU}
	default:
		return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(name)}
	}
}
