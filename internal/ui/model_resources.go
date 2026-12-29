package ui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/kranz-org/kranz/internal/resource"
	kranzruntime "github.com/kranz-org/kranz/internal/runtime"
)

var resourceIntervals = []time.Duration{time.Second, 2 * time.Second, 5 * time.Second, 10 * time.Second}
var resourceSortColumns = []string{"cpu", "environment", "rss", "processes", "runtime", "service", "state"}

var resourceDetailWindows = [...]struct {
	duration time.Duration
	caption  string
}{
	{resource.DefaultDetailWindow, "Last 1 minute"},
	{2 * time.Minute, "Last 2 minutes"},
	{5 * time.Minute, "Last 5 minutes"},
	{10 * time.Minute, "Last 10 minutes"},
	{time.Hour, "Last 1 hour"},
}

type resourceLocation struct {
	showExternal  bool
	hostsView     bool
	host          string
	all           bool
	group         string
	runtime       string
	service       string
	supervisor    bool
	cursor        int
	viewportStart int
}

func (location resourceLocation) showDetail() bool {
	return location.supervisor || location.service != ""
}

type resourceView struct {
	resourceLocation
	parents             []resourceLocation
	previousServiceList *resourceLocation
	snapshot            resource.Snapshot
	total               *resource.Row
	paused              bool
	loaded              bool
	failed              bool
	sortHeader          bool
	sortColumn          string
	activeOnly          bool
	hostRows            []resource.Row
	localRows           []resource.Row
	localTotal          *resource.Row
	refresh             int
	detailWindow        int
	sort                string
	ascending           bool
	detailOffset        int
	generation          uint64
	cancel              context.CancelFunc
}

func resourceDetailRow(snapshot *resource.Snapshot, supervisor bool) *resource.Row {
	if supervisor {
		return snapshot.Supervisor
	}
	if len(snapshot.Rows) == 0 {
		return nil
	}
	return &snapshot.Rows[0]
}

type resourceRefreshMsg struct{ generation, session uint64 }

type resourceResultMsg struct {
	generation, session uint64
	started             time.Time
	snapshot            resource.Snapshot
	err                 error
	historyOnly         bool
}

func (m *Model) openResources() tea.Cmd {
	return m.openResourceView(resourceLocation{group: "service"}, []resourceLocation{{all: true, group: "runtime"}})
}

func (m *Model) openResourceView(location resourceLocation, parents []resourceLocation) tea.Cmd {
	state := &m.resources
	state.cancelRead()
	m.resources = resourceView{
		resourceLocation: location,
		parents:          parents,
		activeOnly:       true,
		generation:       state.generation + 1,
	}
	m.mode = ModeResources
	return m.queryResources(true)
}

func (state *resourceView) cancelRead() {
	if state.cancel != nil {
		state.cancel()
		state.cancel = nil
	}
}

func (m *Model) closeResources() {
	m.resources.cancelRead()
	m.resources.generation++
	m.mode = ModeNormal
}

func (m *Model) resourceMessageCurrent(generation, session uint64, paused bool) bool {
	return m.mode == ModeResources && !m.exiting && m.resources.paused == paused &&
		generation == m.resources.generation && session == m.sessionGeneration
}

func (m *Model) queryResources(clear bool) tea.Cmd {
	state := &m.resources
	state.cancelRead()
	state.generation++
	if clear {
		state.failed = false
		state.snapshot = resource.Snapshot{}
		state.localRows, state.localTotal = nil, nil
		state.hostRows = nil
		state.total = nil
		state.loaded = false
	}
	generation, session := state.generation, m.sessionGeneration
	options := resource.Options{
		All: state.all, Runtime: state.runtime, Group: state.group, Service: state.service, Supervisor: state.supervisor,
		Sort: state.querySortField(), Order: "desc", Detail: state.showDetail(),
	}
	historyOnly := state.paused && options.Detail
	if options.Detail {
		options.DetailWindow = resourceDetailWindows[state.detailWindow].duration
		options.ProcessIdentity = true
	}
	if historyOnly {
		options.AsOf = state.snapshot.AsOf
	}
	if state.sortAscending() {
		options.Order = "asc"
	}
	current, registry := m.app, m.registry
	parent, cancel := context.WithCancel(context.Background())
	state.cancel = cancel
	return func() tea.Msg {
		defer cancel()
		started := time.Now()
		ctx, timeout := context.WithTimeout(parent, runtimeSwitchTimeout)
		defer timeout()
		snapshot, err := kranzruntime.QueryResources(ctx, registry, current, options)
		return resourceResultMsg{
			generation: generation, session: session, started: started,
			snapshot: snapshot, err: err, historyOnly: historyOnly,
		}
	}
}

