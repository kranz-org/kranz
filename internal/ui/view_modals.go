package ui

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/kranz-org/kranz/internal/app"
	"github.com/kranz-org/kranz/internal/config"
)

// Overlays drawn on top of the dashboard: help, health history, notifications,
// the confirmations, the port-conflict dialog, and the theme picker.

// renderHelpView composites the current help page over the dimmed dashboard.
func (m *Model) renderHelpView() string {
	body := m.helpBodyLines()
	visibleHeight := m.helpVisibleBodyHeight()
	if m.help.page != helpSearch {
		visibleHeight = min(visibleHeight, len(body))
	}
	maxOffset := max(0, len(body)-visibleHeight)
	offset := min(m.help.offset, maxOffset)
	if m.help.page == helpContents {
		cursor := m.help.selection
		offset = min(max(m.help.contentsOffset, cursor-visibleHeight+1), cursor, maxOffset)
	}

	title, heading := ModalTitleStyle.Render(" Kranz Help "), "  "+m.helpHeading()
	lines := []string{title, "", heading, ""}
	for row := offset; row < offset+visibleHeight; row++ {
		line := ""
		if row < len(body) {
			line = body[row]
		}
		lines = append(lines, "  "+padPlainLine(line, m.helpWidth()))
	}
	lines = append(lines, "")
	lines = append(lines, m.helpFooterLines()...)
	return m.placeOverlay(m.renderFlushModal(strings.Join(lines, "\n")))
}

func (m *Model) helpHeading() string {
	switch m.help.page {
	case helpSearch, helpContents:
		input := m.help.input
		input.Width = max(1, m.helpWidth()-len(input.Prompt)-1)
		input.PromptStyle = HelpKeyStyle
		input.PlaceholderStyle = ContextBarStyle
		return input.View()
	default:
		title := helpSections()[m.help.topic].title
		return HelpSectionStyle.Render(ansi.Truncate(title, m.helpWidth(), "…"))
	}
}

func (m *Model) helpFooterBindings() []mouseKeyBinding {
	switch m.help.page {
	case helpContents:
		return []mouseKeyBinding{
			{label: "[↑] Up", key: "up"}, {label: "[↓] Down", key: "down"}, {label: "[Enter] Open", key: "enter"},
			{label: "[Esc] Close", key: "esc"},
		}
	case helpSearch:
		return []mouseKeyBinding{
			{label: "[↑] Up", key: "up"}, {label: "[↓] Down", key: "down"},
			{label: "[Tab] Sections", key: "tab"}, {label: "[Esc] Back", key: "esc"},
		}
	default:
		return []mouseKeyBinding{
			{label: "[/] Search", key: "/"},
			{label: "[↑] Up", key: "up"}, {label: "[↓] Down", key: "down"}, {label: "[Esc] Sections", key: "esc"},
		}
	}
}

func (m *Model) helpFooterLines() []string {
	var labels []string
	for _, binding := range m.helpFooterBindings() {
		labels = append(labels, binding.label)
	}
	return renderModalShortcutRows(labels, m.helpWidth()+2, ContextBarStyle)
}

type helpSection struct {
	title   string
	summary string
	groups  []helpGroup
}

type helpGroup struct {
	title   string
	entries []helpEntry
}

