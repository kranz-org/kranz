package ui

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/kranz-org/kranz/internal/app"
	"github.com/kranz-org/kranz/internal/config"
	"github.com/kranz-org/kranz/internal/testutil"
)

func selectionTestModel(t *testing.T, lines ...string) *Model {
	t.Helper()
	m := newTestModel()
	t.Cleanup(func() { _ = m.Shutdown() })
	m.width, m.height, m.ready = 100, 24, true
	m.panelFocus = panelLogs
	for _, line := range lines {
		appendTestLog(m, "api", line)
	}
	return m
}
func selectAllSnapshot(m *Model) {
	m.beginLogSelection()
	if m.logSelection != nil {
		_, _ = m.handleKeyMsg(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'A'}})
	}
}
func mouseSelection(m *Model, x, y int, action tea.MouseAction) {
	_, _ = m.Update(tea.MouseMsg{X: x, Y: y, Action: action, Button: tea.MouseButtonLeft})
}

func TestLogSelectionExactTextFrozenAfterIncomingAndEviction(t *testing.T) {
	m := selectionTestModel(t, "\x1b[31mfailed\x1b[0m", "\t at connect (client.js:42)", "https://example.test/a?q=1")
	selectAllSnapshot(m)
	s := m.logSelection
	want := "failed\n\t at connect (client.js:42)\nhttps://example.test/a?q=1"
	if s.text() != want {
		t.Fatalf("text=%q", s.text())
	}
	appendTestLog(m, "api", "new output")
	// Cache retention compacts its backing slice in place. The snapshot must own
	// readable text rather than a slice alias to those mutable entry structs.
	entries := m.logEntries[s.target]
	for i := range entries {
		entries[i] = config.LogEntry{Sequence: uint64(100 + i), Raw: "replacement"}
	}
	m.logEntries[s.target] = entries[len(entries)-1:]
	if s.text() != want {
		t.Fatalf("frozen text changed=%q", s.text())
	}
	_, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 20})
	_, _ = m.handleKeyMsg(keyMessage("w"))
	_ = m.View()
	if s.text() != want {
		t.Fatal("resize/wrap changed payload")
	}
	_, _ = m.handleKeyMsg(keyMessage("esc"))
	if m.logSelection != nil || !m.followMode {
		t.Fatal("Done did not restore follow")
	}
}
func TestLogSelectionMouseSubstringAndReverse(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		m := selectionTestModel(t, "prefix https://example.test/path suffix")
		x := m.dashboardLeftWidth() + 1
		y := 2
		a, b := x+7, x+31
		if reverse {
			a, b = b, a
		}
		mouseSelection(m, a, y, tea.MouseActionPress)
		if m.logSelection == nil || m.logSelection.active {
			t.Fatal("press must capture without selection")
		}
		mouseSelection(m, b, y, tea.MouseActionMotion)
		mouseSelection(m, 0, 0, tea.MouseActionRelease)
		if got := m.logSelection.text(); got != "https://example.test/path" {
			t.Fatalf("reverse=%v text=%q", reverse, got)
		}
		if m.logSelection.dragging {
			t.Fatal("release outside left drag active")
		}
	}
}

func TestLogSelectionDragThroughShortAndEmptyRowPadding(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		t.Run(map[bool]string{false: "forward", true: "reverse"}[reverse], func(t *testing.T) {
			m := selectionTestModel(t, "long first line", "short", "", "last")
			x := m.dashboardLeftWidth() + 1
			startY := 2
			if reverse {
				startY = 5
			}
			mouseSelection(m, x+1, startY, tea.MouseActionPress)
			for _, row := range []int{1, 2} {
				mouseSelection(m, m.width-2, 2+row, tea.MouseActionMotion)
				s := m.logSelection
				if s == nil || !s.active || s.cursor.line != row || s.cursor.offset != len(s.lines[row].text) {
					t.Fatalf("drag did not reach end of row %d", row)
				}
			}
			mouseSelection(m, m.width-2, 4, tea.MouseActionRelease)
			want := "ong first line\nshort\n"
			if reverse {
				want = "\nla"
			}
			if got := m.logSelection.text(); got != want {
				t.Fatalf("text=%q; want %q", got, want)
			}
		})
	}
}

func TestLogSelectionDragPaddingRespectsWrappedRowEnd(t *testing.T) {
	m := selectionTestModel(t, "start", strings.Repeat("x", 100))
	m.wrapLogs = true
	x := m.dashboardLeftWidth() + 1
	mouseSelection(m, x, 2, tea.MouseActionPress)
	s := m.logSelection
	rows := s.rows(m.currentLogContentWidth(), true)
	last := len(rows) - 1
	mouseSelection(m, m.width-2, 2+last, tea.MouseActionMotion)
	if s.cursor != (logPoint{rows[last].line, rows[last].visual.end}) {
		t.Fatal("wrapped padding mapped to wrong source offset")
	}
	if s.text() != "start\n"+strings.Repeat("x", 100) {
		t.Fatal("wrapped drag omitted source text")
	}
}

func TestLogSelectionShiftClickPaddingAndRemovedSave(t *testing.T) {
	m := selectionTestModel(t, "first", "short")
	selectAllSnapshot(m)
	s := m.logSelection
	s.fullLines = false
	s.anchor, s.cursor = logPoint{0, 0}, logPoint{0, 2}
	_, _ = m.Update(tea.MouseMsg{X: m.width - 2, Y: 3, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, Shift: true})
	if s.text() != "first\nshort" {
		t.Fatal("Shift-click padding did not extend selection")
	}
	_, cmd := m.handleKeyMsg(keyMessage("ctrl+s"))
	if cmd != nil || m.logSelection != s || strings.Contains(ansi.Strip(m.View()), "Save") {
		t.Fatal("removed save action changed selection or remains visible")
	}
}

