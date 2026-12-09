package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/kranz-org/kranz/internal/resource"
)

func TestResourceModalHeaderClickSortsAndReverses(t *testing.T) {
	model := newTestModel()
	model.mode, model.ready = ModeResources, true
	model.width, model.height = 120, 28
	state := &model.resources
	state.group, state.loaded = "runtime", true
	state.snapshot.Rows = []resource.Row{{Runtime: "sample-blue", CPU: new(2.5), RSS: new(uint64(10 << 20))}, {Runtime: "sample-green"}}
	defer model.closeResources()

	layout := model.resourceLayout()
	frame := strings.Split(ansi.Strip(model.View()), "\n")
	title := strings.Index(frame[layout.top], "Resources")
	if !layout.modal || layout.left <= 0 || layout.top <= 0 || title < 0 ||
		lipgloss.Width(frame[layout.top][:title]) != layout.left {
		t.Fatal("expected Resources inside a padded overlay over the dashboard")
	}

	heading := len(layout.header) + layout.top
	table := model.resourceTable(layout.bodyHeight, layout.width)
	header, firstRow := ansi.Strip(table[0]), ansi.Strip(table[model.resourceTableFirstRow(layout.bodyHeight)])
	for _, metric := range [][2]string{{"CPU", "2.5%"}, {"Memory", "10.0 MiB"}} {
		labelAt, valueAt := strings.Index(header, metric[0]), strings.Index(firstRow, metric[1])
		if labelAt < 0 || valueAt < 0 || ansi.StringWidth(header[:labelAt]) != ansi.StringWidth(firstRow[:valueAt]) {
			t.Errorf("%s heading and value should share a left edge", metric[0])
		}
	}
	clickResourceTextOnRow(t, model, heading, "Memory")
	if state.sortField() != "rss" || state.ascending {
		t.Fatal("Memory click did not select descending RSS sort")
	}
	clickResourceTextOnRow(t, model, heading, "Memory ↓")
	if !state.ascending {
		t.Fatal("second RSS click did not reverse the direction")
	}
	frame = strings.Split(ansi.Strip(model.View()), "\n")
	if !strings.Contains(frame[heading], "Memory ↑") {
		t.Fatal("Memory column heading did not show the new direction")
	}
	clickResourceTextOnRow(t, model, heading, "Supervisor")
	if state.sortField() != "runtime" || !state.ascending {
		t.Fatal("supervisor heading did not sort by name in ascending order")
	}
}