func helpSections() []helpSection {
	return []helpSection{
		{title: "Open views", summary: "Resources, runtime and config", groups: []helpGroup{
			{title: "Monitoring", entries: []helpEntry{
				{"Ctrl+P", "Open the Resources list"},
				{"Shift+P", "Show CPU, memory and PIDs for the focused service"},
				{"h", "Open health history for the focused service"},
				{"n", "Open notifications unless navigating highlighted log matches"},
			}},
			{title: "Project and tools", entries: []helpEntry{
				{"g", "Show project topology by environment and Compose stack"},
				{"Shift+G", "Open Graph or Steps for the selected or focused services"},
				{"p", "Switch to another local Kranz runtime"},
				{"m", "Show which config files built the metaconfig"},
				{"Ctrl+T", "Open the theme and appearance picker"},
			}},
		}},
		{title: "Navigation", summary: "Panels, tabs and focus", groups: []helpGroup{
			{entries: []helpEntry{
				{"1 / 2 / 3", "Focus Services, Details, or Logs; 1 toggles Services/Tags when already focused"},
				{"Tab / Shift+Tab", "Focus the next or previous panel, including pinned logs"},
				{"↑/k ↓/j", "Navigate or scroll the focused panel"},
				{"←/→", "Cycle Services/Tags, or change the focused parameter's value"},
				{"t", "Toggle Services/Tags from any panel"},
				{"Enter", "Expand/collapse Compose groups, services, actions, action groups, or tags"},
			}},
		}},
		{title: "Services & actions", summary: "Start, stop, restart and select", groups: []helpGroup{
			{title: "Start, stop and restart", entries: []helpEntry{
				{"s", "Start/stop service targets or run/stop the focused action"},
				{"Shift+S", "Start or stop only the selected targets, or the focused target if none are selected"},
				{"r", "Start the focused service with its dependencies, or restart it with its active dependents"},
				{"r", "On a Compose group header, review the stack restart plan"},
				{"Shift+R", "Start or restart only the selected targets, or the focused target if none are selected"},
				{"Ctrl+R", "Confirm restart of all active services"},
				{"Ctrl+A", "Confirm stop of all services"},
			}},
			{title: "Select targets", entries: []helpEntry{
				{"Space", "Select or unselect a service or tag"},
				{"a", "Select or clear all services"},
				{"Shift+A", "Select the focused service and its dependencies. Clear if that exact set is selected."},
				{"Shift+D", "Select the focused service and all its dependents"},
				{"Shift+Q", "Add the focused service and dependencies of focused or selected services"},
				{"Shift+E", "Add the focused service and dependents of focused or selected services"},
				{"Shift+T", "Clear selected tags"},
			}},
		}},
		{title: "Action parameters", summary: "Inline values and toggles", groups: []helpGroup{
			{entries: []helpEntry{
				{"Enter", "Open an action's parameters, a parameter's values, or a text field"},
				{"Space", "Mark the focused value or toggle the focused checkbox"},
				{"←/→", "Walk a list of values, or count a number; Shift counts by ten"},
				{"d", "Disable/re-enable the focused parameter; disabled values are omitted"},
				{"c", "Open every value of the focused action as a form"},
				{"s", "Run from the action or command row; parameter rows do not run"},
			}},
		}},
		{title: "Parameter form", summary: "Edit fields and run an action", groups: []helpGroup{
			{entries: []helpEntry{
				{"↑/↓ / Tab", "Move between fields; Shift+Tab moves to the previous field"},
				{"←/→ h/l", "Choose a value or step a number"},
				{"Shift+←/→", "Step a number by ten; Shift+H and Shift+L also work"},
				{"Space / d", "Toggle a value or disable/re-enable the parameter"},
				{"Enter", "Edit a text or number field; Enter keeps it, Esc discards it"},
				{"s / Esc", "Run the command or close the form"},
			}},
		}},
		{title: "Dependency viewer", summary: "Graph and operation steps", groups: []helpGroup{
			{title: "Graph and Steps", entries: []helpEntry{
				{"1 / 2", "Show Graph or Steps for the selected operation"},
				{"Tab / Shift+Tab", "Switch between Graph and Steps"},
				{"d / u", "Show or hide dependencies or dependents in the graph"},
				{"↑/k ↓/j", "Scroll the current view"},
				{"PgUp/PgDown", "Scroll by a page. Home and End jump to the first and last row."},
				{"Esc", "Dismiss confirmation or close the viewer"},
			}},
			{title: "Lifecycle operations", entries: []helpEntry{
				{"← / →", "Cycle through Start, Stop, and Restart"},
				{"s / x / r", "Choose an operation or request its confirmation"},
				{"f", "Toggle whether the operation applies only to the targets"},
				{"Enter", "Run the selected operation and keep the viewer open"},
			}},
		}},
		{title: "Resources", summary: "CPU, memory and processes", groups: []helpGroup{
			{title: "Navigate", entries: []helpEntry{
				{"Enter", "Open the selected supervisor's services or the selected row's details"},
				{"↑/k ↓/j", "Select a row or scroll process details"},
				{"PgUp/PgDown", "Scroll by a page. Home and End jump to the start and end."},
				{"l", "Go up from details or a supervisor's services. Press l in Supervisors to return to the previous service list."},
				{"1 / 2", "Choose Services or Environments. At the top level choose Supervisors or All services."},
				{"Tab / Shift+Tab", "Cycle tabs"},
				{"[ / ]", "Select the previous or next environment. Press Enter to see its services."},
				{"Esc", "Go back to the parent list, or close Resources from a list or directly opened details"},
				{"Ctrl+P / q", "Close Resources"},
			}},
			{title: "Live updates and charts", entries: []helpEntry{
				{"Space", "Pause or resume live resource updates"},
				{"w / Shift+W", "Cycle the resource history window (1m / 2m / 5m / 10m / 1h) forward or backward"},
				{"r / Shift+R", "Cycle the refresh interval (1 / 2 / 5 / 10 seconds) forward or backward"},
			}},
			{title: "Filter and sort", entries: []helpEntry{
				{"f", "Toggle active-only filtering in a service list"},
				{"e", "Include external services or return to local processes only"},
				{"↑ / ↓", "Press Up from the first row to focus the sort header, and Down to return"},
				{"← / →", "Choose a column while the sort header is focused"},
				{"a / d", "Sort the focused column in ascending or descending order"},
			}},
		}},
		{title: "Logs & run history", summary: "Follow, pin and export", groups: []helpGroup{
			{title: "Log display", entries: []helpEntry{
				{"3", "Switch focus between pinned and current logs"},
				{"Ctrl+G", "Toggle configured log processing or open a terminal viewer"},
				{"Shift+3", "Pin the current run; if a pin exists, unpin it from any panel"},
				{"w / i", "Toggle line wrapping or captured-at timestamps"},
				{"f", "Pause or resume following the main log stream"},
			}},
			{title: "Browse runs", entries: []helpEntry{
				{"x", "Toggle all-runs and single-run views"},
				{"Shift+X", "Switch every service to its latest run, then back to all runs"},
				{"[ / ]", "Open the previous or next run"},
				{"Shift+F / l", "Open the previous failed run or return to the latest run"},
				{"v", "Open the filterable run catalog"},
			}},
			{title: "Export or clear", entries: []helpEntry{
				{"e / Ctrl+E", "Export the selected run to clipboard or a file; all-runs view exports the latest run"},
				{"c", "Confirm clearing focused logs, unless a parameterized action opens its form"},
			}},
		}},
		{title: "Run list", summary: "Browse and filter past runs", groups: []helpGroup{
			{entries: []helpEntry{
				{"↑/k ↓/j", "Select a run"},
				{"Tab", "Cycle available status filters"},
				{"Enter", "Show the selected run"},
				{"d", "Delete the selected completed run after confirmation"},
				{"Esc / q / v", "Close the run list"},
			}},
		}},
		{title: "Log search", summary: "Filter and highlight", groups: []helpGroup{
			{entries: []helpEntry{
				{"/", "Open regex search; Tab switches filter/highlight"},
				{"Enter", "Apply the query and keep editing it"},
				{"Ctrl+U", "Erase query text before the cursor"},
				{"Ctrl+V", "Paste clipboard text"},
				{"Esc", "Discard unapplied edits and close; press again to clear the active query"},
				{"n / Shift+N", "Open the next or previous highlighted match"},
			}},
		}},
		{title: "Select & copy logs", summary: "Text selection and clipboard", groups: []helpGroup{
			{title: "Select text", entries: []helpEntry{
				{"y / mouse drag", "Select a line or text fragment in focused logs; click only focuses"},
				{"2× / 3× click", "Select a non-whitespace token or the full logical line"},
				{"↑/k ↓/j", "Replace the selection with another logical line"},
				{"Shift+↑/↓", "Extend the line range from its anchor"},
				{"PgUp/PgDown", "Move by a page; Alt extends the range"},
				{"Home/End", "First/last snapshot line; Shift extends the range"},
				{"a / Shift+A", "Select visible viewport text or all retained snapshot text"},
				{"Snapshot", "Frozen active panel only; services keep running. Limit: 1 MiB / 20000 lines"},
			}},
			{title: "Copy and exit", entries: []helpEntry{
				{"w", "Toggle soft wrapping"},
				{"Enter", "Copy selected text; selection stays for retry"},
				{"Esc", "Clear selection and restore follow or browse"},
				{"Click outside", "Clear selection; Shift-click extends it"},
			}},
			{title: "Clipboard and terminal", entries: []helpEntry{
				{"Clipboard", "Nothing pasted? Check terminal clipboard permissions and retry."},
				{"Native mouse", "Terminal override: Option in iTerm2, Shift in kitty; settings may differ"},
			}},
		}},
		{title: "Appearance picker", summary: "Themes and colors", groups: []helpGroup{
			{title: "Preview", entries: []helpEntry{
				{"↑/k ↓/j", "Preview the previous or next theme"},
				{"p", "Switch between the project theme and the selected theme"},
				{"m", "Cycle Auto/Dark/Light mode"},
			}},
			{title: "Edit colors", entries: []helpEntry{
				{"a / b", "Cycle accent or canvas sources, including a custom color"},
				{"Shift+A", "Edit the six hex digits of the accent color"},
				{"Shift+B", "Edit the six hex digits of the canvas color"},
			}},
			{title: "Apply and save", entries: []helpEntry{
				{"Enter / r", "Apply for this session or reload saved appearance"},
				{"g / c", "Confirm saving appearance globally or to the project config"},
				{"Esc / q", "Cancel the preview and close the picker"},
			}},
		}},
		{title: "Application", summary: "Shell, reload and quit", groups: []helpGroup{
			{entries: []helpEntry{
				{"Ctrl+L", "Reload configuration and detect terminal appearance"},
				{"Ctrl+O", "Open command shell; Ctrl+O returns to Kranz"},
				{"?", "Show this help"},
				{"q", "Open quit confirmation: stop the runtime or detach"},
				{"Ctrl+C", "Begin shutdown immediately, without quit confirmation"},
			}},
		}},
	}
}

func (m *Model) helpWidth() int {
	return max(8, min(78, m.width-16))
}

func (m *Model) helpBodyLines() []string {
	sections := helpSections()
	width := m.helpWidth()
	switch m.help.page {
	case helpContents:
		lines := make([]string, 0, len(sections))
		for index, section := range sections {
			lines = append(lines, renderHelpSectionRow(section, width, index == m.help.selection))
		}
		return lines
	case helpSearch:
		return searchHelpLines(sections, m.help.input.Value(), width)
	default:
		var lines []string
		for _, group := range sections[m.help.topic].groups {
			if group.title != "" {
				if len(lines) > 0 {
					lines = append(lines, "")
				}
				lines = append(lines, ContextBarStyle.Render(ansi.Truncate(group.title, width, "…")))
			}
			for _, entry := range group.entries {
				lines = append(lines, renderHelpCell(entry.key, entry.desc, width)...)
			}
		}
		return lines
	}
}

func renderHelpSectionRow(section helpSection, width int, selected bool) string {
	prefix := "  "
	if selected {
		prefix = "› "
	}
	title := prefix + ansi.Truncate(section.title, max(1, width-2), "…")
	if width >= 48 {
		const summaryColumn = 24
		title = padPlainLine(title, summaryColumn)
		summary := ansi.Truncate(section.summary, width-summaryColumn-1, "…")
		if !selected {
			summary = ContextBarStyle.Render(summary)
		}
		title += summary
	}
	if selected {
		return SelectionStyle.Render(padPlainLine(title, width))
	}
	return padPlainLine(title, width)
}