func (m *Model) handleResourceResult(msg resourceResultMsg) tea.Cmd {
	if !m.resourceMessageCurrent(msg.generation, msg.session, msg.historyOnly) {
		return nil
	}
	state := &m.resources
	state.cancelRead()
	if msg.historyOnly {
		if msg.err == nil && msg.snapshot.AsOf.Equal(state.snapshot.AsOf) {
			current := resourceDetailRow(&state.snapshot, state.supervisor)
			result := resourceDetailRow(&msg.snapshot, state.supervisor)
			if current != nil && result != nil {
				current.History, current.Events = result.History, result.Events
				current.GraphResolutionMS = result.GraphResolutionMS
			}
		}
		return nil
	}
	var selector *resource.SelectorError
	missingService := state.service != "" && errors.As(msg.err, &selector) && selector.Code == "selector_not_found"
	state.failed = msg.err != nil && !missingService
	if !state.failed {
		state.snapshot = msg.snapshot
		state.total = nil
		if supervisor := state.snapshot.Supervisor; supervisor != nil && state.group == "service" && !state.showDetail() && !state.all {
			system := *supervisor
			system.Service = "Supervisor"
			order := "desc"
			if state.sortAscending() {
				order = "asc"
			}
			// Include the system process in the same ranking as service processes.
			state.snapshot.Rows = append(slices.Clip(state.snapshot.Rows), system)
			resource.SortRows(state.snapshot.Rows, state.querySortField(), order)
			state.total = sumResourceRows(state.snapshot.Rows)
		}
		if state.group == "service" {
			if state.sortField() == "environment" {
				direction := 1
				if !state.sortAscending() {
					direction = -1
				}
				slices.SortStableFunc(state.snapshot.Rows, func(a, b resource.Row) int {
					return direction * strings.Compare(state.snapshot.Environment(a), state.snapshot.Environment(b))
				})
			}
			// Keep the requested metric ordering within each section.
			slices.SortStableFunc(state.snapshot.Rows, func(a, b resource.Row) int {
				switch {
				case a.State == "stopped" && b.State != "stopped":
					return 1
				case b.State == "stopped" && a.State != "stopped":
					return -1
				default:
					return 0
				}
			})
		}
		// Plain SSH commands are a filter, not an observed remote machine.
		// Keep this group out of the supervisor's snapshot and API.
		if state.singleRuntime() && len(state.snapshot.Hosts) > 0 && slices.ContainsFunc(state.snapshot.Rows, isSSHCommand) {
			state.snapshot.Hosts = append(slices.Clip(state.snapshot.Hosts), resource.HostUsage{Name: "ssh"})
		}
		state.prepareLocalRows()
		state.prepareHostRows()
		state.loaded = true
		m.selectResourceRow(state.cursor)
	}
	delay := max(0, resourceIntervals[state.refresh]-time.Since(msg.started))
	return tea.Tick(delay, func(time.Time) tea.Msg {
		return resourceRefreshMsg{msg.generation, msg.session}
	})
}

// A live ranking keeps the cursor on the same table row as values change.
func (state *resourceView) selectRow(index int) {
	state.cursor = max(0, min(index, len(state.resourceRows())-1))
}

func (m *Model) selectResourceRow(index int) {
	m.resources.selectRow(index)
	m.clampResourceTableViewport()
}

func (m *Model) clampResourceTableViewport() {
	state := &m.resources
	if state.loaded && !state.showDetail() {
		capacity := m.resourceTableCapacity(m.resourceLayout().bodyHeight)
		state.viewportStart = state.resourceTableStart(capacity)
	}
}

