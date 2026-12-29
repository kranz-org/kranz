package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/kranz-org/kranz/internal/app"
	"github.com/kranz-org/kranz/internal/config"
	"github.com/kranz-org/kranz/internal/testutil"
)

func TestMainViewExposesPrimaryActionAndReadableState(t *testing.T) {
	model := newTestModel()
	defer model.Shutdown()
	for _, terminalWidth := range []int{64, 80, 100, 120} {
		model.width, model.height, model.ready = terminalWidth, 28, true
		rendered := model.renderMainView()
		plain := ansi.Strip(rendered)
		for _, expected := range []string{"KRANZ", "SERVICES", "DETAILS", "LOGS", "Start", "Select", "●", "READINESS", "LIVENESS"} {
			if !strings.Contains(plain, expected) {
				t.Errorf("width %d: render does not contain %q", terminalWidth, expected)
			}
		}
		for lineNumber, line := range strings.Split(rendered, "\n") {
			if width := lipgloss.Width(line); width > model.width {
				t.Errorf("terminal %d, line %d width = %d", terminalWidth, lineNumber, width)
			}
		}
		if height := lipgloss.Height(rendered); height != model.height {
			t.Errorf("terminal %d: render height = %d, want %d", terminalWidth, height, model.height)
		}
		if strings.HasSuffix(rendered, "\n") {
			t.Errorf("terminal %d: render has an extra trailing row", terminalWidth)
		}
	}
	if action := model.actionAt(1); action != "toggle" {
		t.Fatalf("primary button action = %q", action)
	}
}

func TestStatusBarActionsHaveNoDividers(t *testing.T) {
	model := newTestModel()
	defer model.Shutdown()
	model.width = 120
	bar := ansi.Strip(model.renderStatusBar())
	if strings.Contains(bar, "│") {
		t.Fatal("action bar still has vertical dividers")
	}
	for _, button := range model.actionButtons() {
		label := strings.TrimSpace(ansi.Strip(button.rendered))
		index := strings.Index(bar, label)
		if index < 0 || model.actionAt(lipgloss.Width(bar[:index])) != button.action {
			t.Fatalf("button %q has an incorrect mouse target", label)
		}
		if label := ansi.Strip(button.rendered); !strings.Contains(label, ": ") {
			t.Errorf("action label does not use lazygit key separator: %q", label)
		}
	}
}

func TestMouseActivatesDashboardAndModalControls(t *testing.T) {
	model := newTestModel()
	defer model.Shutdown()
	model.width, model.height, model.ready = 100, 30, true

	clickRenderedText(t, model, "[1]")
	if model.listMode != listTags {
		t.Fatal("clicking the focused [1] title did not switch to tags")
	}
	clickRenderedText(t, model, "[ ] ▸ backend")
	if len(model.selectedTags) != 1 || model.selectedTags[0] != "backend" {
		t.Fatalf("clicking a tag checkbox selected %v", model.selectedTags)
	}
	clickRenderedText(t, model, "[2]")
	if model.panelFocus != panelDetails {
		t.Fatal("clicking [2] did not focus details")
	}
	clickRenderedText(t, model, "[3]")
	if model.panelFocus != panelLogs {
		t.Fatal("clicking [3] did not focus logs")
	}
	clickRenderedText(t, model, "[/] regex")
	if model.mode != ModeSearch {
		t.Fatal("clicking the regex control did not open search")
	}
	clickRenderedText(t, model, "[Tab]")
	if model.searchMode != searchHighlight {
		t.Fatal("clicking the search mode control did not toggle it")
	}
	clickRenderedText(t, model, "[Esc] done")
	if model.mode != ModeNormal {
		t.Fatal("clicking the search exit control did not return to the dashboard")
	}
	clickRenderedText(t, model, "[?] help")
	if model.mode != ModeHelp {
		t.Fatal("clicking help did not open it")
	}
	clickRenderedText(t, model, "[Esc] Close")
	if model.mode != ModeNormal {
		t.Fatal("clicking modal close did not return to the dashboard")
	}
}

func TestServiceStatusUsesQueuedAndRuntimeVisualStates(t *testing.T) {
	model := newTestModel()
	defer model.Shutdown()
	svc := model.FocusedService()

	if state := model.serviceVisualState(svc); state != visualStopped {
		t.Fatalf("stopped service visual state = %v", state)
	}
	svc.Config.DependsOn = []string{"database"}
	model.app.SetServiceDesiredRunningForTest(svc.Name, true)
	svc.DesiredRunning = true
	if state := model.serviceVisualState(svc); state != visualQueued {
		t.Fatalf("queued service visual state = %v", state)
	}
	if line := ansi.Strip(model.renderServiceLine(model.focused, svc, 50)); !strings.Contains(line, "queued") {
		t.Fatalf("queued service line = %q", line)
	}
	if details := ansi.Strip(strings.Join(model.serviceDetailLines(svc, 80), "\n")); !strings.Contains(details, "Queued") || !strings.Contains(details, "Waiting for dependencies: database") {
		t.Fatalf("queued service details:\n%s", details)
	}
	if _, pending, _ := model.serviceCounts(); pending != 1 {
		t.Fatalf("queued service pending count = %d", pending)
	}
	if controls := ansi.Strip(model.renderStatusBar()); !strings.Contains(controls, "Stop") {
		t.Fatalf("queued service controls = %q", controls)
	}
	model.app.SetServiceDesiredRunningForTest(svc.Name, false)
	svc.DesiredRunning = false
	model.app.SetServiceStatusForTest(svc.Name, config.StatusRunning)
	svc.State.Status = config.StatusRunning
	if state := model.serviceVisualState(svc); state != visualRunning {
		t.Fatalf("running service visual state = %v", state)
	}
	svc.Config.HealthCheck = &config.HealthCheckConfig{Readiness: &config.CheckConfig{}}
	if state := model.serviceVisualState(svc); state != visualStarting {
		t.Fatalf("waiting service visual state = %v", state)
	}
	model.app.SetServiceStatusForTest(svc.Name, config.StatusUnhealthy)
	svc.State.Status = config.StatusUnhealthy
	if state := model.serviceVisualState(svc); state != visualUnhealthy {
		t.Fatalf("unhealthy service visual state = %v", state)
	}
}

func TestMainViewUsesEveryTerminalRow(t *testing.T) {
	model := newTestModel()
	defer model.Shutdown()
	for _, terminalHeight := range []int{14, 18, 24, 32} {
		model.width, model.height, model.ready = 80, terminalHeight, true
		rendered := model.renderMainView()
		if height := lipgloss.Height(rendered); height != terminalHeight {
			t.Errorf("terminal height %d rendered as %d rows", terminalHeight, height)
		}
	}
}

func TestPanelFocusUsesNumbersAndContextualArrows(t *testing.T) {
	model := newTestModel()
	defer model.Shutdown()
	model.width, model.height, model.ready = 80, 24, true

	_, _ = model.handleKeyMsg(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'2'}})
	if model.panelFocus != panelDetails {
		t.Fatalf("panel focus = %v, want details", model.panelFocus)
	}
	serviceIndex := model.focused
	_, _ = model.handleKeyMsg(tea.KeyMsg{Type: tea.KeyDown})
	if model.focused != serviceIndex {
		t.Fatal("details scrolling changed the focused service")
	}

	_, _ = model.handleKeyMsg(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'1'}})
	_, _ = model.handleKeyMsg(tea.KeyMsg{Type: tea.KeyDown})
	if model.focused != serviceIndex+1 {
		t.Fatal("service-panel down did not move the service cursor")
	}

	for index := range 40 {
		appendTestLog(model, model.FocusedService().Name, fmt.Sprintf("line %d", index))
	}
	_, _ = model.handleKeyMsg(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'3'}})
	_, _ = model.handleKeyMsg(tea.KeyMsg{Type: tea.KeyUp})
	if model.panelFocus != panelLogs || model.logOffset == 0 || model.followMode {
		t.Fatalf("log focus/scroll state = panel %v offset %d follow %v", model.panelFocus, model.logOffset, model.followMode)
	}
}