func TestLogSelectionClickDoubleTripleAndMetadata(t *testing.T) {
	m := selectionTestModel(t, "head https://example.test/path tail")
	x, y := m.dashboardLeftWidth()+1+10, 2
	mouseSelection(m, x, y, tea.MouseActionPress)
	mouseSelection(m, x, y, tea.MouseActionRelease)
	if m.logSelection != nil {
		t.Fatal("plain click froze logs")
	}
	mouseSelection(m, x, y, tea.MouseActionPress)
	mouseSelection(m, x, y, tea.MouseActionRelease)
	if m.logSelection == nil || m.logSelection.text() != "https://example.test/path" {
		t.Fatal("double click did not select token")
	}
	mouseSelection(m, x, y, tea.MouseActionPress)
	mouseSelection(m, x, y, tea.MouseActionRelease)
	if m.logSelection.text() != "head https://example.test/path tail" {
		t.Fatal("triple click did not select full line")
	}
	m.endLogSelection()
	m.showLogTime = true
	m.logClick = logClickState{}
	mouseSelection(m, m.dashboardLeftWidth()+2, y, tea.MouseActionPress)
	if m.logSelection != nil && m.logSelection.active {
		t.Fatal("metadata click activated selection before dragging")
	}
	mouseSelection(m, m.dashboardLeftWidth()+2, y, tea.MouseActionRelease)
	if m.logSelection != nil {
		t.Fatal("metadata click froze logs")
	}
}

func TestLogSelectionDragStartsInEmptySpace(t *testing.T) {
	for _, start := range []string{"right padding", "empty line", "below logs", "metadata"} {
		t.Run(start, func(t *testing.T) {
			m := selectionTestModel(t, "first", "short", "")
			m.showLogTime = start == "metadata"
			x, y := m.width-2, 3
			want := "first\nshort"
			switch start {
			case "empty line":
				y = 4
				want += "\n"
			case "below logs":
				y = 8
				want += "\n"
			case "metadata":
				x = m.dashboardLeftWidth() + 1
				y = 2
				want = "first\nshort"
			}
			mouseSelection(m, x, y, tea.MouseActionPress)
			if m.logSelection == nil || m.logSelection.active {
				t.Fatal("empty-space press did not prepare a drag")
			}
			toX, toY := m.dashboardLeftWidth()+1, 2
			if start == "metadata" {
				toX, toY = m.width-2, 3
			}
			mouseSelection(m, toX, toY, tea.MouseActionMotion)
			mouseSelection(m, toX, toY, tea.MouseActionRelease)
			if m.logSelection == nil || !m.logSelection.active || m.logSelection.text() != want {
				t.Fatalf("drag from %s did not select expected text", start)
			}
		})
	}
}

func TestLogSelectionRepeatedDragClearAndReselect(t *testing.T) {
	for _, reset := range []string{"esc", "text click", "padding click"} {
		t.Run(reset, func(t *testing.T) {
			m := selectionTestModel(t, "alpha beta", "short")
			x := m.dashboardLeftWidth() + 1
			for cycle := range 5 {
				// Deliberately do not wait for the double-click timeout between
				// gestures or insert keyboard selection to reset mouse state.
				mouseSelection(m, x, 2, tea.MouseActionPress)
				mouseSelection(m, x+4, 2, tea.MouseActionMotion)
				mouseSelection(m, x+4, 2, tea.MouseActionRelease)
				if m.logSelection == nil || m.logSelection.text() != "alpha" {
					t.Fatalf("cycle %d failed to reselect", cycle)
				}
				if reset == "esc" {
					_, _ = m.handleKeyMsg(keyMessage("esc"))
				} else {
					clearX := x
					if reset == "padding click" {
						clearX = m.width - 2
					}
					mouseSelection(m, clearX, 2, tea.MouseActionPress)
					mouseSelection(m, clearX, 2, tea.MouseActionRelease)
				}
				if m.logSelection != nil {
					t.Fatalf("cycle %d failed to clear", cycle)
				}
			}
		})
	}
}
func TestLogSelectionCaptureAtPressAndMissingRelease(t *testing.T) {
	m := selectionTestModel(t, "alpha beta")
	x := m.dashboardLeftWidth() + 1
	mouseSelection(m, x, 2, tea.MouseActionPress)
	appendTestLog(m, "api", "incoming")
	mouseSelection(m, x+4, 2, tea.MouseActionMotion)
	if m.logSelection.text() != "alpha" {
		t.Fatalf("press anchor replaced: %q", m.logSelection.text())
	}
	_, _ = m.Update(tea.BlurMsg{})
	mouseSelection(m, x+8, 2, tea.MouseActionMotion)
	if m.logSelection.text() != "alpha" || m.logSelection.dragging {
		t.Fatal("focus loss retained active drag")
	}
}

func TestLogSelectionPlainClickClearsEverySurface(t *testing.T) {
	for _, surface := range []string{"text", "padding", "empty row", "timestamp", "header", "border", "divider", "footer", "services"} {
		t.Run(surface, func(t *testing.T) {
			m := selectionTestModel(t, "first", "second")
			m.showLogTime = true
			selectAllSnapshot(m)
			s := m.logSelection
			x, y := m.dashboardLeftWidth()+1, 2
			switch surface {
			case "text":
				x += lipgloss.Width(s.lines[0].prefix) + 1
			case "padding":
				x = m.width - 2
			case "empty row":
				y += 3
			case "timestamp":
			case "header":
				y = dashboardHeaderRows
			case "border":
				x = m.width - 1
			case "divider":
				x = m.dashboardLeftWidth()
			case "footer":
				x, y = m.width-1, m.height-1
			case "services":
				x = 1
			}
			mouseSelection(m, x, y, tea.MouseActionPress)
			mouseSelection(m, x, y, tea.MouseActionRelease)
			if m.logSelection != nil {
				t.Fatal("plain click retained selection")
			}
			if !m.followMode {
				t.Fatal("click did not restore follow mode")
			}
		})
	}
}

func TestLogSelectionClickRestoresBrowseAndDisconnectedRecovery(t *testing.T) {
	for _, disconnected := range []bool{false, true} {
		m := selectionTestModel(t, "first", "second")
		m.followMode, m.logPaused, m.logAnchor = false, true, 2
		selectAllSnapshot(m)
		m.logSelection.disconnected = disconnected
		x := m.dashboardLeftWidth() + 1
		mouseSelection(m, x, 2, tea.MouseActionPress)
		mouseSelection(m, x, 2, tea.MouseActionRelease)
		if m.logSelection != nil || m.followMode || !m.logPaused || m.logAnchor != 2 {
			t.Fatal("plain click lost prior browse state")
		}
		if disconnected && m.mode != ModeRuntimeLost {
			t.Fatal("plain click skipped recovery")
		}
	}
}

