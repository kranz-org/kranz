package ui

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/kranz-org/kranz/internal/resource"
)

type resourceViewport struct {
	width, height int
	left, top     int
	modal         bool
}

func (m *Model) resourceViewport() resourceViewport {
	if m.width < 48 || m.height < 14 {
		return resourceViewport{width: m.width, height: m.height}
	}
	style := ModalStyle
	width, height := min(96, m.width*5/6), min(28, m.height-2)
	if m.resources.showDetail() {
		height = min(34, m.height-2)
	} else if m.resources.group == "runtime" {
		width = min(width, 68)
	}
	return resourceViewport{
		width: width - style.GetHorizontalFrameSize(), height: height - style.GetVerticalFrameSize(),
		left:  (m.width-width)/2 + style.GetBorderLeftSize() + style.GetPaddingLeft(),
		top:   (m.height-height)/2 + style.GetBorderTopSize() + style.GetPaddingTop(),
		modal: true,
	}
}

type resourceLayout struct {
	resourceViewport
	header     []string
	footer     []string
	detail     []string
	footerKeys []mouseKeyBinding
	bodyHeight int
}

func (m *Model) resourceLayout() resourceLayout {
	layout := resourceLayout{resourceViewport: m.resourceViewport()}
	layout.header = m.resourceHeader()
	// Keep enough room to show a sortable header and the selected row in short terminals.
	layout.header = layout.header[:min(len(layout.header), max(1, layout.height-4))]
	minimumBodyHeight := 2
	if !m.resources.showDetail() && m.resources.resourceTotal() != nil {
		minimumBodyHeight += 2
	}
	layout.footer, layout.footerKeys = m.resourceFooter(layout.width, max(0, layout.height-len(layout.header)-minimumBodyHeight))
	layout.bodyHeight = max(0, layout.height-len(layout.header)-len(layout.footer))
	if m.resources.showDetail() && m.resources.loaded {
		layout.detail = m.resourceDetail(layout.bodyHeight)
	}
	if layout.modal && (m.resources.group == "runtime" || m.resources.showDetail()) {
		rows := m.resources.resourceRows()
		needed := 1 // Loading or retry message.
		if m.resources.showDetail() {
			needed = max(1, len(layout.detail))
		} else if m.resources.loaded {
			needed = 1 + max(1, len(rows)) // Headings and rows, or the empty message.
			geometry := m.resourceTableGeometry(layout.bodyHeight)
			if geometry.statusLine {
				needed++
			}
			if geometry.scrollMarkers {
				needed += 2
			}
		}
		layout.bodyHeight = min(layout.bodyHeight, needed)
		layout.height = len(layout.header) + layout.bodyHeight + len(layout.footer)
		layout.top = (m.height-layout.height-ModalStyle.GetVerticalFrameSize())/2 + ModalStyle.GetBorderTopSize() + ModalStyle.GetPaddingTop()
	}
	return layout
}

var resourceColumnLabels = map[string]string{
	"cpu": "CPU", "rss": "Memory", "processes": "PIDs",
	"environment": "Environment", "runtime": "Runtime", "service": "Service", "state": "State",
}

func resourceCPU(value *float64) string {
	if value == nil {
		return "—"
	}
	return fmt.Sprintf("%.1f%%", *value)
}

func resourceRSS(value *uint64) string {
	if value == nil {
		return "—"
	}
	return fmt.Sprintf("%.1f MiB", float64(*value)/(1<<20))
}

func resourceCount(value *int) string {
	if value == nil {
		return "—"
	}
	return fmt.Sprint(*value)
}

func resourceLabel(value string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return ' '
		}
		return r
	}, value)
}

func (m *Model) renderResources() string {
	layout := m.resourceLayout()
	state := &m.resources
	lines := layout.header
	var body []string
	switch {
	case !state.loaded:
		message := "Reading resource samples…"
		style := ContextBarStyle
		if state.paused {
			message = "No snapshot captured. Resume to read samples."
		} else if state.failed {
			message = "Resource data unavailable. Retrying…"
			style = StartingBadgeStyle
		}
		body = []string{style.Render(message)}
	case state.showDetail():
		body = layout.detail
	case state.hostsView:
		body, _, _ = m.resourceHostsTable(layout.width, layout.bodyHeight)
	default:
		body = m.resourceTable(layout.bodyHeight, layout.width)
	}
	for index := 0; index < layout.bodyHeight; index++ {
		if index < len(body) {
			lines = append(lines, body[index])
		} else {
			lines = append(lines, "")
		}
	}
	lines = append(lines, layout.footer...)
	lines = lines[:min(len(lines), max(0, layout.height))]
	for index, line := range lines {
		lines[index] = padPlainLine(ansi.Truncate(line, layout.width, "…"), layout.width)
	}
	content := strings.Join(lines, "\n")
	surface := lipgloss.NewStyle().Foreground(ColorGrey).Background(ColorSurfaceAlt)
	if !layout.modal {
		return surface.Render(preserveStyleAfterReset(content, surface))
	}
	return m.placeOverlay(m.renderModal(content))
}