func TestHorizontalArrowsCycleServicesAndTagsOnlyInListPanel(t *testing.T) {
	model := newTestModel()
	defer model.Shutdown()

	if model.listMode != listServices {
		t.Fatalf("initial list mode = %v, want services", model.listMode)
	}
	_, _ = model.handleKeyMsg(tea.KeyMsg{Type: tea.KeyRight})
	if model.listMode != listTags {
		t.Fatalf("Right list mode = %v, want tags", model.listMode)
	}
	_, _ = model.handleKeyMsg(tea.KeyMsg{Type: tea.KeyLeft})
	if model.listMode != listServices {
		t.Fatalf("Left list mode = %v, want services", model.listMode)
	}

	model.panelFocus = panelDetails
	_, _ = model.handleKeyMsg(tea.KeyMsg{Type: tea.KeyRight})
	if model.listMode != listServices {
		t.Fatalf("Right outside list panel changed mode to %v", model.listMode)
	}
}

func TestTabCyclesPanelsAndIncludesPinnedLogs(t *testing.T) {
	model := newTestModel()
	defer model.Shutdown()

	for _, expected := range []panelFocus{panelDetails, panelLogs, panelServices} {
		_, _ = model.handleKeyMsg(tea.KeyMsg{Type: tea.KeyTab})
		if model.panelFocus != expected {
			t.Fatalf("Tab focused panel %v, want %v", model.panelFocus, expected)
		}
	}
	_, _ = model.handleKeyMsg(tea.KeyMsg{Type: tea.KeyShiftTab})
	if model.panelFocus != panelLogs {
		t.Fatalf("Shift+Tab focused panel %v, want logs", model.panelFocus)
	}

	model.panelFocus = panelServices
	pressKey(model, '#')
	for _, expected := range []panelFocus{panelDetails, panelLogs, panelPinnedLogs, panelServices} {
		_, _ = model.handleKeyMsg(tea.KeyMsg{Type: tea.KeyTab})
		if model.panelFocus != expected {
			t.Fatalf("Tab with pinned logs focused panel %v, want %v", model.panelFocus, expected)
		}
	}
	_, _ = model.handleKeyMsg(tea.KeyMsg{Type: tea.KeyShiftTab})
	if model.panelFocus != panelPinnedLogs {
		t.Fatalf("Shift+Tab with pinned logs focused panel %v, want pinned logs", model.panelFocus)
	}
}

func TestOneFocusesListThenTogglesServicesAndTags(t *testing.T) {
	model := newTestModel()
	defer model.Shutdown()
	model.panelFocus = panelLogs

	pressKey(model, '1')
	if model.panelFocus != panelServices || model.listMode != listServices {
		t.Fatalf("first 1 = panel %v mode %v, want focused services", model.panelFocus, model.listMode)
	}
	pressKey(model, '1')
	if model.listMode != listTags {
		t.Fatalf("second 1 mode = %v, want tags", model.listMode)
	}
	pressKey(model, '1')
	if model.listMode != listServices {
		t.Fatalf("third 1 mode = %v, want services", model.listMode)
	}
}