func TestResourceModalMouseDrillAndBack(t *testing.T) {
	model := newTestModel()
	model.width, model.height, model.ready = 120, 28, true
	model.openResources()
	defer model.closeResources()
	state := &model.resources
	if clickRenderedText(t, model, "[l] Supervisors") == nil || !state.all || state.group != "runtime" {
		t.Fatal("clicking Supervisors from current services did not open the supervisor list")
	}
	if clickRenderedText(t, model, "[Tab] All services") == nil || !state.all || state.group != "service" {
		t.Fatal("clicking All services did not open the cross-supervisor table")
	}
	if clickRenderedText(t, model, "[Tab] Supervisors") == nil || !state.all || state.group != "runtime" {
		t.Fatal("clicking Supervisors did not restore the overview")
	}
	state.loaded = true
	state.sort, state.ascending = "runtime", true
	state.snapshot.Rows = []resource.Row{{Runtime: "sample-blue"}, {Runtime: "sample-green"}}

	layout := model.resourceLayout()
	secondRow := layout.top + len(layout.header) + model.resourceTableFirstRow(layout.bodyHeight) + 1
	clickResourceTextOnRow(t, model, secondRow, "sample-green")
	if state.group != "runtime" || state.cursor != 1 {
		t.Fatal("clicking a row label should select the runtime")
	}
	if clickResourceTextOnRow(t, model, secondRow, "› sample-green") == nil ||
		state.group != "service" || state.runtime != "sample-green" {
		t.Fatal("clicking Services did not open its services")
	}
	if state.sortField() != "cpu" || state.sortAscending() {
		t.Fatal("the services table should fall back to descending CPU sort")
	}

	state.loaded = true
	state.snapshot.Rows = []resource.Row{{Service: "sample-worker"}}
	if clickRenderedText(t, model, "[Enter] Details") == nil || state.service != "sample-worker" {
		t.Fatal("clicking Details did not drill into the selected service")
	}
	if detail := ansi.Strip(model.View()); strings.Contains(detail, "[l] Services") || strings.Contains(detail, "[Esc] Close") {
		t.Fatal("service details should use only Esc to return to the services")
	}
	state.loaded = true
	state.snapshot.Rows = []resource.Row{{Service: "sample-worker"}}
	clickRenderedText(t, model, "[r] Refresh")
	if detail := ansi.Strip(model.View()); !strings.Contains(detail, "Last 1 minute · Refresh every 2s") ||
		strings.Contains(detail, "[r] Refresh every") {
		t.Fatal("clicking Refresh should update the chart caption")
	}
	clickRenderedText(t, model, "[w] Window")
	if !strings.Contains(ansi.Strip(model.View()), "Last 2 minutes · Refresh every 2s") {
		t.Fatal("clicking Window should update the chart period")
	}
	if clickRenderedText(t, model, "[Esc] Services") == nil || state.service != "" || state.group != "service" {
		t.Fatal("clicking Services did not return to the service table")
	}
	if clickRenderedText(t, model, "[l] Supervisors") == nil || state.group != "runtime" || state.cursor != 1 {
		t.Fatal("clicking Supervisors did not return to the selected runtime")
	}
	if state.sortField() != "runtime" || !state.sortAscending() {
		t.Fatal("going back should restore ascending supervisor sort")
	}
	state.loaded = true
	state.snapshot.Rows = []resource.Row{{Runtime: "sample-blue"}, {Runtime: "sample-green"}}
	footer := model.resourceLayout().footer
	if len(footer) != 3 || footer[0] != "" || !strings.Contains(ansi.Strip(footer[1]), "[l] Back to services") {
		t.Fatalf("expected navigation and refresh controls on two footer rows, got %q", footer)
	}
	model.handleResourceKeys(keyMessage("home"))
	if state.cursor != 0 {
		t.Fatal("expected a different supervisor to be selected")
	}
	if clickRenderedText(t, model, "[l] Back to services") == nil || state.group != "service" || state.runtime != "sample-green" {
		t.Fatal("clicking Back to services should restore the previous supervisor regardless of selection")
	}
	clickRenderedText(t, model, "[Esc] Close")
	if model.mode != ModeNormal {
		t.Fatal("clicking Close did not return to the dashboard")
	}
}

func TestResourceModalMouseFooterOnNarrowTerminal(t *testing.T) {
	model := newTestModel()
	model.mode, model.ready = ModeResources, true
	model.width, model.height = 42, 11
	state := &model.resources
	state.group, state.loaded = "runtime", true
	defer model.closeResources()

	if clickRenderedText(t, model, "[r] Refresh · 1s") == nil || resourceIntervals[state.refresh] != 2*time.Second {
		t.Fatal("clicking Refresh did not advance to the two-second interval")
	}
	clickRenderedText(t, model, "[Space] Freeze rows")
	if !state.paused {
		t.Fatal("clicking Pause did not freeze the view")
	}
	if clickRenderedText(t, model, "[Space] Resume") == nil || state.paused {
		t.Fatal("clicking Resume did not schedule a resource read")
	}
}

func TestResourceTableFooterGroupsShortcutsWhenWrapped(t *testing.T) {
	model := newTestModel()
	state := &model.resources
	state.all, state.loaded = true, true
	state.snapshot.Rows = []resource.Row{{Runtime: "sample-runtime", Service: "sample-worker"}}

	const freeze = "[Space] Freeze rows"
	const refresh = "[r] Refresh · 1s"
	const close = "[Esc] Close"
	for _, test := range []struct {
		group      string
		navigation string
		controls   string
	}{
		{"runtime", "[Enter] Services  [Tab] All services", freeze + "  " + refresh + "  " + close},
		{"service", "[Enter] Details  [Tab] Supervisors", freeze + "  [f] Active only  " + refresh + "  " + close},
	} {
		t.Run(test.group, func(t *testing.T) {
			state.group = test.group
			joined := test.navigation + "  " + test.controls
			for _, width := range []int{lipgloss.Width(joined), lipgloss.Width(joined) - 1} {
				want := joined
				if width < lipgloss.Width(joined) {
					want = test.navigation + "\n" + test.controls
				}
				lines, _ := model.resourceFooter(width, 3)
				if got := strings.TrimSpace(ansi.Strip(strings.Join(lines, "\n"))); got != want {
					t.Fatalf("footer at width %d = %q, want %q", width, got, want)
				}
			}
		})
	}
}

