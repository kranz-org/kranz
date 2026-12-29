package ui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/kranz-org/kranz/internal/app"
	"github.com/kranz-org/kranz/internal/resource"
)

type resourceWindowTestAPI struct {
	app.API
	options  resource.Options
	snapshot resource.Snapshot
	err      error
}

func (a *resourceWindowTestAPI) ResourceUsage(_ context.Context, options resource.Options) (resource.Snapshot, error) {
	a.options = options
	snapshot := a.snapshot
	snapshot.AsOf = options.AsOf
	return snapshot, a.err
}

func TestResourceDetailCyclesHistoryWithoutChangingRefresh(t *testing.T) {
	m := newTestModel()
	api := &resourceWindowTestAPI{API: m.app}
	m.app = api
	m.mode, m.ready, m.width, m.height = ModeResources, true, 90, 30
	help := ansi.Strip(strings.Join(searchHelpLines(helpSections(), "history window", m.helpWidth()), "\n"))
	if !strings.Contains(strings.Join(strings.Fields(help), " "), "Cycle the resource history window (1m / 2m / 5m / 10m / 1h)") {
		t.Fatal("help should show the available resource history windows")
	}
	state := &m.resources
	state.group, state.sort, state.refresh = "service", "processes", 2
	state.loaded = true
	state.snapshot.Rows = []resource.Row{{Kind: "service", Service: "worker"}}
	defer m.closeResources()
	if cmd := m.handleResourceKeys(keyMessage("w")); cmd != nil || state.detailWindow != 0 {
		t.Fatal("history window should only be selectable in service detail")
	}
	checkQuery := func(cmd tea.Cmd, window time.Duration) resourceResultMsg {
		t.Helper()
		if cmd == nil {
			t.Fatal("expected a history query")
		}
		result := cmd().(resourceResultMsg)
		if result.err != nil || api.options.DetailWindow != window || !api.options.Detail || api.options.Window != 0 || api.options.Sort != "processes" {
			t.Fatalf("expected a %v detail window with live process order, got %+v (%v)", window, api.options, result.err)
		}
		if state.refresh != 2 {
			t.Fatal("changing the history window changed the refresh interval")
		}
		return result
	}
	checkQuery(m.handleResourceKeys(keyMessage("enter")), time.Minute)
	checkQuery(m.handleResourceKeys(keyMessage("W")), time.Hour)
	checkQuery(m.handleResourceKeys(keyMessage("w")), time.Minute)
	checkQuery(clickRenderedText(t, m, "[w] Window"), 2*time.Minute)
	for _, window := range []time.Duration{5 * time.Minute, 10 * time.Minute, time.Hour, time.Minute} {
		checkQuery(m.handleResourceKeys(keyMessage("w")), window)
	}
	checkQuery(m.handleResourceKeys(keyMessage("w")), 2*time.Minute)
	anchor := time.Unix(1000, 0)
	state.snapshot = resource.Snapshot{AsOf: anchor, Rows: []resource.Row{{CPU: new(12.0)}}}
	state.loaded = true
	older := anchor.Add(-3 * time.Minute)
	api.snapshot = resource.Snapshot{Rows: []resource.Row{{
		CPU:     new(50.0),
		History: []resource.Point{{Start: older.Add(-time.Second), End: older, CPU: new(50.0)}},
		Events:  []resource.Event{{At: older, Kind: "restart"}},
	}}}
	m.handleResourceKeys(tea.KeyMsg{Type: tea.KeySpace})
	result := checkQuery(clickRenderedText(t, m, "[w] Window"), 5*time.Minute)
	if !api.options.AsOf.Equal(anchor) {
		t.Fatal("paused history should be requested as of the frozen timestamp")
	}
	if cmd := m.handleResourceResult(result); cmd != nil || !state.paused || !state.snapshot.AsOf.Equal(anchor) {
		t.Fatal("loading paused history should leave the snapshot frozen and avoid scheduling a refresh")
	}
	if detail := ansi.Strip(m.View()); !strings.Contains(detail, "Last 5 minutes") ||
		!strings.Contains(detail, "60% │") || !strings.Contains(detail, "◆ restart") || !strings.Contains(detail, "CPU 12.0%") {
		t.Fatal("paused detail should show older samples and events alongside the frozen readings")
	}
	checkQuery(m.handleResourceKeys(tea.KeyMsg{Type: tea.KeySpace}), 5*time.Minute)
}

