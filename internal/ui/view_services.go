package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/kranz-org/kranz/internal/app"
	"github.com/kranz-org/kranz/internal/config"
)

// The first column: the service list, the tag list with its inline expansion,
// and the state indicators shared by both.

// commandPromptMarker prefixes a line that is a command rather than a setting.
// The run output and the detail panel spell it the same way.
const commandPromptMarker = "$"

// parameterMark tells a collapsed action that its command is assembled rather
// than fixed.
const parameterMark = "◆"

func (m *Model) serviceCounts() (running, pending, stopped int) {
	for _, svc := range m.allServices {
		switch svc.State.Status {
		case config.StatusRunning, config.StatusUnhealthy:
			if d := svc.State.Docker; d != nil && d.Status == "restarting" {
				pending++
			} else {
				running++
			}
		case config.StatusStarting, config.StatusStopping:
			pending++
		default:
			if svc.DesiredRunning {
				pending++
			} else {
				stopped++
			}
		}
	}
	return
}

func (m *Model) renderServiceColumn(width, height int) string {
	listHeight, detailHeight := m.serviceColumnLayout(height)
	serviceList := m.renderServicePanel(width, listHeight)
	if listHeight == collapsedPanelHeight {
		title := "[1] " + m.servicePanelLabel()
		if m.listMode == listTags {
			title = "[1] TAGS"
		}
		serviceList = renderCollapsedPanel(title, width)
	}
	details := m.renderServiceDetails(m.FocusedService(), width, detailHeight)
	if m.listMode == listServices && m.focusedAction != nil {
		details = m.renderActionDetails(width, detailHeight)
	} else if m.listMode == listServices && m.focusedActionGroup != "" {
		details = m.renderActionGroupDetails(m.focusedActionGroup, width, detailHeight)
	} else if stack := m.focusedStack(); stack != "" {
		details = m.renderComposeStackDetails(stack, width, detailHeight)
	} else if m.listMode == listTags {
		if svc := m.focusedTagService(); svc != nil {
			details = m.renderServiceDetails(svc, width, detailHeight)
		} else {
			details = m.renderTagDetails(m.focusedTag(), width, detailHeight)
		}
	}
	if detailHeight == collapsedPanelHeight {
		details = renderCollapsedPanel("[2] DETAILS", width)
	}
	return lipgloss.JoinVertical(lipgloss.Left, serviceList, details)
}

func (m *Model) servicePanelLabel() string {
	hasServices := m.cfg != nil && len(m.cfg.Services) > 0
	hasActionGroups := m.cfg != nil && len(m.cfg.ActionGroups) > 0

	switch {
	case hasServices && hasActionGroups:
		return "SERVICES/ACTIONS"
	case hasActionGroups:
		return "ACTIONS"
	default:
		return "SERVICES"
	}
}

func (m *Model) serviceColumnLayout(height int) (listHeight, detailHeight int) {
	if height <= compactDashboardHeight-dashboardHeaderRows-dashboardFooterRows {
		if m.panelFocus == panelDetails {
			return collapsedPanelHeight, max(collapsedPanelHeight, height-collapsedPanelHeight)
		}
		return max(collapsedPanelHeight, height-collapsedPanelHeight), collapsedPanelHeight
	}

	itemCount := len(m.serviceListRows())
	if m.listMode == listTags {
		itemCount = len(m.tagRows())
	}

	// The title sits in the top border, so only the two border rows are chrome.
	// Keep the list compact for small projects and cap it at 20 visible items.
	const (
		maxVisibleItems = 20
		panelChromeRows = 2
		minPanelHeight  = 6
	)
	desiredHeight := min(itemCount, maxVisibleItems) + panelChromeRows
	listHeight = max(minPanelHeight, desiredHeight)
	if height < listHeight*2 {
		return splitPanelHeights(height)
	}
	return listHeight, height - listHeight
}