func TestLogSelectionNewDragReplacesExistingRange(t *testing.T) {
	m := selectionTestModel(t, "alpha beta")
	selectAllSnapshot(m)
	x := m.dashboardLeftWidth() + 1
	mouseSelection(m, x+6, 2, tea.MouseActionPress)
	mouseSelection(m, x+9, 2, tea.MouseActionMotion)
	mouseSelection(m, x+9, 2, tea.MouseActionRelease)
	if m.logSelection == nil || m.logSelection.text() != "beta" || m.logSelection.dragging {
		t.Fatal("new drag did not replace selected text")
	}
}

func TestLogSelectionCopyUsesOnlyEnterAndCleanText(t *testing.T) {
	m := selectionTestModel(t, "``` sample", "second")
	selectAllSnapshot(m)
	var output bytes.Buffer
	m.terminalOutput = NewTerminalOutput(&output)
	for _, key := range []string{"y", "Y"} {
		_, cmd := m.handleKeyMsg(keyMessage(key))
		if cmd != nil || output.Len() != 0 {
			t.Fatalf("removed shortcut %s still copied", key)
		}
	}
	_, cmd := m.handleKeyMsg(keyMessage("enter"))
	if cmd == nil {
		t.Fatal("Enter did not copy")
	}
	const text = "``` sample\nsecond"
	if m.logSelection == nil || m.logSelection.text() != text {
		t.Fatal("copy changed selected text")
	}
	if runtime.GOOS != "windows" {
		_, _ = m.Update(cmd())
		want := "\x1b]52;c;" + base64.StdEncoding.EncodeToString([]byte(text)) + "\a"
		if output.String() != want {
			t.Fatal("copy changed the clipboard payload")
		}
	}
}

func TestLogSelectionKeyboardScopeAndTransitions(t *testing.T) {
	m := selectionTestModel(t, "first", "second", "third")
	_, _ = m.handleKeyMsg(keyMessage("y"))
	if m.logSelection.text() != "third" {
		t.Fatal("keyboard entry did not select last visible line")
	}
	_, _ = m.handleKeyMsg(keyMessage("shift+up"))
	if m.logSelection.text() != "second\nthird" {
		t.Fatalf("range=%q", m.logSelection.text())
	}
	_, _ = m.handleKeyMsg(keyMessage("up"))
	if m.logSelection.text() != "first" {
		t.Fatalf("line replace=%q", m.logSelection.text())
	}
	for _, key := range []string{"s", "r", "S"} {
		_, _ = m.handleKeyMsg(keyMessage(key))
		if m.mode != ModeNormal || m.logSelection == nil {
			t.Fatalf("lifecycle %s escaped selection", key)
		}
	}
	_, _ = m.handleKeyMsg(keyMessage("/"))
	if m.logSelection != nil || m.mode != ModeSearch {
		t.Fatal("search transition retained selection")
	}
}
func TestLogSelectionFilterVersusHighlight(t *testing.T) {
	for _, mode := range []logSearchMode{searchFilter, searchHighlight} {
		m := selectionTestModel(t, "match first", "hidden middle", "match last")
		m.searchMode = mode
		m.searchInput.SetValue("match")
		if !m.applySearchQuery() {
			t.Fatal("query")
		}
		selectAllSnapshot(m)
		got := m.logSelection.text()
		want := "match first\nmatch last"
		if mode == searchHighlight {
			want = "match first\nhidden middle\nmatch last"
		}
		if got != want {
			t.Fatalf("mode %v text=%q", mode, got)
		}
	}
}
func TestLogSelectionPinnedRunAndOtherPanelClick(t *testing.T) {
	m := selectionTestModel(t)
	finishTestServiceRun(t, m, "api", 0, "old output")
	finishTestServiceRun(t, m, "api", 0, "new output")
	m.refreshServices()
	m.selectLatestRun()
	m.moveRun(-1, false)
	m.togglePinnedLog()
	m.panelFocus = panelPinnedLogs
	selectAllSnapshot(m)
	if !strings.Contains(m.logSelection.text(), "old output") || strings.Contains(m.logSelection.text(), "new output") {
		t.Fatal("pin mixed runs")
	}
	top, _ := m.logColumnLayout(m.height - 1 - m.dashboardFooterHeight())
	mouseSelection(m, m.dashboardLeftWidth()+2, 2+top, tea.MouseActionPress)
	if m.selectionActive(panelPinnedLogs) || m.selectionActive(panelLogs) || m.panelFocus != panelLogs {
		t.Fatal("other panel click carried selection")
	}
}
func TestLogSelectionActionsBothPanelsAndRunViews(t *testing.T) {
	id := config.ActionID{OwnerKind: config.ActionOwnerGroup, Owner: "ops", Name: "sample"}
	m := NewModel(&config.Config{Project: "sample", ActionGroups: map[string]config.ActionGroup{"ops": {Actions: map[string]config.Action{"sample": {Command: testutil.Script(t, "streams", "result\n", "problem\n")}}}}}, "test")
	defer m.Shutdown()
	m.width, m.height, m.ready = 100, 30, true
	m.focusedAction = &id
	m.focusedActionGroup = ""
	m.listMode = listServices
	m.panelFocus = panelLogs
	for range 2 {
		if _, err := m.app.RunAction(context.Background(), id); err != nil {
			t.Fatal(err)
		}
	}
	m.refreshServices()
	m.syncRunTarget()
	for _, combined := range []bool{false, true} {
		if combined {
			m.toggleRunView()
		}
		selectAllSnapshot(m)
		s := m.logSelection
		if strings.Contains(s.text(), "[stderr]") || strings.Contains(s.text(), "printf") || !strings.Contains(s.text(), "problem") {
			t.Fatalf("action text=%q", s.text())
		}
		m.endLogSelection()
	}
	m.togglePinnedLog()
	m.panelFocus = panelPinnedLogs
	selectAllSnapshot(m)
	if m.logSelection == nil || !strings.Contains(m.logSelection.text(), "result") {
		t.Fatal("pinned action empty")
	}
}
func TestLogSelectionDisconnectPreservesCopy(t *testing.T) {
	m := selectionTestModel(t, "captured")
	selectAllSnapshot(m)
	s := m.logSelection
	_, _ = m.handleCurrentRuntimeLostMsg(currentRuntimeLostMsg{sessionGen: m.sessionGeneration})
	if !s.disconnected {
		t.Fatal("disconnect not marked")
	}
	if !strings.Contains(ansi.Strip(m.View()), "captured") {
		t.Fatal("disconnect hid captured text")
	}
	var output bytes.Buffer
	m.terminalOutput = NewTerminalOutput(&output)
	_, cmd := m.handleKeyMsg(keyMessage("enter"))
	if cmd == nil {
		t.Fatal("copy unavailable")
	}
	_, _ = m.Update(cmd())
	if m.logSelection != s {
		t.Fatal("copy discarded selection")
	}
	_, _ = m.handleKeyMsg(keyMessage("esc"))
	if m.mode != ModeRuntimeLost {
		t.Fatal("Done skipped recovery")
	}
}
func TestLogSelectionViewportOnlyAndNowrapFullLine(t *testing.T) {
	text := strings.Repeat("x", 1200)
	m := selectionTestModel(t, text)
	m.wrapLogs = true
	m.height = 14
	m.beginLogSelection()
	if m.logSelection.text() != text {
		t.Fatal("keyboard omitted wrapped tail")
	}
	_, _ = m.handleKeyMsg(keyMessage("a"))
	s := m.logSelection
	want := s.text()
	if len(want) >= len(text) || len(want) == 0 {
		t.Fatal("viewport selection included hidden history")
	}
	_, _ = m.handleKeyMsg(keyMessage("w"))
	if s.text() != want {
		t.Fatal("wrap changed viewport endpoints")
	}
	s.selectLine(0, false)
	if s.text() != text {
		t.Fatal("nowrap omitted invisible tail")
	}
}