func TestResourceTableFooterCompactsWhenHeightIsLimited(t *testing.T) {
	model := newTestModel()
	state := &model.resources
	state.group, state.loaded = "runtime", true
	state.snapshot.Rows = []resource.Row{{Runtime: "sample-runtime"}}

	const want = "[Enter] Services  [Space] Freeze rows\n[r] Refresh · 1s  [Esc] Close"
	lines, _ := model.resourceFooter(42, 2)
	if got := ansi.Strip(strings.Join(lines, "\n")); got != want {
		t.Fatalf("footer = %q, want %q", got, want)
	}
	lines, _ = model.resourceFooter(42, 1)
	const short = "[Enter] Services  [Esc] Close"
	if got := ansi.Strip(strings.Join(lines, "\n")); got != short {
		t.Fatalf("one-row footer = %q, want %q", got, short)
	}
	state.sortHeader = true
	lines, _ = model.resourceFooter(42, 2)
	const sort = "[←/→] Column  [↓] Rows\n[a] Ascending  [d] Descending  [Esc] Close"
	if got := ansi.Strip(strings.Join(lines, "\n")); got != sort {
		t.Fatalf("sort footer = %q, want %q", got, sort)
	}
}

func TestResourceDetailFooterFitsOneRowWhenWideEnough(t *testing.T) {
	model := newTestModel()
	model.resources.service = "sample-worker"
	model.resources.parents = []resourceLocation{{group: "service"}}
	const back = "[Esc] Services"
	const controls = "[Space] Pause  [w] Window  [r] Refresh"
	const joined = controls + "  " + back
	for _, test := range []struct {
		name  string
		width int
		want  string
	}{
		{"wide", len(joined), joined},
		{"narrow", len(joined) - 1, controls + "\n" + back},
	} {
		t.Run(test.name, func(t *testing.T) {
			lines, _ := model.resourceFooter(test.width, 3)
			if got := strings.TrimSpace(ansi.Strip(strings.Join(lines, "\n"))); got != test.want {
				t.Fatalf("footer = %q, want %q", got, test.want)
			}
		})
	}
}

func TestResourceModalShowsOnlyLiveMetrics(t *testing.T) {
	model := newTestModel()
	model.width, model.height, model.ready = 120, 28, true
	model.openResources()
	defer model.closeResources()
	state := &model.resources
	state.loaded = true
	state.snapshot.Rows = []resource.Row{{Service: "sample-worker"}}
	state.snapshot.Rows = []resource.Row{{Runtime: "sample-blue"}}
	liveView := ansi.Strip(model.View())
	if !strings.Contains(liveView, "CPU ↓") || !strings.Contains(liveView, "Memory") || !strings.Contains(liveView, "PIDs") {
		t.Fatal("the current CPU, RSS, and process count should be visible")
	}
	if strings.Contains(liveView, "[w] Period") || strings.Contains(liveView, "Avg CPU") || strings.Contains(liveView, "Peak RSS") {
		t.Fatal("the live table should omit period selection and historical metrics")
	}
	for _, shortcut := range []string{"w", "[", "]"} {
		_, command := model.handleKeyMsg(keyMessage(shortcut))
		if command != nil || ansi.Strip(model.View()) != liveView {
			t.Fatalf("former period shortcut %q changed the live view", shortcut)
		}
	}

	state.group, state.runtime, state.service = "service", "sample-blue", "sample-worker"
	asOf := time.Unix(1000, 0)
	cpu := 10.0
	state.snapshot = resource.Snapshot{AsOf: asOf, Rows: []resource.Row{{History: []resource.Point{{
		Start: asOf.Add(-2 * time.Second), End: asOf.Add(-time.Second), CPU: &cpu,
	}}}}}
	detail := ansi.Strip(model.View())
	if !strings.Contains(detail, "Last 1 minute") || !strings.Contains(detail, "CPU") {
		t.Fatal("live service details should retain the recent CPU trend")
	}
}