// renderServicePanel renders the service list in the upper-left panel.
func (m *Model) renderServicePanel(width, height int) string {
	if m.listMode == listTags {
		return m.renderTagPanel(width, height)
	}
	contentWidth := max(1, width-2)
	contentHeight := max(1, height-2)
	rows := m.serviceListRows()
	panelTitle := "[1] " + m.servicePanelLabel()
	if len(rows) == 0 {
		return renderTitledPanel(m.panelStyle(panelServices), m.panelTitleStyle(panelServices), contentWidth, contentHeight, panelTitle, []string{"", "No services or actions"})
	}

	meta := fmt.Sprintf("%d · 1→Tags", len(m.services))
	if len(m.selected) > 0 {
		meta += fmt.Sprintf(" · SELECTED %d", len(m.selected))
	} else if len(m.selectedTags) > 0 {
		meta += fmt.Sprintf(" · TAGS %d", len(m.selectedTags))
	}
	meta += fmt.Sprintf(" · %d actions · Enter open · s run", len(m.cfg.ActionIDs()))
	title := panelTitle + ContextBarStyle.Render(" │ "+meta)
	lines := make([]string, 0, contentHeight)
	start, end := m.visibleServiceRange(height)
	for index := start; index < end; index++ {
		line := m.renderServiceListRow(index, rows[index], contentWidth)
		lines = append(lines, line)
	}
	for index := range lines {
		lines[index] = ansi.Truncate(lines[index], contentWidth, "…")
	}

	return renderTitledPanel(m.panelStyle(panelServices), m.panelTitleStyle(panelServices), contentWidth, contentHeight, title, lines)
}

func (m *Model) visibleServiceRange(height int) (start, end int) {
	rows := m.serviceListRows()
	available := max(1, height-2) // the title shares the top border row
	if len(rows) <= available {
		return 0, len(rows)
	}
	cursor := max(0, m.focusedServiceListRow())
	start = max(0, cursor-available/2)
	if start+available > len(rows) {
		start = max(0, len(rows)-available)
	}
	return start, min(len(rows), start+available)
}

func (m *Model) renderServiceListRow(index int, row actionListRow, width int) string {
	focused := index == m.focusedServiceListRow()
	switch row.Kind {
	case actionRowService:
		if row.ComposeChild {
			return m.renderComposeChildLine(row.Service, width, focused)
		}
		return m.renderServiceOwnerLine(row.Service, width, focused)
	case actionRowComposeStack:
		return m.renderComposeStackLine(row.Stack, width, focused)
	case actionRowGroup:
		disclosure := "▸"
		if m.expandedActionOwner[actionOwnerKey(config.ActionOwnerGroup, row.Group)] {
			disclosure = "▾"
		}
		line := "   " + ContextBarStyle.Render(disclosure) + "  " + ServiceNameStyle.Render(row.Group)
		return renderListLine(line, width, focused)
	case actionRowAction:
		state := m.cachedActionState(row.Action)
		name := actionRunName(row.Action.Name, state.Run)
		status := actionStatusIndicator(state.Status) + " " + name
		// Keep the settings affordance before run metadata so a narrow list
		// does not truncate it in favour of the status or duration.
		if m.actionHasParams(row.Action) && !m.expandedActionParams[row.Action] {
			status += ContextBarStyle.Render(" " + parameterMark)
		}
		if state.Status != app.ActionReady {
			status += ContextBarStyle.Render("  " + state.Status.String())
		}
		if state.Duration > 0 && state.Status != app.ActionRunning {
			status += ContextBarStyle.Render(" · " + formatExactDuration(state.Duration.Round(time.Millisecond)))
		}
		return renderListLine("      "+status, width, focused)
	case actionRowParam:
		label := m.paramRowLabel(row.Action, row.Param)
		if m.paramEditing(row.Action, row.Param) {
			editor := SearchInputStyle.Render(preserveStyleAfterReset(m.paramInput.View(), SearchInputStyle))
			return renderListLine("          "+label+" "+editor, width, focused)
		}
		// The value that blocks the command is red, and its name carries the
		// accent. The reason itself is said once, on the command line.
		value := m.paramRowText(row.Action, row.Param)
		if m.paramRowBlocked(row.Action, row.Param) {
			value = ParamErrorStyle.Render(ansi.Strip(value))
		}
		line := "          " + label + " " + value
		if focused && m.paramDisabled(row.Action, row.Param) {
			line = ansi.Strip(line)
		}
		return renderListLine(line, width, focused)
	case actionRowParamValue:
		// The indent alone nests a value. A leading arrow here would compete
		// with the one that marks a wrapped line in the details panel.
		return renderListLine("            "+m.paramValueMarker(row.Action, row.Param, row.Value)+" "+row.Value, width, focused)
	case actionRowPreview:
		// The prompt marks the line as the command itself rather than another
		// setting, and matches the one the run output carries. A command that
		// cannot be built shows its template in the error colour; what is wrong
		// with it is said once, in the details panel.
		// Every line of a command carries its style explicitly, so the one
		// that follows the prompt and the ones that follow a plain indent come
		// out the same colour.
		command, marker := ParamCommandIdleStyle.Render(row.Preview), ContextBarStyle.Render(commandPromptMarker)
		switch {
		case row.Blocked:
			command, marker = ParamErrorStyle.Render(row.Preview), ParamErrorStyle.Render(commandPromptMarker)
		case m.focusedParam != nil && m.focusedParam.ID == row.Action:
			command = ParamCommandStyle.Render(row.Preview)
		}
		// Only the first line of a continued command wears the prompt; the
		// rest line up under it, as they would in a shell.
		prefix := "        " + marker + " "
		if row.Continued {
			prefix = "          "
		}
		return renderListLine(prefix+command, width, focused)
	default:
		return ""
	}
}

