package ui

import (
	"fmt"
	"maps"
	"sort"
	"strings"
	"time"

	"github.com/kranz-org/kranz/internal/app"
	"github.com/kranz-org/kranz/internal/config"
)

// Cursor, panel focus, and what is selected. Tags expand into their services
// here, so a tag can be acted on as a single target.

// markServiceLogsRead resets a service's unread log count. It updates the
// local snapshot immediately so the count clears on this render — the
// authoritative reset already happened synchronously in the same call — and
// still reset again on the next tick's refresh, exactly as before.
func (m *Model) markServiceLogsRead(svc *app.ServiceSnapshot) {
	m.app.MarkLogsRead(svc.Name)
	svc.State.NewLogCount = 0
}

func (m *Model) markFocusedRead() {
	if svc := m.FocusedService(); svc != nil {
		m.markServiceLogsRead(svc)
	}
	if svc := m.PinnedService(); svc != nil {
		m.markServiceLogsRead(svc)
	}
}

func (m *Model) moveFocus(next int) {
	if current := m.FocusedService(); current != nil {
		m.markServiceLogsRead(current)
	}
	m.focused = next
	m.focusedAction = nil
	m.focusedActionGroup = ""
	m.focusedComposeStack = ""
	m.detailOffset = 0
	m.logOffset = 0
	m.logAnchor = 0
	m.followMode = true
	m.logPaused = false
	m.markFocusedRead()
	m.portService = ""
	m.portDetails = make(map[int]*config.PortInfo)
	m.portError = nil
	m.portChecked = time.Time{}
	m.portScanBusy = false
}

func (m *Model) cyclePanelFocus(direction int) {
	panels := []panelFocus{panelServices, panelDetails, panelLogs}
	if m.hasPinnedRunView() {
		panels = append(panels, panelPinnedLogs)
	}
	current := 0
	for index, panel := range panels {
		if panel == m.panelFocus {
			current = index
			break
		}
	}
	next := (current + direction + len(panels)) % len(panels)
	m.panelFocus = panels[next]
}

func (m *Model) movePanelCursor(direction int) {
	switch m.panelFocus {
	case panelDetails:
		m.scrollDetails(direction)
	case panelLogs:
		m.scrollLogs(direction)
	case panelPinnedLogs:
		m.scrollLogs(direction)
	default:
		if m.listMode == listTags {
			rows := m.tagRows()
			next := min(max(0, len(rows)-1), max(0, m.tagCursor+direction))
			if next != m.tagCursor {
				m.focusTagRow(next)
			}
			return
		}
		m.moveServiceListCursor(direction)
	}
}

// toggleAllSelection selects or clears every service that batch operations may
// touch. Services marked disabled are deliberately skipped: they stay visible
// and can still be selected and started one by one, which is what "manual start
// only" means.
func (m *Model) toggleAllSelection() {
	selectable := make([]string, 0, len(m.allServices))
	for _, svc := range m.allServices {
		if !svc.Config.Disabled {
			selectable = append(selectable, svc.Name)
		}
	}
	allSelected := len(selectable) > 0 && len(m.selected) == len(selectable)
	if allSelected {
		for _, name := range selectable {
			if !m.selected[name] {
				allSelected = false
				break
			}
		}
	}
	m.selectedTags = nil
	m.selected = make(map[string]bool, len(selectable))
	if !allSelected {
		for _, name := range selectable {
			m.selected[name] = true
		}
	}
}

func (m *Model) focusedGraphTargets() []string {
	if stack := m.focusedStack(); stack != "" {
		return m.stackTargetNames(stack)
	}
	if svc := m.serviceInDetails(); svc != nil {
		return []string{svc.Name}
	}
	return nil
}

func (m *Model) selectFocusedServiceGraph(closure func([]string) map[string]bool, toggle bool) {
	roots := m.focusedGraphTargets()
	if len(roots) == 0 {
		return
	}
	targets := closure(roots)
	m.selectedTags = nil
	if toggle && maps.Equal(m.selected, targets) {
		clear(m.selected)
		return
	}
	m.selected = targets
}

func (m *Model) expandSelectionGraph(closure func([]string) map[string]bool) {
	var roots []string
	if len(m.selected) > 0 || len(m.selectedTags) > 0 {
		roots = m.selectedTargetNames()
	}
	roots = append(roots, m.focusedGraphTargets()...)
	if len(roots) == 0 {
		return
	}
	targets := closure(roots)
	selected := make(map[string]bool, len(targets))
	for _, svc := range m.allServices {
		if targets[svc.Name] {
			selected[svc.Name] = true
		}
	}
	// Store individual marks so services outside selected tags are
	// included in the same batch as services marked with Space.
	m.selectedTags = nil
	m.selected = selected
}

func (m *Model) togglePinnedLog() {
	if m.hasPinnedRunView() {
		m.unpinRunView()
		return
	}
	if m.focusedActionGroup != "" {
		return
	}
	if m.listMode == listTags && m.focusedTagService() == nil {
		return
	}
	if !m.syncRunTarget() {
		return
	}
	target := m.runTarget
	run := latestRun(m.runsForTarget(target))
	if m.runMode == runViewSingle && m.selectedRun > 0 {
		run = m.selectedRun
	}
	m.pinnedTarget, m.pinnedRunMode, m.pinnedRun = target, m.runMode, run
	m.pinnedLog = ""
	if target.Kind == app.RunKindService {
		m.pinnedLog = target.Name
		if svc := m.FocusedService(); svc != nil {
			m.markServiceLogsRead(svc)
		}
	}
	m.pinnedOffset, m.pinnedAnchor, m.pinnedFollow = 0, 0, true
	m.addNotification("logs", fmt.Sprintf("Pinned logs: %s#%d", runTargetLabel(target), run), config.LogInfo)
}