func (m *Model) resourceHeader() []string {
	state := &m.resources
	title := "Resources"
	runtime := state.runtime
	if runtime == "" {
		runtime = m.sessionRecord.Name
	}
	if !state.all && runtime != "" {
		title += " / " + resourceLabel(runtime)
	}
	if state.supervisor {
		title += " / Supervisor"
	} else if state.showDetail() {
		title += " / " + resourceLabel(state.service)
	}
	v := m.resourceViewport()
	height, width := v.height, v.width
	titleLine := ModalTitleStyle.Padding(0).Render(title)
	tabs := renderModalTabs(state.resourceTabs(), state.secondTab(), width)
	status, statusStyle := "Live", RunningBadgeStyle
	switch {
	case state.paused:
		status, statusStyle = "Paused", StartingBadgeStyle
	case state.failed:
		status, statusStyle = "Retrying", StartingBadgeStyle
	case !state.loaded:
		status, statusStyle = "Loading", ContextBarStyle
	}
	statusLine := statusStyle.Render(status)
	if state.singleRuntime() && !state.hostsView && !state.showExternal && len(state.snapshot.Hosts) > 0 && height < 12 {
		statusLine += HelpSectionStyle.Render("  " + resourceLabel(state.snapshot.Hosts[state.hostIndex()].Environment()))
	}
	if state.paused && !state.snapshot.AsOf.IsZero() {
		statusLine += ContextBarStyle.Render(" at " + state.snapshot.AsOf.Local().Format("15:04:05"))
	}
	if n := state.externalCount(); n > 0 && !state.showExternal && (state.host == "" || state.host == "local") {
		note := fmt.Sprintf("  %d external hidden", n)
		if lipgloss.Width(statusLine+note) <= width {
			statusLine += ContextBarStyle.Render(note)
		}
	}
	selectedEnvironment := state.canFilterResources() && !state.hostsView && state.showExternal && width < 43
	if selectedEnvironment {
		if rows := state.resourceRows(); state.cursor < len(rows) {
			statusLine = statusStyle.Render(status) + "  " + resourceLabel(state.snapshot.Environment(rows[state.cursor]))
		}
	}
	unavailable := resourceUnavailableSources(state.snapshot.Sources, state.snapshot.AsOf)
	host := m.resourceHostLines()
	// Use a single title row when it fits. Keep warnings with their status
	// and leave the entire width for long titles and narrow terminals.
	gap := width - lipgloss.Width(titleLine) - lipgloss.Width(statusLine)
	inline := len(tabs) > 0 && unavailable == "" && !selectedEnvironment && gap >= 4
	lines := []string{titleLine}
	if inline {
		lines[0] += strings.Repeat(" ", gap) + statusLine
	}
	shortcutRow := 0
	if len(tabs) > 0 {
		if height >= 20 && inline {
			lines = append(lines, "")
		}
		lines = append(lines, tabs...)
		shortcutRow = len(lines) - 1
	} else if height >= 11 {
		lines = append(lines, "")
	}
	if !inline {
		lines = append(lines, statusLine)
	}
	if unavailable != "" {
		lines = append(lines, StartingBadgeStyle.Render(unavailable))
	}

	if len(host) > 0 {
		// Keep room for the table and wrapped shortcuts on small terminals.
		if height-len(lines)-len(host) >= 9 {
			lines = append(lines, "")
		}
		lines = append(lines, host...)
	}
	if height >= 8 {
		lines = append(lines, "")
	}

	// The CPU scale applies to the service rows, not the host percentages.
	// Reserve the same line as the cursor moves so the table stays put.
	sortHint := ""
	if state.loaded && !state.paused && !state.showDetail() && !state.hostsView && !state.sortHeader && state.cursor == 0 {
		sortHint = "[↑] Sort columns"
	}
	remaining := height - len(lines)
	if width < 48 {
		remaining -= 2
	} // Extra footer lines on narrow terminals.
	if state.loaded && state.canFilterResources() && !state.hostsView && len(state.snapshot.Hosts) > 0 && remaining >= 10 {
		const scale = "100% CPU = 1 core"
		if width < lipgloss.Width(sortHint)+4+len(scale) {
			sortHint = ""
		}
		scaleText := scale
		if width < len(scaleText) {
			scaleText = ansi.Truncate(scaleText, max(0, width), "…")
		}
		lines = append(lines, ContextBarStyle.Render(sortHint+strings.Repeat(" ", max(0, width-lipgloss.Width(scaleText)-lipgloss.Width(sortHint)))+scaleText))
	} else if sortHint != "" {
		// In compact views the navigation row can carry the shortcut.
		if space := width - lipgloss.Width(lines[shortcutRow]) - lipgloss.Width(sortHint); space >= 4 {
			lines[shortcutRow] += strings.Repeat(" ", space) + ContextBarStyle.Render(sortHint)
		}
	}
	return lines
}

func (state *resourceView) resourceSortDirection() string {
	if state.sortAscending() {
		return " ↑"
	}
	return " ↓"
}

func resourceAge(asOf time.Time, sample *time.Time) string {
	if sample == nil || asOf.IsZero() {
		return ""
	}
	return max(0, asOf.Sub(*sample)).Round(time.Second).String() + " ago"
}

func resourceState(asOf time.Time, state, reason string, sample *time.Time) string {
	parts := []string{strings.ReplaceAll(resourceLabel(state), "_", " ")}
	if age := resourceAge(asOf, sample); age != "" {
		parts = append(parts, age)
	}
	if reason != "" {
		parts = append(parts, resourceLabel(reason))
	}
	return strings.Join(parts, "  ")
}

func resourceUnavailableSources(sources []resource.Source, asOf time.Time) string {
	var unavailable []string
	for _, source := range sources {
		state := resourceLabel(source.State)
		switch state {
		case "", "ok", "available", "ready", "live":
			continue
		}
		label := resourceLabel(source.Runtime)
		if label == "" {
			label = "Current runtime"
		}
		unavailable = append(unavailable, label+" ("+resourceState(asOf, state, source.Reason, source.LastSampleAt)+")")
	}
	if len(unavailable) == 0 {
		return ""
	}
	return "Sources  " + strings.Join(unavailable, ", ")
}