func searchHelpLines(sections []helpSection, query string, width int) []string {
	query = strings.TrimSpace(query)
	words := strings.Fields(strings.ToLower(query))
	if len(words) == 0 {
		return nil
	}
	matchesKey := func(entry helpEntry) bool {
		return slices.ContainsFunc(strings.Split(entry.key, " / "), func(key string) bool {
			return strings.EqualFold(key, query)
		})
	}
	exactKey := slices.ContainsFunc(sections, func(section helpSection) bool {
		return slices.ContainsFunc(section.groups, func(group helpGroup) bool {
			return slices.ContainsFunc(group.entries, matchesKey)
		})
	})
	var lines []string
	for _, section := range sections {
		var matches []string
		for _, group := range section.groups {
			for _, entry := range group.entries {
				if exactKey {
					if !matchesKey(entry) {
						continue
					}
				} else {
					text := strings.ToLower(section.title + " " + group.title + " " + entry.key + " " + entry.desc)
					if slices.ContainsFunc(words, func(word string) bool { return !strings.Contains(text, word) }) {
						continue
					}
				}
				matches = append(matches, renderHelpCell(entry.key, entry.desc, width)...)
			}
		}
		if len(matches) > 0 {
			if len(lines) > 0 {
				lines = append(lines, "")
			}
			lines = append(lines, HelpSectionStyle.Render(ansi.Truncate(section.title, width, "…")))
			lines = append(lines, matches...)
		}
	}
	if len(lines) == 0 {
		return wrapHelpText("No matching shortcuts.", width)
	}
	return lines
}

func (m *Model) helpVisibleBodyHeight() int {
	const chromeAndMargin = 11
	return min(24, max(1, m.height-chromeAndMargin-len(m.helpFooterLines())))
}

func (m *Model) maxHelpOffset() int {
	return max(0, len(m.helpBodyLines())-m.helpVisibleBodyHeight())
}

func renderHelpCell(keyText, description string, width int) []string {
	if width < 42 {
		var lines []string
		for _, line := range wrapHelpText(keyText, width) {
			lines = append(lines, HelpKeyStyle.Render(line))
		}
		for _, line := range wrapHelpText(description, width-2) {
			lines = append(lines, "  "+line)
		}
		return lines
	}
	const keyWidth = 16
	descriptionLines := wrapHelpText(description, width-keyWidth-1)
	result := make([]string, 0, len(descriptionLines))
	for index, line := range descriptionLines {
		keyPart := strings.Repeat(" ", keyWidth)
		if index == 0 {
			keyPart = HelpKeyStyle.Render(padPlainLine(keyText, keyWidth))
		}
		cell := keyPart + " " + line
		result = append(result, padPlainLine(cell, width))
	}
	return result
}

func wrapHelpText(value string, width int) []string {
	wrapped := ansi.Wordwrap(value, width, "")
	return strings.Split(ansi.Hardwrap(wrapped, width, false), "\n")
}

// renderHealthHistoryView renders readiness and liveness history.
func (m *Model) renderHealthHistoryView() string {
	title := "Health"
	if svc := m.FocusedService(); svc != nil {
		title += ": " + svc.Name
	}
	return m.placeOverlay(m.infoModalContent(title, m.healthHistoryBodyLines()))
}

func (m *Model) healthHistoryBodyLines() []string {
	svc := m.FocusedService()
	if svc == nil {
		return modalTextRows("No service selected", m.infoModalWidth())
	}

	var lines []string
	appendText := func(text string) {
		lines = append(lines, modalTextRows(text, m.infoModalWidth())...)
	}
	appendTarget := func(check *config.CheckConfig) {
		if check == nil {
			return
		}
		target := checkDescription(check, svc.DetectedPorts, svc.State.Status != config.StatusStopped)
		for _, row := range modalTextRows(target, m.infoModalWidth()-2) {
			lines = append(lines, "  "+ContextBarStyle.Render(row))
		}
	}
	if svc.Config.HealthCheck != nil {
		appendText("Readiness: " + m.readinessSummary(svc))
		appendTarget(healthReadiness(svc))
		appendText("")
		appendText("Liveness:  " + m.livenessSummary(svc))
		appendTarget(healthLiveness(svc))
		if svc.Health.Observed {
			appendText("")
			appendText(renderConfirmTitle("History"))
			appendText("")
			for _, event := range m.app.HealthHistory(svc.Name) {
				timestamp, message, ok := strings.Cut(event, "  ")
				if ok {
					event = LogTimestampStyle.Bold(true).Render(timestamp) + "  " + message
				}
				appendText(event)
			}
		}
	} else {
		appendText("No health checks configured for this service")
	}
	return lines
}

// renderNotificationsView renders the in-memory notification center.
func (m *Model) renderNotificationsView() string {
	return m.placeOverlay(m.infoModalContent("Notifications", m.notificationBodyLines()))
}

func (m *Model) notificationBodyLines() []string {
	m.notifMu.RLock()
	defer m.notifMu.RUnlock()

	if len(m.notifications) == 0 {
		return modalTextRows("No notifications", m.infoModalWidth())
	}
	var lines []string
	for _, notif := range m.notifications {
		messageStyle := LogInfoStyle
		switch notif.Level {
		case config.LogError:
			messageStyle = LogErrorStyle
		case config.LogWarn:
			messageStyle = LogWarnStyle
		case config.LogDebug:
			messageStyle = LogDebugStyle
		}
		timestamp := LogTimestampStyle.Bold(true).Render(notif.Time.Format("15:04:05"))
		service := ServiceNameStyle.Foreground(ColorAccentText).Render("[" + notif.Service + "]")
		line := fmt.Sprintf("%s %s %s", timestamp, service, messageStyle.Render(notif.Message))
		lines = append(lines, modalTextRows(line, m.infoModalWidth())...)
	}
	return lines
}

func (m *Model) infoModalWidth() int {
	return flushModalContentWidth(m.width, 78)
}

func (m *Model) infoModalVisibleHeight() int {
	if m.mode == ModeTopology {
		// Topology keeps its title and footer on one line each.
		available := m.height - modalVerticalChrome - 2
		if m.topologyGaps() {
			available -= 2
		}
		return max(1, available)
	}
	// Reserve title, two separators, and up to two wrapped shortcut rows.
	return min(24, max(1, m.height-modalVerticalChrome-5))
}

func (m *Model) maxInfoModalOffset() int {
	var body []string
	switch m.mode {
	case ModeTopology:
		body = m.topologyBodyLines()
	case ModeHealthHistory:
		body = m.healthHistoryBodyLines()
	default:
		body = m.notificationBodyLines()
	}
	return max(0, len(body)-m.infoModalVisibleHeight())
}

func (m *Model) infoModalBounds(total int) (offset, end int) {
	visibleHeight := m.infoModalVisibleHeight()
	offset = max(0, min(m.infoModalOffset, total-visibleHeight))
	return offset, min(total, offset+visibleHeight)
}

func (m *Model) infoModalContent(title string, body []string) string {
	width := m.infoModalWidth()
	offset, end := m.infoModalBounds(len(body))
	lines := modalTextRows(renderConfirmTitle(title), width)
	lines = append(lines, "")
	lines = append(lines, body[offset:end]...)
	lines = append(lines, "")
	groups := []string{}
	if offset > 0 || end < len(body) {
		groups = append(groups, "[↑/↓ · j/k] Scroll")
	}
	groups = append(groups, "[Esc] Close")
	lines = append(lines, renderModalShortcutRows(groups, width, lipgloss.NewStyle().Foreground(ColorDim))...)
	return m.renderFlushModal(strings.Join(lines, "\n"))
}

// renderConfirmQuitView explains the process cleanup performed on exit.
func (m *Model) renderConfirmQuitView() string {
	plan := m.app.ShutdownPlan()
	actions := []string{
		"[Enter/y] Stop runtime and quit",
		"[d]       Detach and keep runtime running",
	}
	if m.switcherSupported() {
		actions = append(actions, "[c]       Close & choose another runtime")
	}
	actions = append(actions, "", "[Esc/n]   Stay here")
	content := renderShutdownConfirmation(shutdownConfirmation{
		width: m.width, title: "Quit Kranz?", plan: &plan, operationActive: m.operation != "",
		footer: []string{"", HelpSectionStyle.Render("EXIT")}, actions: actions,
	})
	return m.placeOverlay(content)
}

type shutdownConfirmation struct {
	width           int
	title           string
	plan            *app.ShutdownPlan
	operationActive bool
	footer          []string
	actions         []string
}

func renderShutdownConfirmation(options shutdownConfirmation) string {
	var body []string
	if options.plan != nil {
		body = append(body, shutdownPlanBody(*options.plan, options.operationActive)...)
	}
	body = append(body, options.footer...)
	return renderConfirmationModalAtWidth(options.width, options.title, body, options.actions...)
}