func (state *resourceView) resourceTableStart(capacity int) int {
	count := len(state.resourceRows())
	if capacity <= 0 {
		return min(state.viewportStart, max(0, count-1))
	}
	start := min(state.viewportStart, max(0, count-capacity))
	if state.cursor < start {
		return state.cursor
	}
	if state.cursor >= start+capacity {
		return state.cursor - capacity + 1
	}
	return start
}

// Older supervisors only sent the reason. Missing metrics alone can also
// mean that a local process is warming up or its latest sample failed.
func isExternalResource(row resource.Row) bool {
	return row.External || row.Reason == "External service"
}

// Build the alternate ranking once per refresh. Both filters can then be
// changed while frozen, without another query or mutating the captured rows.
func (state *resourceView) prepareLocalRows() {
	nonLocal := func(row resource.Row) bool { return isExternalResource(row) || isSSHCommand(row) }
	state.localRows, state.localTotal = nil, nil
	if !state.canFilterResources() || !slices.ContainsFunc(state.snapshot.Rows, nonLocal) {
		return
	}
	state.localRows = slices.DeleteFunc(slices.Clone(state.snapshot.Rows), nonLocal)
	if state.total != nil {
		state.localTotal = sumResourceRows(state.localRows)
	}
}

func (state *resourceView) externalCount() int {
	if state.localRows == nil || !state.canFilterResources() || state.hostsView {
		return 0
	}
	return len(state.activeRows(state.snapshot.Rows)) - len(state.activeRows(state.localRows))
}

func (state *resourceView) resourceRows() []resource.Row {
	rows := state.snapshot.Rows
	if state.host != "" && state.host != "local" && state.canFilterResources() {
		return state.activeRows(state.hostRows)
	}
	if state.canFilterResources() && !state.showExternal && state.localRows != nil {
		rows = state.localRows
	}
	return state.activeRows(rows)
}

func (state *resourceView) activeRows(rows []resource.Row) []resource.Row {
	if !state.activeOnly || !state.canFilterResources() {
		return rows
	}
	// Service results place stopped rows at the end without changing either section's order.
	firstStopped := slices.IndexFunc(rows, func(row resource.Row) bool {
		return row.State == "stopped"
	})
	if firstStopped >= 0 {
		return rows[:firstStopped]
	}
	return rows
}

// resourceTotal includes hidden stopped services as well as the supervisor.
func (state *resourceView) resourceTotal() *resource.Row {
	if state.all || !state.canFilterResources() || len(state.snapshot.Hosts) > 0 {
		return nil
	}
	if !state.showExternal && state.localRows != nil {
		return state.localTotal
	}
	return state.total
}

func sumResourceRows(rows []resource.Row) *resource.Row {
	total := resource.Row{Kind: "total"}
	for _, row := range rows {
		total.Partial = total.Partial || row.Partial || row.CPU == nil || row.RSS == nil || row.ProcessCount == nil
		total.CPU = addResourceMetric(total.CPU, row.CPU)
		total.RSS = addResourceMetric(total.RSS, row.RSS)
		total.ProcessCount = addResourceMetric(total.ProcessCount, row.ProcessCount)
	}
	return &total
}

func addResourceMetric[T float64 | uint64 | int](sum, value *T) *T {
	if value == nil {
		return sum
	}
	if sum == nil {
		sum = new(T)
	}
	*sum += *value
	return sum
}

func (state *resourceView) canFilterResources() bool {
	return state.group == "service" && !state.showDetail()
}

func (state *resourceView) resetLocation(location resourceLocation) {
	state.paused = false
	state.resourceLocation = location
	state.detailOffset = 0
	state.sortHeader = false
}

func (state *resourceView) canReturnToServiceList() bool {
	return state.group == "runtime" && state.previousServiceList != nil
}