func (m *Model) resourceFooter(width, budget int) ([]string, []mouseKeyBinding) {
	state := &m.resources
	navigation, controls := m.resourceFooterBindings(state.sortHeader, false)
	lines, bindings := layoutResourceFooterRows(width, budget, navigation, controls)
	lineCount := len(lines)
	if state.loaded && !state.paused && !state.showDetail() && !state.hostsView {
		for _, sortHeader := range []bool{false, true} {
			reserveNavigation, reserveControls := m.resourceFooterBindings(sortHeader, true)
			reserveLines, _ := layoutResourceFooterRows(width, budget, reserveNavigation, reserveControls)
			lineCount = max(lineCount, len(reserveLines))
		}
	}
	for len(lines) < min(lineCount, budget) {
		lines = append(lines, "")
	}
	if len(lines) < budget {
		lines = append([]string{""}, lines...)
	}
	if budget > 0 && len(lines) > budget {
		close := bindings[len(bindings)-1:]
		if lipgloss.Width(close[0].label) <= width {
			// Leave a clickable exit when the terminal cannot show the full footer.
			for end := len(bindings) - 2; end >= 0; end-- {
				compacted := renderResourceFooterRows(width, slices.Concat(bindings[:end], close))
				if len(compacted) <= budget {
					return append(compacted, make([]string, budget-len(compacted))...), bindings
				}
			}
		}
	}
	return lines[:min(len(lines), budget)], bindings
}

func (m *Model) resourceFooterBindings(sortHeader, reserveOpen bool) ([]mouseKeyBinding, []mouseKeyBinding) {
	state := &m.resources
	close := mouseKeyBinding{label: "[Esc] Close", key: "esc"}
	if state.showDetail() && len(state.parents) > 0 {
		close.label = "[Esc] Services"
	}
	var navigation, controls []mouseKeyBinding
	if sortHeader {
		navigation = []mouseKeyBinding{{"[←/→] Column", ""}, {"[↓] Rows", "down"}}
		controls = []mouseKeyBinding{{"[a] Ascending", "a"}, {"[d] Descending", "d"}}
	} else {
		rows := state.resourceRows()
		canOpen := state.cursor < len(rows) && resourceRowCanOpen(state.group, rows[state.cursor])
		if state.hostsView {
			canOpen = len(state.snapshot.Hosts) > 0
		}
		if state.loaded && !state.showDetail() && (canOpen || reserveOpen) {
			open := "[Enter] Details"
			if state.group == "runtime" || state.hostsView {
				open = "[Enter] Services"
			}
			navigation = append(navigation, mouseKeyBinding{open, "enter"})
		}
		if state.singleRuntime() && len(state.snapshot.Hosts) > 1 {
			navigation = append(navigation, mouseKeyBinding{"[ / ] Environment", "]"})
		}
		if state.canReturnToServiceList() {
			navigation = append(navigation, mouseKeyBinding{"[l] Back to services", "l"})
		} else if len(state.parents) > 0 && !state.showDetail() {
			parentLabel := "[l] Services"
			if state.parents[len(state.parents)-1].group == "runtime" {
				parentLabel = "[l] Supervisors"
			}
			navigation = append(navigation, mouseKeyBinding{parentLabel, "l"})
		}
		space := "[Space] Freeze rows"
		if state.paused {
			space = "[Space] Resume"
		} else if state.showDetail() {
			space = "[Space] Pause"
		}
		controls = append(controls, mouseKeyBinding{space, " "})
		if state.canFilterResources() && !state.hostsView {
			filter := "[f] Active only"
			if state.activeOnly {
				filter = "[f] Show all"
				if state.localRows != nil {
					filter = "[f] Show stopped"
				}
			}
			controls = append(controls, mouseKeyBinding{filter, "f"})
			if state.externalCount() > 0 || state.showExternal || (state.host != "" && state.host != "local") {
				external := "[e] Show external"
				if state.host != "" && state.host != "local" {
					external = "[e] All environments"
				} else if state.showExternal {
					external = "[e] Local only"
				}
				controls = append(controls, mouseKeyBinding{external, "e"})
			}
		}
		if state.showDetail() {
			controls = append(controls, mouseKeyBinding{"[w] Window", "w"})
		}
		if !state.paused {
			refresh := "[r] Refresh"
			if !state.showDetail() {
				refresh += " " + resourceIntervals[state.refresh].String()
			}
			controls = append(controls, mouseKeyBinding{refresh, "r"})
		}
	}
	return navigation, append(controls, close)
}

func layoutResourceFooterRows(width, budget int, navigation, controls []mouseKeyBinding) ([]string, []mouseKeyBinding) {
	bindings := slices.Concat(navigation, controls)
	compact := renderResourceFooterRows(width, bindings)
	if len(compact) <= 1 || len(navigation) == 0 {
		return compact, bindings
	}
	grouped := renderResourceFooterRows(width, navigation, controls)
	if len(grouped) > budget && len(compact) < len(grouped) {
		return compact, bindings
	}
	return grouped, bindings
}

func renderResourceFooterRows(width int, groups ...[]mouseKeyBinding) []string {
	var lines []string
	for _, group := range groups {
		labels := make([]string, len(group))
		for i, action := range group {
			labels[i] = action.label
		}
		lines = append(lines, renderIndentedModalShortcutRows(labels, max(1, width), ContextBarStyle, "")...)
	}
	return lines
}

type resourceTableColumn struct {
	key   string
	width int
}

