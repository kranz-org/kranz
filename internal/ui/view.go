package ui

import (
	"fmt"
	"sort"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/kranz-org/kranz/internal/app"
	"github.com/kranz-org/kranz/internal/config"
)

const (
	compactDashboardHeight = 21
	collapsedPanelHeight   = 1
)

// View renders the complete Bubble Tea frame.
func (m *Model) View() string {
	if !m.ready {
		return AppStyle.Render("Loading...")
	}

	var content string
	exact := false
	mode := m.mode
	if m.logSelection != nil && m.logSelection.active {
		mode = ModeNormal
	}
	if m.shutdownProgress != nil {
		mode = modeShutdownProgress
	}
	switch mode {
	case modeShutdownProgress:
		content = m.renderShutdownProgress()
	case ModeHelp:
		content = m.renderHelpView()
	case ModeHealthHistory:
		content = m.renderHealthHistoryView()
	case ModeNotifications:
		content = m.renderNotificationsView()
	case ModeSearch:
		content = m.renderSearchView()
	case ModeConfirmQuit:
		content = m.renderConfirmQuitView()
	case ModePortConflict:
		content = m.renderPortConflictView()
	case ModeConfirmRestart:
		content = m.renderConfirmRestartView()
	case ModeConfirmConfigReload:
		content = m.renderConfirmConfigReloadView()
	case ModeConfirmClearLogs:
		content = m.renderConfirmClearLogsView()
	case ModeConfirmAction:
		content = m.renderConfirmActionView()
	case ModeConfirmServiceStart:
		content = m.renderConfirmServiceStartView()
	case ModeConfirmServiceStop:
		content = m.renderConfirmServiceStopView()
	case ModeConfirmThemeSave:
		content = m.renderConfirmThemeSaveView()
	case ModeThemes:
		content = m.renderThemeView()
	case ModeConfigMap:
		content = m.renderConfigMapView()
	case ModeResources:
		content = m.renderResources()
	case ModeTopology:
		content = m.placeOverlay(m.topologyContent())
	case ModeDependencies:
		content = m.placeOverlay(m.dependencyModalContent())
	case ModeRunList:
		content = m.renderRunListView()
	case ModeRunExport:
		content = m.renderRunExportView()
	case ModeParamForm:
		content = m.renderParamFormView()
	case ModeConfirmDeleteRun:
		content = m.renderConfirmDeleteRunView()
	case ModeRuntimeSwitcher:
		content = m.renderRuntimeSwitcherView()
	case ModeRuntimeStop:
		content = m.renderRuntimeStopView()
	case ModeRuntimeLost:
		content = m.renderRuntimeLostView()
	default:
		// The dashboard reports the size it assembled itself at, so the frame
		// can skip the measuring pass that fits it to the terminal.
		block := m.renderDashboardBlock(m.renderStatusBar())
		exact = block.width == m.width && len(block.lines) == m.height
		content = block.String()
	}
	// Lipgloss styles embedded in a larger styled block end with SGR 0, which
	// resets both foreground and background. Restore the canvas after those
	// nested resets before applying the outer application style. The outer
	// style's own final reset is added afterwards and remains untouched.
	if !TerminalCanvas {
		content = preserveCanvasBackground(content, ColorBackground)
	}
	if exact {
		return AppStyle.Render(content)
	}
	return frameToTerminal(content, m.width, m.height)
}

// frameToTerminal sizes the finished frame to the terminal. Lipgloss can do it,
// but Width makes it word-wrap the whole frame, pad it, and then truncate it
// again under MaxWidth — three passes over the largest string in the program.
// A frame whose lines already fit needs none of that, only padding, so it takes
// a single-pass path. Anything that genuinely has to wrap, such as a message
// too wide for an undersized terminal, still goes through Lipgloss.
func frameToTerminal(content string, width, height int) string {
	if lines, ok := padFrameLines(content, width, height); ok {
		return AppStyle.Render(strings.Join(lines, "\n"))
	}
	style := AppStyle.Width(width).Height(height).MaxWidth(width).MaxHeight(height)
	return style.Render(content)
}