func TestTagsExpandServicesInlineAndToggleWithEnter(t *testing.T) {
	model := NewModel(&config.Config{
		Project: "Tag details",
		Services: map[string]config.Service{
			"database": {
				Command: "exit 0", Dir: ".", Shell: "sh", Ports: []int{5432}, Tags: []string{"data", "core"},
			},
			"api": {
				Command: "exit 0", Dir: ".", Shell: "sh", Ports: []int{8080},
				Tags: []string{"backend", "core"}, DependsOn: []string{"database"},
			},
			"worker": {
				Command: "exit 0", Dir: ".", Shell: "sh",
				Tags: []string{"backend", "jobs"}, DependsOn: []string{"database"},
			},
		},
	}, "test")
	defer model.Shutdown()
	model.width, model.height, model.ready = 100, 30, true

	pressKey(model, 't')
	for index, row := range model.tagRows() {
		if row.Tag == "backend" {
			model.tagCursor = index
			break
		}
	}
	plain := ansi.Strip(model.renderServiceColumn(48, model.height-2))
	for _, expected := range []string{
		"TAG DETAILS", "#backend", "2 services", "api · stopped · :8080",
		"worker · stopped", "PORTS 8080", "RELATED", "core", "jobs",
		"DEPENDS database",
	} {
		if !strings.Contains(plain, expected) {
			t.Errorf("tag details do not contain %q:\n%s", expected, plain)
		}
	}

	_, command := model.handleKeyMsg(tea.KeyMsg{Type: tea.KeyEnter})
	if command != nil {
		t.Fatal("tag expansion scheduled an unexpected command")
	}
	if model.listMode != listTags || !model.expandedTags["backend"] || len(model.services) != len(model.allServices) {
		t.Fatalf("expansion = mode %v expanded %v services %d/%d",
			model.listMode, model.expandedTags["backend"], len(model.services), len(model.allServices))
	}

	plain = ansi.Strip(model.renderServiceColumn(48, model.height-2))
	for _, expected := range []string{"▾ backend (2)", "api", "worker"} {
		if !strings.Contains(plain, expected) {
			t.Errorf("expanded tag does not contain %q:\n%s", expected, plain)
		}
	}

	_, _ = model.handleKeyMsg(tea.KeyMsg{Type: tea.KeyDown})
	if svc := model.focusedTagService(); svc == nil || svc.Name != "api" {
		t.Fatalf("first expanded child = %v, want api", svc)
	}
	plain = ansi.Strip(model.renderServiceColumn(48, model.height-2))
	if !strings.Contains(plain, "DETAILS") || !strings.Contains(plain, "● api  Stopped") || strings.Contains(plain, "TAG DETAILS") {
		t.Fatalf("child focus did not switch to service details:\n%s", plain)
	}

	_, _ = model.handleKeyMsg(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
	if !model.selected["api"] || len(model.selectedTags) != 0 {
		t.Fatalf("child selection = services %v tags %v", model.selected, model.selectedTags)
	}
	if targets := model.selectedTargetNames(); len(targets) != 1 || targets[0] != "api" {
		t.Fatalf("expanded child targets = %v", targets)
	}

	_, _ = model.handleKeyMsg(tea.KeyMsg{Type: tea.KeyUp})
	if model.focusedTagService() != nil || model.focusedTag() != "backend" {
		t.Fatalf("up from child did not return to backend tag")
	}
	_, _ = model.handleKeyMsg(tea.KeyMsg{Type: tea.KeyEnter})
	if model.expandedTags["backend"] {
		t.Fatal("second Enter did not collapse backend")
	}
	plain = ansi.Strip(model.renderServicePanel(48, 12))
	if strings.Contains(plain, "▾ backend") {
		t.Fatalf("collapsed tag still renders expanded disclosure:\n%s", plain)
	}

	_, _ = model.handleKeyMsg(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
	if !model.selected["api"] || !model.selected["worker"] || len(model.selected) != 2 {
		t.Fatalf("selecting backend selected services %v", model.selected)
	}
	_, _ = model.handleKeyMsg(tea.KeyMsg{Type: tea.KeyEnter})
	plain = ansi.Strip(model.renderServicePanel(48, 12))
	for _, expected := range []string{"[✓] ▾ backend", "[✓] ● api", "[✓] ● worker"} {
		if !strings.Contains(plain, expected) {
			t.Errorf("selected tag expansion does not contain %q:\n%s", expected, plain)
		}
	}
}

func TestMovingTagCursorChangesDetailsWithoutMovingServiceFocus(t *testing.T) {
	model := newTestModel()
	defer model.Shutdown()
	model.width, model.height, model.ready = 80, 24, true
	pressKey(model, 't')
	serviceIndex := model.focused
	firstTag := model.focusedTag()
	model.detailOffset = 3

	_, _ = model.handleKeyMsg(tea.KeyMsg{Type: tea.KeyDown})
	if model.focused != serviceIndex {
		t.Fatalf("tag navigation moved service focus from %d to %d", serviceIndex, model.focused)
	}
	if model.focusedTag() == firstTag {
		t.Fatalf("tag cursor did not move from %q", firstTag)
	}
	if model.detailOffset != 0 {
		t.Fatalf("tag navigation kept stale detail offset %d", model.detailOffset)
	}
}

func TestServiceColumnShowsUpToTwentyItems(t *testing.T) {
	services := make(map[string]config.Service, 25)
	for index := range 25 {
		services[fmt.Sprintf("service-%02d", index)] = config.Service{Command: "exit 0", Dir: ".", Shell: "sh"}
	}
	model := NewModel(&config.Config{Project: "Layout", Services: services}, "test")
	defer model.Shutdown()

	listHeight, detailHeight := model.serviceColumnLayout(100)
	if listHeight != 22 || detailHeight != 78 {
		t.Fatalf("25-item, 100-row column split = %d/%d, want 22/78", listHeight, detailHeight)
	}
	model.services = model.allServices[:20]
	if start, end := model.visibleServiceRange(22); start != 0 || end != 20 {
		t.Fatalf("20 services unexpectedly scroll: visible range = %d:%d", start, end)
	}
	model.services = model.allServices[:21]
	model.focused = 20
	if start, end := model.visibleServiceRange(22); start != 1 || end != 21 {
		t.Fatalf("21 services do not scroll to the focused row: visible range = %d:%d", start, end)
	}
	model.focused = 0
	model.services = model.services[:2]
	listHeight, detailHeight = model.serviceColumnLayout(100)
	if listHeight != 6 || detailHeight != 94 {
		t.Fatalf("2-item, 100-row column split = %d/%d, want compact 6/94", listHeight, detailHeight)
	}
	model.services = model.allServices
	listHeight, detailHeight = model.serviceColumnLayout(22)
	if listHeight != 11 || detailHeight != 11 {
		t.Fatalf("25-item, 22-row column split = %d/%d, want balanced 11/11", listHeight, detailHeight)
	}
}

func TestServicePanelLabelReflectsConfiguredContent(t *testing.T) {
	tests := []struct {
		name string
		cfg  *config.Config
		want string
	}{
		{
			name: "services only",
			cfg: &config.Config{Services: map[string]config.Service{
				"app": {Command: "exit 0"},
			}},
			want: "SERVICES",
		},
		{
			name: "actions only",
			cfg: &config.Config{ActionGroups: map[string]config.ActionGroup{
				"tools": {Actions: map[string]config.Action{
					"lint": {Command: "exit 0"},
				}},
			}},
			want: "ACTIONS",
		},
		{
			name: "service actions remain part of services",
			cfg: &config.Config{Services: map[string]config.Service{
				"app": {
					Command: "exit 0",
					Actions: map[string]config.Action{
						"lint": {Command: "exit 0"},
					},
				},
			}},
			want: "SERVICES",
		},
		{
			name: "services and action groups",
			cfg: &config.Config{
				Services: map[string]config.Service{
					"app": {Command: "exit 0"},
				},
				ActionGroups: map[string]config.ActionGroup{
					"tools": {Actions: map[string]config.Action{
						"lint": {Command: "exit 0"},
					}},
				},
			},
			want: "SERVICES/ACTIONS",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			model := NewModel(test.cfg, "test")
			defer model.Shutdown()
			if got := model.servicePanelLabel(); got != test.want {
				t.Fatalf("service panel label = %q, want %q", got, test.want)
			}
		})
	}
}

func TestCompactDashboardCollapsesInactivePanels(t *testing.T) {
	model := newTestModel()
	defer model.Shutdown()
	model.width, model.height, model.ready = 100, compactDashboardHeight, true
	panelHeight := model.height - dashboardHeaderRows - dashboardFooterRows

	listHeight, detailHeight := model.serviceColumnLayout(panelHeight)
	if listHeight != panelHeight-collapsedPanelHeight || detailHeight != collapsedPanelHeight {
		t.Fatalf("compact service split = %d/%d, want %d/%d", listHeight, detailHeight, panelHeight-collapsedPanelHeight, collapsedPanelHeight)
	}
	if renderedHeight := lipgloss.Height(model.renderServiceColumn(40, panelHeight)); renderedHeight != panelHeight {
		t.Fatalf("compact service column height = %d, want %d", renderedHeight, panelHeight)
	}

	model.panelFocus = panelDetails
	listHeight, detailHeight = model.serviceColumnLayout(panelHeight)
	if listHeight != collapsedPanelHeight || detailHeight != panelHeight-collapsedPanelHeight {
		t.Fatalf("focused detail split = %d/%d, want %d/%d", listHeight, detailHeight, collapsedPanelHeight, panelHeight-collapsedPanelHeight)
	}

	pressKey(model, '#')
	model.panelFocus = panelLogs
	pinnedHeight, currentHeight := model.logColumnLayout(panelHeight)
	if pinnedHeight != collapsedPanelHeight || currentHeight != panelHeight-collapsedPanelHeight {
		t.Fatalf("compact log split = %d/%d, want %d/%d", pinnedHeight, currentHeight, collapsedPanelHeight, panelHeight-collapsedPanelHeight)
	}
	model.panelFocus = panelPinnedLogs
	pinnedHeight, currentHeight = model.logColumnLayout(panelHeight)
	if pinnedHeight != panelHeight-collapsedPanelHeight || currentHeight != collapsedPanelHeight {
		t.Fatalf("focused pinned split = %d/%d, want %d/%d", pinnedHeight, currentHeight, panelHeight-collapsedPanelHeight, collapsedPanelHeight)
	}
	if renderedHeight := lipgloss.Height(model.renderLogColumn(60, panelHeight)); renderedHeight != panelHeight {
		t.Fatalf("compact log column height = %d, want %d", renderedHeight, panelHeight)
	}

	collapsed := ansi.Strip(renderCollapsedPanel("[2] DETAILS", 40))
	if !strings.HasPrefix(collapsed, " [2] DETAILS") || lipgloss.Width(collapsed) != 40 {
		t.Fatalf("collapsed title is not aligned inside its 40-column panel: %q", collapsed)
	}
}

func TestMouseWheelMovesThroughServices(t *testing.T) {
	model := newTestModel()
	defer model.Shutdown()
	model.width, model.height, model.ready = 100, 24, true

	start := model.focused
	_, _ = model.handleMouseMsg(tea.MouseMsg{X: 1, Y: dashboardHeaderRows + 1, Button: tea.MouseButtonWheelDown})
	if model.panelFocus != panelServices || model.focused != start+1 {
		t.Fatalf("wheel down over services focused panel %v and service %d, want %v and %d", model.panelFocus, model.focused, panelServices, start+1)
	}

	_, _ = model.handleMouseMsg(tea.MouseMsg{X: 1, Y: dashboardHeaderRows + 1, Button: tea.MouseButtonWheelUp})
	if model.focused != start {
		t.Fatalf("wheel up over services focused service %d, want %d", model.focused, start)
	}
}

func TestServiceAndDetailsTitlesSeparateMetadata(t *testing.T) {
	model := newTestModel()
	defer model.Shutdown()

	services := ansi.Strip(model.renderServicePanel(48, 8))
	if !strings.Contains(services, "[1] SERVICES │ 2 · 1→Tags") {
		t.Fatalf("service title does not separate metadata:\n%s", services)
	}

	details := ansi.Strip(model.renderServiceDetails(model.FocusedService(), 48, 8))
	if !strings.Contains(details, "[2] DETAILS │ ") {
		t.Fatalf("details title does not separate scroll metadata:\n%s", details)
	}

	model.listMode = listTags
	tags := ansi.Strip(model.renderTagPanel(48, 8))
	if !strings.Contains(tags, "[1] TAGS │ 2 · Enter expand") {
		t.Fatalf("tag title does not separate metadata:\n%s", tags)
	}
}

func TestHelpOverlaysDimmedDashboard(t *testing.T) {
	model := newTestModel()
	defer model.Shutdown()
	model.width, model.height, model.ready = 80, 24, true
	rendered := model.renderHelpView()
	plain := ansi.Strip(rendered)
	if !strings.Contains(plain, "KRANZ") || !strings.Contains(plain, "Kranz Help") {
		t.Fatalf("help is not composited over the dashboard:\n%s", plain)
	}
	if lipgloss.Height(rendered) != model.height {
		t.Fatalf("help height = %d, want %d", lipgloss.Height(rendered), model.height)
	}
	if serviceStyle := terminalStylePrefix(ServiceNameStyle); serviceStyle != "" && !strings.Contains(rendered, serviceStyle) {
		t.Fatal("help overlay discarded the dashboard's service colours")
	}
}

func TestHelpAndThemeModalsUseFlushContentAndSeparatedTitles(t *testing.T) {
	plain := ansi.Strip(renderFlushModal("title\n\n  body\n\n[Esc] Close"))
	for _, expected := range []string{"  title", "    body", "  [Esc] Close"} {
		found := false
		for _, line := range strings.Split(plain, "\n") {
			if strings.TrimRight(line, " ") == expected {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("flush modal does not preserve content alignment for %q:\n%s", expected, plain)
		}
	}

	model := newTestModel()
	defer model.Shutdown()
	model.width, model.height, model.ready = 100, 28, true
	model.openThemePicker()
	theme := ansi.Strip(model.renderThemeView())
	themeLines := strings.Split(theme, "\n")
	titleRow, summaryRow, actionRow := -1, -1, -1
	for index, line := range themeLines {
		if strings.Contains(line, "Themes") {
			titleRow = index
		}
		if summaryRow < 0 && strings.Contains(line, "Theme:") {
			summaryRow = index
		}
		if strings.Contains(line, "[p] Theme:") {
			actionRow = index
		}
	}
	if titleRow < 0 || summaryRow != titleRow+2 {
		t.Fatalf("theme title is not followed by a blank line (title %d, summary %d):\n%s", titleRow, summaryRow, theme)
	}
	summaryColumn, actionColumn := -1, -1
	if summaryRow >= 0 {
		summaryColumn = lipgloss.Width(themeLines[summaryRow][:strings.Index(themeLines[summaryRow], "Theme:")])
	}
	if actionRow >= 0 {
		actionColumn = lipgloss.Width(themeLines[actionRow][:strings.Index(themeLines[actionRow], "[p]")])
	}
	if actionRow < 0 || actionColumn != summaryColumn {
		t.Fatalf("theme actions do not share the content inset (summary %d, action %d):\n%s", summaryRow, actionRow, theme)
	}
}

func TestModalShortcutHintsHighlightOnlyKeys(t *testing.T) {
	line := renderModalShortcuts("[Enter] Apply   [g] Save globally", ContextBarStyle)
	if ansi.Strip(line) != "[Enter] Apply   [g] Save globally" {
		t.Fatalf("shortcut styling changed text: %q", ansi.Strip(line))
	}
	for _, shortcut := range []string{"[Enter]", "[g]"} {
		if !strings.Contains(line, HelpKeyStyle.Render(shortcut)) {
			t.Fatalf("shortcut %q is not highlighted in %q", shortcut, line)
		}
	}
}

func TestConfirmationModalAlignsTitleBodyAndActions(t *testing.T) {
	modal := ansi.Strip(renderConfirmationModal(
		"Confirm action",
		[]string{"Confirmation details"},
		"[Enter/y] Continue  [Esc/n] Cancel",
	))
	columns := make([]int, 0, 3)
	for _, expected := range []string{"Confirm action", "Confirmation details", "[Enter/y] Continue"} {
		column := -1
		for _, line := range strings.Split(modal, "\n") {
			if index := strings.Index(line, expected); index >= 0 {
				column = lipgloss.Width(line[:index])
				break
			}
		}
		if column < 0 {
			t.Fatalf("confirmation modal does not contain %q:\n%s", expected, modal)
		}
		columns = append(columns, column)
	}
	if columns[0] != columns[1] || columns[1] != columns[2] {
		t.Fatalf("confirmation title, body, and actions use different left insets %v:\n%s", columns, modal)
	}
}

func TestQuitConfirmationDescribesManagedAndDetachedExitPlan(t *testing.T) {
	profile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(profile) })
	stopOnExit := true
	model := NewModel(&config.Config{Project: "Exit plan", Services: map[string]config.Service{
		"api": {Command: "true"},
		"remote-kept": {
			Supervision: config.SupervisionDetached,
			Lifecycle:   config.LifecycleConfig{Stop: &config.Action{Command: "true"}},
		},
		"remote-stopped": {
			Supervision: config.SupervisionDetached,
			StopOnExit:  &stopOnExit,
			Lifecycle:   config.LifecycleConfig{Stop: &config.Action{Command: "true"}},
		},
	}}, "test")
	defer model.Shutdown()
	model.width, model.height, model.ready = 100, 40, true
	for _, name := range []string{"api", "remote-kept", "remote-stopped"} {
		svc, _ := model.app.Service(name)
		model.app.SetServiceStatusForTest(svc.Name, config.StatusRunning)
		svc.State.Status = config.StatusRunning
	}

	frame := model.renderConfirmQuitView()
	for _, name := range []string{"api", "remote-stopped", "remote-kept"} {
		if !strings.Contains(frame, shutdownValueStyle().Render(name)) {
			t.Errorf("expected %q highlighted in the exit plan", name)
		}
	}
	plain := ansi.Strip(frame)
	for _, expected := range []string{
		"Managed processes will stop and release their ports:",
		"api",
		"Detached stop commands will run:",
		"remote-stopped",
		"⚠ WILL REMAIN RUNNING AFTER KRANZ EXITS",
		"remote-kept",
		"EXIT",
		"[Enter/y] Stop runtime and quit",
		"[d]       Detach and keep runtime running",
		"[Esc/n]   Stay here",
	} {
		if !strings.Contains(plain, expected) {
			t.Errorf("quit confirmation does not contain %q:\n%s", expected, plain)
		}
	}
	if strings.Contains(plain, "Stop everything") {
		t.Fatalf("quit confirmation still promises to stop everything:\n%s", plain)
	}
}