func actionRunName(name string, run uint32) string {
	if run > 0 {
		return fmt.Sprintf("%s#%d", name, run)
	}
	return name
}

func (m *Model) renderComposeStackLine(stack string, width int, focused bool) string {
	members := m.composeStackServices(stack)
	disclosure := "▸"
	if m.expandedComposeStacks[stack] {
		disclosure = "▾"
	}
	visual, _, running := m.stackStatus(members)
	selectedCount := 0
	for _, svc := range members {
		if m.selected[svc.Name] {
			selectedCount++
		}
	}
	sel := selectionIndicator(len(members) > 0 && selectedCount == len(members))
	if selectedCount > 0 && selectedCount < len(members) {
		sel = RunningBadgeStyle.Render("[–]")
	}
	summary := fmt.Sprintf("  %d/%d", running, len(members))
	targetBadge := ""
	if len(members) > 0 {
		if badge := serviceTargetBadge(members[0]); badge != "" {
			targetBadge = "  " + ContextBarStyle.Render(badge)
		}
	}
	line := "  " + sel + " " + serviceStatusIndicator(visual) + " " + ContextBarStyle.Render(disclosure) + " " + ServiceNameStyle.Render(stack) + ContextBarStyle.Render(summary) + targetBadge
	return renderListLine(line, width, focused)
}

func (m *Model) renderComposeChildLine(svc *app.ServiceSnapshot, width int, focused bool) string {
	visualState := m.serviceVisualState(svc)
	selection := selectionIndicator(m.selected[svc.Name])
	label := composeShortName(svc)
	line := "      " + selection + " " + serviceStatusIndicator(visualState) + " " + ServiceNameStyle.Render(label)
	if len(svc.Config.Actions) > 0 {
		disclosure := "▸"
		if m.expandedActionOwner[actionOwnerKey(config.ActionOwnerService, svc.Name)] {
			disclosure = "▾"
		}
		line += ContextBarStyle.Render(" " + disclosure)
	}
	if visualState == visualQueued {
		line += StartingBadgeStyle.Render("  queued")
	}
	if !focused && svc.State.NewLogCount > 0 {
		line += NewLogIndicatorStyle.Render(fmt.Sprintf(" +%d", svc.State.NewLogCount))
	}
	return renderListLine(withServicePorts(line, svc, width), width, focused)
}

func (m *Model) renderServiceOwnerLine(svc *app.ServiceSnapshot, width int, focused bool) string {
	disclosure := " "
	if len(svc.Config.Actions) > 0 {
		disclosure = "▸"
		if m.expandedActionOwner[actionOwnerKey(config.ActionOwnerService, svc.Name)] {
			disclosure = "▾"
		}
	}
	visualState := m.serviceVisualState(svc)
	selection := selectionIndicator(m.selected[svc.Name])
	line := "  " + selection + " " + serviceStatusIndicator(visualState) + " " + ServiceNameStyle.Render(svc.Name)
	if badge := serviceTargetBadge(svc); badge != "" {
		line += "  " + ContextBarStyle.Render(badge)
	}
	if visualState == visualQueued {
		line += StartingBadgeStyle.Render("  queued")
	}
	if !focused && svc.State.NewLogCount > 0 {
		line += NewLogIndicatorStyle.Render(fmt.Sprintf(" +%d", svc.State.NewLogCount))
	}
	if disclosure != " " {
		line += ContextBarStyle.Render(" " + disclosure)
	}
	return renderListLine(withServicePorts(line, svc, width), width, focused)
}