// padFrameLines pads every line out to width and the frame out to height. It
// reports false when a line is too wide to place without wrapping, which is the
// one case the caller must hand back to Lipgloss.
func padFrameLines(content string, width, height int) ([]string, bool) {
	if width <= 0 || height <= 0 {
		return nil, false
	}
	lines := strings.Split(content, "\n")
	if len(lines) > height {
		return nil, false
	}
	for index, line := range lines {
		rendered := ansi.StringWidth(line)
		if rendered > width {
			return nil, false
		}
		if rendered < width {
			lines[index] = line + strings.Repeat(" ", width-rendered)
		}
	}
	blank := strings.Repeat(" ", width)
	for len(lines) < height {
		lines = append(lines, blank)
	}
	return lines, true
}

func preserveCanvasBackground(content string, background lipgloss.TerminalColor) string {
	return preserveStyleAfterReset(content, lipgloss.NewStyle().Background(background))
}

// preserveStyleAfterReset keeps a deliberately styled region cohesive when a
// nested Lipgloss span emits SGR 0. It is used for selected rows and modals;
// otherwise their background would be punctured by terminal-default patches.
func preserveStyleAfterReset(content string, style lipgloss.Style) string {
	const sgrReset = "\x1b[0m"
	prefix := terminalStylePrefix(style)
	if prefix == "" || !strings.Contains(content, sgrReset) {
		return content
	}
	return strings.ReplaceAll(content, sgrReset, sgrReset+prefix)
}

func terminalStylePrefix(style lipgloss.Style) string {
	const marker = "K"
	rendered := style.Render(marker)
	index := strings.Index(rendered, marker)
	if index <= 0 {
		return ""
	}
	return rendered[:index]
}

// renderMainView renders the dashboard and its contextual action bar.
func (m *Model) renderMainView() string {
	return m.renderDashboard(m.renderStatusBar())
}

func (m *Model) renderDashboard(footer string) string {
	return m.renderDashboardBlock(footer).String()
}

// renderDashboardBlock keeps the assembled frame in block form so the caller
// can see the size it came out at without measuring it again.
func (m *Model) renderDashboardBlock(footer string) frameBlock {
	if m.width < 64 || m.height < 14 {
		return measureBlock(renderModal("Kranz needs a terminal of at least 64×14"))
	}

	leftWidth := m.dashboardLeftWidth()
	rightWidth := m.width - leftWidth
	panelHeight := m.height - 2
	if m.logSelection != nil && m.logSelection.active {
		panelHeight = m.height - 1 - lenSelectionFooter(m)
	}

	header := m.renderHeader()
	leftPanel := m.renderServiceColumn(leftWidth, panelHeight)
	rightPanel := m.renderLogColumn(rightWidth, panelHeight)

	mainContent := joinBlocksHorizontal(measureBlock(leftPanel), measureBlock(rightPanel))
	return joinBlocksVertical(measureBlock(header), mainContent, measureBlock(footer))
}

func (m *Model) panelStyle(focus panelFocus) lipgloss.Style {
	// A rejected click while searching flashes the panel the filter applies to,
	// which is the one holding the user's attention.
	if m.panelFocus == focus && m.searchNudgeActive() {
		return NudgedPanelStyle
	}
	if m.panelFocus == focus {
		return FocusedPanelStyle
	}
	return PanelStyle
}

func (m *Model) panelTitleStyle(focus panelFocus) lipgloss.Style {
	if m.panelFocus == focus {
		return FocusedTitleStyle
	}
	return PanelTitleStyle
}

func (m *Model) dashboardLeftWidth() int {
	leftWidth := m.width * 36 / 100
	if leftWidth < 32 {
		leftWidth = 32
	}
	if leftWidth > 52 {
		leftWidth = 52
	}
	return leftWidth
}