func (m *Model) resourceTableColumns(width int) []resourceTableColumn {
	state := &m.resources
	name := state.group
	if name != "runtime" {
		name = "service"
	}
	columns := []resourceTableColumn{{key: name, width: max(0, width)}}
	active := state.sortField()
	var metrics []resourceTableColumn
	if name == "service" && state.showExternal && (len(state.snapshot.Hosts) > 0 && width >= 43 || active == "environment") {
		metrics = append(metrics, resourceTableColumn{"environment", min(24, max(11, width-width/4-22))})
	}
	metrics = append(metrics, resourceTableColumn{"cpu", 8}, resourceTableColumn{"rss", 11})
	if name == "service" {
		metrics = append(metrics, resourceTableColumn{"state", 11})
	}
	metrics = append(metrics, resourceTableColumn{"processes", 6})
	if name == "service" && state.all {
		metrics = append(metrics, resourceTableColumn{"runtime", 12})
	}
	nameMinimum := min(24, max(10, width/4))
	available := columns[0].width - nameMinimum
	// Leave space for the active label before adding the other columns in their usual order.
	includeActive := false
	for _, column := range metrics {
		if column.key == active && column.width+1 <= available {
			available -= column.width + 1
			columns[0].width -= column.width + 1
			includeActive = true
			break
		}
	}
	for _, column := range metrics {
		if column.key == active {
			if !includeActive {
				continue
			}
		} else {
			if column.width+1 > available {
				continue
			}
			available -= column.width + 1
			columns[0].width -= column.width + 1
		}
		columns = append(columns, column)
	}
	return columns
}

func (m *Model) resourceTableRange(height int) (int, int) {
	state := &m.resources
	capacity := m.resourceTableCapacity(height)
	start := state.resourceTableStart(capacity)
	return start, min(len(state.resourceRows()), start+capacity)
}

func (m *Model) resourceTableCapacity(height int) int {
	return m.resourceTableGeometry(height).capacity
}

func (m *Model) resourceTableFirstRow(height int) int {
	if m.resourceTableGeometry(height).scrollMarkers {
		return 2
	}
	return 1
}

type resourceTableGeometry struct {
	capacity      int
	statusLine    bool
	scrollMarkers bool
	compactScroll bool
	total         *resource.Row
}

func (m *Model) resourceTableGeometry(height int) resourceTableGeometry {
	geometry := resourceTableGeometry{capacity: max(0, height-1)}
	rows := m.resources.resourceRows()
	if geometry.capacity >= 3 {
		geometry.total = m.resources.resourceTotal()
		if geometry.total != nil {
			geometry.capacity -= 2
		}
	}
	// The layout cannot depend on the cursor or on whether the header has focus.
	if geometry.capacity >= 2 && slices.ContainsFunc(rows, resourceRowHasStatus) {
		geometry.statusLine = true
		geometry.capacity--
	}
	if len(rows) > geometry.capacity {
		geometry.scrollMarkers = geometry.capacity >= 6
		geometry.compactScroll = !geometry.scrollMarkers
	} else if m.resources.group == "runtime" && len(rows) > 0 {
		geometry.scrollMarkers = geometry.capacity-len(rows) >= 2
	}
	if geometry.scrollMarkers {
		geometry.capacity -= 2
	}
	return geometry
}

func resourceRowHasStatus(row resource.Row) bool {
	return row.Partial || row.Reason != "" || row.State == "stale" || row.State == "unavailable"
}

func resourceRowCanOpen(group string, row resource.Row) bool {
	return row.Kind == "supervisor" || row.Service != "" || group == "runtime" && row.Runtime != ""
}

func (state *resourceView) resourceColumnHeading(column resourceTableColumn, showRuntime bool) string {
	label := resourceColumnLabels[column.key]
	direction := ""
	if column.key == state.sortField() {
		direction = state.resourceSortDirection()
	}
	switch {
	case state.all && !showRuntime && column.key == "service" && column.width >= lipgloss.Width("Service / Supervisor"+direction):
		label = "Service / Supervisor"
	case column.key == "runtime":
		label = "Supervisor"
	}
	return ansi.Truncate(label+direction, column.width, "…")
}