func TestResourceModalSortHeaderAppliesFieldAndOrder(t *testing.T) {
	model := newTestModel()
	model.width, model.height, model.ready = 120, 28, true
	model.openResources()
	defer model.closeResources()
	state := &model.resources
	state.loaded = true

	if strings.Contains(ansi.Strip(model.View()), "[s] Sort") {
		t.Fatal("sorting should be available through the header without a footer action")
	}
	model.handleKeyMsg(keyMessage("up"))
	model.handleKeyMsg(keyMessage("right"))
	if !state.sortHeader || state.sortColumn != "rss" || state.sortField() != "cpu" {
		t.Fatal("moving header focus should preserve the current sort")
	}
	clickRenderedText(t, model, "[↓] Rows")
	if state.sortHeader || state.sortField() != "cpu" {
		t.Fatal("leaving the header should preserve the current sort")
	}

	model.handleKeyMsg(keyMessage("up"))
	model.handleKeyMsg(keyMessage("right"))
	if cmd := model.handleResourceKeys(keyMessage("enter")); cmd != nil || state.sortField() != "cpu" {
		t.Fatal("Enter should leave sort order unchanged while the header has focus")
	}
	if clickRenderedText(t, model, "[d] Descending") == nil || !state.sortHeader || state.sortField() != "rss" || state.ascending {
		t.Fatal("descending should apply RSS sort and leave focus in the header")
	}
	if clickRenderedText(t, model, "[a] Ascending") == nil || !state.sortHeader || state.sortField() != "rss" || !state.ascending {
		t.Fatal("ascending should apply RSS sort and leave focus in the header")
	}
}

func clickResourceTextOnRow(t *testing.T, model *Model, row int, label string) tea.Cmd {
	t.Helper()
	frame := strings.Split(ansi.Strip(model.View()), "\n")
	if row < 0 || row >= len(frame) {
		t.Fatal("resource row is outside the terminal frame")
	}
	index := strings.Index(frame[row], label)
	if index < 0 {
		t.Fatalf("control %q is missing from the resource row", label)
	}
	_, command := model.handleMouseMsg(tea.MouseMsg{
		X: lipgloss.Width(frame[row][:index]), Y: row, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft,
	})
	return command
}

func TestResourceSortKeepsRowPositionAndModalOrigin(t *testing.T) {
	m := newTestModel()
	m.width, m.height, m.ready = 100, 30, true
	m.openResources()
	defer m.closeResources()
	s := &m.resources
	s.all, s.group, s.parents = true, "runtime", nil
	s.loaded = true
	a := resource.Row{Runtime: "sample-a"}
	b := resource.Row{Runtime: "sample-b"}
	c := resource.Row{Runtime: "sample-c"}
	s.snapshot.Rows = []resource.Row{a, b, c}
	s.selectRow(1)
	viewport := m.resourceViewport()
	if !m.focusResourceSortHeader() {
		t.Fatal("could not focus the sort header")
	}
	if m.resourceViewport() != viewport {
		t.Fatal("focusing the sort header moved the modal")
	}
	m.handleKeyMsg(keyMessage("right"))
	if m.resourceViewport() != viewport {
		t.Fatal("choosing a column moved the modal")
	}
	clickRenderedText(t, m, "[d] Descending")
	for _, rows := range [][]resource.Row{{b, c, a}, {c, a, b}} {
		m.handleResourceResult(resourceResultMsg{generation: s.generation, session: m.sessionGeneration, snapshot: resource.Snapshot{Rows: rows}})
		if s.cursor != 1 {
			t.Fatal("the highlight moved after sorting or refreshing the table")
		}
	}
	s.selectRow(1)
	m.handleResourceResult(resourceResultMsg{generation: s.generation, session: m.sessionGeneration, snapshot: resource.Snapshot{Rows: []resource.Row{b, c, a}}})
	if s.cursor != 1 {
		t.Fatal("refresh moved the highlight after an explicit selection")
	}
	m.handleKeyMsg(keyMessage("down"))
	layout := m.resourceLayout()
	frame := strings.Split(ansi.Strip(m.View()), "\n")
	for _, item := range []struct {
		y     int
		label string
	}{
		{layout.top, "Resources"}, {layout.top + len(layout.header), "Supervisor"}, {layout.top + len(layout.header) + m.resourceTableFirstRow(layout.bodyHeight), "› sample-b"},
		{layout.top + layout.height - len(layout.footer) + 1, "[Enter] Services"},
	} {
		if !strings.HasPrefix(ansi.Cut(frame[item.y], layout.left, layout.left+layout.width), item.label) {
			t.Fatalf("%q did not start at the content edge", item.label)
		}
	}
}