// renderHeader renders project identity, service counts, and header controls.
func (m *Model) renderHeader() string {
	running, pending, stopped := m.serviceCounts()
	identity := fmt.Sprintf("KRANZ  /  %s", m.cfg.Project)
	left := HeaderStyle.Render(identity)
	summary := RunningBadgeStyle.Render(fmt.Sprintf("%d active", running)) + "  " +
		StartingBadgeStyle.Render(fmt.Sprintf("%d pending", pending)) + "  " +
		StoppedBadgeStyle.Render(fmt.Sprintf("%d stopped", stopped))
	version := displayVersion(m.version)
	rightText := summary + "   " + ContextBarStyle.Render(version) + "   " + HelpKeyStyle.Render("[?] help") + " "
	if m.width < 90 {
		rightText = ContextBarStyle.Render(version) + "  " + HelpKeyStyle.Render("[?] help") + " "
	}
	if m.configReloading {
		rightText = StartingBadgeStyle.Render("RELOADING CONFIG") + "   " + rightText
	} else if m.configChanged && m.width >= 90 {
		rightText = StartingBadgeStyle.Render("CONFIG CHANGED") + "  " + HelpKeyStyle.Render("[Ctrl+L] apply") + "   " + rightText
	}
	if state := m.shutdownProgress; state != nil && state.hidden && state.intent != "a" {
		status := "  " + HelpKeyStyle.Render("Shutting down…")
		left = HeaderStyle.Render(ansi.Truncate(identity, max(0, m.width-lipgloss.Width(status)-2), "…")) + status
		rightText = summary + "   " + ContextBarStyle.Render(version) + " "
		if m.width < 90 {
			rightText = ContextBarStyle.Render(version) + " "
		}
	}
	if m.shutdownProgress == nil {
		link := HelpKeyStyle.Render(topologyShortcut) + "   "
		if lipgloss.Width(left)+lipgloss.Width(link)+lipgloss.Width(rightText)+2 <= m.width {
			rightText = link + rightText
		}
	}
	right := ansi.Truncate(rightText, max(0, m.width-lipgloss.Width(left)), "…")

	width := m.width
	spaces := width - lipgloss.Width(left) - lipgloss.Width(right)
	if spaces < 0 {
		spaces = 0
	}

	return left + strings.Repeat(" ", spaces) + right
}

func displayVersion(version string) string {
	if version == "" || version == "dev" {
		return "dev build"
	}
	return "v" + strings.TrimPrefix(version, "v")
}

// renderStatusBar renders lifecycle actions and contextual log/search state.
func (m *Model) renderStatusBar() string {
	if m.logSelection != nil && m.logSelection.active {
		return m.selectionFooter()
	}
	buttons := m.dashboardActionButtons()
	parts := make([]string, 0, len(buttons))
	for _, button := range buttons {
		parts = append(parts, button.rendered)
	}
	left := strings.Join(parts, actionSeparator())

	return m.appendStatusContext(left)
}

func (m *Model) appendStatusContext(left string) string {
	context := m.contextMessage()
	space := m.width - lipgloss.Width(left) - lipgloss.Width(context)
	if space < 1 {
		context = ansi.Truncate(context, max(0, m.width-lipgloss.Width(left)-1), "…")
		space = 1
	}
	return left + strings.Repeat(" ", space) + ContextBarStyle.Render(context)
}

func actionSeparator() string {
	return " "
}

type actionButton struct {
	action   string
	rendered string
}