func TestResourceDetailUpdatesPIDsWhileOpen(t *testing.T) {
	m := newTestModel()
	api := &resourceWindowTestAPI{API: m.app}
	m.app = api
	m.mode, m.ready, m.width, m.height = ModeResources, true, 100, 22
	m.resources.group, m.resources.loaded = "service", true
	m.resources.snapshot.Rows = []resource.Row{{Kind: "service", Service: "worker"}}
	defer m.closeResources()

	setProcesses := func(child int) {
		end := time.Now()
		api.snapshot = resource.Snapshot{Rows: []resource.Row{{
			Service: "worker",
			State:   "running",
			History: []resource.Point{{Start: end.Add(-time.Second), End: end, CPU: new(12.0), RSS: new(uint64(2 << 20))}},
			Processes: []resource.Process{
				{PID: 7100, Root: true},
				{PID: child},
			},
		}}}
	}
	nextRefresh := func(query tea.Cmd) tea.Cmd {
		t.Helper()
		if query == nil {
			t.Fatal("expected a resource query")
		}
		result := query().(resourceResultMsg)
		// Make the next tick due without waiting for the configured interval.
		result.started = result.started.Add(-resourceIntervals[m.resources.refresh])
		_, tick := m.update(result)
		if tick == nil {
			t.Fatal("detail should keep polling after receiving a snapshot")
		}
		_, next := m.update(tick())
		return next
	}
	checkPIDs := func(present, absent string) {
		t.Helper()
		detail := ansi.Strip(m.View())
		if !strings.Contains(detail, "7100") || !strings.Contains(detail, present) || strings.Contains(detail, absent) {
			t.Fatalf("expected the root and child %s without child %s:\n%s", present, absent, detail)
		}
	}

	setProcesses(7200)
	query := nextRefresh(m.handleResourceKeys(keyMessage("enter")))
	checkPIDs("7200", "7300")
	setProcesses(7300)
	query = nextRefresh(query)
	checkPIDs("7300", "7200")

	api.snapshot.Rows = nil
	api.err = &resource.SelectorError{Code: "selector_not_found"}
	query = nextRefresh(query)
	if detail := ansi.Strip(m.View()); !strings.Contains(detail, "No matching service") ||
		strings.Contains(detail, "7100") || strings.Contains(detail, "7300") {
		t.Fatalf("a removed service left old PIDs in the detail:\n%s", detail)
	}

	api.err = nil
	setProcesses(7400)
	nextRefresh(query)
	checkPIDs("7400", "7300")
}

func TestResourceDetailHistoryWindowChangesChartRange(t *testing.T) {
	m := newTestModel()
	end := time.Unix(1000, 0)
	m.resources.snapshot.AsOf = end
	row := resource.Row{
		History: []resource.Point{{Start: end.Add(-91 * time.Second), End: end.Add(-90 * time.Second), CPU: new(80.0)}},
		Events:  []resource.Event{{At: end.Add(-90 * time.Second), Kind: "restart"}},
	}
	render := func() string { return ansi.Strip(strings.Join(m.resourceDetailHeader(row, 18, 80), "\n")) }
	if got := render(); !strings.Contains(got, "Last 1 minute") || strings.Contains(got, "90% │") || strings.Contains(got, "◆") {
		t.Fatalf("one-minute chart should exclude the older sample and event:\n%s", got)
	}
	m.resources.detailWindow = 1
	if got := render(); !strings.Contains(got, "Last 2 minutes") || !strings.Contains(got, "90% │") || !strings.Contains(got, "◆") {
		t.Fatalf("two-minute chart should include the older sample and event:\n%s", got)
	}
}

func TestResourcePauseRejectsInFlightResult(t *testing.T) {
	model := &Model{mode: ModeResources, keys: DefaultKeyMap()}
	state := &model.resources
	state.generation = 3
	state.loaded = true
	asOf := time.Unix(1000, 0)
	state.snapshot = resource.Snapshot{AsOf: asOf}
	cancelled := false
	state.cancel = func() { cancelled = true }
	model.handleResourceKeys(tea.KeyMsg{Type: tea.KeySpace})
	if !state.paused || !cancelled {
		t.Fatal("pausing did not cancel the in-flight read")
	}
	newer := resource.Snapshot{AsOf: asOf.Add(time.Second)}
	if command := model.handleResourceResult(resourceResultMsg{generation: 3, snapshot: newer}); command != nil {
		t.Fatal("stale result scheduled another refresh")
	}
	if !state.snapshot.AsOf.Equal(asOf) {
		t.Fatal("the snapshot changed while paused")
	}
	if command := model.handleResourceKeys(tea.KeyMsg{Type: tea.KeySpace}); command == nil || state.paused {
		t.Fatal("resuming did not schedule a new read")
	}
	model.closeResources()
}

