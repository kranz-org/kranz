package ui

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/kranz-org/kranz/internal/config"
	"github.com/muesli/termenv"
)

func topologyFixture(t *testing.T) *Model {
	t.Helper()
	m := dependencyModalFixture(t)
	m.width, m.height = 104, 38
	for _, svc := range m.allServices {
		switch svc.Name {
		case "cache", "index":
			svc.Config.ComposeRuntime = &config.ComposeRuntimeSpec{
				StackName: "data", ServiceName: svc.Name, ConnectionName: "lab",
				SSH: &config.SSHConnectionConfig{Host: "lab.example", Port: 2222, WSL: "Linux"},
			}
			svc.Config.DependsOn = nil
			if svc.Name == "cache" {
				svc.State.Status = config.StatusUnhealthy
			}
		case "gateway":
			svc.DetectedPorts = []int{8080}
		case "worker":
			svc.Config.ContainerRuntime = &config.ContainerRuntimeSpec{ConnectionName: "engine", Docker: &config.DockerConnectionConfig{Host: "tcp://engine.example:2376"}}
		case "archive":
			svc.Config.Command = "ssh -N -L 15432:localhost:5432 lab.example"
			svc.Config.Ports = []int{15432}
		case "report":
			svc.Config.ComposeRuntime = &config.ComposeRuntimeSpec{StackName: "report", IsStackRow: true, StackServices: []string{"api", "web"}}
		}
	}
	return m
}

func TestTopologyIsProjectWideAndReadOnly(t *testing.T) {
	m := topologyFixture(t)
	m.selected["gateway"] = true
	m.panelFocus = panelLogs
	focus := m.focused
	clickRenderedText(t, m, "[g] topology")
	if m.mode != ModeTopology {
		t.Fatal("header did not open topology")
	}
	content := ansi.Strip(m.topologyContent())
	for _, want := range []string{
		"Project topology", "LOCAL ", "gateway", ":8080", "LOCAL DOCKER", "stack (2)",
		"DOCKER (engine)", "SSH (lab)", "lab.example:2222", "WSL Linux", "data",
		"Unhealthy 1/2", "→ data  SSH (lab)", "SSH TUNNELS", ":15432", "[Esc] Close",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("missing %q in\n%s", want, content)
		}
	}
	for _, unwanted := range []string{"→ cache", "→ index", "tcp://", "[1] Graph", "[2] Steps", "[s] Start", "[Enter]", "Selected only"} {
		if strings.Contains(content, unwanted) {
			t.Errorf("unexpected %q in topology", unwanted)
		}
	}
	for _, key := range []string{"s", "x", "r", "f", "1", "2", "3", "tab", "enter", " "} {
		if _, cmd := m.handleKeyMsg(keyMessage(key)); cmd != nil || m.mode != ModeTopology || len(m.operations) != 0 {
			t.Fatalf("topology accepted %q", key)
		}
	}
	clickRenderedText(t, m, "[Esc] Close")
	if m.mode != ModeNormal || m.panelFocus != panelLogs || m.focused != focus || len(m.selected) != 1 || !m.selected["gateway"] {
		t.Fatal("opening topology changed dashboard focus or selection")
	}
}

func TestTopologyScrollAndResize(t *testing.T) {
	m := topologyFixture(t)
	m.width, m.height = 40, 14
	pressKey(m, 'g')
	if m.mode != ModeTopology || m.maxInfoModalOffset() < 2 {
		t.Fatal("g did not open scrollable topology")
	}
	m.handleMouseMsg(tea.MouseMsg{Button: tea.MouseButtonWheelDown})
	if m.infoModalOffset != 1 {
		t.Fatal("wheel did not scroll topology")
	}
	m.handleKeyMsg(tea.KeyMsg{Type: tea.KeyPgDown})
	if m.infoModalOffset != 1+m.infoModalVisibleHeight() {
		t.Fatal("wrong page size")
	}
	m.handleKeyMsg(tea.KeyMsg{Type: tea.KeyEnd})
	if m.infoModalOffset != m.maxInfoModalOffset() || !strings.Contains(ansi.Strip(m.View()), ":15432") {
		t.Fatal("end did not show the last environment")
	}
	for _, width := range []int{32, 40, 60, 80, 104} {
		m.width = width
		for _, line := range m.topologyBodyLines() {
			if lipgloss.Width(line) > m.infoModalWidth() {
				t.Errorf("line too wide at %d: %q", width, ansi.Strip(line))
			}
		}
		frame := m.View()
		if lipgloss.Width(frame) != width || lipgloss.Height(frame) != m.height || !strings.Contains(ansi.Strip(frame), "[Esc] Close") {
			t.Fatalf("topology did not fit at %d\n%s", width, ansi.Strip(frame))
		}
	}
	pressEsc(m)
	pressKey(m, 'g')
	if m.infoModalOffset != 0 {
		t.Fatal("topology reopened scrolled")
	}
	m.allServices = nil
	if !strings.Contains(strings.Join(m.topologyBodyLines(), " "), "No services configured.") {
		t.Fatal("missing empty state")
	}
}