func TestResourceTableIncludesSupervisorAndTotalsWithActiveFilter(t *testing.T) {
	m := newTestModel()
	m.width, m.height, m.ready = 120, 28, true
	m.openResources()
	defer m.closeResources()
	s := &m.resources
	cpu := 2.5
	m.handleResourceResult(resourceResultMsg{generation: s.generation, session: m.sessionGeneration, snapshot: resource.Snapshot{
		Rows:       []resource.Row{{Service: "sample-worker", State: "stopped"}},
		Supervisor: &resource.Row{Kind: "supervisor", State: "measured", CPU: &cpu},
	}})
	table := func() []string {
		layout := m.resourceLayout()
		lines := m.resourceTable(layout.bodyHeight, layout.width)
		for index := range lines {
			lines[index] = ansi.Strip(lines[index])
		}
		return lines
	}
	lines := table()
	if len(lines) != 4 || !strings.HasPrefix(lines[0], "Service") || !strings.HasPrefix(lines[1], "[system] Supervisor") ||
		!strings.HasPrefix(lines[2], "─") || !strings.Contains(lines[3], "Total") || !strings.Contains(lines[3], "2.5%") {
		t.Fatalf("expected the heading, supervisor and total with the default active filter, got %q", lines)
	}
	m.handleKeyMsg(keyMessage("f"))
	lines = table()
	if len(lines) != 5 || !strings.HasPrefix(lines[1], "[system] Supervisor") || !strings.HasPrefix(lines[2], "sample-worker") ||
		!strings.HasPrefix(lines[3], "─") || !strings.Contains(lines[4], "Total") || !strings.Contains(lines[4], "2.5%") {
		t.Fatalf("expected all services with a separate total, got %q", lines)
	}
	m.handleKeyMsg(keyMessage("f"))
	lines = table()
	if len(lines) != 4 || !strings.HasPrefix(lines[0], "Service") || !strings.HasPrefix(lines[1], "[system] Supervisor") ||
		!strings.HasPrefix(lines[2], "─") || !strings.Contains(lines[3], "Total") || !strings.Contains(lines[3], "2.5%") {
		t.Fatalf("expected the heading, supervisor and total after reapplying the active filter, got %q", lines)
	}
}

func TestResourceTableKeepsViewportWhenHeaderTakesFocus(t *testing.T) {
	m := newTestModel()
	m.width, m.height, m.ready = 42, 17, true
	m.openResources()
	defer m.closeResources()
	s := &m.resources
	s.loaded = true
	for i := 0; i < 20; i++ {
		s.snapshot.Rows = append(s.snapshot.Rows, resource.Row{Service: fmt.Sprintf("worker-%02d", i)})
	}
	layout := m.resourceLayout()
	start, end := m.resourceTableRange(layout.bodyHeight)
	if start != 0 || end <= start || end >= len(s.snapshot.Rows) {
		t.Fatalf("expected scrollable rows, got %d:%d", start, end)
	}
	rows := ansi.Strip(strings.Join(m.resourceTable(layout.bodyHeight, layout.width), "\n"))
	if !strings.Contains(rows, "\n↓ ") || strings.Contains(rows, "\n↑ ") {
		t.Fatal("the top of the viewport should show only a down marker")
	}
	m.handleResourceKeys(keyMessage("up"))
	focused := m.resourceLayout()
	if !s.sortHeader || focused.bodyHeight != layout.bodyHeight {
		t.Fatal("focusing the sort header changed table height")
	}
	focusStart, focusEnd := m.resourceTableRange(focused.bodyHeight)
	if focusStart != start || focusEnd != end {
		t.Fatal("focusing the sort header changed visible rows")
	}
	m.handleResourceKeys(keyMessage("down"))
	m.handleResourceKeys(keyMessage("end"))
	rows = ansi.Strip(strings.Join(m.resourceTable(layout.bodyHeight, layout.width), "\n"))
	if !strings.Contains(rows, "\n↑ ") || strings.Contains(rows, "\n↓ ") {
		t.Fatal("the bottom of the viewport should show only an up marker")
	}
	compact := ansi.Strip(m.resourceTable(3, layout.width)[0])
	if !strings.Contains(compact, "↑18") || strings.Contains(compact, "↓18") {
		t.Fatalf("expected compact scroll indicator in the header, got %q", compact)
	}
}