func shutdownPlanBody(plan app.ShutdownPlan, operationActive bool) []string {
	managed, detachedStop, detachedKeep := plan.Managed, plan.DetachedStop, plan.DetachedKeep
	body := make([]string, 0, 10)
	if len(managed) == 0 {
		body = append(body, "No managed processes will be stopped.")
	} else {
		body = appendQuitServiceNames(body, "Managed processes will stop and release their ports:", managed)
	}
	if len(detachedStop) > 0 {
		body = append(body, "")
		body = appendQuitServiceNames(body, "Detached stop commands will run:", detachedStop)
	}
	if len(detachedKeep) > 0 {
		body = append(body, "")
		body = appendQuitRetainedResources(body, detachedKeep)
	}
	if operationActive {
		body = append(body, "", "The current operation will be cancelled.")
	}
	return body
}

func shutdownValueStyle() lipgloss.Style {
	color := ensureContrast(string(ColorInfo), string(ColorSurfaceAlt), 4.5)
	return ServiceNameStyle.Foreground(lipgloss.Color(color))
}

func appendQuitServiceNames(lines []string, heading string, names []string) []string {
	return appendServiceNameRows(append(lines, heading), names, shutdownValueStyle())
}

func appendQuitRetainedResources(lines []string, names []string) []string {
	return appendQuitServiceNames(lines, StartingBadgeStyle.Render("⚠ WILL REMAIN RUNNING AFTER KRANZ EXITS"), names)
}

func appendHighlightedServiceNames(lines []string, heading string, names []string) []string {
	return appendServiceNameRows(append(lines, StartingBadgeStyle.Render(heading)), names, ServiceNameStyle)
}

func appendServiceNameRows(lines []string, names []string, style lipgloss.Style) []string {
	wrapped := strings.Split(ansi.Wordwrap(strings.Join(names, ", "), 58, ",/"), "\n")
	for _, line := range wrapped {
		lines = append(lines, "  "+style.Render(line))
	}
	return lines
}

// renderPortConflictView renders verified ownership details for occupied ports.
func (m *Model) renderPortConflictView() string {
	var lines []string
	lines = append(lines, renderConfirmTitle("⚠ Port conflict: "+m.conflictService))
	lines = append(lines, "")

	var forwardByPort map[int]string
	if svc, ok := m.app.Service(m.conflictService); ok && svc.Config.ForwardRuntime != nil {
		forwardByPort = make(map[int]string, len(svc.Config.ForwardRuntime.Forwards))
		for _, f := range svc.Config.ForwardRuntime.Forwards {
			forwardByPort[f.LocalPort] = f.Display()
		}
	}
	for port, info := range m.conflictPorts {
		if mapping, ok := forwardByPort[port]; ok {
			lines = append(lines, fmt.Sprintf("Port %d (forward %s) is occupied:", port, mapping))
		} else {
			lines = append(lines, fmt.Sprintf("Port %d is occupied:", port))
		}
		if m.conflictExternal {
			lines = append(lines, "  Owner: external process (not started by Kranz)")
		} else if m.conflictOwner != "" {
			lines = append(lines, "  Owner: Kranz service "+m.conflictOwner)
		}
		lines = append(lines, fmt.Sprintf("  PID: %d", info.PID))
		lines = append(lines, fmt.Sprintf("  Process: %s", info.Process))
		if info.Command != "" {
			lines = append(lines, fmt.Sprintf("  Command: %s", info.Command))
		}
	}

	lines = append(lines, "")
	if m.conflictExternal {
		lines = append(lines, renderModalShortcuts("[k] Stop this external process and retry", lipgloss.NewStyle()))
	} else {
		lines = append(lines, "Stop the owning Kranz service before retrying.")
	}
	lines = append(lines, renderModalShortcuts("[r/Enter] Retry  [s/Esc] Close", lipgloss.NewStyle()))

	content := m.renderModal(strings.Join(lines, "\n"))
	if m.conflictPlanID != 0 {
		return m.placeOverlayOver(content, m.placeOverlay(m.dependencyModalContent()))
	}
	return m.placeOverlay(content)
}

// renderConfirmRestartView lists dependent services affected by a restart.
func (m *Model) renderConfirmRestartView() string {
	body := []string{"Running services will be stopped and started again."}
	if len(m.forceRestartNames) > 0 {
		body = []string{"Only the selected targets will be started or restarted."}
		names := m.app.StartConfirmationNames(m.forceRestartNames, false)
		if len(names) > 0 {
			body = append(body, m.renderStartCommands(names)...)
		}
	}
	if m.confirmAction != "" {
		body = append(body, fmt.Sprintf("Also restarts: %s", m.confirmAction))
	}
	content := m.renderConfirmationModal(
		fmt.Sprintf("Restart %q?", m.confirmTarget),
		body,
		"[Enter/y] Continue  [Esc/n] Cancel",
	)
	return m.placeOverlay(content)
}

func (m *Model) renderConfirmConfigReloadView() string {
	body := appendHighlightedServiceNames(nil, "⚠ WILL REMAIN RUNNING AFTER CONFIG RELOAD", m.pendingReloadRemoved)
	body = append(body, "", "These services will disappear from the list but continue running.")
	content := m.renderConfirmationModal("Apply changed configuration?", body,
		"  [Enter/s] Stop listed services, then apply config",
		"  [k]       Keep listed services running and apply config",
		"", "  [Esc/n]   Keep current config")
	return m.placeOverlay(content)
}

func (m *Model) renderConfirmClearLogsView() string {
	panel := "logs"
	if m.clearPinned {
		panel = "pinned logs"
	}
	content := m.renderConfirmationModal(
		fmt.Sprintf("Clear %s for %q?", panel, m.clearTarget),
		[]string{"This cannot be undone."},
		"[Enter] Clear  [Esc] Cancel",
	)
	return m.placeOverlay(content)
}

func (m *Model) renderConfirmActionView() string {
	if m.pendingAction == nil {
		return m.placeOverlay(m.renderConfirmationModal(
			"Run action?",
			[]string{"The selected action is no longer available."},
			"[Esc/n] Cancel",
		))
	}
	id := *m.pendingAction
	if m.pendingActionStop {
		content := m.renderConfirmationModal(
			fmt.Sprintf("Stop action %q?", id.Name),
			[]string{fmt.Sprintf("Owner: %s", id.Owner), "The running action will be cancelled."},
			"[Enter/y] Stop  [Esc/n] Cancel",
		)
		return m.placeOverlay(content)
	}
	action, exists := m.cfg.ResolveAction(id)
	if !exists {
		return m.placeOverlay(m.renderConfirmationModal(
			fmt.Sprintf("Run action %q?", id.Name),
			[]string{"The action is no longer configured."},
			"[Esc/n] Cancel",
		))
	}
	body := m.renderActionStartConfirmationBody(id, action)
	prompt := "[Enter/y] Run  [Esc/n] Cancel"
	if action.InteractiveEnabled() {
		prompt = "[Enter/y] Hand over the terminal  [Esc/n] Cancel"
	}
	content := m.renderConfirmationModal(
		fmt.Sprintf("Run action %q?", id.Name),
		body,
		prompt,
	)
	return m.placeOverlay(content)
}

func (m *Model) renderActionStartConfirmationBody(id config.ActionID, action config.Action) []string {
	notice := "⚠ CONFIRM BEFORE RUNNING"
	if action.InteractiveEnabled() {
		notice = "⚠ KRANZ WILL LEAVE THE SCREEN"
	}
	body := []string{
		StartingBadgeStyle.Render(notice),
		DetailLabelStyle.Render("OWNER  ") + LogSystemStyle.Render(id.Owner),
	}
	if action.InteractiveEnabled() {
		body = append(body,
			"",
			ServiceStartingStyle.Render("This action takes over your terminal so you can answer it."),
			ServiceStartingStyle.Render("Kranz returns as soon as the command exits."),
		)
	}
	if action.Description != "" {
		body = append(body, ServiceNameStyle.Render(action.Description))
	}
	commandWidth := max(20, min(58, m.width-20))
	if m.pendingParamRequest != nil {
		if render, err := m.renderActionParams(id); err == nil {
			body = append(body, "", DetailLabelStyle.Render("PARAMETERS"))
			for _, spec := range m.actionParamSpecs(id) {
				body = append(body, "  "+LogSystemStyle.Render(spec.Name+": "+m.paramValueText(id, spec)))
			}
			body = append(body, "", DetailLabelStyle.Render("COMMAND PREVIEW"))
			for _, line := range wrapDetailValue(render.Preview, commandWidth) {
				body = append(body, "  "+LogSystemStyle.Render(line))
			}
			for _, reason := range render.Reasons {
				body = append(body, "  "+LogWarnStyle.Render("⚠ "+reason))
			}
			return body
		}
	}
	body = append(body, "", DetailLabelStyle.Render("COMMAND"))
	for _, line := range wrapDetailValue(action.Command, commandWidth) {
		body = append(body, "  "+LogSystemStyle.Render(line))
	}
	return body
}