func (m *Model) unpinRunView() {
	m.pinnedLog = ""
	m.pinnedTarget = app.RunTarget{}
	m.pinnedRun = 0
	m.pinnedOffset, m.pinnedAnchor, m.pinnedFollow = 0, 0, true
	if m.panelFocus == panelPinnedLogs {
		m.panelFocus = panelLogs
	}
	m.addNotification("logs", "Pinned run closed", config.LogInfo)
}

func (m *Model) toggleListMode() {
	if m.listMode == listServices {
		m.listMode = listTags
		m.focusedAction = nil
		m.focusedActionGroup = ""
		m.focusedComposeStack = ""
	} else {
		m.listMode = listServices
	}
	// The parameter focus belongs to a row that is no longer on screen. Left
	// behind, it would keep drawing the cursor on a setting while the keys
	// acted on whatever service the list actually points at.
	m.focusedParam = nil
	m.detailOffset = 0
}

func (m *Model) toggleFocusedSelection() {
	if stack := m.focusedStack(); stack != "" {
		members := m.composeStackServices(stack)
		if len(members) == 0 {
			return
		}
		m.selectedTags = nil
		allSelected := true
		for _, svc := range members {
			if !m.selected[svc.Name] {
				allSelected = false
				break
			}
		}
		for _, svc := range members {
			if allSelected {
				delete(m.selected, svc.Name)
			} else {
				m.selected[svc.Name] = true
			}
		}
		return
	}
	svc := m.FocusedService()
	if svc == nil {
		return
	}
	m.selectedTags = nil
	if m.selected[svc.Name] {
		delete(m.selected, svc.Name)
	} else {
		m.selected[svc.Name] = true
	}
}

func (m *Model) toggleCurrentSelection() {
	if m.listMode == listTags {
		row, ok := m.focusedTagRow()
		if !ok {
			return
		}
		if row.Service != nil {
			m.selectedTags = nil
			if m.selected[row.Service.Name] {
				delete(m.selected, row.Service.Name)
			} else {
				m.selected[row.Service.Name] = true
			}
		} else {
			m.selectedTags = toggleTag(m.selectedTags, row.Tag)
			m.syncSelectedServicesFromTags()
		}
		return
	}
	if m.focusedAction != nil || m.focusedActionGroup != "" {
		return
	}
	m.toggleFocusedSelection()
}

func (m *Model) syncSelectedServicesFromTags() {
	m.selected = make(map[string]bool)
	if len(m.selectedTags) == 0 {
		return
	}
	for _, name := range m.cfg.GetServicesByTags(m.selectedTags) {
		m.selected[name] = true
	}
}

func (m *Model) currentTags() []string {
	tags := m.cfg.GetAllTags()
	sort.Strings(tags)
	return tags
}

func (m *Model) focusedTag() string {
	row, ok := m.focusedTagRow()
	if !ok {
		return ""
	}
	return row.Tag
}

func (m *Model) servicesForTag(tag string) []*app.ServiceSnapshot {
	if tag == "" {
		return nil
	}
	names := make(map[string]bool)
	for _, name := range m.cfg.GetServicesByTags([]string{tag}) {
		names[name] = true
	}
	services := make([]*app.ServiceSnapshot, 0, len(names))
	for _, svc := range m.allServices {
		if names[svc.Name] {
			services = append(services, svc)
		}
	}
	return services
}

func (m *Model) tagRows() []tagListRow {
	tags := m.currentTags()
	rows := make([]tagListRow, 0, len(tags))
	for _, tag := range tags {
		rows = append(rows, tagListRow{Tag: tag})
		if m.expandedTags[tag] {
			for _, svc := range m.servicesForTag(tag) {
				rows = append(rows, tagListRow{Tag: tag, Service: svc})
			}
		}
	}
	return rows
}

func (m *Model) focusedTagRow() (tagListRow, bool) {
	rows := m.tagRows()
	if m.tagCursor < 0 || m.tagCursor >= len(rows) {
		return tagListRow{}, false
	}
	return rows[m.tagCursor], true
}

func (m *Model) serviceInDetails() *app.ServiceSnapshot {
	if m.listMode == listTags {
		return m.focusedTagService()
	}
	if m.focusedAction != nil || m.focusedActionGroup != "" || m.focusedStack() != "" {
		return nil
	}
	return m.FocusedService()
}

func (m *Model) focusedTagService() *app.ServiceSnapshot {
	row, ok := m.focusedTagRow()
	if !ok {
		return nil
	}
	return row.Service
}

func (m *Model) focusTagRow(index int) {
	rows := m.tagRows()
	if index < 0 || index >= len(rows) {
		return
	}
	m.tagCursor = index
	m.detailOffset = 0
	if rows[index].Service == nil {
		return
	}
	for serviceIndex, svc := range m.services {
		if svc.Name == rows[index].Service.Name && serviceIndex != m.focused {
			m.moveFocus(serviceIndex)
			return
		}
	}
}

func (m *Model) toggleFocusedTagExpansion() bool {
	row, ok := m.focusedTagRow()
	if !ok || row.Service != nil {
		return false
	}
	if m.expandedTags == nil {
		m.expandedTags = make(map[string]bool)
	}
	m.expandedTags[row.Tag] = !m.expandedTags[row.Tag]
	m.detailOffset = 0
	return true
}

func toggleTag(tags []string, tag string) []string {
	for i, current := range tags {
		if strings.EqualFold(current, tag) {
			return append(tags[:i], tags[i+1:]...)
		}
	}
	return append(tags, tag)
}