func TestLogSelectionAllAndViewportControls(t *testing.T) {
	for _, panel := range []panelFocus{panelLogs, panelPinnedLogs} {
		m := selectionTestModel(t, strings.Repeat("雪 é ", 300), "", "last")
		m.wrapLogs = true
		m.height = 20
		if panel == panelPinnedLogs {
			m.togglePinnedLog()
			m.panelFocus = panel
		}
		m.beginLogSelection()
		s := m.logSelection
		top := s.top
		clickRenderedText(t, m, "[Shift+A] All")
		want := strings.Repeat("雪 é ", 300) + "\n\nlast"
		if s.text() != want || !s.fullLines || s.top != top || s.scrolled {
			t.Fatal("select all omitted offscreen text or moved the viewport")
		}
		appendTestLog(m, "api", "new log")
		clickRenderedText(t, m, "[a] Viewport")
		if s.text() == want || s.text() == "" || s.fullLines {
			t.Fatal("viewport control did not narrow the selection")
		}
		_, _ = m.handleKeyMsg(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'A'}})
		if s.text() != want {
			t.Fatal("Shift+A did not restore the frozen snapshot")
		}
	}
}

func TestLogSelectionCountsMatchPayload(t *testing.T) {
	s := &logSelection{lines: []selectionLine{
		{text: "generated"}, {text: "雪 é", selectable: true},
		{text: "", selectable: true}, {text: "tail", selectable: true}, {text: "marker"},
	}}
	for _, points := range [][2]logPoint{
		{{0, 0}, {4, 6}}, {{3, 2}, {1, 3}}, {{2, 0}, {2, 0}}, {{0, 0}, {0, 0}},
	} {
		s.anchor, s.cursor = points[0], points[1]
		lines, bytes := s.counts()
		payload := s.text()
		if lines != strings.Count(payload, "\n")+1 || bytes != len(payload) {
			t.Fatalf("counts=%d/%d for %q", lines, bytes, payload)
		}
		if allocs := testing.AllocsPerRun(10, func() { s.counts() }); allocs != 0 {
			t.Fatalf("redraw counting allocated: %v", allocs)
		}
	}
}
func TestLogSelectionFrameFitsThemesAndSizes(t *testing.T) {
	restoreDefaultTheme(t)
	m := selectionTestModel(t, "ERROR example", "\t雪 é 👩‍💻")
	selectAllSnapshot(m)
	for _, theme := range []string{DefaultTheme, "dracula", "nord"} {
		if _, err := applyAppearance(theme, "", backgroundTerminal, colorModeAuto, true); err != nil {
			t.Fatal(err)
		}
		for _, width := range []int{64, 80, 120} {
			m.width = width
			view := m.View()
			if lipgloss.Height(view) != m.height {
				t.Fatalf("height at %d", width)
			}
			for _, line := range strings.Split(view, "\n") {
				if ansi.StringWidth(line) > width {
					t.Fatalf("line wider than %d", width)
				}
			}
			for _, label := range []string{"[Enter] Copy", "Done"} {
				if !strings.Contains(ansi.Strip(view), label) {
					t.Fatalf("missing %s at %d", label, width)
				}
			}
		}
	}
}
func TestLogProjectionGraphemesTabsControlsAndMapping(t *testing.T) {
	raw := "\x1b[31mA\x1b[0m\t雪é👩‍💻\x1b]8;;https://example.test\aZ\x1b]8;;\a"
	text := readableLog(raw)
	if text != "A\t雪é👩‍💻Z" {
		t.Fatalf("readable=%q", text)
	}
	for _, width := range []int{3, 8, 17, 80} {
		rows := projectLogLine(text, "[meta] ", width, true)
		var extracted strings.Builder
		last := -1
		for _, row := range rows {
			for _, c := range row.cells {
				if c.start >= 0 && c.start != last {
					extracted.WriteString(text[c.start:c.end])
					last = c.start
				}
			}
		}
		if extracted.String() != text {
			t.Fatalf("width %d extracted=%q", width, extracted.String())
		}
	}
	if got := readableLog("12345\rXY\bZ\x00\x7f"); got != "XZ345" {
		t.Fatalf("overwrite=%q", got)
	}
}
func TestLogSelectionWideCellAndTabsHitWholeGrapheme(t *testing.T) {
	m := selectionTestModel(t, "雪é👩‍💻\tend")
	s := m.captureLogSelection(panelLogs)
	x := m.dashboardLeftWidth() + 1
	for _, tc := range []struct{ x, a, b int }{{0, 0, 3}, {1, 0, 3}, {2, 3, 6}, {3, 6, 17}, {4, 6, 17}, {5, 17, 18}, {7, 17, 18}} {
		p, end, ok := m.selectionHit(s, x+tc.x, 2)
		if !ok || p.offset != tc.a || end != tc.b {
			t.Fatalf("cell %d => %v,%d,%v", tc.x, p, end, ok)
		}
	}
}
func TestLogSelectionClipboardBudgetFailureAndExactCommand(t *testing.T) {
	m := selectionTestModel(t, "text")
	selectAllSnapshot(m)
	var output bytes.Buffer
	m.terminalOutput = NewTerminalOutput(&output)
	// Windows rejects an embedded NUL before opening the native clipboard.
	// This payload exercises terminal fallback without touching the clipboard.
	const payload = "text\x00"
	result := m.sendClipboard(payload, "selection")().(clipboardResultMsg)
	if result.err != nil {
		t.Fatal(result.err)
	}
	want := "\x1b]52;c;" + base64.StdEncoding.EncodeToString([]byte(payload)) + "\a"
	if output.String() != want {
		t.Fatalf("OSC=%q", output.String())
	}
	_, _ = m.Update(result)
	if !strings.Contains(m.toastMessage, "Sent") || m.logSelection == nil {
		t.Fatal("delivery claimed or selection lost")
	}
	output.Reset()
	if cmd := m.sendClipboard(strings.Repeat("z", clipboardMaxBytes+1), "selection"); cmd != nil || output.Len() != 0 {
		t.Fatal("oversized sent/truncated")
	}
	m.terminalOutput = NewTerminalOutput(failingSelectionWriter{})
	result = m.sendClipboard(payload, "selection")().(clipboardResultMsg)
	if result.err == nil {
		t.Fatal("write failure ignored")
	}
	_, _ = m.Update(result)
	if m.logSelection == nil || !strings.Contains(m.toastMessage, "retry") {
		t.Fatal("failed copy lost retry")
	}
}