func (m *Model) renderConfirmServiceStopView() string {
	verb := "Stop"
	if m.pendingStopForce {
		verb = "Force stop"
	}
	body := []string{"Running services will be stopped."}
	for _, name := range m.pendingStopNames {
		if svc, ok := m.app.Service(name); ok && svc.Config.IsDetached() {
			body = append(body, "Configured detached lifecycle stop commands will be executed.")
			break
		}
	}
	content := m.renderConfirmationModal(
		fmt.Sprintf("%s %s?", verb, m.pendingStopTarget),
		body,
		"[Enter/y] Stop  [Esc/n] Cancel",
	)
	return m.placeOverlay(content)
}

func (m *Model) renderConfirmServiceStartView() string {
	verb := "Start"
	if m.pendingStartForce {
		verb = "Force start"
	}
	body := m.renderServiceStartConfirmationBody()
	content := m.renderConfirmationModal(
		fmt.Sprintf("%s %s?", verb, m.pendingStartTarget),
		body,
		"[Enter/y] Start  [Esc/n] Cancel",
	)
	return m.placeOverlay(content)
}

func (m *Model) renderServiceStartConfirmationBody() []string {
	names := m.app.StartConfirmationNames(m.pendingStartNames, !m.pendingStartForce)
	return m.renderStartCommands(names)
}

func (m *Model) renderStartCommands(names []string) []string {
	body := []string{StartingBadgeStyle.Render("⚠ CONFIRM BEFORE STARTING")}
	if len(names) == 0 {
		return append(body, "The lifecycle start command requires confirmation.")
	}

	commandWidth := max(20, min(58, m.width-20))
	for index, name := range names {
		if index > 0 {
			body = append(body, "")
		}
		svc, ok := m.app.Service(name)
		if !ok {
			continue
		}
		start := svc.Config.StartAction()
		if start == nil {
			continue
		}
		body = append(body, DetailLabelStyle.Render("SERVICE  ")+ServiceNameStyle.Render(name))
		if start.Description != "" {
			body = append(body, start.Description)
		}
		body = append(body, DetailLabelStyle.Render("COMMAND"))
		for _, line := range wrapDetailValue(start.Command, commandWidth) {
			body = append(body, "  "+LogSystemStyle.Render(line))
		}
	}
	return body
}

func (m *Model) renderConfirmThemeSaveView() string {
	title := "Save global appearance?"
	path := m.settingsPath
	if m.themeSaveScope == themeSaveProject {
		title = "Save project appearance?"
		path = m.themeProjectConfigPath()
	}
	body := []string{"This will write the current appearance to:"}
	body = append(body, wrapDetailValue(path, max(20, m.width-20))...)
	body = append(body, "")
	body = append(body, m.renderThemePickerSummaryRows()...)
	content := m.renderConfirmationModal(title, body, "[Enter/y] Save  [Esc/n] Cancel")
	return m.placeOverlay(content)
}

func (m *Model) renderThemeView() string {
	names := ThemeNames()
	contentWidth := max(1, modalWidth(m.width)-6)
	pathWidth := contentWidth
	pathLines := make([]string, 0, 2)
	if m.settingsPath != "" {
		pathLines = append(pathLines, renderThemePath("Global", m.settingsPath, pathWidth)...)
	}
	if path := m.themeProjectConfigPath(); path != "" {
		pathLines = append(pathLines, renderThemePath("Project", path, pathWidth)...)
	}

	projectTheme := m.cfg.UI.Theme
	if projectTheme == "" {
		projectTheme = DefaultTheme
	}
	previewThemeName := names[m.themeCursor]
	if m.themeUseProject {
		previewThemeName = projectTheme
	}
	// The card must show what Apply would produce, so it is built from the
	// picker's own resolved accent and canvas rather than from the theme's
	// defaults. A colour still being typed overrides only the channel its editor
	// targets — otherwise a background in progress would repaint the accent.
	previewAccent := m.themePickerAccent()
	previewBackground, _ := customBackgroundColor(m.themePickerBackground())
	if candidate, ok := m.themeColorCandidate(); ok {
		if m.themeColorTarget == themeColorTargetBackground {
			previewBackground = candidate
		} else {
			previewAccent = candidate
		}
	}
	previewTheme, err := BuildTheme(previewThemeName, previewAccent, previewBackground,
		colorModeIsDark(m.themeColorMode, m.terminalDark))
	if err != nil {
		previewTheme, _ = LookupTheme(previewThemeName)
		previewTheme = adaptThemeBackground(previewTheme, colorModeIsDark(m.themeColorMode, m.terminalDark))
	}
	// Measure wrapped summary, paths and controls before allocating table rows.
	// Narrow terminals stack the two control columns instead of splitting labels.
	summary := wrapModalContent(strings.Join(m.renderThemePickerSummaryRows(), "\n"), contentWidth)
	controls := renderThemeControlRows([][2]string{
		{"[p] Theme: Project / Selected", "[m] Mode: Auto / Dark / Light"},
		{m.themeAccentControlLabel(), "[Shift+A] Edit color"},
		{m.themeBackgroundControlLabel(), "[Shift+B] Edit color"},
	}, m.themeControlLabelReserve(), contentWidth)
	controls = append(controls, renderThemeActionRows("SESSION", []string{"[Enter] Apply", "[r] Reload saved", "[Esc] Cancel"}, contentWidth)...)
	controls = append(controls, renderThemeActionRows("SAVE   ", []string{"[g] Global", "[c] Project"}, contentWidth)...)
	footer := wrapModalContent(strings.Join(controls, "\n"), contentWidth)
	pathSeparatorRows := 0
	if len(pathLines) > 0 {
		pathSeparatorRows = 1
	}
	fixedRows := 2 + lipgloss.Height(summary) + 1 + lipgloss.Height(footer) + modalVerticalChrome + pathSeparatorRows + len(pathLines)
	compactPadding := fixedRows+2 > m.height
	if compactPadding {
		fixedRows -= 2
	}
	sectionRows := max(2, m.height-fixedRows)
	// The side preview is a fixed-height panel, and JoinHorizontal stretches the
	// whole section to the taller side. Showing it in a section that cannot hold
	// it would push the footer and the config paths off the bottom of the modal,
	// so a short terminal keeps the theme table alone.
	showPreview := m.width >= themePreviewMinWidth && sectionRows >= themePreviewCardRows
	themeCapacity := max(1, sectionRows-1) // ATMB header
	showPosition := len(names) > themeCapacity && sectionRows >= 3
	visibleRows := min(len(names), themeCapacity)
	if showPosition {
		// The scroll position indicator consumes one additional row.
		visibleRows--
	}
	start := max(0, m.themeCursor-visibleRows/2)
	if start+visibleRows > len(names) {
		start = max(0, len(names)-visibleRows)
	}

	lines := []string{
		ModalTitleStyle.Render(" Themes "),
		"",
	}
	lines = append(lines, summary)
	// The header aligns with the palette column: the row indent plus the marker
	// plus the padded name width.
	themeLines := []string{"  " + strings.Repeat(" ", themeRowMarkerWidth+themeRowNameWidth) + ContextBarStyle.Render("A T M B")}
	for index := start; index < start+visibleRows; index++ {
		theme, _ := LookupTheme(names[index])
		theme = adaptThemeBackground(theme, colorModeIsDark(m.themeColorMode, m.terminalDark))
		marker := "  "
		if index == m.themeCursor {
			marker = "› "
		}
		name := themeNameStyle(theme).Render(theme.DisplayName)
		line := marker + name + strings.Repeat(" ", themeRowNamePadding(theme)) + themePalettePreview(theme, m.activeTheme.SurfaceAlt)
		if index == m.themeCursor {
			line = renderSelectedLine(line)
		}
		themeLines = append(themeLines, "  "+line)
	}
	if showPosition {
		themeLines = append(themeLines, "  "+ContextBarStyle.Render(fmt.Sprintf("%d/%d", m.themeCursor+1, len(names))))
	}
	themeSection := strings.Join(themeLines, "\n")
	if showPreview {
		themeSection = lipgloss.JoinHorizontal(lipgloss.Top, themeSection, "   ", renderThemePreviewCard(previewTheme))
	}
	lines = append(lines, themeSection, "")
	lines = append(lines, footer)
	if len(pathLines) > 0 {
		lines = append(lines, "")
		lines = append(lines, pathLines...)
	}
	content := strings.Join(lines, "\n")
	if compactPadding {
		return m.placeOverlay(renderModalWithStyle(padModalSideMargin(content), ModalStyle.Padding(1, 2), m.width))
	}
	return m.placeOverlay(m.renderFlushModal(content))
}

