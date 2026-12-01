package ui

import (
	"fmt"
	"math"
	"slices"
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
	"runtime": "Runtime", "service": "Service", "state": "State",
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
	title := "Resources · Supervisors"
	runtime := state.runtime
	if runtime == "" {
		runtime = m.sessionRecord.Name
	}
	if runtime == "" {
		runtime = "Current supervisor"
	}
	switch {
	case state.supervisor:
		title = "Resources · " + resourceLabel(runtime) + " / Supervisor"
	case state.showDetail():
		title = "Resources · " + resourceLabel(runtime) + " / " + resourceLabel(state.service)
	case state.all && state.group == "service":
		title = "Resources · All services"
	case state.group == "service":
		title = "Resources · Services / " + resourceLabel(runtime)
	}
	height := m.resourceViewport().height
	lines := []string{ModalTitleStyle.Padding(0).Render(title)}
	if height >= 11 {
		lines = append(lines, "")
	}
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
	if state.paused && !state.snapshot.AsOf.IsZero() {
		statusLine += ContextBarStyle.Render(" at " + state.snapshot.AsOf.Local().Format("15:04:05"))
	}
	lines = append(lines, statusLine)
	if unavailable := resourceUnavailableSources(state.snapshot.Sources, state.snapshot.AsOf); unavailable != "" {
		lines = append(lines, StartingBadgeStyle.Render(unavailable))
	}
	if height >= 8 {
		lines = append(lines, "")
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
	return strings.Join(parts, " · ")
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
	return "Sources · " + strings.Join(unavailable, ", ")
}

func (m *Model) resourceFooter(width, budget int) ([]string, []mouseKeyBinding) {
	state := &m.resources
	navigation, controls := m.resourceFooterBindings(state.sortHeader, false)
	lines, bindings := layoutResourceFooterRows(width, budget, navigation, controls)
	lineCount := len(lines)
	if state.loaded && !state.paused && !state.showDetail() {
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
	if state.showDetail() {
		close.label = "[Esc] Services"
	}
	var navigation, controls []mouseKeyBinding
	if sortHeader {
		navigation = []mouseKeyBinding{{"[←/→] Column", ""}, {"[↓] Rows", "down"}}
		controls = []mouseKeyBinding{{"[a] Ascending", "a"}, {"[d] Descending", "d"}}
	} else {
		rows := state.resourceRows()
		canOpen := state.cursor < len(rows) && resourceRowCanOpen(state.group, rows[state.cursor])
		if state.loaded && !state.showDetail() && (canOpen || reserveOpen) {
			open := "[Enter] Details"
			if state.group == "runtime" {
				open = "[Enter] Services"
			}
			navigation = append(navigation, mouseKeyBinding{open, "enter"})
		}
		if !state.paused && state.all && len(state.parents) == 0 {
			toggle := "[Tab] All services"
			if state.group == "service" {
				toggle = "[Tab] Supervisors"
			}
			navigation = append(navigation, mouseKeyBinding{toggle, "tab"})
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
		if state.canFilterResources() {
			filter := "[f] Active only"
			if state.activeOnly {
				filter = "[f] Show all"
			}
			controls = append(controls, mouseKeyBinding{filter, "f"})
		}
		if state.showDetail() {
			controls = append(controls, mouseKeyBinding{"[w] Window", "w"})
		}
		if !state.paused {
			refresh := "[r] Refresh"
			if !state.showDetail() {
				refresh += " · " + resourceIntervals[state.refresh].String()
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
	metrics := []resourceTableColumn{{"cpu", 8}, {"rss", 11}}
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
			header += renderSelectedLine(padPlainLine(label, column.width))
		case focus != "":
			header += headerFocusStyle.Render(padPlainLine(label, column.width))
		default:
			header += padPlainLine(style.Render(label), column.width)
		}
	}
	body := []string{header}

	renderRow := func(row resource.Row, name string, selected bool) string {
		if row.Partial && row.Kind != "supervisor" {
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
			if !selected && !stopped {
				value = resourceCellStyle(column.key, value, row.State).Render(value)
			}
			line += " " + padPlainLine(value, column.width)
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
		body = append(body, ContextBarStyle.Render(message))
	}
	if geometry.total != nil {
		body = append(body, ContextBarStyle.Render(strings.Repeat("─", max(0, width))))
		body = append(body, renderRow(*geometry.total, "Total", false))
	}

	return body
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
	lines := m.resourceDetailHeader(*row, height, width)
	if len(row.Processes) == 0 {
		if len(lines) < height {
			lines = append(lines, "No process samples.")
		}
		return lines
	}
	offset := min(state.detailOffset, resourceDetailProcessMaxOffset(len(row.Processes), height-len(lines)))
	cpuStyle, memoryStyle := resourceMetricStyles()
	for index := offset; index < len(row.Processes) && len(lines) < height; index++ {
		process := row.Processes[index]
		lines = append(lines, resourceDetailProcessLine(fmt.Sprint(process.PID), resourceCPU(process.CPU), resourceRSS(process.RSS), width, cpuStyle, memoryStyle))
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

func resourceDetailProcessLine(pid, cpu, memory string, width int, cpuStyle, memoryStyle lipgloss.Style) string {
	cpuWidth, gap := 8, "  "
	if width < 28 {
		cpuWidth, gap = 6, " "
	}
	pidPadding := strings.Repeat(" ", max(0, 7-ansi.StringWidth(pid)))
	return pid + pidPadding + gap + cpuStyle.Render(fmt.Sprintf("%-*s", cpuWidth, cpu)) + gap + memoryStyle.Render(memory)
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
	processRows := 1
	if len(row.Processes) > 0 {
		processRows = 2
	}
	if row.State != "" || row.Reason != "" || row.Partial {
		status := strings.Trim(resourceState(time.Time{}, row.State, row.Reason, nil), " ·")
		if row.Partial {
			if status != "" {
				status += " · "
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
		if len(lines)+3 <= height {
			lines = append(lines, PanelTitleStyle.Render("Per-PID usage"))
		}
		pidLabel := lipgloss.NewStyle().Foreground(ColorDim).Render("PID")
		lines = append(lines, resourceDetailProcessLine(pidLabel, "CPU", "Memory", width, cpuStyle, memoryStyle))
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
		if at.After(start) && !at.After(end) && slices.ContainsFunc(row.History, func(point resource.Point) bool {
			return point.Start.Before(at) && point.End.After(start) && (point.CPU != nil || point.RSS != nil)
		}) {
			row.Events = append(slices.Clip(row.Events), resource.Event{At: at, Kind: "runtime_start"})
		}
		break
	}
	graph := resourceGraph(row, start, end, width-labelWidth)
	// Reserve the marker track and the tallest possible legend at this width.
	// In short terminals keep at least one plot row for each metric.
	eventKinds := []string{"┆ runtime start", "| start", "× stop", "◆ restart", "✚ multiple events"}
	eventRows := min(height-4, 1+len(wrapDetailValue(strings.Join(eventKinds, "  "), width)))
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
	// The two charts share a separator and a time caption.
	chartHeight := min(4, (height-eventRows-2)/2)
	caption := window.caption
	if !m.resources.paused {
		interval := resourceIntervals[m.resources.refresh].String()
		caption += " · Refresh every " + interval
		if lipgloss.Width(caption) > width {
			caption = window.caption + " · " + interval
		}
	}
	indent := min(labelWidth, width-lipgloss.Width(caption))
	lines := []string{strings.Repeat(" ", indent) + ContextBarStyle.Render(caption)}
	lines = append(lines, resourceMetricChart(graph.cpu, "CPU", "%", labelWidth, chartHeight, cpuStyle)...)
	lines = append(lines, "")
	lines = append(lines, resourceMetricChart(graph.rssMiB, "Memory", " MiB", labelWidth, chartHeight, memoryStyle)...)
	return append(lines, events...)
}

func resourceMetricChart(values []float64, name, unit string, labelWidth, height int, style lipgloss.Style) []string {
	// Keep a visible axis for series that are entirely missing or zero.
	peak := 0.2
	for _, value := range values {
		peak = max(peak, value)
	}
	lines := resourceBraillePlot(values, peak, height)
	for index, line := range lines {
		label := ""
		value := peak
		if index == 0 {
			label = name
		}
		if height > 1 {
			value *= float64(height-1-index) / float64(height-1)
		}
		scale := fmt.Sprintf("%.3g%s", value, unit)
		scaleWidth := labelWidth - 9
		if height == 1 && ansi.StringWidth(scale)+2 <= scaleWidth {
			scale = "0–" + scale
		}
		axis := fmt.Sprintf("%-6s %*s │", label, scaleWidth, scale)
		lines[index] = style.Render(axis + line)
	}
	return lines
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