type failingSelectionWriter struct{}

func (failingSelectionWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }
func TestLogSelectionPriorPauseAndRuntimeScope(t *testing.T) {
	m := selectionTestModel(t, "first", "second")
	m.followMode = false
	m.logPaused = true
	m.logAnchor = 2
	m.logOffset = 0
	m.beginLogSelection()
	_, _ = m.handleKeyMsg(keyMessage("esc"))
	if m.followMode || !m.logPaused || m.logOffset != 0 || m.logAnchor != 2 {
		t.Fatal("prior viewport was not preserved")
	}
	selectAllSnapshot(m)
	state := m.captureUIState()
	m.applyUIState(state)
	if m.logSelection != nil {
		t.Fatal("runtime restore carried snapshot")
	}
}
func TestLogSelectionBudgetAndSyntheticRows(t *testing.T) {
	m := selectionTestModel(t, "real")
	target := app.ServiceRunTarget("api")
	m.logEntries[target] = []config.LogEntry{{Raw: "truncation notice"}, {Sequence: 1, Raw: "real"}}
	selectAllSnapshot(m)
	if m.logSelection.text() != "real" {
		t.Fatal("synthetic marker copied")
	}
	m.endLogSelection()
	m.logEntries[target] = []config.LogEntry{{Sequence: 2, Raw: strings.Repeat("x", selectionMaxBytes+1)}}
	if s := m.captureLogSelection(panelLogs); s != nil {
		t.Fatal("oversized snapshot silently trimmed")
	}
	m.logEntries[target] = []config.LogEntry{{Sequence: 3, Raw: strings.Repeat("x\n", selectionMaxLines-1) + "last"}}
	selectAllSnapshot(m)
	if m.logSelection == nil || m.logSelection.text() != m.logEntries[target][0].Raw {
		t.Fatal("select all did not include the full line budget")
	}
	m.endLogSelection()
	m.logEntries[target][0].Raw += "\none too many"
	if s := m.captureLogSelection(panelLogs); s != nil {
		t.Fatal("snapshot beyond line budget silently trimmed")
	}
}
func TestLogSelectionExcludesGeneratedTimestamp(t *testing.T) {
	m := selectionTestModel(t)
	m.showLogTime = true
	appendTestLogAt(m, "api", time.Date(2026, 10, 14, 9, 0, 0, 0, time.UTC), "[12:34:56.789] app timestamp")
	selectAllSnapshot(m)
	if m.logSelection.text() != "[12:34:56.789] app timestamp" {
		t.Fatal("app timestamp lost or generated copied")
	}
}

func TestTerminalOutputPreservesTerminalFileAndShortWrite(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "terminal")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	w := NewTerminalOutput(f)
	if w.Fd() != f.Fd() {
		t.Fatal("terminal descriptor hidden from Bubble Tea")
	}
	if _, err = w.Write([]byte("frame")); err != nil {
		t.Fatal(err)
	}
	if _, err = NewTerminalOutput(shortSelectionWriter{}).Write([]byte("osc")); !errors.Is(err, io.ErrShortWrite) {
		t.Fatal("short write ignored")
	}
}

type shortSelectionWriter struct{}

func (shortSelectionWriter) Write(p []byte) (int, error) { return len(p) - 1, nil }

func TestLogSelectionEdgeScrollAndStaleTimer(t *testing.T) {
	var lines []string
	for range 50 {
		lines = append(lines, "synthetic output")
	}
	m := selectionTestModel(t, lines...)
	m.beginLogSelection()
	s := m.logSelection
	s.dragging = true
	s.pressPoint = s.anchor
	s.pressEnd = s.cursor.offset
	s.scrollDirection = -1
	top := s.top
	_, cmd := m.handleSelectionScroll(selectionScrollMsg{s})
	if cmd == nil || !pointLess(s.top, top) {
		t.Fatal("edge drag did not scroll bounded snapshot")
	}
	s.dragging = false
	_, cmd = m.handleSelectionScroll(selectionScrollMsg{s})
	if cmd != nil {
		t.Fatal("lost release retained timer")
	}
	m.endLogSelection()
	_, cmd = m.handleSelectionScroll(selectionScrollMsg{s})
	if cmd != nil {
		t.Fatal("stale timer changed new view")
	}
}