func (m *Model) drillResource() tea.Cmd {
	state := &m.resources
	rows := state.resourceRows()
	if state.showDetail() || len(rows) == 0 {
		return nil
	}
	row := rows[state.cursor]
	if !resourceRowCanOpen(state.group, row) {
		return nil
	}
	state.parents = append(state.parents, state.resourceLocation)
	next := resourceLocation{group: "service", runtime: state.runtime, supervisor: row.Kind == "supervisor"}
	if !next.supervisor {
		next.service = row.Service
	}
	if state.all {
		next.runtime = row.Runtime
	}
	state.resetLocation(next)
	return m.queryResources(true)
}

func (m *Model) scrollResources(step int) {
	state := &m.resources
	if !state.showDetail() {
		if state.loaded {
			m.selectResourceRow(state.cursor + step)
		}
		return
	}
	limit := m.resourceDetailMaxOffset()
	state.detailOffset = min(max(0, min(state.detailOffset, limit)+step), limit)
}

func (m *Model) resourcePageStep() int {
	if !m.resources.showDetail() {
		return max(1, m.resourceTableCapacity(m.resourceLayout().bodyHeight))
	}
	return max(1, m.resourceViewport().height-10)
}

func (m *Model) handleResourceKeys(msg tea.KeyMsg) tea.Cmd {
	state := &m.resources
	backFromDetail := msg.String() == "esc" && state.showDetail() && len(state.parents) > 0
	if (msg.String() == "esc" && !backFromDetail) || key.Matches(msg, m.keys.Resources) {
		m.closeResources()
		return nil
	}
	if backFromDetail || msg.String() == "l" {
		if state.canReturnToServiceList() {
			state.parents = append(state.parents, state.resourceLocation)
			state.resetLocation(*state.previousServiceList)
			return m.queryResources(true)
		}
		if len(state.parents) == 0 {
			return nil
		}
		parent := state.parents[len(state.parents)-1]
		if parent.group == "runtime" && state.group == "service" && !state.showDetail() {
			previous := state.resourceLocation
			state.previousServiceList = &previous
		}
		state.parents = state.parents[:len(state.parents)-1]
		state.resetLocation(parent)
		return m.queryResources(true)
	}
	if !state.showDetail() {
		if second, ok := modalTabKey(msg.String(), state.secondTab()); ok {
			return m.selectResourceTab(second)
		}
		if msg.String() == "[" || msg.String() == "]" {
			if state.singleRuntime() && len(state.snapshot.Hosts) > 1 {
				step := 1
				if msg.String() == "[" {
					step = -1
				}
				m.moveResourceHost(step)
			}
			return nil
		}
		if state.hostsView {
			switch {
			case key.Matches(msg, m.keys.Up), msg.String() == "pgup":
				m.moveResourceHost(-1)
				return nil
			case key.Matches(msg, m.keys.Down), msg.String() == "pgdown":
				m.moveResourceHost(1)
				return nil
			case msg.String() == "home":
				m.pickResourceHost(0)
				return nil
			case msg.String() == "end":
				m.pickResourceHost(len(state.snapshot.Hosts) - 1)
				return nil
			case key.Matches(msg, m.keys.Open):
				m.pickResourceHost(state.hostIndex())
				return m.selectResourceTab(false)
			case msg.String() == "f", msg.String() == "e":
				return nil
			}
		}
	}
	if state.sortHeader {
		switch {
		case key.Matches(msg, m.keys.Down):
			state.sortHeader = false
			return nil
		case key.Matches(msg, m.keys.Left):
			m.moveResourceSortColumn(-1)
			return nil
		case key.Matches(msg, m.keys.Right):
			m.moveResourceSortColumn(1)
			return nil
		case msg.String() == "a", msg.String() == "d":
			return m.applyResourceSort(m.resourceSortColumn(m.resourceViewport().width), msg.String() == "a")
		case key.Matches(msg, m.keys.Up), key.Matches(msg, m.keys.Open):
			return nil
		}
	}
	switch {
	case msg.String() == "q":
		m.closeResources()
	case msg.String() == " ":
		state.sortHeader = false
		state.paused = !state.paused
		if !state.paused {
			return m.queryResources(false)
		}
		state.cancelRead()
		state.generation++
	case key.Matches(msg, m.keys.Up):
		if state.cursor != 0 || !m.focusResourceSortHeader() {
			m.scrollResources(-1)
		}
	case key.Matches(msg, m.keys.Down):
		m.scrollResources(1)
	case msg.String() == "pgup":
		m.scrollResources(-m.resourcePageStep())
	case msg.String() == "pgdown":
		m.scrollResources(m.resourcePageStep())
	case msg.String() == "home":
		m.scrollResources(-state.cursor - state.detailOffset)
	case msg.String() == "end":
		m.scrollResources(len(state.snapshot.Rows) + m.resourceDetailMaxOffset())
	case msg.String() == "e" && state.canFilterResources() && (state.externalCount() > 0 || state.showExternal || (state.host != "" && state.host != "local")):
		rows := state.resourceRows()
		index := state.cursor
		wasExternalHost := state.host != "" && state.host != "local"
		state.host = ""
		state.hostRows = nil
		if wasExternalHost {
			state.showExternal = true
		} else {
			state.showExternal = !state.showExternal
		}
		if index < len(rows) {
			selected := rows[index]
			if next := slices.IndexFunc(state.resourceRows(), func(row resource.Row) bool {
				return row.Kind == selected.Kind && row.Runtime == selected.Runtime && row.Service == selected.Service
			}); next >= 0 {
				index = next
			}
		}
		m.selectResourceRow(index)
	case msg.String() == "f" && state.canFilterResources():
		state.activeOnly = !state.activeOnly
		if state.loaded {
			m.selectResourceRow(state.cursor)
		}
	case key.Matches(msg, m.keys.Open):
		return m.drillResource()
	case key.Matches(msg, m.keys.ResourceWindowPrevious) && state.showDetail():
		state.detailWindow = (state.detailWindow + len(resourceDetailWindows) - 1) % len(resourceDetailWindows)
		if !state.paused || !state.snapshot.AsOf.IsZero() {
			return m.queryResources(false)
		}
	case msg.String() == "w" && state.showDetail():
		state.detailWindow = (state.detailWindow + 1) % len(resourceDetailWindows)
		if !state.paused || !state.snapshot.AsOf.IsZero() {
			return m.queryResources(false)
		}
	case state.paused:
		return nil
	case key.Matches(msg, m.keys.ResourceRefreshPrevious):
		state.refresh = (state.refresh + len(resourceIntervals) - 1) % len(resourceIntervals)
		return m.queryResources(false)
	case msg.String() == "r":
		state.refresh = (state.refresh + 1) % len(resourceIntervals)
		return m.queryResources(false)
	}
	return nil
}