// renderThemePickerSummaryRows is shared by the picker and its save
// confirmation so labels, punctuation, source names, and colour styling cannot
// drift between the two views.
func (m *Model) renderThemePickerSummaryRows() []string {
	projectTheme := m.cfg.UI.Theme
	if projectTheme == "" {
		projectTheme = DefaultTheme
	}
	return []string{
		"  " + m.renderThemePickerThemeSetting(projectTheme),
		"  " + m.renderThemePickerAccentSetting(),
		"  " + m.renderThemePickerBackgroundSetting(),
		"  " + renderThemeSetting("Mode", m.themePickerColorModeLabel()),
	}
}

const (
	// Layout of one theme row: "› " marker, the display name padded to a fixed
	// column, then the A/T/M/B palette. renderThemeView draws it and
	// handleThemeMouseClick sizes its hit target from the same numbers.
	themeRowMarkerWidth = 2
	themeRowNameWidth   = 20
	// The side preview is renderTitledPanel(height: 4): a titled top border,
	// four content rows, and a bottom border. Both dimensions gate it — the
	// narrowest terminal that fits the table and the card side by side, and the
	// shortest section that can hold the card without stealing rows from the
	// footer below it.
	themePreviewCardRows = 6
	themePreviewMinWidth = 78
	// Space between the two columns of key hints below the theme table.
	themeControlColumnGap = 2
	// Gutter a flush modal keeps on the right, matching the indent its content
	// carries on the left.
	modalSideMargin = 2
	// Rows ModalStyle's vertical padding adds above and below modal content.
	// A modal that windows its own body has to subtract these from m.height,
	// because placeOverlay clips whatever does not fit rather than scrolling.
	modalVerticalChrome = 4
)

// renderThemeControlRows lays the picker's key hints out as two columns. The
// left column's width is measured from its own longest entry, so the right
// column stays aligned when a label grows a Custom position.
func renderThemeControlRows(rows [][2]string, leftWidth int, width int) []string {
	for _, row := range rows {
		leftWidth = max(leftWidth, lipgloss.Width(row[0]))
	}
	lines := make([]string, 0, len(rows))
	for _, row := range rows {
		left := renderModalShortcuts(row[0], lipgloss.NewStyle())
		if row[1] == "" {
			lines = append(lines, "  "+left)
			continue
		}
		gap := strings.Repeat(" ", leftWidth-lipgloss.Width(row[0])+themeControlColumnGap)
		right := renderModalShortcuts(row[1], lipgloss.NewStyle())
		if 2+leftWidth+themeControlColumnGap+lipgloss.Width(row[1]) > width {
			lines = append(lines, "  "+left, "  "+right)
		} else {
			lines = append(lines, "  "+left+gap+right)
		}
	}
	return lines
}

// renderThemeActionRows keeps each shortcut with its action on narrow screens.
func renderThemeActionRows(label string, groups []string, width int) []string {
	prefix := "  " + DetailLabelStyle.Render(label)
	prefixWidth := lipgloss.Width(prefix)
	rows := renderModalShortcutRows(groups, max(1, width-prefixWidth), lipgloss.NewStyle())
	for index := range rows {
		if index == 0 {
			rows[index] = prefix + rows[index]
		} else {
			rows[index] = strings.Repeat(" ", prefixWidth) + rows[index]
		}
	}
	return rows
}

// themeRowNamePadding reports the spaces between a theme's display name and the
// palette column, keeping at least one space when the name overflows.
func themeRowNamePadding(theme Theme) int {
	return max(1, themeRowNameWidth-lipgloss.Width(theme.DisplayName))
}

// themePalettePreview renders a theme's accent, text, muted, and background
// colours as dots. They are drawn over the active theme's modal surface rather
// than their own, so each dot needs a contrast floor of its own: without it a
// dark theme's background dot is invisible on a dark modal.
func themePalettePreview(theme Theme, surface string) string {
	dot := func(color string) string {
		return lipgloss.NewStyle().Foreground(lipgloss.Color(ensureContrast(color, surface, 3.0))).Bold(true).Render("●")
	}
	return strings.Join([]string{
		dot(theme.Accent),
		dot(theme.Text),
		dot(theme.Muted),
		dot(theme.Background),
	}, " ")
}

func renderThemePreviewCard(theme Theme) string {
	const contentWidth = 22
	text := lipgloss.NewStyle().Foreground(lipgloss.Color(theme.Text)).Render(" Text")
	muted := lipgloss.NewStyle().Foreground(lipgloss.Color(theme.Muted)).Render(" Muted text")
	accentText := ensureContrast(theme.Text, theme.Accent, 4.5)
	accentBackground := lipgloss.NewStyle().
		Width(contentWidth).
		Foreground(lipgloss.Color(accentText)).
		Background(lipgloss.Color(theme.Accent)).
		Bold(true).
		Render(" Accent background")
	neutralText := ensureContrast(theme.Text, theme.SurfaceAlt, 4.5)
	neutralBackground := lipgloss.NewStyle().
		Width(contentWidth).
		Foreground(lipgloss.Color(neutralText)).
		Background(lipgloss.Color(theme.SurfaceAlt)).
		Render(" Neutral background")
	panelStyle := lipgloss.NewStyle().
		Foreground(lipgloss.Color(theme.Text)).
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color(theme.Accent))
	titleBackground := focusedPanelTitleBackground(theme)
	titleText := ensureContrast(theme.Text, titleBackground, 4.5)
	titleStyle := lipgloss.NewStyle().
		Foreground(lipgloss.Color(titleText)).
		Background(lipgloss.Color(titleBackground)).
		Bold(true)
	return renderTitledPanel(panelStyle, titleStyle, contentWidth, 4, "Preview", []string{
		text,
		muted,
		accentBackground,
		neutralBackground,
	})
}

func themeNameStyle(theme Theme) lipgloss.Style {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(theme.AccentText)).Bold(true)
}

func renderThemePath(label, path string, width int) []string {
	prefix := label + ": "
	prefixWidth := lipgloss.Width(prefix)
	parts := wrapDetailValue(path, max(1, width-prefixWidth))
	lines := make([]string, 0, len(parts))
	for index, part := range parts {
		linePrefix := strings.Repeat(" ", prefixWidth)
		if index == 0 {
			linePrefix = ContextBarStyle.Render(prefix)
		}
		lines = append(lines, "  "+linePrefix+ContextBarStyle.Bold(true).Render(part))
	}
	return lines
}

// modalMaxWidth includes padding; modalOuterMargin keeps the dashboard visible.
const (
	modalMaxWidth    = 120
	modalOuterMargin = 2
)

func modalWidth(terminalWidth int) int {
	if terminalWidth <= 0 {
		return modalMaxWidth
	}
	return max(1, min(modalMaxWidth, terminalWidth-2*modalOuterMargin))
}

func (m *Model) renderModal(content string) string {
	return renderModal(content, m.width)
}

func (m *Model) renderFlushModal(content string) string {
	return renderFlushModal(content, m.width)
}

func renderModal(content string, terminalWidth ...int) string {
	return renderModalWithStyle(content, ModalStyle, terminalWidth...)
}

func renderFlushModal(content string, terminalWidth ...int) string {
	return renderModalWithStyle(padModalSideMargin(content), ModalStyle.PaddingLeft(2).PaddingRight(2), terminalWidth...)
}