func TestDependencyTabsStayScopedToTargets(t *testing.T) {
	m := topologyFixture(t)
	pressKey(m, 'G')
	for _, key := range []string{"3", "g", "tab", "tab", "shift+tab", "shift+tab"} {
		before := m.dependencyModal.plan
		m.handleKeyMsg(keyMessage(key))
		wantSwitch := key == "tab" || key == "shift+tab"
		if m.mode != ModeDependencies || (m.dependencyModal.plan != before) != wantSwitch || strings.Join(m.dependencyModal.roots, ",") != "gateway" {
			t.Fatalf("unexpected viewer state after %q", key)
		}
		if strings.Contains(ansi.Strip(m.dependencyModalContent()), "Topology") {
			t.Fatal("project topology is still a service tab")
		}
	}
}

func TestCollapsedStackFocusAndSelection(t *testing.T) {
	m := topologyFixture(t)
	m.focusServiceByName("cache")
	if m.focusedStack() != "data" || !strings.Contains(ansi.Strip(m.renderServiceColumn(44, 32)), "SERVICES (2)") {
		t.Fatal("initial cursor did not resolve to the stack")
	}
	pressKey(m, 'G')
	if !m.dependencyModal.plan || strings.Join(m.dependencyModal.roots, ",") != "cache,index" {
		t.Fatal("Shift+G did not target both stack members")
	}
	pressEsc(m)
	m.focusServiceByName("gateway")
	for i, row := range m.serviceListRows() {
		if row.Kind == actionRowComposeStack {
			m.focusServiceListRow(i)
			break
		}
	}
	pressKey(m, 'r')
	if m.mode != ModeDependencies || m.dependencyModal.operation != "restart" || strings.Join(m.dependencyModal.roots, ",") != "cache,index" {
		t.Fatal("stack restart targeted the previous service")
	}
	pressEsc(m)
	pressKey(m, ' ')
	if len(m.selected) != 2 {
		t.Fatal("stack selection missed members")
	}
	pressKey(m, ' ')
	m.handleKeyMsg(keyMessage("enter"))
	m.moveServiceListCursor(1)
	pressKey(m, 'G')
	if m.dependencyModal.plan || strings.Join(m.dependencyModal.roots, ",") != "cache" {
		t.Fatal("Shift+G on child selected the full stack")
	}
}

func TestTopologyPartialStackLinkAndLiveStatus(t *testing.T) {
	m := topologyFixture(t)
	m.FocusedService().Config.DependsOn = []string{"cache"}
	pressKey(m, 'g')
	for _, svc := range m.composeStackServices("data") {
		svc.State.Status = config.StatusRunning
	}
	body := ansi.Strip(strings.Join(m.topologyBodyLines(), "\n"))
	if !strings.Contains(body, "→ cache  SSH (lab)") || strings.Contains(body, "→ data") || !strings.Contains(body, "Running 2/2") {
		t.Fatalf("partial dependency or updated status lost:\n%s", body)
	}
	pressKey(m, 'g')
	if m.mode != ModeNormal {
		t.Fatal("g did not close topology")
	}
}