func TestLogSelectionFooterMouseAndClearTransition(t *testing.T) {
	m := selectionTestModel(t, "sample")
	m.beginLogSelection()
	s := m.logSelection
	_, cmd := m.handleKeyMsg(keyMessage("c"))
	if cmd != nil || m.mode != ModeNormal || m.logSelection != s || s.text() != "sample" {
		t.Fatal("Clear must be inactive while text is selected")
	}
	clickRenderedText(t, m, "[Esc] Done")
	if m.logSelection != nil {
		t.Fatal("Done footer did not clear selection")
	}
	_, _ = m.handleKeyMsg(keyMessage("c"))
	if m.mode != ModeConfirmClearLogs {
		t.Fatal("clear skipped existing confirmation")
	}
}

func TestLogPanelClearButtonUsesExistingConfirmation(t *testing.T) {
	for _, panel := range []panelFocus{panelLogs, panelPinnedLogs} {
		m := selectionTestModel(t, "keep until confirmed")
		if panel == panelPinnedLogs {
			m.togglePinnedLog()
		}
		m.panelFocus = panel
		clickRenderedText(t, m, "[c] Clear")
		if m.mode != ModeConfirmClearLogs {
			t.Fatal("Clear button skipped confirmation")
		}
		_, _ = m.handleKeyMsg(keyMessage("esc"))
		if m.mode != ModeNormal || !strings.Contains(ansi.Strip(m.View()), "keep until confirmed") {
			t.Fatal("cancelling Clear changed log text")
		}
	}
}

func TestRunExportUsesSameTerminalTransportAndKeepsFileShortcut(t *testing.T) {
	m := selectionTestModel(t)
	finishTestServiceRun(t, m, "api", 0, "run report")
	m.refreshServices()
	var output bytes.Buffer
	m.terminalOutput = NewTerminalOutput(&output)
	_, cmd := m.handleKeyMsg(keyMessage("e"))
	if cmd == nil {
		t.Fatal("e did not export run")
	}
	target, run, ok := m.selectedRunIdentity()
	if !ok {
		t.Fatal("run export lost the selected run")
	}
	export, err := m.app.ExportRun(target, run)
	if err != nil {
		t.Fatal(err)
	}
	report := formatRunExport(export)
	if !strings.Contains(report, "Kranz run: api#1") || !strings.Contains(report, "run report") {
		t.Fatal("run report changed")
	}
	if runtime.GOOS != "windows" {
		result, ok := cmd().(clipboardResultMsg)
		if !ok || result.err != nil {
			t.Fatal("run export bypassed terminal transport")
		}
		want := "\x1b]52;c;" + base64.StdEncoding.EncodeToString([]byte(report)) + "\a"
		if output.String() != want {
			t.Fatal("clipboard did not receive the run report")
		}
	}
	for _, panel := range []panelFocus{panelServices, panelLogs} {
		m.panelFocus = panel
		_, _ = m.handleKeyMsg(tea.KeyMsg{Type: tea.KeyCtrlE})
		if m.mode != ModeRunExport {
			t.Fatalf("Ctrl+E did not open run file export from panel %v", panel)
		}
		_, _ = m.handleKeyMsg(keyMessage("esc"))
	}
}

func TestLogSelectionFilteredActionPerLineAndPinnedCombinedBoundary(t *testing.T) {
	id := config.ActionID{OwnerKind: config.ActionOwnerGroup, Owner: "ops", Name: "sample"}
	m := NewModel(&config.Config{Project: "sample", ActionGroups: map[string]config.ActionGroup{"ops": {Actions: map[string]config.Action{"sample": {Command: "exit 0"}}}}}, "test")
	defer m.Shutdown()
	m.width, m.height, m.ready = 100, 30, true
	m.focusedAction = &id
	m.focusedActionGroup = ""
	m.listMode = listServices
	m.panelFocus = panelLogs
	m.syncRunTarget()
	m.runMode = runViewCombined
	target := app.ActionRunTarget(id)
	m.logEntries[target] = []config.LogEntry{{Sequence: 1, Run: 1, Source: "stdout", Raw: "hidden\nkeep one"}, {Sequence: 2, Run: 2, Source: "stdout", Raw: "keep two"}, {Sequence: 3, Run: 3, Source: "stdout", Raw: "keep three"}}
	m.searchMode = searchFilter
	if err := m.logSearcher.SetPattern("keep"); err != nil {
		t.Fatal(err)
	}
	selectAllSnapshot(m)
	if m.logSelection.text() != "keep one\nkeep two\nkeep three" {
		t.Fatalf("hidden action line returned: %q", m.logSelection.text())
	}
	m.endLogSelection()
	m.pinnedTarget = target
	m.pinnedRunMode = runViewCombined
	m.pinnedRun = 2
	m.panelFocus = panelPinnedLogs
	selectAllSnapshot(m)
	if strings.Contains(m.logSelection.text(), "three") {
		t.Fatal("combined pin included later run")
	}
}

func TestLogSelectionRetainedBrowseAnchorAfterEvictionAndResize(t *testing.T) {
	var lines []string
	for i := range 60 {
		lines = append(lines, strings.Repeat("long ", 20)+string(rune('A'+i%26)))
	}
	m := selectionTestModel(t, lines...)
	m.followMode = false
	m.logAnchor = 60
	m.logOffset = 8
	m.beginLogSelection()
	s := m.logSelection
	s.scrollTo(logPoint{s.top.line - 3, s.top.offset})
	seq := s.lines[s.top.line].entry.Sequence
	entries := m.logEntries[s.target]
	m.logEntries[s.target] = append([]config.LogEntry(nil), entries[5:]...)
	m.width = 80
	m.wrapLogs = true
	m.endLogSelection()
	if m.followMode {
		t.Fatal("browse became live")
	}
	fresh := m.captureLogSelection(panelLogs)
	rows := fresh.rows(m.currentLogContentWidth(), m.wrapLogs)
	if fresh.lines[rows[fresh.start].line].entry.Sequence != seq {
		t.Fatal("semantic browsing anchor moved after resize/eviction")
	}
}