func (m *Model) handleResourceMouse(msg tea.MouseMsg) tea.Cmd {
	layout := m.resourceLayout()
	x, y := msg.X-layout.left, msg.Y-layout.top
	if x < 0 || y < 0 || x >= layout.width || y >= layout.height {
		return nil
	}
	state := &m.resources
	switch msg.Button {
	case tea.MouseButtonWheelUp, tea.MouseButtonWheelDown:
		if state.hostsView {
			step := 1
			if msg.Button == tea.MouseButtonWheelUp {
				step = -1
			}
			m.moveResourceHost(step)
			return nil
		}
		step := 3
		if msg.Button == tea.MouseButtonWheelUp {
			step = -step
		}
		state.sortHeader = false
		m.scrollResources(step)
	case tea.MouseButtonLeft:
		if msg.Action != tea.MouseActionPress {
			return nil
		}
		if y < len(layout.header) && !state.showDetail() {
			for _, tab := range state.resourceTabs() {
				if renderedTextHit(layout.header[y], x, 0, tab.label) {
					return m.handleResourceKeys(keyMessage(tab.key))
				}
			}
			return nil
		}
		footerRow := y - len(layout.header) - layout.bodyHeight
		if footerRow >= 0 && footerRow < len(layout.footer) {
			for _, binding := range layout.footerKeys {
				if binding.key != "" && renderedTextHit(layout.footer[footerRow], x, 0, binding.label) {
					key := keyMessage(binding.key)
					if binding.key == " " {
						key.Type = tea.KeySpace
					}
					return m.handleResourceKeys(key)
				}
			}
		}
		if !state.loaded || state.showDetail() || layout.bodyHeight == 0 {
			return nil
		}
		tableRow := y - len(layout.header)
		if state.hostsView {
			_, start, n := m.resourceHostsTable(layout.width, layout.bodyHeight)
			tableRow -= environmentHeaderRows(layout.width, layout.bodyHeight) - 1
			if tableRow >= 1 && tableRow <= n {
				m.pickResourceHost(start + tableRow - 1)
			}
			return nil
		}
		if tableRow == 0 && !state.paused {
			start := 0
			for _, column := range m.resourceTableColumns(layout.width) {
				if x >= start && x < start+column.width {
					return m.sortResourceColumn(column.key)
				}
				start += column.width + 1
			}
		}
		start, end := m.resourceTableRange(layout.bodyHeight)
		index := start + tableRow - m.resourceTableFirstRow(layout.bodyHeight)
		if index >= start && index < end {
			state.sortHeader = false
			m.selectResourceRow(index)
			if state.group == "runtime" && x == 0 {
				return m.drillResource()
			}
		}
	}
	return nil
}