func TestQuitConfirmationCanLeaveOnlyDetachedResourcesRunning(t *testing.T) {
	model := NewModel(&config.Config{Project: "Exit plan", Services: map[string]config.Service{
		"external-stack": {
			Supervision: config.SupervisionDetached,
			Lifecycle:   config.LifecycleConfig{Stop: &config.Action{Command: "true"}},
		},
	}}, "test")
	defer model.Shutdown()
	model.width, model.height, model.ready = 100, 40, true
	svc, _ := model.app.Service("external-stack")
	model.app.SetServiceStatusForTest(svc.Name, config.StatusRunning)
	svc.State.Status = config.StatusRunning

	plain := ansi.Strip(model.renderConfirmQuitView())
	for _, expected := range []string{
		"No managed processes will be stopped.",
		"⚠ WILL REMAIN RUNNING AFTER KRANZ EXITS",
		"external-stack",
		"[Enter/y] Stop runtime and quit",
		"[d]       Detach and keep runtime running",
	} {
		if !strings.Contains(plain, expected) {
			t.Errorf("quit confirmation does not contain %q:\n%s", expected, plain)
		}
	}
}

func TestQuitConfirmationEmphasizesRetainedDetachedResources(t *testing.T) {
	model := NewModel(&config.Config{Project: "Exit plan"}, "test")
	defer model.Shutdown()

	lines := appendQuitRetainedResources(nil, []string{"external-stack"})
	if len(lines) != 2 {
		t.Fatalf("retained resource block has %d lines, want 2", len(lines))
	}
	if lines[0] != StartingBadgeStyle.Render("⚠ WILL REMAIN RUNNING AFTER KRANZ EXITS") {
		t.Fatalf("retained resource heading is not warning-emphasized: %q", lines[0])
	}
	if lines[1] != "  "+shutdownValueStyle().Render("external-stack") {
		t.Fatalf("retained resource name is not bold: %q", lines[1])
	}
}