func TestStackMouseSelectionAndRuntimeSwitch(t *testing.T) {
	m := topologyFixture(t)
	clickRenderedText(t, m, "▸ data")
	clickRenderedText(t, m, "▸ data")
	if m.focusedStack() != "data" || !m.expandedComposeStacks["data"] {
		t.Fatal("double click did not expand the stack")
	}
	state := m.captureUIState()
	m.resetUIStateToDefaults()
	if m.focusedComposeStack != "" || len(m.expandedComposeStacks) != 0 {
		t.Fatal("stack focus leaked into another session")
	}
	m.applyUIState(state)
	if m.focusedStack() != "data" || !m.expandedComposeStacks["data"] {
		t.Fatal("stack state was lost on return")
	}
	clickRenderedText(t, m, "[ ] ● cache")
	if len(m.selected) != 1 || !m.selected["cache"] || !strings.Contains(ansi.Strip(m.View()), "[–]") {
		t.Fatal("child checkbox did not mark a partial selection")
	}
	clickRenderedText(t, m, "[–]")
	if len(m.selected) != 2 || !m.selected["index"] {
		t.Fatal("clicking the partially selected group did not select the rest")
	}
}

func TestGraphShortcutsRespectScopeAndKeyboardLayout(t *testing.T) {
	m := topologyFixture(t)
	m.selected["gateway"] = true
	m.selected["worker"] = true
	for _, key := range []string{"g", "п"} {
		m.handleKeyMsg(keyMessage(key))
		if m.mode != ModeTopology {
			t.Fatalf("%q did not open project topology with services selected", key)
		}
		pressEsc(m)
	}
	for _, key := range []string{"G", "П", "shift+g"} {
		m.handleKeyMsg(keyMessage(key))
		if m.mode != ModeDependencies || !m.dependencyModal.plan || strings.Join(m.dependencyModal.roots, ",") != "gateway,worker" {
			t.Fatalf("%q did not open Steps for the selection", key)
		}
		pressEsc(m)
	}
}

func TestTopologyPortsAndStatusesAcrossWidths(t *testing.T) {
	m := topologyFixture(t)
	profile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	defer lipgloss.SetColorProfile(profile)
	svc := m.FocusedService()
	svc.Config.Ports = []int{80, 443, 443, 8080}
	svc.DetectedPorts = []int{443, 8080, 9090, 9090}
	for p := 10001; p <= 10014; p++ {
		svc.DetectedPorts = append(svc.DetectedPorts, p)
	}
	item := m.topologyService(svc)
	wantPorts := []string{":80", ":443", ":8080", ":9090"}
	for p := 10001; p <= 10014; p++ {
		wantPorts = append(wantPorts, fmt.Sprintf(":%d", p))
	}
	item.name = "仓库-реплика-notification-processor"
	item.status = "Unhealthy"
	for width := 12; width <= 78; width++ {
		for _, member := range []bool{false, true} {
			lines := item.lines(20, width, member)
			var gotPorts []string
			for _, line := range lines {
				if lipgloss.Width(line) > width {
					t.Fatalf("width %d, member %t, overflow %q", width, member, ansi.Strip(line))
				}
				for _, field := range strings.Fields(ansi.Strip(line)) {
					if strings.HasPrefix(field, ":") {
						gotPorts = append(gotPorts, field)
					}
				}
			}
			text := ansi.Strip(strings.Join(lines, "\n"))
			if strings.Join(gotPorts, " ") != strings.Join(wantPorts, " ") || !strings.Contains(text, item.status) || !strings.Contains(strings.Join(strings.Fields(text), ""), item.name) {
				t.Fatalf("width %d, member %t, incomplete row:\n%s", width, member, text)
			}
		}
	}
}