func (m *Model) actionButtons() []actionButton {
	// A parameter row is a setting, not the thing that runs: the run controls
	// belong to the action's own row and to the command it builds.
	paramFocused := m.paramRowFocused()
	actionFocused := m.listMode == listServices && m.focusedAction != nil && !paramFocused
	actionGroupFocused := m.listMode == listServices && m.focusedActionGroup != ""
	targets := m.selectedTargetNames()
	allActive := len(targets) > 0
	allRunning := len(targets) > 0
	canToggle := len(targets) > 0
	for _, name := range targets {
		svc, ok := m.cachedService(name)
		primary := app.PrimaryServiceAction(svc)
		if !ok || !app.ServiceStartPlanned(svc) {
			allActive = false
		}
		if !ok || svc.State.Status == config.StatusStopped {
			allRunning = false
		}
		if !ok || primary == "" {
			canToggle = false
		}
	}
	toggleStyle := PrimaryButtonStyle
	toggleLabel := "▶ Start: s"
	compactToggle := "Start: s"
	if allActive {
		toggleStyle = DangerButtonStyle
		toggleLabel = "■ Stop: s"
		compactToggle = "Stop: s"
	}
	forceLabel := "Force start: S"
	if allRunning {
		forceLabel = "Force stop: S"
	}
	// Only overlapping operations block the toggle. A disjoint in-flight start
	// (for example a docs server with no dependency relation) must not disable
	// this selection, matching what beginCancelableOperation now allows.
	toggleKind := operationStartSet
	if allActive {
		toggleKind = operationStopSet
	}
	toggleNames := m.operationAffectedServices(toggleKind, targets)
	interruptibleStart := false
	blockedByOperation := false
	for _, op := range m.operations {
		if !setsIntersect(toggleNames, op.services) {
			continue
		}
		blockedByOperation = true
	}
	if blockedByOperation {
		interruptibleStart = m.canInterruptOperations(toggleKind, m.overlappingOperations(toggleNames))
	}
	if actionFocused {
		toggleStyle = PrimaryButtonStyle
		toggleLabel = "▶ Run action: s"
		compactToggle = "Run: s"
		if state := m.cachedActionState(*m.focusedAction); state.Status == app.ActionRunning {
			toggleStyle = DangerButtonStyle
			toggleLabel = "■ Stop action: s"
			compactToggle = "Stop: s"
		}
	} else if !canToggle || (blockedByOperation && !interruptibleStart) {
		toggleStyle = DisabledButtonStyle
	}
	if m.width < 100 {
		compact := func(style lipgloss.Style, label string) string {
			return style.Padding(0).Render(label)
		}
		allLabel := "All: a"
		if len(m.allServices) > 0 && len(m.selected) == len(m.allServices) {
			allLabel = "Clear: a"
		}
		if paramFocused {
			return []actionButton{
				{action: "configure", rendered: compact(SecondaryButtonStyle, "Form: c")},
				{action: "disable", rendered: compact(SecondaryButtonStyle, "Disable: d")},
				{action: "quit", rendered: compact(DangerButtonStyle, "Quit: q")},
			}
		}
		if actionFocused {
			return []actionButton{
				{action: "toggle", rendered: compact(toggleStyle, compactToggle)},
				{action: "all", rendered: compact(SecondaryButtonStyle, allLabel)},
				{action: "quit", rendered: compact(DangerButtonStyle, "Quit: q")},
			}
		}
		if actionGroupFocused {
			return []actionButton{
				{action: "all", rendered: compact(SecondaryButtonStyle, allLabel)},
				{action: "quit", rendered: compact(DangerButtonStyle, "Quit: q")},
			}
		}
		return []actionButton{
			{action: "toggle", rendered: compact(toggleStyle, compactToggle)},
			{action: "force", rendered: compact(WarningButtonStyle, "Force: S")},
			{action: "select", rendered: compact(SecondaryButtonStyle, "Select: Space")},
			{action: "restart", rendered: compact(SecondaryButtonStyle, "Restart: r")},
			{action: "all", rendered: compact(SecondaryButtonStyle, allLabel)},
			{action: "quit", rendered: compact(DangerButtonStyle, "Quit: q")},
		}
	}
	allLabel := "Select all: a"
	if len(m.allServices) > 0 && len(m.selected) == len(m.allServices) {
		allLabel = "Clear all: a"
	}
	// Standing on a setting, the only thing on offer is the form that holds
	// every setting at once. Start and force start belong to services, and
	// running belongs to the action's own row.
	if paramFocused {
		return []actionButton{
			{action: "configure", rendered: SecondaryButtonStyle.Render("◆ Form: c")},
			{action: "disable", rendered: SecondaryButtonStyle.Render("Disable: d")},
			{action: "quit", rendered: DangerButtonStyle.Render("Quit: q")},
		}
	}
	if actionFocused {
		buttons := []actionButton{{action: "toggle", rendered: toggleStyle.Render(toggleLabel)}}
		if m.actionHasParams(*m.focusedAction) {
			buttons = append(buttons, actionButton{action: "configure", rendered: SecondaryButtonStyle.Render("◆ Form: c")})
		}
		return append(buttons,
			actionButton{action: "all", rendered: SecondaryButtonStyle.Render(allLabel)},
			actionButton{action: "quit", rendered: DangerButtonStyle.Render("Quit: q")})
	}
	if actionGroupFocused {
		return []actionButton{
			{action: "all", rendered: SecondaryButtonStyle.Render(allLabel)},
			{action: "quit", rendered: DangerButtonStyle.Render("Quit: q")},
		}
	}
	return []actionButton{
		{action: "toggle", rendered: toggleStyle.Render(toggleLabel)},
		{action: "force", rendered: WarningButtonStyle.Render(forceLabel)},
		{action: "select", rendered: SecondaryButtonStyle.Render("✓ Select: Space")},
		{action: "restart", rendered: SecondaryButtonStyle.Render("↻ Restart: r")},
		{action: "all", rendered: SecondaryButtonStyle.Render(allLabel)},
		{action: "quit", rendered: DangerButtonStyle.Render("Quit: q")},
	}
}