func TestThemeSummaryHighlightsCurrentValues(t *testing.T) {
	line := renderThemeSetting("Theme", "SELECTED · Nord")
	if ansi.Strip(line) != "Theme: SELECTED · Nord" {
		t.Fatalf("theme summary styling changed text: %q", ansi.Strip(line))
	}
	if !strings.Contains(line, HelpKeyStyle.Render("SELECTED · Nord")) {
		t.Fatalf("theme summary value is not highlighted: %q", line)
	}
}

func TestThemeSummaryUsesSelectedThemeAccentForItsName(t *testing.T) {
	model := newTestModel()
	defer model.Shutdown()
	model.openThemePicker()
	model.themeUseProject = false
	model.previewThemePicker()

	line := model.renderThemePickerThemeSetting(model.cfg.UI.Theme)
	_, name, ok := strings.Cut(model.themePickerThemeLabel(model.cfg.UI.Theme), " · ")
	if !ok {
		t.Fatal("theme picker label does not contain a theme name")
	}
	want := lipgloss.NewStyle().
		Foreground(lipgloss.Color(model.activeTheme.AccentText)).
		Bold(true).
		Render(name)
	if !strings.Contains(line, want) {
		t.Fatalf("selected theme name does not use its accent: %q", line)
	}
}

func TestApplicationHeaderStartsOneCellFromTheEdge(t *testing.T) {
	model := newTestModel()
	defer model.Shutdown()
	model.width = 100
	header := ansi.Strip(model.renderHeader())
	if !strings.HasPrefix(header, " KRANZ") || strings.HasPrefix(header, "  KRANZ") {
		t.Fatalf("header starts at the wrong column: %q", header)
	}
}

func TestHelpWrapsDescriptionsAndScrollsWithoutTruncatingThem(t *testing.T) {
	model := newTestModel()
	defer model.Shutdown()
	model.width, model.height, model.ready = 80, 24, true
	model.showHelpTopic(0)
	body := ansi.Strip(strings.Join(model.helpBodyLines(), "\n"))
	for _, description := range []string{
		"Focus Services, Details, or Logs; 1 toggles Services/Tags when already focused",
		"Pin the current run; if a pin exists, unpin it from any panel",
		"Open regex search; Tab switches filter/highlight",
		"Open the theme and appearance picker",
	} {
		if rebuilt := strings.Join(wrapHelpText(description, 24), " "); rebuilt != description {
			t.Errorf("wrapped help rebuilt %q as %q", description, rebuilt)
		}
	}
	if strings.Contains(body, "…") {
		t.Fatalf("help still truncates descriptions:\n%s", body)
	}
	widest := 0
	for _, line := range model.helpBodyLines() {
		width := lipgloss.Width(line)
		widest = max(widest, width)
		if width > 64 {
			t.Fatalf("help line width = %d, want at most 64: %q", width, ansi.Strip(line))
		}
	}
	if widest < 60 {
		t.Fatalf("help became unnecessarily narrow: widest line = %d", widest)
	}
	model.help.page = helpContents
	contents := ansi.Strip(strings.Join(model.helpBodyLines(), "\n"))
	model.help.page = helpTopic
	lastSection := -1
	for _, section := range []string{
		"Open views", "Navigation", "Services & actions", "Action parameters",
		"Parameter form", "Dependency viewer", "Resources", "Logs & run history",
		"Run list", "Log search", "Select & copy logs", "Appearance picker", "Application",
	} {
		index := strings.Index(contents, section+"  ")
		if index <= lastSection {
			t.Fatalf("help section %q missing or out of order:\n%s", section, contents)
		}
		lastSection = index
	}

	model.mode = ModeHelp
	initial := ansi.Strip(model.renderHelpView())
	title, heading := strings.Index(initial, "Open views"), strings.Index(initial, "Monitoring")
	if title < 0 || heading < title || strings.Count(initial[title:heading], "\n") != 2 {
		t.Fatalf("expected one blank row before the first group in the topic:\n%s", initial)
	}
	for _, shortcut := range []string{"Ctrl+P", "Shift+P"} {
		if !strings.Contains(initial, shortcut) {
			t.Fatalf("resource shortcut %q is missing from the first help page", shortcut)
		}
	}
	if !strings.Contains(initial, "[Esc] Sections") || !strings.Contains(initial, "[/] Search") || lipgloss.Height(model.renderHelpView()) != model.height {
		t.Fatalf("scrollable help layout is invalid:\n%s", initial)
	}
	for index, section := range helpSections() {
		if section.title == "Resources" {
			model.showHelpTopic(index)
			break
		}
	}
	resources := ansi.Strip(strings.Join(model.helpBodyLines(), "\n"))
	offset := -1
	for _, heading := range []string{"Navigate", "Live updates and charts", "Filter and sort"} {
		index := strings.Index(resources, heading+"\n")
		if index <= offset {
			t.Fatalf("Resources group %q is missing or out of order:\n%s", heading, resources)
		}
		offset = index
	}
	matches := ansi.Strip(strings.Join(searchHelpLines(helpSections(), "filter and sort", model.helpWidth()), "\n"))
	if !strings.Contains(matches, "Toggle active-only filtering") || strings.Contains(matches, "Pause or resume") {
		t.Fatalf("group search should find commands from the matching group:\n%s", matches)
	}

	model.width = 42
	model.showHelpTopic(2)
	if model.maxHelpOffset() == 0 {
		t.Fatal("the long services topic should scroll in a narrow terminal")
	}
	for range model.maxHelpOffset() {
		_, _ = model.handleKeyMsg(tea.KeyMsg{Type: tea.KeyDown})
	}
	if model.help.offset != model.maxHelpOffset() {
		t.Fatalf("help offset = %d, want %d", model.help.offset, model.maxHelpOffset())
	}
}