func TestResourcePauseTimeSharesStatusLineAtEachLevel(t *testing.T) {
	m := newTestModel()
	m.width, m.height = 120, 28
	s := &m.resources
	s.paused, s.loaded = true, true
	s.snapshot = resource.Snapshot{
		AsOf:    time.Unix(1000, 0),
		Sources: []resource.Source{{Runtime: "sample-blue", State: "unavailable", Reason: "Sampling delayed"}},
	}
	stamp := s.snapshot.AsOf.Local().Format("15:04:05")
	for _, loc := range []resourceLocation{{group: "runtime", all: true}, {group: "service"}, {group: "service", service: "sample-worker"}} {
		s.resourceLocation = loc
		header := ansi.Strip(strings.Join(m.resourceLayout().header, "\n"))
		if !strings.Contains(header, "\nPaused at "+stamp+"\nSources · sample-blue (unavailable · Sampling delayed)\n") ||
			strings.Contains(header, "Supervisor + services") {
			t.Fatalf("expected timestamp, source warning and a gap below status, got %q", header)
		}
	}
}

func TestSupervisorModalFitsRows(t *testing.T) {
	m := newTestModel()
	m.width, m.height, m.ready = 120, 40, true
	m.resources.group, m.resources.all, m.resources.loaded = "service", true, true
	serviceWidth := m.resourceViewport().width
	m.resources.group = "runtime"
	viewport := m.resourceViewport()
	if !viewport.modal || viewport.width >= serviceWidth || viewport.width+ModalStyle.GetHorizontalFrameSize() != 68 {
		t.Fatalf("expected a narrower supervisor modal, got %d columns versus %d", viewport.width, serviceWidth)
	}
	if columns := m.resourceTableColumns(viewport.width); len(columns) != 4 {
		t.Fatalf("expected supervisor name and all three metric columns, got %v", columns)
	}
	for _, count := range []int{1, 2, 80} {
		m.resources.snapshot.Rows = make([]resource.Row, count)
		layout := m.resourceLayout()
		table := m.resourceTable(layout.bodyHeight, layout.width)
		if count <= 2 {
			if len(table) != count+3 || layout.bodyHeight != len(table) || table[1] != "" || table[len(table)-1] != "" {
				t.Fatalf("%d supervisors should have one blank row above and below the entries", count)
			}
			continue
		}
		if layout.height != m.resourceViewport().height {
			t.Fatal("long list should use the full available modal height")
		}
		if table[1] != "" || !strings.Contains(ansi.Strip(table[len(table)-1]), "↓ ") {
			t.Fatal("the top of the list should indicate hidden rows below")
		}
		m.selectResourceRow(count / 2)
		table = m.resourceTable(layout.bodyHeight, layout.width)
		if !strings.Contains(ansi.Strip(table[1]), "↑ ") || !strings.Contains(ansi.Strip(table[len(table)-1]), "↓ ") {
			t.Fatal("the middle of the list should indicate hidden rows in both directions")
		}
		m.selectResourceRow(count - 1)
		table = m.resourceTable(layout.bodyHeight, layout.width)
		if !strings.Contains(ansi.Strip(table[1]), "↑ ") || table[len(table)-1] != "" {
			t.Fatal("the bottom of the list should indicate hidden rows above")
		}
	}
	if strings.Contains(ansi.Strip(m.renderHeader()), "Ctrl+P") {
		t.Fatal("dashboard header includes the resource shortcut")
	}
}