func TestTopologyPortColumnAndStackMembers(t *testing.T) {
	m := topologyFixture(t)
	var column int
	for _, status := range []string{"Running", "Unhealthy", "Stopping", "Queued"} {
		item := topologyItem{name: "gateway", status: status, ports: []string{":80", ":443", ":8080", ":8081", ":8082", ":8083", ":8084"}}
		rows := item.lines(10, 54, false)
		if len(rows) < 2 || !strings.Contains(ansi.Strip(rows[0]), "gateway") || !strings.Contains(ansi.Strip(rows[0]), status) {
			t.Fatalf("expected ports to wrap without displacing the status: %q", rows)
		}
		for _, row := range rows {
			line := ansi.Strip(row)
			at := strings.Index(line, ":")
			if at == -1 {
				t.Fatalf("port missing on %q", line)
			}
			start := lipgloss.Width(line[:at])
			if column != 0 && column != start {
				t.Fatalf("port column moved from %d to %d for %q", column, start, line)
			}
			column = start
		}
	}
	members := m.composeStackServices("data")
	members[0].Config.Ports = []int{6379, 16379}
	members[0].DetectedPorts = []int{16379, 65535}
	members[1].Config.ComposeRuntime.ServiceName = "search-replica-with-long-name"
	for width := 14; width <= 78; width++ {
		rows := m.topologyMembers(members, width)
		plain := strings.Join(strings.Fields(ansi.Strip(strings.Join(rows, "\n"))), "")
		for _, want := range []string{"cacheUnhealthy:6379:16379:65535", "search-replica-with-long-nameStopped"} {
			if !strings.Contains(plain, want) {
				t.Fatalf("width %d lost %q: %q", width, want, plain)
			}
		}
		for _, row := range rows {
			if lipgloss.Width(row) > width {
				t.Fatalf("width %d exceeded: %q", width, ansi.Strip(row))
			}
		}
	}
}

func TestTopologyShortTerminal(t *testing.T) {
	m := topologyFixture(t)
	m.openTopology()
	for _, size := range [][2]int{{22, 8}, {28, 10}, {32, 10}, {48, 12}, {80, 9}, {96, 36}} {
		m.width, m.height = size[0], size[1]
		m.handleKeyMsg(tea.KeyMsg{Type: tea.KeyEnd})
		content := m.topologyContent()
		if lipgloss.Height(content) > m.height || lipgloss.Width(content) > m.width || !strings.Contains(ansi.Strip(content), "[Esc]") || !strings.Contains(ansi.Strip(content), ":15432") {
			t.Fatalf("topology does not fit %v:\n%s", size, ansi.Strip(content))
		}
	}
}

func TestForwardPortRenderingAcrossDashboardTopologyAndConflictModal(t *testing.T) {
	yamlCfg := `
project: Shop
connections:
  dev-box:
    ssh:
      host: dev.example.internal
      port: 2222
services:
  db-tunnel:
    connection: dev-box
    forward:
      - "15432:5432"
      - "16379:10.0.0.5:6379"
`
	cfg, err := config.LoadBytes("kranz.yaml", []byte(yamlCfg))
	if err != nil {
		t.Fatalf("LoadBytes failed: %v", err)
	}
	m := NewModel(cfg, "")
	t.Cleanup(func() { _ = m.Shutdown() })
	m.width, m.height = 110, 32

	// 1. Services list badge
	listPlain := ansi.Strip(m.renderServicePanel(44, 10))
	if !strings.Contains(listPlain, "db-tunnel") || !strings.Contains(listPlain, "tunnel:dev-box") {
		t.Fatalf("services list missing tunnel badge:\n%s", listPlain)
	}

	// 2. Details panel TARGET + FORWARDS
	detailsPlain := ansi.Strip(m.renderServiceDetails(m.FocusedService(), 64, 20))
	for _, want := range []string{"TARGET", "SSH tunnel (dev-box, dev.example.internal:2222)", "FORWARDS", ":15432→:5432", ":16379→10.0.0.5:6379"} {
		if !strings.Contains(detailsPlain, want) {
			t.Fatalf("details panel missing %q:\n%s", want, detailsPlain)
		}
	}

	// 3. Topology modal shows explicit local->remote mappings under SSH TUNNELS
	m.openTopology()
	topoPlain := ansi.Strip(m.topologyContent())
	for _, want := range []string{"SSH TUNNELS", "dev-box (dev.example.internal:2222)", ":15432→:5432", ":16379→10.0.0.5:6379"} {
		if !strings.Contains(topoPlain, want) {
			t.Fatalf("topology modal missing %q:\n%s", want, topoPlain)
		}
	}

	// 4. Port conflict modal notes that the occupied port is a forward
	m.mode = ModePortConflict
	m.conflictService = "db-tunnel"
	m.conflictExternal = true
	m.conflictPorts = map[int]*config.PortInfo{15432: {Port: 15432, PID: 4242, Process: "postgres"}}
	conflictPlain := ansi.Strip(m.renderPortConflictView())
	if !strings.Contains(conflictPlain, "Port 15432 (forward :15432→:5432) is occupied:") {
		t.Fatalf("port conflict modal did not identify forwarded port:\n%s", conflictPlain)
	}
}