func TestResourceSelectionClampsAfterRowsDisappear(t *testing.T) {
	state := resourceView{snapshot: resource.Snapshot{Rows: make([]resource.Row, 3)}}
	state.selectRow(2)
	state.snapshot.Rows = state.snapshot.Rows[:1]
	state.selectRow(state.cursor)
	if state.cursor != 0 {
		t.Fatal("cursor must stay within the remaining rows")
	}
	state.snapshot.Rows = nil
	state.selectRow(state.cursor)
	if state.cursor != 0 {
		t.Fatal("empty table should reset the cursor")
	}
}

func TestResourceHeaderSortFollowsVisibleColumnOrder(t *testing.T) {
	m := newTestModel()
	m.mode, m.width, m.height = ModeResources, 36, 16
	s := &m.resources
	s.group, s.loaded = "service", true
	s.snapshot.Rows = []resource.Row{{Service: "sample-worker"}}
	defer m.closeResources()

	m.handleResourceKeys(keyMessage("up"))
	if !s.sortHeader || m.resourceSortColumn(m.resourceViewport().width) != "cpu" {
		t.Fatal("Up at the first row should focus the current sort heading")
	}
	m.handleResourceKeys(tea.KeyMsg{Type: tea.KeyLeft})
	if s.sortColumn != "service" {
		t.Fatal("Left should focus the visible name column")
	}
	for range 4 {
		m.handleResourceKeys(tea.KeyMsg{Type: tea.KeyRight})
	}
	columns := m.resourceTableColumns(m.resourceViewport().width)
	if want := columns[len(columns)-1].key; s.sortColumn != want || s.sortField() != "cpu" {
		t.Fatalf("focused sort = %q, applied sort = %q, want focus on %q without applying it", s.sortColumn, s.sortField(), want)
	}
	if cmd := m.handleResourceKeys(keyMessage("down")); cmd != nil || s.sortHeader || m.mode != ModeResources || s.sortField() != "cpu" {
		t.Fatal("Down should cancel header focus and preserve the resource table and sort")
	}

	m.handleResourceKeys(keyMessage("up"))
	m.handleResourceKeys(tea.KeyMsg{Type: tea.KeyRight})
	if cmd := m.handleResourceKeys(keyMessage("enter")); cmd != nil || !s.sortHeader || s.sortField() != "cpu" {
		t.Fatal("Enter should leave the focused column and applied sort alone")
	}
	if cmd := m.handleResourceKeys(keyMessage("d")); cmd == nil || !s.sortHeader || s.sortField() != "rss" || s.sortAscending() {
		t.Fatal("d should apply Memory descending and keep header focus")
	}
	if cmd := m.handleResourceKeys(keyMessage("a")); cmd == nil || !s.sortHeader || s.sortField() != "rss" || !s.sortAscending() {
		t.Fatal("a should apply Memory ascending and keep header focus")
	}
	if cmd := m.handleResourceKeys(keyMessage("a")); cmd != nil || !s.sortAscending() {
		t.Fatal("applying the same sort should leave the order and active read alone")
	}
}