func renderListLine(line string, width int, focused bool) string {
	marker := "  "
	if focused {
		marker = HelpKeyStyle.Render("› ")
	}
	line = marker + strings.TrimPrefix(line, "  ")
	line = ansi.Truncate(line, width, "…")
	if lipgloss.Width(line) < width {
		line += strings.Repeat(" ", width-lipgloss.Width(line))
	}
	if focused {
		return renderSelectedLine(line)
	}
	return line
}

func selectionIndicator(selected bool) string {
	if selected {
		return RunningBadgeStyle.Render("[✓]")
	}
	return ContextBarStyle.Render("[ ]")
}

func actionStatusIndicator(status app.ActionStatus) string {
	switch status {
	case app.ActionRunning:
		return StartingBadgeStyle.Render("◐")
	case app.ActionSucceeded:
		return RunningBadgeStyle.Render("✓")
	case app.ActionFailed, app.ActionTimedOut:
		return FailedBadgeStyle.Render("×")
	case app.ActionCancelled:
		return StartingBadgeStyle.Render("■")
	default:
		return ContextBarStyle.Render("○")
	}
}

func (m *Model) renderTagPanel(width, height int) string {
	contentWidth := max(1, width-2)
	contentHeight := max(1, height-2)
	tags := m.currentTags()
	rows := m.tagRows()
	meta := fmt.Sprintf("%d · Enter expand", len(tags))
	if len(m.selectedTags) > 0 {
		meta += fmt.Sprintf(" · SELECTED %d", len(m.selectedTags))
	} else if len(m.selected) > 0 {
		meta += fmt.Sprintf(" · SERVICES %d", len(m.selected))
	}
	title := "[1] TAGS" + ContextBarStyle.Render(" │ "+meta)
	lines := make([]string, 0, contentHeight)
	if len(rows) == 0 {
		lines = append(lines, "", "No tags")
	} else {
		start, end := m.visibleTagRange(height)
		for index := start; index < end; index++ {
			row := rows[index]
			marker := "  "
			if index == m.tagCursor {
				marker = HelpKeyStyle.Render("› ")
			}
			check := selectionIndicator(false)
			var line string
			if row.Service == nil {
				if containsTagStr(m.selectedTags, row.Tag) {
					check = selectionIndicator(true)
				}
				disclosure := "▸"
				if m.expandedTags[row.Tag] {
					disclosure = "▾"
				}
				count := len(m.servicesForTag(row.Tag))
				line = fmt.Sprintf("%s%s %s %s (%d)", marker, check, disclosure, row.Tag, count)
			} else {
				if m.selected[row.Service.Name] {
					check = selectionIndicator(true)
				}
				visualState := m.serviceVisualState(row.Service)
				line = fmt.Sprintf("%s  %s %s %s", marker, check, serviceStatusIndicator(visualState), row.Service.Name)
				line = withServicePorts(line, row.Service, contentWidth)
			}
			line = ansi.Truncate(line, contentWidth, "…")
			if lipgloss.Width(line) < contentWidth {
				line += strings.Repeat(" ", contentWidth-lipgloss.Width(line))
			}
			if index == m.tagCursor {
				line = renderSelectedLine(line)
			}
			lines = append(lines, line)
		}
	}
	for index := range lines {
		lines[index] = ansi.Truncate(lines[index], contentWidth, "…")
	}
	return renderTitledPanel(m.panelStyle(panelServices), m.panelTitleStyle(panelServices), contentWidth, contentHeight, title, lines)
}

func (m *Model) visibleTagRange(height int) (start, end int) {
	rows := m.tagRows()
	available := max(1, height-2) // the title shares the top border row
	if len(rows) <= available {
		return 0, len(rows)
	}
	start = max(0, m.tagCursor-available/2)
	if start+available > len(rows) {
		start = max(0, len(rows)-available)
	}
	return start, min(len(rows), start+available)
}