func TestHelpSectionsAndLiveSearch(t *testing.T) {
	m := newTestModel()
	defer m.Shutdown()
	m.ready, m.width, m.height = true, 80, 24
	m.handleKeyMsg(keyMessage("?"))
	view := func() string { return ansi.Strip(m.View()) }

	initial := view()
	title, search := strings.Index(initial, "Kranz Help"), strings.Index(initial, "Search Keys")
	if title < 0 || search < title || strings.Count(initial[title:search], "\n") != 2 {
		t.Fatalf("expected one blank row between the help title and search:\n%s", initial)
	}
	if got := initial; m.help.page != helpContents || !strings.Contains(got, "Search Keys, commands or sections") ||
		!strings.Contains(got, "Open views") || !strings.Contains(got, "Panels, tabs and focus") ||
		!strings.Contains(got, "[Enter] Open") {
		t.Fatalf("help should open the section list with its search field ready:\n%s", got)
	}
	m.handleKeyMsg(keyMessage("p"))
	if got := view(); m.help.page != helpSearch || !strings.Contains(got, "Switch to another local Kranz runtime") {
		t.Fatal("typing in the section list should search immediately")
	}
	m.handleKeyMsg(keyMessage("ctrl+u"))
	if m.help.page != helpContents {
		t.Fatal("clearing a search started from the list should show the full section list")
	}
	m.handleKeyMsg(keyMessage("down"))
	m.handleKeyMsg(keyMessage("enter"))
	if got := view(); m.help.page != helpTopic || !strings.Contains(got, "Navigation") ||
		strings.Contains(got, "Open the Resources list") {
		t.Fatal("Enter should open the selected topic")
	}

	clickRenderedText(t, m, "[/] Search")
	m.handleKeyMsg(keyMessage("SHIFT+P"))
	if got := view(); m.help.page != helpSearch || !strings.Contains(got, "Shift+P") ||
		!strings.Contains(got, "Show CPU, memory and PIDs") || strings.Contains(got, "Open the Resources list") {
		t.Fatalf("search should find a shortcut in another topic and omit unrelated entries:\n%s", got)
	}
	m.handleKeyMsg(keyMessage("ctrl+u"))
	m.handleKeyMsg(keyMessage("p"))
	if got := view(); !strings.Contains(got, "Switch to another local Kranz runtime") || strings.Contains(got, "Shift+P") {
		t.Fatal("an exact shortcut should show only its bindings")
	}
	m.handleKeyMsg(keyMessage("ctrl+u"))
	m.handleKeyMsg(keyMessage("interval refresh"))
	if got := view(); !strings.Contains(got, "Resources") || !strings.Contains(got, "Cycle the refresh interval") {
		t.Fatal("search should match description words in either order")
	}
	m.handleKeyMsg(keyMessage("ctrl+u"))
	m.handleKeyMsg(keyMessage("no-such-shortcut"))
	if got := view(); !strings.Contains(got, "No matching shortcuts.") {
		t.Fatal("search should show a clear no-results state")
	}
	m.handleKeyMsg(keyMessage("esc"))
	if got := view(); m.help.page != helpTopic || !strings.Contains(got, "Navigation") {
		t.Fatal("Esc in search should return to the previous topic")
	}
	clickRenderedText(t, m, "[Esc] Sections")
	if got := view(); m.help.page != helpContents || !strings.Contains(got, "› Navigation") ||
		!strings.Contains(got, "[Esc] Close") {
		t.Fatal("Esc from a topic should return to its selected row in the section list")
	}
	clickRenderedText(t, m, "Filter and highlight")
	if got := view(); m.help.page != helpTopic || !strings.Contains(got, "Open regex search") {
		t.Fatal("clicking anywhere on a topic row should open it")
	}
	m.handleKeyMsg(keyMessage("esc"))
	if got := view(); m.help.page != helpContents || !strings.Contains(got, "› Log search") {
		t.Fatal("Esc should keep the topic selected in the section list")
	}
	m.handleKeyMsg(keyMessage("esc"))
	if m.mode != ModeNormal {
		t.Fatal("Esc in the section list should close help")
	}
}

func TestHelpKeepsSelectedSectionVisibleInShortTerminal(t *testing.T) {
	m := newTestModel()
	defer m.Shutdown()
	m.ready, m.width, m.height = true, 42, 18
	m.openHelp()
	for range len(helpSections()) {
		m.handleHelpKeys(keyMessage("down"))
	}
	got := ansi.Strip(m.View())
	if !strings.Contains(got, "› Application") || !strings.Contains(got, "[Esc] Close") {
		t.Fatalf("the menu should show its selected topic and footer on a short terminal:\n%s", got)
	}
}

func TestHelpUsesOneWideColumnAndRespectsTerminalBackground(t *testing.T) {
	defer func() { _, _ = ApplyTheme(DefaultTheme, "") }()
	dark := true
	model := NewModelWithOptions(&config.Config{
		Project: "Terminal", UI: config.UIConfig{Theme: "forest", Background: backgroundTerminal},
		Services: map[string]config.Service{"api": {Command: "exit 0"}},
	}, "test", ModelOptions{DarkBackground: &dark})
	defer model.Shutdown()
	model.width, model.height, model.ready = 120, 32, true
	model.showHelpTopic(0)

	widest := 0
	for _, line := range model.helpBodyLines() {
		widest = max(widest, lipgloss.Width(line))
		plain := ansi.Strip(line)
		if strings.Contains(plain, "1 / 2 / 3") && strings.Contains(plain, "Ctrl+T") {
			t.Fatalf("help still renders two shortcut columns: %q", plain)
		}
	}
	if widest < 74 || widest > 78 {
		t.Fatalf("help body width = %d, want compact 74–78 cell range", widest)
	}
	if got := model.helpVisibleBodyHeight(); got < 16 {
		t.Fatalf("help visible body height = %d, want room for at least 16 rows", got)
	}
	if reflect.DeepEqual(HelpSectionStyle.GetForeground(), HelpKeyStyle.GetForeground()) {
		t.Fatal("help section headers still use the shortcut accent color")
	}
	if !reflect.DeepEqual(ModalStyle.GetBackground(), lipgloss.Color(model.activeTheme.SurfaceAlt)) {
		t.Fatalf("terminal-owned help background = %#v, want modal surface %s", ModalStyle.GetBackground(), model.activeTheme.SurfaceAlt)
	}
	if !reflect.DeepEqual(ModalTitleStyle.GetBackground(), lipgloss.Color(model.activeTheme.SurfaceAlt)) {
		t.Fatalf("terminal-owned help title background = %#v, want modal surface %s", ModalTitleStyle.GetBackground(), model.activeTheme.SurfaceAlt)
	}

	painted, err := ApplyTheme(DefaultTheme, "")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(ModalStyle.GetBackground(), lipgloss.Color(painted.SurfaceAlt)) {
		t.Fatalf("painted help background = %#v, want %s", ModalStyle.GetBackground(), painted.SurfaceAlt)
	}
}

func TestManualConfigReloadReconcilesModel(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "kranz.yaml")
	write := func(command string) {
		t.Helper()
		data := "project: Reload Test\nservices:\n  api:\n    command: " + command + "\n"
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("sleep 60")
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	model := NewModelWithOptions(cfg, "test", ModelOptions{ConfigPaths: []string{path}})
	defer model.Shutdown()
	write("sleep 61")
	command := model.reloadConfig(true)
	if command == nil {
		t.Fatal("manual reload did not schedule a command")
	}
	message := command().(configReloadMsg)
	_, _ = model.handleConfigReload(message)
	if message.err != nil {
		t.Fatalf("reload message error = %v", message.err)
	}
	if got := model.FocusedService().Config.Command; got != "sleep 61" {
		t.Fatalf("reloaded command = %q", got)
	}
}