// padModalSideMargin gives a flush modal the same surface gutter on the right
// that its content already indents on the left. Flush modals drop the style's
// horizontal padding and every line carries its own two-space indent.
func padModalSideMargin(content string) string {
	lines := strings.Split(content, "\n")
	widest := 0
	for _, line := range lines {
		widest = max(widest, lipgloss.Width(line))
	}
	for index, line := range lines {
		lines[index] = line + strings.Repeat(" ", widest-lipgloss.Width(line)+modalSideMargin)
	}
	return strings.Join(lines, "\n")
}

func renderModalWithStyle(content string, style lipgloss.Style, terminalWidth ...int) string {
	width := modalMaxWidth
	if len(terminalWidth) > 0 {
		width = modalWidth(terminalWidth[0])
	}
	available := max(1, width-style.GetHorizontalFrameSize())
	content = wrapModalContent(content, available)
	modalContentStyle := lipgloss.NewStyle().Foreground(ColorGrey).Background(ColorSurfaceAlt)
	return style.Render(preserveStyleAfterReset(content, modalContentStyle))
}

func wrapModalContent(content string, available int) string {
	lines := strings.Split(content, "\n")
	for index, line := range lines {
		if lipgloss.Width(line) > available {
			// Wrap before painting the surface, keeping ANSI styles and Unicode cell
			// widths intact. Hardwrap also handles long names, paths and URLs.
			line = strings.TrimRight(line, " ")
			lines[index] = ansi.Hardwrap(ansi.Wordwrap(line, available, ""), available, true)
		}
	}
	return strings.Join(lines, "\n")
}

func renderModalShortcuts(value string, textStyle lipgloss.Style) string {
	var result strings.Builder
	for len(value) > 0 {
		start := strings.IndexByte(value, '[')
		if start < 0 {
			result.WriteString(textStyle.Render(value))
			break
		}
		end := strings.IndexByte(value[start:], ']')
		if end < 0 {
			result.WriteString(textStyle.Render(value))
			break
		}
		end += start
		result.WriteString(textStyle.Render(value[:start]))
		result.WriteString(HelpKeyStyle.Render(value[start : end+1]))
		value = value[end+1:]
	}
	return result.String()
}

// flushModalContentWidth leaves room for the flush modal's own padding and a
// small strip of dimmed dashboard on either side. preferred keeps list modals
// readable on a very wide terminal instead of turning them into full-screen
// tables.
func flushModalContentWidth(terminalWidth, preferred int) int {
	const flushChromeAndGutters = 10
	return max(8, min(preferred, modalMaxWidth-6, terminalWidth-flushChromeAndGutters))
}

func modalTabs(first, second string) []mouseKeyBinding {
	return []mouseKeyBinding{{"[1] " + first, "1"}, {"[2] " + second, "2"}}
}

func modalTabKey(key string, second bool) (bool, bool) {
	switch key {
	case "1", "2":
		return key == "2", true
	case "tab", "shift+tab":
		return !second, true
	}
	return second, false
}

func renderModalTabs(tabs []mouseKeyBinding, second bool, width int) []string {
	if len(tabs) == 0 {
		return nil
	}
	rows := renderModalShortcutRows([]string{tabs[0].label, tabs[1].label}, width, lipgloss.NewStyle().Foreground(ColorDim))
	active := 0
	if second {
		active = 1
	}
	highlightActiveBinding(rows, tabs[active].label)
	return rows
}

func highlightActiveBinding(rows []string, active string) {
	for i, row := range rows {
		plain := ansi.Strip(row)
		if at := strings.Index(plain, active); at >= 0 {
			start := lipgloss.Width(plain[:at])
			end := start + lipgloss.Width(active)
			rows[i] = ansi.Cut(row, 0, start) + SelectionStyle.Render(active) +
				ansi.Cut(row, end, lipgloss.Width(row))
			break
		}
	}
}

// renderModalShortcutRows wraps controls only between complete key/action
// groups. A narrow modal therefore gains another footer row instead of
// cutting a key binding or its label in half.
func renderModalShortcutRows(groups []string, width int, textStyle lipgloss.Style) []string {
	return renderIndentedModalShortcutRows(groups, width, textStyle, "  ")
}

func renderIndentedModalShortcutRows(groups []string, width int, textStyle lipgloss.Style, indent string) []string {
	rows := make([]string, 0, 2)
	current := indent
	for _, group := range groups {
		if group == "" {
			continue
		}
		if lipgloss.Width(indent+group) > width {
			if current != indent {
				rows = append(rows, renderModalShortcuts(current, textStyle))
				current = indent
			}
			wrappedGroup := ansi.Hardwrap(ansi.Wordwrap(indent+group, width, ""), width, true)
			for _, wrapped := range strings.Split(wrappedGroup, "\n") {
				rows = append(rows, renderModalShortcuts(wrapped, textStyle))
			}
			continue
		}
		candidate := current
		if candidate != indent {
			candidate += "  "
		}
		candidate += group
		if current != indent && lipgloss.Width(candidate) > width {
			rows = append(rows, renderModalShortcuts(current, textStyle))
			current = indent + group
			continue
		}
		current = candidate
	}
	if current != indent {
		rows = append(rows, renderModalShortcuts(current, textStyle))
	}
	return rows
}

func modalTextRows(value string, width int) []string {
	const indent = "  "
	available := max(1, width-lipgloss.Width(indent))
	wrapped := ansi.Hardwrap(ansi.Wordwrap(value, available, ""), available, true)
	parts := strings.Split(wrapped, "\n")
	for index := range parts {
		parts[index] = indent + parts[index]
	}
	return parts
}

func (m *Model) renderConfirmationModal(title string, bodyLines []string, actionLines ...string) string {
	return renderConfirmationModalAtWidth(m.width, title, bodyLines, actionLines...)
}

func renderConfirmationModal(title string, bodyLines []string, actionLines ...string) string {
	return renderConfirmationModalAtWidth(0, title, bodyLines, actionLines...)
}

func renderConfirmationModalAtWidth(terminalWidth int, title string, bodyLines []string, actionLines ...string) string {
	lines := []string{renderConfirmTitle(title)}
	if len(bodyLines) > 0 {
		lines = append(lines, "")
		lines = append(lines, bodyLines...)
	}
	if len(actionLines) > 0 {
		lines = append(lines, "")
		for _, action := range actionLines {
			lines = append(lines, renderModalShortcuts(action, lipgloss.NewStyle()))
		}
	}
	return renderModal(strings.Join(lines, "\n"), terminalWidth)
}

func renderConfirmTitle(title string) string {
	return ModalTitleStyle.Padding(0).Render(title)
}

func renderThemeSetting(label, value string) string {
	return label + ": " + HelpKeyStyle.Render(value)
}

func (m *Model) renderThemePickerAccentSetting() string {
	return m.renderThemePickerColorSetting(themeColorTargetAccent, "Accent", m.themePickerAccentLabel())
}

func (m *Model) renderThemePickerBackgroundSetting() string {
	return m.renderThemePickerColorSetting(themeColorTargetBackground, "Background", m.themePickerBackgroundLabel())
}

// renderThemePickerColorSetting draws one settings row for a colour that can be
// edited. While its editor is open the row becomes the input; otherwise it shows
// the label, tinting a trailing #RRGGBB with the colour it names.
func (m *Model) renderThemePickerColorSetting(target themeColorTarget, label, value string) string {
	if m.themeColorEditing && m.themeColorTarget == target {
		// The field itself becomes the colour: the value being typed is its
		// background, so the colour shows as an area and stays visible whatever
		// it is. Its foreground is lifted off that background, otherwise a pale
		// canvas colour — the common case — would swallow its own digits.
		inputStyle := HelpKeyStyle
		swatch := ContextBarStyle.Render("○")
		if candidate, ok := m.themeColorCandidate(); ok {
			inputStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Color(readableTextOn(candidate, m.activeTheme.Text))).
				Background(lipgloss.Color(candidate)).
				Bold(true)
			swatch = lipgloss.NewStyle().Foreground(lipgloss.Color(candidate)).Bold(true).Render("●")
		}
		m.themeColorInput.TextStyle = inputStyle
		m.themeColorInput.PlaceholderStyle = ContextBarStyle
		m.themeColorInput.Cursor.Style = inputStyle.Reverse(true)
		m.themeColorInput.Cursor.TextStyle = inputStyle
		suffix := renderModalShortcuts("[Enter] Apply  [Esc] Cancel", ContextBarStyle)
		if m.themeColorError != "" {
			suffix = PortWarningStyle.Render(m.themeColorError)
		}
		input := lipgloss.NewStyle().Width(7).Render(m.themeColorInput.View())
		return label + ": " + inputStyle.Render("#") + input + " " + swatch + "  " + suffix
	}
	source, color, ok := strings.Cut(value, " · ")
	if !ok || !hexColorPattern.MatchString(color) {
		return renderThemeSetting(label, value)
	}
	colorStyle := lipgloss.NewStyle().Foreground(lipgloss.Color(color)).Bold(true)
	return label + ": " + HelpKeyStyle.Render(source+" · ") + colorStyle.Render(color)
}