// renderServiceLine renders selection, health state, name, and unread log count.
func (m *Model) renderServiceLine(index int, svc *app.ServiceSnapshot, width int) string {
	return m.renderServiceOwnerLine(svc, width, index == m.focused && m.focusedAction == nil && m.focusedActionGroup == "")
}

func serviceStatusIndicator(state serviceVisualState) string {
	switch state {
	case visualRunning:
		return RunningBadgeStyle.Render("●")
	case visualStarting:
		return StartingBadgeStyle.Render("●")
	case visualQueued:
		return StartingBadgeStyle.Render("●")
	case visualUnhealthy:
		return FailedBadgeStyle.Render("●")
	case visualExternal:
		return ContextBarStyle.Render("○")
	case visualChecking:
		return StartingBadgeStyle.Render("○")
	case visualUnknown:
		return ContextBarStyle.Render("?")
	default:
		return StoppedBadgeStyle.Render("●")
	}
}

func serviceDisplayStatus(svc *app.ServiceSnapshot, visual serviceVisualState) string {
	if d := svc.State.Docker; d != nil {
		if d.Status == "restarting" {
			return "Restarting"
		}
		if visual == visualRunning && d.Health == "healthy" {
			return "Healthy"
		}
	}
	return serviceStatusLabel(svc.State.Status, visual)
}

func serviceStatusLabel(status config.ServiceStatus, state serviceVisualState) string {
	if status == config.StatusStopping {
		return "Stopping"
	}
	switch state {
	case visualRunning:
		return "Running"
	case visualStarting:
		return "Starting"
	case visualQueued:
		return "Queued"
	case visualUnhealthy:
		return "Unhealthy"
	case visualExternal:
		return "External"
	case visualChecking:
		return "Checking"
	case visualUnknown:
		return "Unknown"
	default:
		return "Stopped"
	}
}

func (m *Model) serviceVisualState(svc *app.ServiceSnapshot) serviceVisualState {
	if d := svc.State.Docker; d != nil {
		if d.Status == "restarting" || d.Health == "starting" {
			return visualStarting
		}
		if d.Health == "unhealthy" {
			return visualUnhealthy
		}
	}
	switch svc.State.Status {
	case config.StatusUnknown:
		if svc.Config.IsDetached() {
			if svc.Config.Lifecycle.Status == nil && svc.Config.ComposeRuntime == nil {
				return visualExternal
			}
			if !svc.StatusObserved {
				return visualChecking
			}
		}
		return visualUnknown
	case config.StatusStopped:
		if svc.DesiredRunning {
			return visualQueued
		}
		return visualStopped
	case config.StatusStarting, config.StatusStopping:
		return visualStarting
	case config.StatusUnhealthy:
		return visualUnhealthy
	}

	if svc.Config.IsDetached() && dockerTarget(svc) != nil && svc.State.Docker == nil {
		return visualChecking
	}
	checkConfig := svc.Config.HealthCheck
	if checkConfig == nil {
		return visualRunning
	}
	if !svc.Health.Observed {
		return visualStarting
	}
	if checkConfig.Readiness != nil && !svc.Health.Ready {
		return visualStarting
	}
	if checkConfig.Liveness != nil {
		if svc.Health.LastCheck.IsZero() {
			return visualStarting
		}
		if !svc.Health.Alive {
			return visualUnhealthy
		}
	}
	return visualRunning
}

// containsTagStr reports whether tags contains target, ignoring case.
func containsTagStr(tags []string, tag string) bool {
	for _, t := range tags {
		if strings.EqualFold(t, tag) {
			return true
		}
	}
	return false
}

// actionStatusWord spells an outcome only where the indicator glyph cannot.
// "✓" and "succeeded" are the same statement, and a running action already
// carries its own badge, but "×" covers both failed and timed_out, so those
// still need the word to stay distinguishable.
func actionStatusWord(status app.ActionStatus) string {
	switch status {
	case app.ActionSucceeded, app.ActionReady:
		return ""
	case app.ActionRunning:
		return StartingBadgeStyle.Render("RUNNING")
	case app.ActionFailed, app.ActionTimedOut, app.ActionCancelled:
		return FailedBadgeStyle.Render(strings.ToUpper(status.String()))
	}
	return ContextBarStyle.Render(status.String())
}