func TestResourceViewportOnlyScrollsAfterSelectionLeavesVisibleRows(t *testing.T) {
	m := newTestModel()
	m.mode, m.width, m.height, m.ready = ModeResources, 80, 18, true
	s := &m.resources
	s.group = "service"
	rows := make([]resource.Row, 40)
	for i := range rows {
		rows[i] = resource.Row{Service: "sample-worker", State: "running"}
	}
	deliver := func(rows []resource.Row) {
		m.handleResourceResult(resourceResultMsg{generation: s.generation, session: m.sessionGeneration, snapshot: resource.Snapshot{Rows: rows}})
	}
	deliver(rows)
	defer m.closeResources()

	layout := m.resourceLayout()
	capacity := m.resourceTableCapacity(layout.bodyHeight)
	if capacity < 2 || capacity >= len(rows) {
		t.Fatal("test needs a scrollable table with at least two visible rows")
	}
	m.selectResourceRow(capacity - 1)
	if s.cursor != capacity-1 || s.viewportStart != 0 {
		t.Fatal("selecting the last visible row moved the viewport")
	}
	m.handleResourceKeys(keyMessage("down"))
	if s.cursor != capacity || s.viewportStart != 1 {
		t.Fatal("moving below the viewport should scroll by one row")
	}
	m.handleResourceKeys(keyMessage("up"))
	deliver(rows)
	if s.cursor != capacity-1 || s.viewportStart != 1 {
		t.Fatal("moving inside the viewport and refreshing should preserve the scroll position")
	}

	m.handleResourceMouse(tea.MouseMsg{X: layout.left, Y: layout.top + len(layout.header) + m.resourceTableFirstRow(layout.bodyHeight), Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	if s.cursor != 1 || s.viewportStart != 1 {
		t.Fatal("clicking the first visible row should select it at the scrolled position")
	}
	if cmd := m.handleResourceKeys(keyMessage("enter")); cmd == nil || s.service == "" {
		t.Fatal("Enter should open the selected scrolled row")
	}
	m.handleResourceKeys(keyMessage("esc"))
	deliver(rows)
	if s.cursor != 1 || s.viewportStart != 1 {
		t.Fatal("returning from a drill-down should restore the cursor and viewport")
	}
	deliver(rows[:1])
	if s.cursor != 0 || s.viewportStart != 0 {
		t.Fatal("when rows disappear, the scroll position should stay inside the table")
	}
}

func TestResourceActiveFilterKeepsSnapshotAndDrillsVisibleRow(t *testing.T) {
	m := newTestModel()
	m.mode, m.width, m.height, m.ready = ModeResources, 100, 24, true
	s := &m.resources
	s.group = "service"
	rows := []resource.Row{
		{Service: "sample-idle", State: "stopped"},
		{Service: "sample-worker", State: "running"},
		{Service: "sample-unknown", State: "unavailable"},
	}
	m.handleResourceResult(resourceResultMsg{generation: s.generation, session: m.sessionGeneration, snapshot: resource.Snapshot{Rows: rows}})
	s.selectRow(2)
	defer m.closeResources()

	generation := s.generation
	if cmd := m.handleResourceKeys(keyMessage("f")); cmd != nil || !s.activeOnly || s.generation != generation {
		t.Fatal("the active filter should apply without starting a read")
	}
	visible := s.resourceRows()
	if len(visible) != 2 || visible[0].Service != "sample-worker" || visible[1].Service != "sample-unknown" || s.cursor != 1 {
		t.Fatal("the active filter should hide stopped services and clamp the selection")
	}
	if len(s.snapshot.Rows) != 3 || s.snapshot.Rows[2].Service != "sample-idle" {
		t.Fatal("the active filter changed the captured resource data")
	}
	m.handleResourceKeys(keyMessage("f"))
	if s.activeOnly || len(s.resourceRows()) != 3 {
		t.Fatal("disabling the filter should restore the complete snapshot")
	}
	m.handleResourceKeys(keyMessage("f"))
	clickRenderedText(t, m, "sample-worker")
	if cmd := m.handleResourceKeys(keyMessage("enter")); cmd == nil || s.service != "sample-worker" {
		t.Fatal("drill should use the selected visible service")
	}
}

func TestResourceGraphShowsUnknownAndRestart(t *testing.T) {
	start := time.Unix(1000, 0)
	cpu, halfCPU, idle, rss := 15.0, 7.5, 0.0, uint64(1<<20)
	row := resource.Row{
		History: []resource.Point{
			{Start: start, End: start.Add(time.Second), CPU: &cpu},
			{Start: start.Add(time.Second), End: start.Add(1500 * time.Millisecond), CPU: &halfCPU},
			{Start: start.Add(2500 * time.Millisecond), End: start.Add(3 * time.Second), RSS: &rss},
			{Start: start.Add(3 * time.Second), End: start.Add(3500 * time.Millisecond), CPU: &idle},
		},
		Events: []resource.Event{
			{At: start.Add(time.Second), Kind: "restart"},
		},
	}
	graph := resourceGraph(row, start, start.Add(4*time.Second), 4)
	cpuPlot := strings.Join(resourceBraillePlot(graph.cpu, cpu, 3), "\n")
	memoryPlot := strings.Join(resourceBraillePlot(graph.rssMiB, 1, 3), "\n")
	if cpuPlot != "⣿   \n⣿⡆  \n⣿⡇ ⡀" || memoryPlot != "  ⢸ \n  ⢸ \n  ⢸ " || graph.events != " ◆  " || !graph.hasEvents {
		t.Fatalf("unexpected graph: %+v", graph)
	}
}

func TestResourcesNarrowFrameKeepsSelectedRow(t *testing.T) {
	model := &Model{mode: ModeResources, width: 32, height: 11, ready: true}
	state := &model.resources
	state.group = "service"
	state.loaded = true
	for _, name := range []string{"queue", "web", "workers", "scheduler", "gateway", "cache"} {
		state.snapshot.Rows = append(state.snapshot.Rows, resource.Row{Service: name})
	}
	state.selectRow(5)
	frame := strings.Split(ansi.Strip(model.View()), "\n")
	if len(frame) != model.height {
		t.Fatalf("rendered %d lines for a %d-line terminal", len(frame), model.height)
	}
	for _, line := range frame {
		if ansi.StringWidth(line) != model.width {
			t.Fatalf("rendered line with width %d for a %d-column terminal", ansi.StringWidth(line), model.width)
		}
	}
	if !strings.Contains(strings.Join(frame, "\n"), "cache") {
		t.Fatal("selected row is outside the narrow viewport")
	}
}

func TestResourceRankingIncludesSystemProcessInTotal(t *testing.T) {
	m := newTestModel()
	m.openResources()
	defer m.closeResources()
	active, system := 3.0, 5.0
	m.handleResourceResult(resourceResultMsg{generation: m.resources.generation, session: m.sessionGeneration,
		snapshot: resource.Snapshot{
			Rows:       []resource.Row{{Service: "queue", CPU: &active}},
			Supervisor: &resource.Row{Kind: "supervisor", CPU: &system},
		},
	})
	rows := m.resources.resourceRows()
	if len(rows) != 2 || rows[0].Kind != "supervisor" || rows[1].Service != "queue" {
		t.Fatal("system process should participate in the CPU ranking")
	}
	total := m.resources.resourceTotal()
	if total.CPU == nil || *total.CPU != 8 || total.RSS != nil || !total.Partial {
		t.Fatal("subtotal should preserve measured values and indicate missing metrics")
	}
}

func TestResourceSupervisorDetailsOpenAndReturnToServiceList(t *testing.T) {
	m := newTestModel()
	m.mode, m.width, m.height, m.ready = ModeResources, 120, 40, true
	api := &resourceWindowTestAPI{API: m.app}
	m.app = api
	defer m.closeResources()
	state := &m.resources
	state.group, state.loaded, state.cursor = "service", true, 1
	state.snapshot.Rows = []resource.Row{
		{Kind: "service", Service: "Supervisor"},
		{Kind: "supervisor", Service: "Supervisor"},
	}

	open := clickRenderedText(t, m, "[Enter] Details")
	if open == nil || !state.supervisor || state.service != "" {
		t.Fatal("opening the supervisor row should select its own process")
	}
	result := open().(resourceResultMsg)
	if result.err != nil || !api.options.Supervisor || !api.options.Detail || api.options.Service != "" {
		t.Fatalf("expected a supervisor detail query, got %+v (%v)", api.options, result.err)
	}
	at := result.snapshot.AsOf.Add(-time.Second)
	result.snapshot.Supervisor = &resource.Row{
		Kind: "supervisor", Processes: []resource.Process{{PID: 6100}},
		History: []resource.Point{{Start: at.Add(-time.Second), End: at, CPU: new(12.0)}},
	}
	m.handleResourceResult(result)
	frame := ansi.Strip(m.renderResources())
	for _, content := range []string{"/ Supervisor", "Last 1 minute", "Per-PID usage", "6100", "[Esc] Services"} {
		if !strings.Contains(frame, content) {
			t.Fatalf("supervisor detail is missing %q", content)
		}
	}

	back := clickRenderedText(t, m, "[Esc] Services")
	if back == nil || state.showDetail() || state.cursor != 1 {
		t.Fatal("back should restore the selected row in the service table")
	}
	backResult := back().(resourceResultMsg)
	if backResult.err != nil || api.options.Supervisor || api.options.Detail || api.options.Service != "" {
		t.Fatalf("expected an unfiltered service list query, got %+v", api.options)
	}

	state.runtime, state.loaded = "sample-runtime", true
	state.snapshot.Rows = []resource.Row{{Kind: "supervisor", Service: "Supervisor"}}
	state.cursor = 0
	if cmd := m.handleResourceKeys(keyMessage("enter")); cmd == nil || !state.supervisor || state.runtime != "sample-runtime" {
		t.Fatal("opening supervisor detail should retain the selected runtime")
	}
}

func TestResourceModalShortcutAndMouse(t *testing.T) {
	model := newTestModel()
	model.width, model.height, model.ready = 120, 28, true
	_, command := model.handleKeyMsg(tea.KeyMsg{Type: tea.KeyCtrlP})
	if model.mode != ModeResources || command == nil {
		t.Fatal("Ctrl+P did not open Resources")
	}
	model.resources.group = "service"
	model.resources.loaded = true
	model.resources.snapshot.Rows = []resource.Row{{Service: "sample-first"}, {Service: "sample-second"}}
	view := ansi.Strip(model.View())
	if !strings.Contains(view, "KRANZ") || !strings.Contains(view, "Resources") {
		t.Fatal("Resources did not render over the dashboard")
	}
	clickRenderedText(t, model, "sample-second")
	if model.resources.cursor != 1 {
		t.Fatal("a row click did not account for the modal position")
	}
	model.handleKeyMsg(tea.KeyMsg{Type: tea.KeyCtrlP})
	if model.mode != ModeNormal {
		t.Fatal("Ctrl+P did not dismiss Resources")
	}
}

func TestFocusedServiceResourceShortcutClosesDirectly(t *testing.T) {
	m := newTestModel()
	defer m.Shutdown()
	m.ready, m.width, m.height = true, 120, 30
	m.focused = 1
	focused := m.FocusedService()
	api := &resourceWindowTestAPI{API: m.app, snapshot: resource.Snapshot{
		Rows: []resource.Row{{Service: focused.Name, Processes: []resource.Process{{PID: 7100}}}},
	}}
	m.app = api
	for _, shortcut := range []string{"P", "З"} {
		_, open := m.handleKeyMsg(keyMessage(shortcut))
		if open == nil || m.mode != ModeResources || m.resources.service != focused.Name ||
			m.resources.runtime != "" || len(m.resources.parents) != 0 {
			t.Fatalf("%s should open the focused service in the current runtime directly", shortcut)
		}
		m.handleResourceResult(open().(resourceResultMsg))
		if api.options.Service != focused.Name || !api.options.Detail {
			t.Fatalf("shortcut requested the wrong resources: %+v", api.options)
		}
		if view := ansi.Strip(m.View()); !strings.Contains(view, "7100") ||
			!strings.Contains(view, "[Esc] Close") || strings.Contains(view, "[Esc] Services") {
			t.Fatal("direct detail should show process data and a Close shortcut")
		}
		if shortcut == "P" {
			m.handleKeyMsg(keyMessage("esc"))
		} else {
			clickRenderedText(t, m, "[Esc] Close")
		}
		if m.mode != ModeNormal || m.FocusedService() != focused {
			t.Fatal("closing direct detail should return to the same service on the dashboard")
		}
	}
	m.focused = -1
	if _, open := m.handleKeyMsg(keyMessage("P")); open != nil || m.mode != ModeNormal {
		t.Fatal("shortcut should leave the dashboard open when there is no focused service")
	}
}

func TestResourceOverviewNavigation(t *testing.T) {
	m := newTestModel()
	m.openResources()
	defer m.closeResources()
	s := &m.resources
	if s.all || s.runtime != "" || s.group != "service" {
		t.Fatal("expected services of the attached supervisor on entry")
	}
	s.cursor, s.viewportStart = 4, 2
	m.handleResourceKeys(keyMessage("l"))
	if !s.all || s.group != "runtime" {
		t.Fatal("expected supervisor overview on Back")
	}
	if cmd := m.handleResourceKeys(keyMessage("l")); cmd == nil || s.group != "service" || s.runtime != "" || s.cursor != 4 || s.viewportStart != 2 {
		t.Fatal("repeating Back should restore the attached supervisor's service list and viewport")
	}
	m.handleResourceKeys(keyMessage("l"))
	s.snapshot.Rows = []resource.Row{{Runtime: "garden", Kind: "runtime_total"}}
	m.drillResource()
	if s.all || s.runtime != "garden" || s.group != "service" {
		t.Fatal("expected services of selected supervisor")
	}
	rows := []resource.Row{{Service: "idle", State: "stopped"}, {Service: "worker", State: "running"}, {Service: "api", State: "running"}}
	m.handleResourceResult(resourceResultMsg{generation: s.generation, session: m.sessionGeneration, snapshot: resource.Snapshot{Rows: rows}})
	if s.snapshot.Rows[0].Service != "worker" || s.snapshot.Rows[1].Service != "api" || s.snapshot.Rows[2].Service != "idle" {
		t.Fatal("expected stopped services last, preserving metric order")
	}
	m.handleResourceKeys(tea.KeyMsg{Type: tea.KeySpace})
	m.handleResourceKeys(keyMessage("enter"))
	if s.paused || s.service != "worker" || s.runtime != "garden" {
		t.Fatal("expected selected service details")
	}
	m.handleResourceKeys(tea.KeyMsg{Type: tea.KeyEsc})
	if m.mode != ModeResources || s.service != "" || s.runtime != "garden" {
		t.Fatal("Escape should restore the service list")
	}
	m.handleResourceKeys(keyMessage("l"))
	if !s.all || s.group != "runtime" || len(s.parents) != 0 {
		t.Fatal("back should restore fleet overview")
	}
	if cmd := m.handleResourceKeys(keyMessage("l")); cmd == nil || s.group != "service" || s.runtime != "garden" {
		t.Fatal("repeating Back should restore the last supervisor's service list")
	}
}

func TestResourceServiceRefreshKeepsHighlightedRank(t *testing.T) {
	m := newTestModel()
	m.openResources()
	defer m.closeResources()
	s := &m.resources
	s.group, s.all, s.runtime = "service", false, "garden"
	rows := []resource.Row{{Service: "first"}, {Service: "second"}, {Service: "third"}}
	deliver := func(rows []resource.Row) {
		m.handleResourceResult(resourceResultMsg{session: m.sessionGeneration, generation: s.generation, snapshot: resource.Snapshot{Rows: rows}})
	}
	deliver(rows)
	m.handleResourceKeys(keyMessage("down"))
	deliver([]resource.Row{rows[1], rows[2], rows[0]})
	if s.cursor != 1 {
		t.Fatal("live update moved the highlight")
	}
	if strings.Contains(ansi.Strip(strings.Join(m.resourceTable(8, 70), "\n")), "›") {
		t.Fatal("service rows should have no disclosure arrow")
	}
	m.handleResourceKeys(keyMessage("enter"))
	if s.service != "third" {
		t.Fatal("Enter should open the service currently at the highlighted rank")
	}
}

func TestResourceEscapeClosesFromEveryLevel(t *testing.T) {
	for _, level := range []string{"current", "header", "supervisors"} {
		t.Run(level, func(t *testing.T) {
			m := newTestModel()
			m.openResources()
			switch level {
			case "header":
				m.resources.sortHeader = true
			case "supervisors":
				m.handleResourceKeys(keyMessage("l"))
			}
			m.handleResourceKeys(tea.KeyMsg{Type: tea.KeyEsc})
			if m.mode != ModeNormal || m.resources.cancel != nil {
				t.Fatal("Esc should close Resources and cancel pending reads")
			}
		})
	}
}

func TestShiftRSelectsPreviousResourceRefreshWithoutRestarting(t *testing.T) {
	m := newTestModel()
	m.mode = ModeResources
	t.Cleanup(m.closeResources)
	m.resources.refresh = 0
	_, cmd := m.handleKeyMsg(keyMessage("R"))
	if cmd == nil || resourceIntervals[m.resources.refresh] != 10*time.Second || len(m.operations) != 0 {
		t.Fatal("Shift+R should wrap to the previous interval inside Resources")
	}
	m.resources.paused = true
	_, cmd = m.handleKeyMsg(keyMessage("R"))
	if cmd != nil || resourceIntervals[m.resources.refresh] != 10*time.Second {
		t.Fatal("Shift+R should leave a paused view unchanged")
	}
}

func TestResourceExternalFilterIsIndependentOfActivity(t *testing.T) {
	m := newTestModel()
	m.width, m.height, m.ready = 120, 30, true
	m.openResources()
	defer m.closeResources()
	s := &m.resources
	rows := []resource.Row{
		{Kind: "service", Service: "cache", State: "running", External: true, Partial: true},
		{Kind: "service", Service: "worker", State: "running", Reason: "Waiting for CPU baseline", Partial: true},
		{Kind: "service", Service: "api", State: "stopped"},
		{Kind: "service", Service: "queue", State: "stopped", Reason: "External service", Partial: true},
	}
	m.handleResourceResult(resourceResultMsg{generation: s.generation, session: m.sessionGeneration, snapshot: resource.Snapshot{Rows: rows}})
	check := func(names string, hidden int) {
		t.Helper()
		var got []string
		for _, row := range s.resourceRows() {
			got = append(got, row.Service)
		}
		if strings.Join(got, ",") != names || s.externalCount() != hidden {
			t.Fatalf("visible %v, external %d, expected %q and %d", got, s.externalCount(), names, hidden)
		}
	}
	check("worker", 1)
	if !strings.Contains(ansi.Strip(m.renderResources()), "1 external hidden") {
		t.Fatal("missing filter hint")
	}
	m.handleResourceKeys(tea.KeyMsg{Type: tea.KeySpace})
	generation := s.generation
	clickRenderedText(t, m, "[e] Show external")
	check("cache,worker", 1)
	if s.cursor != 1 || !strings.Contains(ansi.Strip(m.renderResources()), "[ext] cache") {
		t.Fatal("lost local selection or external label")
	}
	m.handleResourceKeys(keyMessage("f"))
	check("cache,worker,api,queue", 2)
	s.selectRow(3)
	clickRenderedText(t, m, "[e] Local only")
	check("worker,api", 2)
	if !s.paused || s.generation != generation || len(s.snapshot.Rows) != 4 || s.cursor != 1 {
		t.Fatal("filters changed snapshot or selection while frozen")
	}
	if cmd := m.handleResourceKeys(keyMessage("enter")); cmd == nil || s.service != "api" {
		t.Fatal("opened a hidden service")
	}
}

func TestResourceExternalFilterTotalAndDetail(t *testing.T) {
	m := newTestModel()
	m.width, m.height, m.ready = 100, 25, true
	m.openResources()
	defer m.closeResources()
	s := &m.resources
	external := resource.Row{Kind: "service", Service: "cache", External: true, Partial: true, State: "running", History: []resource.Point{{}}}
	m.handleResourceResult(resourceResultMsg{generation: s.generation, session: m.sessionGeneration, snapshot: resource.Snapshot{
		Rows:       []resource.Row{external},
		Supervisor: &resource.Row{Kind: "supervisor", State: "running", CPU: new(1.0), RSS: new(uint64(8)), ProcessCount: new(1)},
	}})
	if len(s.resourceRows()) != 1 || s.resourceTotal().Partial {
		t.Fatal("hidden external service degraded the local total")
	}
	m.handleResourceKeys(keyMessage("e"))
	if len(s.resourceRows()) != 2 || !s.resourceTotal().Partial {
		t.Fatal("missing data must not be presented as zero")
	}
	s.service = "cache"
	m.handleResourceResult(resourceResultMsg{generation: s.generation, session: m.sessionGeneration, snapshot: resource.Snapshot{Rows: []resource.Row{external}}})
	text := ansi.Strip(m.renderResources())
	if !strings.Contains(text, "External service") || !strings.Contains(text, "CPU and memory are only sampled") || strings.Contains(text, "[e]") {
		t.Fatalf("unexpected external details: %s", text)
	}
}

func TestResourceExternalOnlyAcrossSupervisors(t *testing.T) {
	m := newTestModel()
	m.width, m.height, m.ready = 80, 22, true
	m.openResourceView(resourceLocation{group: "service", all: true}, nil)
	defer m.closeResources()
	s := &m.resources
	m.handleResourceResult(resourceResultMsg{generation: s.generation, session: m.sessionGeneration, snapshot: resource.Snapshot{Rows: []resource.Row{
		{Kind: "service", Service: "cache", Runtime: "shop", External: true, State: "running"},
	}}})
	if len(s.resourceRows()) != 0 || !strings.Contains(ansi.Strip(m.renderResources()), "[e] Show external") {
		t.Fatal("no way to show hidden services")
	}
	m.handleResourceKeys(keyMessage("e"))
	if cmd := m.handleResourceKeys(keyMessage("enter")); cmd == nil || s.service != "cache" || s.runtime != "shop" {
		t.Fatal("cross-supervisor drill failed")
	}
}