func TestLogSelectionShiftClickResizeEndsDragAndSourceRemoval(t *testing.T) {
	m := selectionTestModel(t, "first", "second")
	m.beginLogSelection()
	s := m.logSelection
	x := m.dashboardLeftWidth() + 1
	_, _ = m.Update(tea.MouseMsg{X: x, Y: 2, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress, Shift: true})
	if s.text() != "first\nsecond" {
		t.Fatalf("shift click=%q", s.text())
	}
	s.dragging = true
	_, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if s.dragging {
		t.Fatal("resize left drag captured")
	}
	m.allServices = nil
	m.services = nil
	if !strings.Contains(ansi.Strip(m.View()), "first") {
		t.Fatal("source removal hid captured text")
	}
	if s.text() != "first\nsecond" {
		t.Fatal("removed source rebound selection")
	}
}

func TestLogSelectionGeneratedSourcePrefixesAreMetadata(t *testing.T) {
	m := selectionTestModel(t)
	target := app.ServiceRunTarget("api")
	m.logEntries[target] = []config.LogEntry{{Sequence: 1, Source: "kranz", Raw: "[Kranz] Starting"}, {Sequence: 2, Source: "stdout", Raw: "[Kranz] application text"}}
	selectAllSnapshot(m)
	if m.logSelection.text() != "Starting\n[Kranz] application text" {
		t.Fatalf("generated source badge copied or application content lost: %q", m.logSelection.text())
	}
}

func TestPinnedActionSelectionMatchesFilteredMultilineView(t *testing.T) {
	m := selectionTestModel(t)
	id := config.ActionID{OwnerKind: config.ActionOwnerGroup, Owner: "ops", Name: "sample"}
	target := app.ActionRunTarget(id)
	m.pinnedTarget, m.pinnedRunMode = target, runViewCombined
	m.panelFocus = panelPinnedLogs
	m.showLogTime = true
	m.logEntries[target] = []config.LogEntry{{Sequence: 1, Source: "stderr", Raw: "keep first\nsecond", Timestamp: time.Unix(1, 0)}}
	m.pinnedSearchMode = searchFilter
	if err := m.pinnedSearcher.SetPattern("keep"); err != nil {
		t.Fatal(err)
	}
	entry := m.logEntries[target][0]
	want := projectedTextRows(m.pinnedActionDisplayLine(entry), m.currentLogContentWidth(), m.wrapLogs)
	selectAllSnapshot(m)
	s := m.logSelection
	if s == nil || s.text() != "keep first\nsecond" {
		t.Fatal("selection omitted a visible line from the matching record")
	}
	rows := s.rows(m.currentLogContentWidth(), m.wrapLogs)
	if len(rows) != len(want) {
		t.Fatalf("selection rows = %d; visible rows = %d", len(rows), len(want))
	}
	for i, row := range rows {
		if visualRowText(row.visual) != ansi.Strip(want[i]) {
			t.Fatalf("row %d moved when selection started", i)
		}
	}
}

func TestPinnedActionMultilineRowCountWithoutWrap(t *testing.T) {
	m := selectionTestModel(t)
	m.wrapLogs = false
	entry := config.LogEntry{Sequence: 1, Raw: "first\nsecond"}
	metrics := &logRowMetrics{counts: make(map[uint64]int)}
	got := metrics.pinnedActionRowCount(m, entry, 40)
	want := len(projectedTextRows(m.pinnedActionDisplayLine(entry), 40, false))
	if got != want {
		t.Fatalf("row count = %d; rendered rows = %d", got, want)
	}
}

func TestLogSelectionClicksOnDifferentLinesOfOneRecord(t *testing.T) {
	m := selectionTestModel(t)
	m.logEntries[app.ServiceRunTarget("api")] = []config.LogEntry{{Sequence: 1, Raw: "first\nsecond"}}
	x := m.dashboardLeftWidth() + 1
	for _, y := range []int{2, 3} {
		mouseSelection(m, x, y, tea.MouseActionPress)
		mouseSelection(m, x, y, tea.MouseActionRelease)
		if m.logSelection != nil {
			t.Fatal("clicks on different logical lines were treated as a double click")
		}
	}
}

func TestLogSelectionExitKeepsScrolledViewport(t *testing.T) {
	for _, panel := range []panelFocus{panelLogs, panelPinnedLogs} {
		for _, follow := range []bool{false, true} {
			for _, direction := range []int{-1, 1} {
				for _, method := range []string{"drag", "wheel", "keyboard"} {
					t.Run(fmt.Sprintf("panel=%d/follow=%v/direction=%d/%s", panel, follow, direction, method), func(t *testing.T) {
						var lines []string
						for i := range 80 {
							lines = append(lines, fmt.Sprintf("synthetic line %03d", i))
						}
						m := selectionTestModel(t, lines...)
						m.followMode = follow
						m.logAnchor, m.logOffset = 80, 20
						m.logPaused = !follow
						if panel == panelPinnedLogs {
							m.togglePinnedLog()
							m.pinnedFollow = follow
							m.pinnedAnchor, m.pinnedOffset = 80, 20
						}
						m.panelFocus = panel
						m.beginLogSelection()
						s := m.logSelection
						// A live view starts at the bottom: scroll upward first so
						// both directions can move without reaching a boundary.
						if follow && direction > 0 {
							s.top = logPoint{30, 0}
						}
						before := s.top
						switch method {
						case "drag":
							x := m.dashboardLeftWidth() + 2
							top := dashboardHeaderRows + 1
							if panel == panelLogs && m.hasPinnedRunView() {
								ph, _ := m.logColumnLayout(m.height - 1 - m.dashboardFooterHeight())
								top += ph
							}
							mouseSelection(m, x, top+1, tea.MouseActionPress)
							y := top - 1
							if direction > 0 {
								y = top + m.selectionHeight(panel)
							}
							mouseSelection(m, x, y, tea.MouseActionMotion)
							_, _ = m.handleSelectionScroll(selectionScrollMsg{s})
							mouseSelection(m, x, y, tea.MouseActionRelease)
						case "wheel":
							button := tea.MouseButtonWheelUp
							if direction > 0 {
								button = tea.MouseButtonWheelDown
							}
							_, _ = m.Update(tea.MouseMsg{X: m.dashboardLeftWidth() + 2, Y: 3, Action: tea.MouseActionPress, Button: button})
						case "keyboard":
							key := "home"
							if direction > 0 {
								key = "end"
							}
							_, _ = m.handleKeyMsg(keyMessage(key))
						}
						if s.top == before {
							t.Fatal("selection did not scroll")
						}
						rows := s.rows(m.currentLogContentWidth(), m.wrapLogs)
						top := rows[m.selectionViewport(s, rows)]
						want := s.lines[top.line].entry.Sequence
						appendTestLog(m, "api", "incoming after scroll")
						_, _ = m.handleKeyMsg(keyMessage("esc"))
						fresh := m.captureLogSelection(panel)
						rows = fresh.rows(m.currentLogContentWidth(), m.wrapLogs)
						got := fresh.lines[rows[fresh.start].line].entry.Sequence
						if got != want {
							t.Fatalf("viewport jumped to sequence %d; want %d", got, want)
						}
						if panel == panelLogs && (m.followMode || m.logPaused != !follow) || panel == panelPinnedLogs && m.pinnedFollow {
							t.Fatal("scrolled selection resumed follow or changed pause")
						}
					})
				}
			}
		}
	}
}