func (m *Model) resourceTable(height, width int) []string {
	state := &m.resources
	rows := state.resourceRows()
	geometry := m.resourceTableGeometry(height)
	start := state.resourceTableStart(geometry.capacity)
	end := min(len(rows), start+geometry.capacity)
	columns := m.resourceTableColumns(width)
	showRuntime := state.group == "service" && columns[len(columns)-1].key == "runtime"
	focus := ""
	if state.sortHeader {
		focus = m.resourceSortColumn(width)
	}
	headerFocusStyle := SelectionStyle.Background(ColorBorder).Foreground(ColorGrey)
	header := ""
	for index, column := range columns {
		label := state.resourceColumnHeading(column, showRuntime)
		if index == 0 && geometry.compactScroll {
			label = resourceCompactScrollHeading(label, column.width, start, len(rows)-end)
		}
		label = column.pad(label)
		style := DetailLabelStyle
		if column.key == state.sortField() {
			style = HelpSectionStyle
		}
		if index > 0 {
			if focus != "" {
				header += headerFocusStyle.Render(" ")
			} else {
				header += " "
			}
		}
		switch {
		case column.key == focus:
			header += renderSelectedLine(label)
		case focus != "":
			header += headerFocusStyle.Render(label)
		default:
			header += style.Render(label)
		}
	}
	body := []string{header}

	showEnvironment := slices.ContainsFunc(columns, func(c resourceTableColumn) bool { return c.key == "environment" })
	renderRow := func(row resource.Row, name string, selected bool) string {
		if !showEnvironment {
			switch {
			case row.Execution != "", row.Host != "" && state.host != row.Host:
				label := resourceLabel(state.snapshot.Environment(row))
				if lipgloss.Width(name+label)+3 <= columns[0].width {
					name += " [" + label + "]"
				}
			case row.Host == "" && isExternalResource(row):
				name = "[ext] " + name
			}
		}
		if row.Partial && row.Kind != "supervisor" && (row.Host != "" || !isExternalResource(row)) {
			name = "~ " + name
		}
		if state.group == "runtime" {
			name = "› " + name
		}
		stopped := row.State == "stopped"
		if !selected && !stopped && (state.group == "runtime" || row.Kind == "supervisor" || row.Kind == "total") {
			name = HelpSectionStyle.Foreground(ColorAccentText).Render(name)
		}
		line := padPlainLine(name, columns[0].width)
		for _, column := range columns[1:] {
			value := resourceTableCell(row, column.key)
			if column.key == "environment" && row.Kind != "total" {
				value = resourceLabel(state.snapshot.Environment(row))
				if lipgloss.Width(value) > column.width {
					value = strings.TrimPrefix(value, "Local ")
					if value == "processes" {
						value = "Local"
					}
					value = strings.Replace(value, "Docker via ", "", 1)
					value = ansi.Truncate(value, column.width, "…")
				}
			}
			if !selected && !stopped {
				value = resourceCellStyle(column.key, value, row.State).Render(value)
			}
			line += " " + column.pad(value)
		}
		if selected {
			return renderSelectedLine(line)
		}
		if stopped {
			return ContextBarStyle.Render(line)
		}
		return line
	}
	if geometry.scrollMarkers {
		body = append(body, resourceScrollMarker("↑", start))
	}
	for index := start; index < end; index++ {
		row := rows[index]
		name := resourceLabel(row.Service)
		if row.Service == "" {
			name = resourceLabel(row.Runtime)
		} else if state.all && !showRuntime {
			name += " / " + resourceLabel(row.Runtime)
		}
		if row.Kind == "supervisor" {
			name = "[system] " + name
		}
		body = append(body, renderRow(row, name, !state.sortHeader && index == state.cursor))
	}
	if geometry.scrollMarkers {
		body = append(body, resourceScrollMarker("↓", len(rows)-end))
	}
	if geometry.statusLine {
		line := ""
		if state.cursor < len(rows) && resourceRowHasStatus(rows[state.cursor]) {
			row := rows[state.cursor]
			status := resourceState(state.snapshot.AsOf, row.State, row.Reason, row.LastSampleAt)
			line = resourceStatusStyle(row.State).Render(status)
		}
		body = append(body, line)
	}
	if len(rows) == 0 && height > len(body) {
		message := "No resources to display."
		if state.activeOnly && state.group == "service" {
			message = "No active services."
		}
		if state.externalCount() > 0 && !state.showExternal && (state.host == "" || state.host == "local") {
			message = "No local services in this view."
		}
		body = append(body, ContextBarStyle.Render(message))
	}
	if geometry.total != nil {
		body = append(body, ContextBarStyle.Render(strings.Repeat("─", max(0, width))))
		body = append(body, renderRow(*geometry.total, "Total", false))
	}

	return body
}

func (column resourceTableColumn) pad(value string) string {
	if column.key == "processes" {
		return resourceRightAlign(value, column.width)
	}
	return padPlainLine(value, column.width)
}

func resourceRightAlign(value string, width int) string {
	value = ansi.Truncate(value, width, "…")
	return strings.Repeat(" ", max(0, width-lipgloss.Width(value))) + value
}

func resourceScrollMarker(direction string, count int) string {
	if count == 0 {
		return ""
	}
	return ContextBarStyle.Render(fmt.Sprintf("%s %d more", direction, count))
}

func resourceCompactScrollHeading(label string, width, above, below int) string {
	markers := ""
	if above > 0 {
		markers += fmt.Sprintf(" ↑%d", above)
	}
	if below > 0 {
		markers += fmt.Sprintf(" ↓%d", below)
	}
	labelWidth := max(0, width-lipgloss.Width(markers))
	if labelWidth == 0 {
		return ansi.Truncate(strings.TrimLeft(markers, " "), width, "")
	}
	return padPlainLine(label, labelWidth) + markers
}

func resourceCellStyle(column, value, state string) lipgloss.Style {
	if value == "—" {
		return ContextBarStyle
	}
	switch {
	case strings.HasPrefix(column, "cpu"):
		return lipgloss.NewStyle().Foreground(ColorInfo)
	case strings.HasPrefix(column, "rss"):
		return lipgloss.NewStyle().Foreground(ColorData)
	case column == "state":
		return resourceStatusStyle(state)
	default:
		return lipgloss.NewStyle()
	}
}

func resourceStatusStyle(state string) lipgloss.Style {
	switch state {
	case "running", "available", "live":
		return RunningBadgeStyle
	case "queued", "starting", "stopping", "stale", "degraded":
		return StartingBadgeStyle
	case "unhealthy", "failed", "unavailable":
		return FailedBadgeStyle
	case "stopped":
		return StoppedBadgeStyle
	default:
		return ContextBarStyle
	}
}

func resourceTableCell(row resource.Row, column string) string {
	switch column {
	case "cpu":
		return resourceCPU(row.CPU)
	case "rss":
		return resourceRSS(row.RSS)
	case "processes":
		return resourceCount(row.ProcessCount)
	case "runtime":
		return resourceLabel(row.Runtime)
	case "service":
		return resourceLabel(row.Service)
	case "state":
		return resourceLabel(row.State)
	}
	return ""
}

func (m *Model) resourceDetailMaxOffset() int {
	if !m.resources.showDetail() {
		return 0
	}
	row := resourceDetailRow(&m.resources.snapshot, m.resources.supervisor)
	if row == nil {
		return 0
	}
	layout := m.resourceLayout()
	fixed := len(m.resourceDetailHeader(*row, layout.bodyHeight, layout.width))
	return resourceDetailProcessMaxOffset(len(row.Processes), layout.bodyHeight-fixed)
}

func resourceDetailProcessMaxOffset(count, visible int) int {
	if visible <= 0 {
		return 0
	}
	return max(0, count-visible)
}