func TestComposedReloadShowsNewActionsWhileServiceUpdateIsPending(t *testing.T) {
	t.Setenv("TERM", "dumb")
	directory := t.TempDir()
	root := filepath.Join(directory, "kranz.yaml")
	child := filepath.Join(directory, "backend.yaml")
	write := func(path, contents string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	initial := testutil.Script(t, "sleep", "60s")
	updated := testutil.Script(t, "sleep", "61s")
	write(root, "project: Reload Test\ninclude: [{path: backend.yaml}]\n")
	write(child, "services:\n  api:\n    command: "+testutil.YAMLScalar(initial)+"\n    actions:\n      check: {command: 'exit 0'}\n")
	options := config.LoadOptions{Directory: directory}
	cfg, err := config.Compose(options)
	if err != nil {
		t.Fatal(err)
	}
	local := app.NewLocal(cfg, nil, app.Options{LoadOptions: &options})
	model := NewModelWithOptions(cfg, "test", ModelOptions{App: local})
	defer model.Shutdown()
	if err := local.StartServicesContext(t.Context(), []string{"api"}); err != nil {
		t.Fatal(err)
	}
	before, _ := local.Service("api")
	if !model.toggleFocusedActionOwner() {
		t.Fatal("could not expand service actions")
	}

	write(child, "services:\n  api:\n    command: "+testutil.YAMLScalar(updated)+"\n    actions:\n      verify: {command: 'exit 0'}\n      check: {command: 'exit 0'}\n")
	_, reload := model.Update(tea.KeyMsg{Type: tea.KeyCtrlL})
	if reload == nil {
		t.Fatal("Ctrl+L did not schedule a reload")
	}
	event := reload()
	message, ok := event.(configReloadMsg)
	if !ok {
		t.Fatalf("Ctrl+L returned %T, want configReloadMsg", event)
	}
	if message.err != nil || len(message.result.Pending) != 1 {
		t.Fatalf("expected one pending service update, got %#v", message)
	}
	model.Update(message)

	rows := model.serviceListRows()
	if len(rows) != 3 || rows[1].Action.Name != "verify" || rows[2].Action.Name != "check" {
		t.Fatal("the expanded list did not show the reloaded actions in YAML order")
	}
	after, _ := local.Service("api")
	if after.Config.Command != initial || after.State.PID != before.State.PID {
		t.Fatal("reload changed the running process")
	}
	if got := after.Config.ActionNames(); !reflect.DeepEqual(got, []string{"verify", "check"}) {
		t.Fatalf("service snapshot action order = %v", got)
	}
	fields := make(map[string]any)
	for _, entry := range local.Config().Provenance {
		fields[entry.FieldPath] = entry.EffectiveValue
	}
	if fields["services.api.command"] != initial || fields["services.api.actions.verify.command"] != "exit 0" {
		t.Fatalf("command provenance does not match the accepted config: %v", fields)
	}
	if _, err := local.RunAction(t.Context(), rows[1].Action); err != nil {
		t.Fatalf("new action could not be run: %v", err)
	}
}

func TestExternalConfigReloadReconcilesModelWithoutOpeningModal(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "kranz.yaml")
	initial := "project: Reload Test\nservices:\n  api:\n    command: sleep 60\n"
	if err := os.WriteFile(path, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	model := NewModelWithOptions(cfg, "test", ModelOptions{ConfigPaths: []string{path}})
	defer model.Shutdown()
	updated := "project: Reload Test\nservices:\n  api:\n    command: sleep 61\n"
	if err := os.WriteFile(path, []byte(updated), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := model.app.Reload(true); err != nil {
		t.Fatal(err)
	}
	message := model.checkConfigChanges()().(configChangedMsg)
	model.Update(message)
	if model.mode != ModeNormal || model.configGeneration != 2 || model.cfg.Services["api"].Command != "sleep 61" {
		t.Fatal("external reload was not reconciled")
	}
}

func TestCtrlLWaitsForPassiveConfigCheck(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "kranz.yaml")
	initial := "project: Reload Test\nservices:\n  api:\n    command: sleep 60\n"
	if err := os.WriteFile(path, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	model := NewModelWithOptions(cfg, "test", ModelOptions{ConfigPaths: []string{path}})
	defer model.Shutdown()
	check := model.checkConfigChanges()
	if check == nil {
		t.Fatal("passive check was not scheduled")
	}
	if command := model.reloadConfig(true); command != nil || !model.reloadRequested {
		t.Fatal("Ctrl+L was not queued during the check")
	}
	_, command := model.Update(check())
	if command == nil || model.reloadRequested {
		t.Fatal("queued Ctrl+L was not resumed")
	}
	if result, ok := command().(configReloadMsg); !ok || result.err != nil {
		t.Fatalf("queued reload result = %#v", result)
	}
}

func TestConfigReloadConfirmsRemovalOfRunningService(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "kranz.yaml")
	sleep := testutil.YAMLScalar(testutil.Script(t, "sleep", "60s"))
	write := func(includeRemoved bool) {
		t.Helper()
		content := "project: Reload Test\nservices:\n  kept:\n    command: " + sleep + "\n"
		if includeRemoved {
			content += "  removed:\n    command: " + sleep + "\n"
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(true)
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	model := NewModelWithOptions(cfg, "test", ModelOptions{ConfigPaths: []string{path}})
	defer model.Shutdown()
	if err := model.app.StartServicesContext(t.Context(), []string{"removed"}); err != nil {
		t.Fatal(err)
	}
	model.refreshServices()
	model.selected["removed"] = true
	write(false)
	preview := func() configReloadPreviewMsg {
		t.Helper()
		msg, ok := model.reloadConfig(true)().(configReloadPreviewMsg)
		if !ok || len(msg.removed) != 1 || msg.removed[0] != "removed" {
			t.Fatalf("reload preview = %#v", msg)
		}
		model.handleConfigReloadPreview(msg)
		return msg
	}
	preview()
	model.handleConfirmConfigReloadKeys(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	if _, exists := model.app.Service("removed"); !exists || model.configGeneration != 1 {
		t.Fatal("cancelled reload changed the runtime")
	}
	model.lastConfigCheck = time.Time{}
	if check := model.checkConfigChanges(); check == nil {
		t.Fatal("config change check was not scheduled")
	} else if message := check().(configChangedMsg); !message.changed || message.err != nil {
		t.Fatalf("cancelled change was not detected: %#v", message)
	} else {
		model.Update(message)
	}
	if model.mode != ModeNormal || !model.configChanged || model.configGeneration != 1 {
		t.Fatal("background check applied config or opened confirmation")
	}
	if !strings.Contains(ansi.Strip(model.contextMessage()), "Ctrl+L to apply") {
		t.Fatal("changed config is not visible in the status bar")
	}
	preview()
	model.width, model.height, model.ready = 100, 30, true
	plain := ansi.Strip(model.renderConfirmConfigReloadView())
	for _, phrase := range []string{"removed", "WILL REMAIN RUNNING AFTER CONFIG RELOAD", "disappear from the list", "Stop listed services, then apply config", "Keep listed services running and apply config", "Keep current config"} {
		if !strings.Contains(plain, phrase) {
			t.Fatalf("confirmation omitted %q: %q", phrase, plain)
		}
	}
	_, command := model.handleConfirmConfigReloadKeys(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'k'}})
	message := command().(configReloadMsg)
	if message.err != nil {
		t.Fatal(message.err)
	}
	model.handleConfigReload(message)
	if _, exists := model.app.Service("removed"); !exists {
		t.Fatal("keep-running choice stopped the service")
	}
	if len(model.services) != 1 || model.services[0].Name != "kept" {
		t.Fatalf("removed service is still visible: %#v", model.services)
	}
	if model.selected["removed"] {
		t.Fatal("removed service is still selected")
	}
	model.refreshServices()
	if len(model.services) != 1 || model.services[0].Name != "kept" {
		t.Fatal("periodic refresh restored the removed service")
	}
	model.lastConfigCheck = time.Time{}
	if check := model.checkConfigChanges(); check == nil {
		t.Fatal("config change check was not scheduled")
	} else if message := check().(configChangedMsg); message.changed || message.err != nil {
		t.Fatalf("applied config still appears changed: %#v", message)
	}
	preview()
	_, command = model.handleConfirmConfigReloadKeys(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}})
	message = command().(configReloadMsg)
	if message.err != nil {
		t.Fatal(message.err)
	}
	model.handleConfigReload(message)
	if _, exists := model.app.Service("removed"); exists {
		t.Fatal("stop-and-reload choice kept the removed service")
	}
}