// themeAccentControlLabel and themeBackgroundControlLabel name what their key
// will cycle through. Custom appears only once a colour exists, so the label
// never promises a position the cycle cannot reach.
func (m *Model) themeAccentControlLabel() string {
	return m.accentControlLabel(m.themeCustomAccent != "")
}

func (m *Model) accentControlLabel(withCustom bool) string {
	names := make([]string, 0, 3)
	if strings.TrimSpace(m.cfg.UI.Accent) != "" {
		names = append(names, "Project")
	}
	names = append(names, "Theme")
	if withCustom {
		names = append(names, "Custom")
	}
	if len(names) == 1 {
		return "[a/Shift+A] Accent: Edit color"
	}
	return "[a] Accent: " + strings.Join(names, " / ")
}

func (m *Model) themeBackgroundControlLabel() string {
	return m.backgroundControlLabel(m.themeCustomBackground != "")
}

func (m *Model) backgroundControlLabel(withCustom bool) string {
	names := []string{"Terminal", "Theme"}
	if withCustom {
		names = append(names, "Custom")
	}
	return "[b] Background: " + strings.Join(names, " / ")
}

// themeControlLabelReserve is the width the key-hint column holds open: the
// widest label these controls can reach in this project. Measuring only the
// current labels would let the modal grow sideways the moment a Custom position
// appears, so the picker would change width while the user is typing in it.
func (m *Model) themeControlLabelReserve() int {
	reserve := 0
	for _, label := range []string{
		m.accentControlLabel(true),
		m.backgroundControlLabel(true),
	} {
		reserve = max(reserve, lipgloss.Width(label))
	}
	return reserve
}

func (m *Model) themeColorCandidate() (string, bool) {
	candidate := "#" + strings.ToUpper(m.themeColorInput.Value())
	return candidate, m.themeColorEditing && hexColorPattern.MatchString(candidate)
}

func (m *Model) renderThemePickerThemeSetting(projectTheme string) string {
	value := m.themePickerThemeLabel(projectTheme)
	source, name, ok := strings.Cut(value, " · ")
	if !ok {
		return renderThemeSetting("Theme", value)
	}
	themeName := projectTheme
	if !m.themeUseProject {
		themeName = ThemeNames()[m.themeCursor]
	}
	theme, _ := LookupTheme(themeName)
	theme = adaptThemeBackground(theme, colorModeIsDark(m.themeColorMode, m.terminalDark))
	return "Theme: " + HelpKeyStyle.Render(source+" · ") + themeNameStyle(theme).Render(name)
}

func (m *Model) themePickerThemeLabel(projectTheme string) string {
	if m.themeUseProject {
		return "PROJECT · " + projectTheme
	}
	theme, _ := LookupTheme(ThemeNames()[m.themeCursor])
	return "SELECTED · " + theme.DisplayName
}

func (m *Model) themePickerAccentLabel() string {
	switch m.themeAccentSource {
	case themeAccentSourceCustom:
		return "CUSTOM · " + m.themePickerAccent()
	case themeAccentSourceProject:
		return "PROJECT · " + m.themePickerAccent()
	default:
		return "THEME DEFAULT"
	}
}

func (m *Model) themePickerBackgroundLabel() string {
	switch m.themeBackgroundSource {
	case themeBackgroundSourceCustom:
		return "CUSTOM · " + m.themeCustomBackground
	case themeBackgroundSourceTheme:
		return "THEME · painted " + m.activeTheme.Background
	default:
		if m.activeTheme.TerminalCanvas {
			return "TERMINAL · inherited"
		}
		return "TERMINAL · painted for mode"
	}
}

func (m *Model) themePickerColorModeLabel() string {
	switch m.themeColorMode {
	case colorModeDark:
		return "DARK"
	case colorModeLight:
		return "LIGHT"
	default:
		detected := "Light"
		if m.terminalDark {
			detected = "Dark"
		}
		return "AUTO · " + detected + " detected"
	}
}

// placeOverlay composites a modal over a dimmed snapshot of the dashboard.
func (m *Model) placeOverlay(content string) string {
	return m.placeOverlayOver(content, m.renderMainView())
}

func (m *Model) placeOverlayOver(content, backgroundView string) string {
	background := strings.Split(backgroundView, "\n")
	for len(background) < m.height {
		background = append(background, "")
	}
	contentLines := strings.Split(content, "\n")
	contentWidth := 0
	for _, line := range contentLines {
		contentWidth = max(contentWidth, lipgloss.Width(line))
	}
	contentWidth = min(m.width, contentWidth)
	if len(contentLines) > m.height {
		contentLines = contentLines[:m.height]
	}
	top := max(0, (m.height-len(contentLines))/2)
	left := max(0, (m.width-contentWidth)/2)
	// Emulate a translucent layer by mixing every ANSI colour with its tint.
	// The explicit background applies the same blend to otherwise empty cells.
	dim := lipgloss.NewStyle().Background(ColorOverlay)
	dimBackground := func(fragment string) string {
		fragment = blendANSIColors(fragment, modalOverlayTint, modalOverlayOpacity)
		return dim.Render(preserveStyleAfterReset(fragment, dim))
	}

	result := make([]string, m.height)
	for row := 0; row < m.height; row++ {
		base := padPlainLine(background[row], m.width)
		modalRow := row - top
		if modalRow < 0 || modalRow >= len(contentLines) {
			result[row] = dimBackground(base)
			continue
		}
		foreground := ansi.Truncate(contentLines[modalRow], contentWidth, "")
		foreground += strings.Repeat(" ", max(0, contentWidth-lipgloss.Width(foreground)))
		end := min(m.width, left+contentWidth)
		result[row] = dimBackground(ansi.Cut(base, 0, left)) + foreground + dimBackground(ansi.Cut(base, end, m.width))
	}
	return strings.Join(result, "\n")
}

// blendANSIColors emulates a translucent overlay for true-colour SGR
// foregrounds, backgrounds, and underline colours.
func blendANSIColors(value, tint string, opacity float64) string {
	tintColor, ok := parseHex(tint)
	if !ok {
		return value
	}
	var result strings.Builder
	for len(value) > 0 {
		start := strings.Index(value, "\x1b[")
		if start < 0 {
			result.WriteString(value)
			break
		}
		result.WriteString(value[:start])
		end := strings.IndexByte(value[start+2:], 'm')
		if end < 0 {
			result.WriteString(value[start:])
			break
		}
		end += start + 2
		params := strings.Split(value[start+2:end], ";")
		kept := make([]string, 0, len(params))
		for index := 0; index < len(params); index++ {
			parameter := params[index]
			if (parameter == "38" || parameter == "48" || parameter == "58") &&
				index+4 < len(params) && params[index+1] == "2" {
				kept = append(kept, parameter, "2")
				for component := index + 2; component <= index+4; component++ {
					componentValue, err := strconv.Atoi(params[component])
					if err != nil {
						kept = append(kept, params[component])
						continue
					}
					blended := float64(componentValue) + (tintColor[component-index-2]-float64(componentValue))*opacity
					kept = append(kept, strconv.Itoa(max(0, min(255, int(math.Round(blended))))))
				}
				index += 4
				continue
			}
			// Default background would punch a terminal-coloured hole through the
			// overlay; leaving it out lets the blended canvas remain in force.
			if parameter == "49" {
				continue
			}
			kept = append(kept, parameter)
		}
		if len(kept) > 0 {
			result.WriteString("\x1b[")
			result.WriteString(strings.Join(kept, ";"))
			result.WriteByte('m')
		}
		value = value[end+1:]
	}
	return result.String()
}