func (m *Model) resourceDetail(height int) []string {
	state := &m.resources
	row := resourceDetailRow(&state.snapshot, state.supervisor)
	if row == nil {
		if state.supervisor {
			return []string{"No supervisor process samples."}
		}
		return []string{"No matching service in this snapshot."}
	}
	width := m.resourceViewport().width
	if row.Host == "" && isExternalResource(*row) && !slices.ContainsFunc(row.History, func(p resource.Point) bool { return p.CPU != nil || p.RSS != nil }) {
		status := resourceStatusStyle(row.State).Render(resourceLabel(row.State)) + "    External service"
		if row.Execution == "ssh" {
			return append([]string{status}, wrapDetailValue("SSH command. Remote process usage is unavailable.", width)...)
		}
		return append([]string{status}, wrapDetailValue("CPU and memory are only sampled for managed processes and Docker containers.", width)...)
	}
	lines := m.resourceDetailHeader(*row, height, width)
	if len(row.Processes) == 0 {
		if row.Host != "" {
			if len(lines) < height && row.ProcessCount != nil {
				lines = append(lines, ContextBarStyle.Render(fmt.Sprintf("Docker PIDs  %d  includes threads", *row.ProcessCount)))
			}
			return lines
		}
		if len(lines) < height {
			lines = append(lines, "No process samples.")
		}
		return lines
	}
	offset := min(state.detailOffset, resourceDetailProcessMaxOffset(len(row.Processes), height-len(lines)))
	table := newResourceProcessTable(row.Processes, width)
	for index := offset; index < len(row.Processes) && len(lines) < height; index++ {
		process := row.Processes[index]
		name := strings.TrimSpace(resourceLabel(process.Name))
		if name == "" {
			name = "—"
		}
		lines = append(lines, table.render(strconv.Itoa(process.PID), resourceCPU(process.CPU), resourceRSS(process.RSS), name, process.Root))
	}
	return lines
}

func resourceMetricStyles() (lipgloss.Style, lipgloss.Style) {
	hueSpan := 50.0
	if backgroundIsDark(string(ColorSurfaceAlt)) {
		hueSpan = 30.0
	}
	renderer := lipgloss.DefaultRenderer()
	return accentShadeStyle(renderer, -1, hueSpan), accentShadeStyle(renderer, 1, hueSpan)
}

type resourceProcessTable struct {
	pid, name, cpu, memory, gap int
	compactRoot                 bool
	cpuStyle, memoryStyle       lipgloss.Style
	rootStyle                   lipgloss.Style
}

func newResourceProcessTable(processes []resource.Process, width int) resourceProcessTable {
	table := resourceProcessTable{pid: len("PID"), cpu: len("CPU"), memory: len("Memory")}
	table.cpuStyle, table.memoryStyle = resourceMetricStyles()
	rootColor := ensureContrast(string(ColorAccentText), string(ColorSurfaceAlt), 4.5)
	table.rootStyle = lipgloss.NewStyle().Foreground(lipgloss.Color(rootColor))
	hasRoot := false
	for _, process := range processes {
		table.pid = max(table.pid, len(strconv.Itoa(process.PID)))
		hasRoot = hasRoot || process.Root
		table.cpu = max(table.cpu, lipgloss.Width(resourceCPU(process.CPU)))
		table.memory = max(table.memory, lipgloss.Width(resourceRSS(process.RSS)))
	}
	columnWidths := table.pid + table.cpu + table.memory
	table.gap = 2
	if width < columnWidths+3*table.gap+len("Name") {
		table.gap = 1
	}
	table.name = width - columnWidths - 3*table.gap
	if table.name >= len("Name") {
		return table
	}
	table.name = 0
	table.compactRoot = hasRoot
	metricSpace := width - table.pid
	if table.compactRoot {
		metricSpace--
	}
	if metricSpace < 2+table.cpu+table.memory {
		table.memory = 0
	}
	if metricSpace < 1+table.cpu {
		table.cpu = 0
	}
	return table
}

func (table resourceProcessTable) render(pid, cpu, memory, name string, root bool) string {
	line := resourceRightAlign(pid, table.pid)
	gap := strings.Repeat(" ", table.gap)
	if table.compactRoot {
		mark := " "
		if root {
			mark = table.rootStyle.Render("*")
		}
		line += mark
	}
	if table.cpu > 0 {
		line += gap + padPlainLine(table.cpuStyle.Render(cpu), table.cpu)
	}
	if table.memory > 0 {
		value := table.memoryStyle.Render(memory)
		if table.name > 0 {
			value = padPlainLine(value, table.memory)
		}
		line += gap + value
	}
	if table.name > 0 {
		nameWidth := table.name
		if root {
			nameWidth -= len(" root")
			if nameWidth < 2 {
				return line + gap + table.rootStyle.Render("root")
			}
		}
		line += gap + ContextBarStyle.Render(ansi.Truncate(name, nameWidth, "…"))
		if root {
			line += " " + table.rootStyle.Render("root")
		}
	}
	return line
}