func (m *Model) actionAt(x int) string {
	left := 0
	buttons := m.dashboardActionButtons()
	for index, button := range buttons {
		right := left + lipgloss.Width(button.rendered)
		if x >= left && x < right {
			return button.action
		}
		left = right
		if index < len(buttons)-1 {
			left += lipgloss.Width(actionSeparator())
		}
	}
	return ""
}

func (m *Model) contextMessage() string {
	if m.operation != "" {
		return "◐ " + m.operation + " "
	}
	if m.configReloading {
		return "Reloading configuration… "
	}
	if m.configChanged {
		return "Config changed · Ctrl+L to apply "
	}
	m.notifMu.RLock()
	toast := m.toastMessage
	m.notifMu.RUnlock()
	if toast != "" {
		return toast + " "
	}
	mode := "filter"
	if m.activeSearchMode() == searchHighlight {
		mode = "highlight"
	}
	if target, ok := m.pinnedRunTarget(); ok {
		searchTarget := runTargetLabel(target)
		if m.panelFocus != panelPinnedLogs {
			if svc := m.FocusedService(); svc != nil {
				searchTarget = svc.Name
			}
		}
		return fmt.Sprintf("[Shift+3] unpin %s · [/] regex %s · %s ", runTargetLabel(target), mode, searchTarget)
	}
	if svc := m.FocusedService(); svc != nil {
		message := fmt.Sprintf("[/] regex %s · %s ", mode, svc.Name)
		if m.panelFocus == panelServices && m.focusedAction == nil && m.focusedActionGroup == "" {
			return message + "· [Shift+A/D] Select related · [Shift+Q/E] Add related "
		}
		return message
	}
	return "[?] help "
}

// searchEditorMinWidth is the narrowest regex editor worth showing before the
// hint text is sacrificed to make room for it.
const searchEditorMinWidth = 24

// searchBarLayout splits the search bar into its label, its hint text, and the
// width left over for the editor. The editor takes priority: seeing what you
// are typing matters more than the reminders, so the hints shrink and then
// disappear before the input is squeezed below a usable width.
func (m *Model) searchBarLayout() (label, hints string, editorWidth int) {
	mode, alternate := "FILTER", "Highlight"
	if m.activeSearchMode() == searchHighlight {
		mode, alternate = "HIGHLIGHT", "Filter"
	}
	label = fmt.Sprintf(" Regex %s /", mode)
	remaining := func(hints string) int {
		return m.width - lipgloss.Width(label) - lipgloss.Width(hints) - 1
	}
	hints = fmt.Sprintf("  [Enter] apply  [Esc] done  [Tab] %s  [Ctrl+U] erase", alternate)
	if remaining(hints) < searchEditorMinWidth {
		hints = "  [Enter] apply  [Esc] done"
	}
	if remaining(hints) < searchEditorMinWidth {
		hints = ""
	}
	return label, hints, max(1, remaining(hints))
}

// renderSearchView keeps the dashboard visible while editing a log expression.
func (m *Model) renderSearchView() string {
	label, hints, _ := m.searchBarLayout()
	contents := label + m.searchInput.View() + hints
	searchBar := SearchInputStyle.Render(preserveStyleAfterReset(contents, SearchInputStyle))
	searchBar = ansi.Truncate(searchBar, m.width, "…")
	if lipgloss.Width(searchBar) < m.width {
		searchBar += strings.Repeat(" ", m.width-lipgloss.Width(searchBar))
	}
	return m.renderDashboard(searchBar)
}