func TestActionLogSelectionScrolledPositionBothPanelsAndRunViews(t *testing.T) {
	for _, panel := range []panelFocus{panelLogs, panelPinnedLogs} {
		for _, mode := range []runViewMode{runViewSingle, runViewCombined} {
			t.Run(fmt.Sprintf("panel=%d/mode=%d", panel, mode), func(t *testing.T) {
				id := config.ActionID{OwnerKind: config.ActionOwnerGroup, Owner: "ops", Name: "sample"}
				var output strings.Builder
				for i := range 80 {
					fmt.Fprintf(&output, "synthetic line %03d\n", i)
				}
				path := filepath.Join(t.TempDir(), "output.txt")
				if err := os.WriteFile(path, []byte(output.String()), 0o600); err != nil {
					t.Fatal(err)
				}
				action := config.Action{
					Command: testutil.Script(t, "cat-env", "KRANZ_TEST_LOG"),
					Env:     map[string]string{"KRANZ_TEST_LOG": path},
				}
				m := NewModel(&config.Config{Project: "sample", ActionGroups: map[string]config.ActionGroup{"ops": {Actions: map[string]config.Action{"sample": action}}}}, "test")
				t.Cleanup(func() { _ = m.Shutdown() })
				m.width, m.height, m.ready = 100, 30, true
				m.focusedAction = &id
				m.focusedActionGroup = ""
				m.listMode = listServices
				m.panelFocus = panelLogs
				for range 2 {
					if _, err := m.app.RunAction(context.Background(), id); err != nil {
						t.Fatal(err)
					}
				}
				m.refreshServices()
				m.syncRunTarget()
				m.selectLatestRun()
				m.runMode = mode
				if panel == panelPinnedLogs {
					m.togglePinnedLog()
				}
				m.panelFocus = panel
				m.beginLogSelection()
				s := m.logSelection
				if s == nil {
					t.Fatal("action snapshot unavailable")
				}
				x, y := m.dashboardLeftWidth()+2, dashboardHeaderRows+1
				if panel == panelLogs && m.hasPinnedRunView() {
					ph, _ := m.logColumnLayout(m.height - 1 - m.dashboardFooterHeight())
					y += ph
				}
				for range 4 {
					_, _ = m.Update(tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonWheelUp})
				}
				if !s.scrolled {
					t.Fatal("action selection did not scroll")
				}
				rows := s.rows(m.currentLogContentWidth(), m.wrapLogs)
				line := s.lines[rows[m.selectionViewport(s, rows)].line]
				clickRenderedText(t, m, "[Esc] Done")
				fresh := m.captureLogSelection(panel)
				rows = fresh.rows(m.currentLogContentWidth(), m.wrapLogs)
				got := fresh.lines[rows[fresh.start].line]
				if got.entry.Sequence != line.entry.Sequence || got.text != line.text {
					t.Fatal("clearing action selection changed the visible source line")
				}
			})
		}
	}
}

func TestLogSelectionFooterKeepsStatusOnControlRow(t *testing.T) {
	restoreDefaultTheme(t)
	for _, theme := range []string{"light", "dark"} {
		t.Run(theme, func(t *testing.T) {
			m := selectionTestModel(t, "output")
			if _, err := ApplyThemeForBackground(DefaultTheme, "", theme == "dark"); err != nil {
				t.Fatal(err)
			}
			for _, width := range []int{64, 100, 160} {
				m.width = width
				m.height = 14
				for _, running := range []bool{false, true} {
					m.operation = ""
					m.toastMessage = "sample succeeded in 1.78s"
					if running {
						m.operation = "running sample"
					}
					selectAllSnapshot(m)
					footer := ansi.Strip(m.renderStatusBar())
					status := strings.TrimSpace(m.contextMessage())
					for _, hint := range []string{"[Enter] Copy", "[Shift+A] All", "[a] Viewport", "[Esc] Done"} {
						if !strings.Contains(footer, hint) {
							t.Fatalf("missing %q at width %d: %q", hint, width, footer)
						}
					}
					footerRows := strings.Split(footer, "\n")
					if ansi.StringWidth(footerRows[len(footerRows)-1]) != width {
						t.Fatalf("status is not aligned right at width %d: %q", width, footer)
					}
					if width >= 100 && !strings.HasSuffix(footer, status+" ") {
						t.Fatalf("status truncated with room available: %q", footer)
					}
					if width == 64 && !strings.Contains(footer, "…") {
						t.Fatalf("narrow footer did not truncate status: %q", footer)
					}
					if got := lipgloss.Height(m.View()); got != m.height {
						t.Fatalf("view height = %d, want %d", got, m.height)
					}
					m.endLogSelection()
				}
			}
		})
	}
}