func (m *Model) resourceDetailHeader(row resource.Row, height, width int) []string {
	if height <= 0 {
		return nil
	}
	cpuStyle, memoryStyle := resourceMetricStyles()
	cpu := cpuStyle.Render("CPU " + resourceCPU(row.CPU))
	memory := memoryStyle.Render("Memory " + resourceRSS(row.RSS))
	metrics := cpu + "   " + memory
	lines := []string{metrics}
	if ansi.StringWidth(metrics) > width && height >= 2 {
		lines = []string{cpu, memory}
	}
	if host := m.resourceHostDetail(row, width); len(host) > 0 && len(lines)+len(host) < height {
		lines = append(host, lines...)
	}
	processRows := 1
	if len(row.Processes) > 0 {
		processRows = 2
	}
	if row.State != "" || row.Reason != "" || row.Partial {
		status := strings.TrimSpace(resourceState(time.Time{}, row.State, row.Reason, nil))
		if row.Partial {
			if status != "" {
				status += "  "
			}
			status += "partial sample"
		}
		status = resourceStatusStyle(row.State).Render(status)
		last := len(lines) - 1
		if withStatus := lines[last] + "    " + status; ansi.StringWidth(withStatus) <= width {
			lines[last] = withStatus
		} else if len(lines)+processRows < height {
			lines = append(lines, ansi.Truncate(status, width, "…"))
		}
	}
	if len(row.Processes) > 0 && len(lines)+processRows < height {
		processRows++ // Leave room for the per-PID section heading as well as a row.
	}
	// Leave room for children alongside the root while keeping space for compact charts.
	extraProcesses := min(max(0, len(row.Processes)-1), 3, max(0, height-len(lines)-processRows-4))
	processRows += extraProcesses
	chartSpace := height - len(lines) - processRows
	if trends := m.resourceDetailTrends(row, width, chartSpace, cpuStyle, memoryStyle); len(trends) > 0 {
		if chartSpace-len(trends) >= 2 {
			lines = append(lines, "")
		}
		lines = append(lines, trends...)
	}
	if len(lines)+processRows < height {
		lines = append(lines, "")
	}
	if len(row.Processes) > 0 && len(lines)+2 <= height {
		table := newResourceProcessTable(row.Processes, width)
		if len(lines)+3 <= height {
			heading := "Per-PID usage"
			visible := height - len(lines) - 2 // Section heading and column labels.
			if count := len(row.Processes); count > visible {
				offset := min(m.resources.detailOffset, resourceDetailProcessMaxOffset(count, visible))
				rangeLabel := fmt.Sprintf("  %d–%d / %d", offset+1, offset+visible, count)
				if lipgloss.Width(heading+rangeLabel) <= width {
					heading += rangeLabel
				}
			}
			if table.compactRoot && lipgloss.Width(heading+"  * root") <= width {
				heading += "  * root"
			}
			lines = append(lines, PanelTitleStyle.Render(heading))
		}
		lines = append(lines, table.render(ContextBarStyle.Render("PID"), "CPU", "Memory", "Name", false))
	}
	return lines
}

func (m *Model) resourceDetailTrends(row resource.Row, width, height int, cpuStyle, memoryStyle lipgloss.Style) []string {
	const labelWidth = 21
	if width <= labelWidth || height < 4 {
		return nil
	}
	window := resourceDetailWindows[m.resources.detailWindow]
	end := m.resources.snapshot.AsOf
	start := end.Add(-window.duration)
	for _, source := range m.resources.snapshot.Sources {
		if source.Runtime != row.Runtime || source.RuntimeStartedAt == nil {
			continue
		}
		at := *source.RuntimeStartedAt
		if !at.Before(start) && !at.After(end) {
			row.Events = append(slices.Clip(row.Events), resource.Event{At: at, Kind: "runtime_start"})
		}
		break
	}
	graphWidth := width - labelWidth
	graph := resourceGraph(row, start, end, graphWidth)
	timeAxis := resourceTimeAxis(window.duration, graphWidth)
	// Keep one row per metric, the caption, and the time axis when it fits.
	baseRows := 3
	if timeAxis != "" {
		baseRows++
	}
	separator := height >= 7
	if separator {
		baseRows++
	}
	// Reserve the marker track and the tallest possible legend at this width.
	eventKinds := []string{"┆ runtime start", "| start", "× stop", "◆ restart", "✚ multiple events"}
	eventRows := min(height-baseRows, 1+len(wrapDetailValue(strings.Join(eventKinds, "  "), width)))
	events := make([]string, eventRows)
	if graph.hasEvents && eventRows > 0 {
		events[0] = StartingBadgeStyle.Render(fmt.Sprintf("%-*s │%s", labelWidth-2, "Events", graph.events))
		var entries, markerStyles []string
		for _, entry := range eventKinds {
			mark, _, _ := strings.Cut(entry, " ")
			if strings.Contains(graph.events, mark) {
				entries = append(entries, entry)
				markerStyles = append(markerStyles, mark, StartingBadgeStyle.Render(mark))
			}
		}
		styleMarkers := strings.NewReplacer(markerStyles...)
		legend := wrapDetailValue(strings.Join(entries, "  "), width)
		for i, line := range legend[:min(len(legend), eventRows-1)] {
			styled := preserveStyleAfterReset(styleMarkers.Replace(line), ContextBarStyle)
			events[i+1] = ContextBarStyle.Render(styled)
		}
	}
	chartHeight := min(4, 1+(height-eventRows-baseRows)/2)
	caption := window.caption
	if !m.resources.paused {
		interval := resourceIntervals[m.resources.refresh].String()
		caption += "    Refresh every " + interval
		if lipgloss.Width(caption) > width {
			caption = window.caption + "  " + interval
		}
	}
	indent := min(labelWidth, max(0, width-lipgloss.Width(caption)))
	lines := []string{strings.Repeat(" ", indent) + ContextBarStyle.Render(caption)}
	lines = append(lines, resourceMetricChart(graph.cpu, "CPU", "%", labelWidth, chartHeight, cpuStyle)...)
	if separator {
		lines = append(lines, "")
	}
	lines = append(lines, resourceMetricChart(graph.rssMiB, "Memory", " MiB", labelWidth, chartHeight, memoryStyle)...)
	if timeAxis != "" {
		lines = append(lines, ContextBarStyle.Render(strings.Repeat(" ", labelWidth)+timeAxis))
	}
	return append(lines, events...)
}