type helpEntry struct{ key, desc string }

// ---- Dashboard panels ---- //

func splitPanelHeights(height int) (topHeight, bottomHeight int) {
	topHeight = max(0, height/2)
	return topHeight, max(0, height-topHeight)
}

func renderCollapsedPanel(title string, width int) string {
	if width <= 1 {
		return PanelTitleStyle.Foreground(ColorDim).Render(ansi.Truncate(title, max(1, width), "…"))
	}
	contentWidth := width - 2
	title = ansi.Truncate(title, contentWidth, "…")
	title += strings.Repeat(" ", max(0, contentWidth-lipgloss.Width(title)))
	return " " + PanelTitleStyle.Foreground(ColorDim).Render(title) + " "
}

type serviceVisualState int

const (
	visualStopped serviceVisualState = iota
	visualQueued
	visualStarting
	visualRunning
	visualUnhealthy
	visualExternal
	visualChecking
	visualUnknown
)

func sortedStringSet(values map[string]bool) []string {
	items := make([]string, 0, len(values))
	for value := range values {
		items = append(items, value)
	}
	sort.Strings(items)
	if len(items) == 0 {
		return []string{"—"}
	}
	return items
}

func renderTitledPanel(style, titleStyle lipgloss.Style, width, height int, title string, lines []string) string {
	if len(lines) > height {
		lines = lines[:height]
	}
	for index := range lines {
		lines[index] = ansi.Truncate(lines[index], width, "")
	}
	// Every line above is already truncated to width and the slice is already
	// capped at height, so Width and Height only pad. A MaxWidth/MaxHeight pair
	// on top of that would re-measure the whole panel to clamp what cannot
	// exceed the clamp.
	bodyStyle := style.BorderTop(false).Width(width).Height(height)
	return renderPanelTop(style, titleStyle, title, width) + "\n" + bodyStyle.Render(strings.Join(lines, "\n"))
}

func renderPanelTitle(style lipgloss.Style, title string, width int) string {
	if width <= 0 {
		return ""
	}
	if width == 1 {
		title = ansi.Truncate(title, width, "")
	} else {
		title = " " + ansi.Truncate(title, max(1, width-2), "…") + " "
	}
	title = ansi.Truncate(title, width, "")
	return style.Render(preserveStyleAfterReset(title, style))
}

func renderPanelTop(style, titleStyle lipgloss.Style, title string, width int) string {
	border := style.GetBorderStyle()
	borderStyle := lipgloss.NewStyle().Foreground(style.GetBorderTopForeground())
	leading := ""
	if width > 0 {
		leading = border.Top
	}
	label := renderPanelTitle(titleStyle, title, max(0, width-lipgloss.Width(leading)))
	trailingWidth := max(0, width-lipgloss.Width(leading)-lipgloss.Width(label))
	top := border.TopLeft + leading + label + strings.Repeat(border.Top, trailingWidth) + border.TopRight
	return borderStyle.Render(preserveStyleAfterReset(top, borderStyle))
}

// ---- Rendering helpers ---- //

func renderSelectedLine(line string) string {
	return SelectionStyle.Render(preserveStyleAfterReset(line, SelectionStyle))
}

func padPlainLine(line string, width int) string {
	line = ansi.Truncate(line, width, "")
	if lipgloss.Width(line) < width {
		line += strings.Repeat(" ", width-lipgloss.Width(line))
	}
	return line
}

func (m *Model) dashboardActionButtons() []actionButton {
	if m.panelFocus == panelLogs || m.panelFocus == panelPinnedLogs {
		return []actionButton{
			{action: "select-logs", rendered: SecondaryButtonStyle.Render("[y] Select & copy")},
			{action: "clear-logs", rendered: SecondaryButtonStyle.Render("[c] Clear")},
			{action: "quit", rendered: DangerButtonStyle.Render("Quit: q")},
		}
	}
	return m.actionButtons()
}