func TestConfigReloadUpdatesPortHintsWithoutConfirmation(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "kranz.yaml")
	sleep := testutil.YAMLScalar(testutil.Script(t, "sleep", "60s"))
	write := func(declared bool) {
		t.Helper()
		content := "project: Reload Test\nservices:\n  api:\n    command: " + sleep + "\n"
		if declared {
			content += "    ports: [45000]\n"
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(true)
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	model := NewModelWithOptions(cfg, "test", ModelOptions{ConfigPaths: []string{path}})
	defer model.Shutdown()
	if err := model.app.StartServicesContext(t.Context(), []string{"api"}); err != nil {
		t.Fatal(err)
	}
	write(false)
	message, ok := model.reloadConfig(true)().(configReloadMsg)
	if !ok || message.err != nil || len(message.result.Pending) != 0 {
		t.Fatalf("port-only reload required confirmation: %#v", message)
	}
	model.handleConfigReload(message)
	if ports := model.FocusedService().Config.Ports; len(ports) != 0 {
		t.Fatalf("declared ports remained after reload: %v", ports)
	}
}

func TestConfigReloadDoesNotClaimUnstoppableServiceWasStopped(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "kranz.yaml")
	initial := "project: Reload Test\nservices:\n  external:\n    supervision: detached\n    lifecycle:\n      start:\n        command: exit 0\n"
	if err := os.WriteFile(path, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	model := NewModelWithOptions(cfg, "test", ModelOptions{ConfigPaths: []string{path}})
	defer model.Shutdown()
	if err := model.app.StartServicesContext(t.Context(), []string{"external"}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("project: Reload Test\nservices:\n  placeholder:\n    command: exit 0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	rawPreview := model.reloadConfig(true)()
	preview, ok := rawPreview.(configReloadPreviewMsg)
	if !ok || len(preview.removed) != 1 {
		t.Fatalf("reload preview = %T %#v", rawPreview, rawPreview)
	}
	model.handleConfigReloadPreview(preview)
	_, command := model.handleConfirmConfigReloadKeys(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}})
	message := command().(configReloadMsg)
	if message.err == nil {
		t.Fatal("unstoppable service was silently accepted as stopped")
	}
	if _, exists := model.app.Service("external"); !exists {
		t.Fatal("failed stop applied the config anyway")
	}
}

func TestProcfileAndDotenvReloadReconcileModel(t *testing.T) {
	directory := t.TempDir()
	procfilePath := filepath.Join(directory, "Procfile")
	dotenvPath := filepath.Join(directory, ".env")
	writeProcfile := func(command string) {
		t.Helper()
		if err := os.WriteFile(procfilePath, []byte("api: "+command+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeDotenv := func(value string) {
		t.Helper()
		if err := os.WriteFile(dotenvPath, []byte("RELOAD_VALUE="+value+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	writeProcfile("sleep 60")
	writeDotenv("one")
	cfg, err := config.Load(procfilePath)
	if err != nil {
		t.Fatal(err)
	}
	model := NewModelWithOptions(cfg, "test", ModelOptions{ConfigPaths: []string{procfilePath}})
	defer model.Shutdown()
	watchPaths := model.app.Project().WatchPaths
	if !containsPath(watchPaths, procfilePath) || !containsPath(watchPaths, dotenvPath) {
		t.Fatalf("watch paths = %v", watchPaths)
	}

	writeProcfile("sleep 61")
	reloadModelForTest(t, model)
	if got := model.FocusedService().Config.Command; got != "sleep 61" {
		t.Fatalf("reloaded command = %q", got)
	}

	writeDotenv("two")
	reloadModelForTest(t, model)
	if got := model.FocusedService().Config.Env["RELOAD_VALUE"]; got != "two" {
		t.Fatalf("reloaded dotenv value = %q", got)
	}
}

func reloadModelForTest(t *testing.T, model *Model) {
	t.Helper()
	command := model.reloadConfig(true)
	if command == nil {
		t.Fatal("reload did not schedule a command")
	}
	message := command().(configReloadMsg)
	_, _ = model.handleConfigReload(message)
	if message.err != nil {
		t.Fatalf("reload message error = %v", message.err)
	}
}

func containsPath(paths []string, want string) bool {
	for _, path := range paths {
		if path == want {
			return true
		}
	}
	return false
}

func TestCtrlOSchedulesCommandShell(t *testing.T) {
	t.Setenv("SHELL", "")
	model := newTestModel()
	defer model.Shutdown()
	_, command := model.handleKeyMsg(tea.KeyMsg{Type: tea.KeyCtrlO})
	if command == nil {
		t.Fatal("Ctrl+O did not schedule a command shell handoff")
	}
}

func TestDisplayVersionLabelsDevelopmentBuild(t *testing.T) {
	if got := displayVersion("dev"); got != "dev build" {
		t.Fatalf("displayVersion(dev) = %q", got)
	}
	if got := displayVersion("v1.2.3"); got != "v1.2.3" {
		t.Fatalf("displayVersion(v1.2.3) = %q", got)
	}
}

type fakePortChecker struct {
	details map[int]*config.PortInfo
}

func (f fakePortChecker) CheckPort(portNumber int) (*config.PortInfo, error) {
	return f.details[portNumber], nil
}

func (f fakePortChecker) CheckPorts([]int) (map[int]*config.PortInfo, error) {
	return f.details, nil
}

func newTestModel() *Model {
	return NewModel(&config.Config{
		Project: "Test Project",
		Services: map[string]config.Service{
			"api":    {Command: "exit 0", Dir: ".", Ports: []int{8080}, Tags: []string{"backend"}},
			"worker": {Command: "exit 0", Dir: ".", DependsOn: []string{"api"}, Tags: []string{"jobs"}},
		},
	}, "test")
}

func appendTestLog(model *Model, name, line string) {
	model.app.AppendLogForTest(name, line)
	model.refreshLogCache(app.ServiceRunTarget(name))
}

func appendTestLogAt(model *Model, name string, captured time.Time, line string) {
	model.app.AppendLogAtForTest(name, captured, line)
	model.refreshLogCache(app.ServiceRunTarget(name))
}

func pressKey(model *Model, character rune) {
	_, _ = model.handleKeyMsg(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{character}})
}

func clickRenderedText(t *testing.T, model *Model, label string) tea.Cmd {
	t.Helper()
	for y, line := range strings.Split(ansi.Strip(model.View()), "\n") {
		if index := strings.Index(line, label); index >= 0 {
			x := lipgloss.Width(line[:index])
			_, command := model.handleMouseMsg(tea.MouseMsg{
				X: x, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft,
			})
			return command
		}
	}
	t.Fatalf("visible control %q not found:\n%s", label, ansi.Strip(model.View()))
	return nil
}

func TestSelectAllSkipsDisabledServices(t *testing.T) {
	model := NewModel(&config.Config{Project: "Batch", Services: map[string]config.Service{
		"api":  {Command: "sleep 60", Dir: ".", Shell: "sh"},
		"web":  {Command: "sleep 60", Dir: ".", Shell: "sh"},
		"demo": {Command: "sleep 60", Dir: ".", Shell: "sh", Disabled: true},
	}}, "test")
	model.toggleAllSelection()
	if len(model.selected) != 2 || model.selected["demo"] {
		t.Fatalf("select all = %#v, want only the enabled services", model.selected)
	}
	// Selecting all twice clears the selection rather than latching it on.
	model.toggleAllSelection()
	if len(model.selected) != 0 {
		t.Fatalf("second select all = %#v, want an empty selection", model.selected)
	}
}

func TestCtrlLShowsProgressFailureAndRetry(t *testing.T) {
	t.Setenv("TERM", "dumb") // Disable the independent terminal background probe.
	path := filepath.Join(t.TempDir(), "kranz.yaml")
	write := func(content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("project: Shop\nservices:\n  api: {command: sleep 1}\n")
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	m := NewModelWithOptions(cfg, "test", ModelOptions{ConfigPaths: []string{path}})
	defer m.Shutdown()
	m.width, m.height, m.ready = 120, 28, true
	write("project: Shop\nservices: [")
	m.Update(m.checkConfigChanges()())
	if !m.configChanged || m.configReloading {
		t.Fatal("passive check should only flag the edit")
	}
	reload := func() {
		t.Helper()
		_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlL})
		header := ansi.Strip(m.renderHeader())
		if cmd == nil || !strings.Contains(header, "RELOADING CONFIG") || strings.Contains(header+m.contextMessage(), "Ctrl+L") {
			t.Fatalf("missing reload progress: %q", header)
		}
		m.Update(cmd())
	}
	reload()
	if m.mode != ModeNotifications || !strings.Contains(ansi.Strip(m.View()), "Reload failed") || !m.configChanged || m.configReloading {
		t.Fatal("failed reload did not show the error and retain the pending edit")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	write("project: Shop\nservices:\n  api: {command: sleep 2}\n")
	reload()
	if m.configChanged || m.configReloading || m.cfg.Services["api"].Command != "sleep 2" {
		t.Fatal("retry did not apply the corrected configuration")
	}
}