func resourceTimeAxis(window time.Duration, width int) string {
	const now = "now"
	if width < len(now) {
		return ""
	}
	format := func(offset time.Duration) string {
		switch {
		case window <= time.Minute:
			return fmt.Sprintf("-%ds", int(offset/time.Second))
		case offset%time.Hour == 0:
			return fmt.Sprintf("-%dh", int(offset/time.Hour))
		case offset%time.Minute == 0:
			return fmt.Sprintf("-%dm", int(offset/time.Minute))
		default:
			return "-" + offset.String()
		}
	}
	start, middle := format(window), format(window/2)
	right := width - len(now)
	if len(start) >= right {
		return strings.Repeat(" ", right) + now
	}
	center := (width - len(middle)) / 2
	if center > len(start) && center+len(middle) < right {
		return start + strings.Repeat(" ", center-len(start)) + middle + strings.Repeat(" ", right-center-len(middle)) + now
	}
	return start + strings.Repeat(" ", right-len(start)) + now
}

func resourceMetricChart(values []float64, name, unit string, labelWidth, height int, style lipgloss.Style) []string {
	peak := 0.0
	for _, value := range values {
		peak = max(peak, value)
	}
	intervals := max(1, height-1)
	step, precision := resourceChartStep(peak, intervals)
	upper := min(math.MaxFloat64, step*float64(intervals))
	lines := resourceBraillePlot(values, upper, height)
	for index, line := range lines {
		label := ""
		if index == 0 {
			label = name
		}
		value := min(upper, step*float64(intervals-index))
		scaleWidth := labelWidth - 9
		scale := strconv.FormatFloat(value, 'f', precision, 64)
		if strings.ContainsRune(scale, '.') {
			scale = strings.TrimRight(strings.TrimRight(scale, "0"), ".")
		}
		if len(scale)+len(unit) > scaleWidth {
			scale = strconv.FormatFloat(value, 'g', 3, 64)
		}
		scale += unit
		if height == 1 && ansi.StringWidth(scale)+2 <= scaleWidth {
			scale = "0–" + scale
		}
		axis := fmt.Sprintf("%-6s %*s │", label, scaleWidth, scale)
		lines[index] = style.Render(axis + line)
	}
	return lines
}

func resourceChartStep(peak float64, intervals int) (float64, int) {
	// Give zero and missing series a visible axis.
	if peak == 0 {
		return 1, 0
	}
	target := max(1e-9, peak/float64(intervals))
	exponent := int(math.Floor(math.Log10(target)))
	magnitude := math.Pow10(exponent)
	for _, multiplier := range []float64{1, 2, 2.5, 3, 4, 5, 6, 8, 10} {
		step := multiplier * magnitude
		upper := step * float64(intervals)
		if upper >= peak && !math.IsInf(upper, 0) {
			precision := -exponent
			if multiplier == 2.5 {
				precision++
			}
			return step, max(0, precision)
		}
	}
	return target, max(0, -exponent)
}

type resourceGraphSamples struct {
	cpu       []float64
	rssMiB    []float64
	events    string
	hasEvents bool
}

func resourceGraph(row resource.Row, start, end time.Time, width int) resourceGraphSamples {
	var result resourceGraphSamples
	if !end.After(start) || width <= 0 {
		return result
	}
	// Each Braille character has two horizontal dot columns.
	cpu := make([]float64, width*2)
	rss := make([]float64, width*2)
	events := make([]rune, width)
	for index := range cpu {
		cpu[index], rss[index] = -1, -1
	}
	for index := range events {
		events[index] = ' '
	}
	window := end.Sub(start)
	slot := func(at time.Time, count int) int {
		return min(count-1, max(0, int(float64(at.Sub(start))/float64(window)*float64(count))))
	}
	for _, point := range row.History {
		if !point.End.After(start) || !point.Start.Before(end) || !point.End.After(point.Start) {
			continue
		}
		last := slot(point.End.Add(-time.Nanosecond), len(cpu))
		for index := slot(point.Start, len(cpu)); index <= last; index++ {
			if point.CPU != nil && !math.IsNaN(*point.CPU) && !math.IsInf(*point.CPU, 0) {
				cpu[index] = max(cpu[index], *point.CPU)
			}
			if point.RSS != nil {
				rss[index] = max(rss[index], float64(*point.RSS)/(1<<20))
			}
		}
	}
	for _, event := range row.Events {
		if event.At.Before(start) || event.At.After(end) {
			continue
		}
		index := slot(event.At, width)
		var mark rune
		switch event.Kind {
		case "runtime_start":
			mark = '┆'
		case "start":
			mark = '|'
		case "stop", "exit":
			mark = '×'
		case "restart":
			mark = '◆'
		default:
			continue
		}
		if events[index] == '┆' || mark == '┆' {
			mark = '┆'
		} else if events[index] == '◆' {
			mark = '◆'
		} else if mark != '◆' && events[index] != ' ' && events[index] != mark {
			mark = '✚'
		}
		events[index] = mark
		result.hasEvents = true
	}
	result.cpu = cpu
	result.rssMiB = rss
	result.events = string(events)
	return result
}

func resourceBraillePlot(values []float64, peak float64, height int) []string {
	// Braille dot bits progress from the bottom of each column to the top.
	dots := [2][4]rune{{0x40, 0x04, 0x02, 0x01}, {0x80, 0x20, 0x10, 0x08}}
	const dotsPerRow = 4
	rows := make([]strings.Builder, height)
	for index := 0; index < len(values); index += len(dots) {
		var filled [2]int
		for column, value := range values[index : index+2] {
			if value >= 0 {
				filled[column] = 1 + int(math.Round(value/peak*float64(height*dotsPerRow-1)))
			}
		}
		for row := range rows {
			var cell rune
			baseline := (height - 1 - row) * dotsPerRow
			for column, columnDots := range dots {
				visible := max(0, min(dotsPerRow, filled[column]-baseline))
				for _, dot := range columnDots[:visible] {
					cell |= dot
				}
			}
			if cell == 0 {
				rows[row].WriteRune(' ')
			} else {
				rows[row].WriteRune(0x2800 | cell)
			}
		}
	}
	lines := make([]string, height)
	for index := range rows {
		lines[index] = rows[index].String()
	}
	return lines
}