func (state *resourceView) sortColumns() []string {
	return slices.DeleteFunc(slices.Clone(resourceSortColumns), func(column string) bool {
		switch column {
		case "environment":
			return !state.showExternal || !state.canFilterResources()
		case "service", "state":
			return state.group == "runtime"
		case "runtime":
			return state.group != "runtime" && !state.all
		}
		return false
	})
}

func (state *resourceView) sortField() string {
	columns := state.sortColumns()
	if slices.Contains(columns, state.sort) {
		return state.sort
	}
	return columns[0]
}

// Environment is a display label computed from each supervisor's hosts.
func (state *resourceView) querySortField() string {
	if field := state.sortField(); field != "environment" {
		return field
	}
	return "service"
}

func (state *resourceView) sortAscending() bool {
	field := state.sortField()
	if state.sort != field {
		return resourceSortDefaultsAscending(field)
	}
	return state.ascending
}

func (m *Model) focusResourceSortHeader() bool {
	state := &m.resources
	if !state.loaded || state.paused || state.showDetail() {
		return false
	}
	layout := m.resourceLayout()
	if layout.bodyHeight == 0 || layout.width <= 0 {
		return false
	}
	state.sortColumn = state.sortField()
	state.sortColumn = m.resourceSortColumn(layout.width)
	state.sortHeader = true
	return true
}

func (m *Model) resourceSortColumn(width int) string {
	if width <= 0 {
		return ""
	}
	columns := m.resourceTableColumns(width)
	return columns[m.resourceSortColumnIndex(columns)].key
}

func (m *Model) resourceSortColumnIndex(columns []resourceTableColumn) int {
	state := &m.resources
	if index := slices.IndexFunc(columns, func(column resourceTableColumn) bool { return column.key == state.sortColumn }); index >= 0 {
		return index
	}
	field := state.sortField()
	return max(0, slices.IndexFunc(columns, func(column resourceTableColumn) bool { return column.key == field }))
}

func (m *Model) moveResourceSortColumn(step int) {
	columns := m.resourceTableColumns(m.resourceViewport().width)
	index := m.resourceSortColumnIndex(columns)
	m.resources.sortColumn = columns[min(max(0, index+step), len(columns)-1)].key
}

func resourceSortDefaultsAscending(field string) bool {
	return field == "runtime" || field == "service" || field == "state" || field == "environment"
}

func (m *Model) sortResourceColumn(field string) tea.Cmd {
	state := &m.resources
	state.sortHeader = false
	ascending := resourceSortDefaultsAscending(field)
	if state.sortField() == field {
		ascending = !state.sortAscending()
	}
	return m.applyResourceSort(field, ascending)
}

func (m *Model) applyResourceSort(field string, ascending bool) tea.Cmd {
	state := &m.resources
	if field == "" || state.paused || state.sortField() == field && state.sortAscending() == ascending {
		return nil
	}
	state.sort, state.ascending = field, ascending
	return m.queryResources(false)
}
