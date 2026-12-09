package ui

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/kranz-org/kranz/internal/resource"
	"github.com/lucasb-eyer/go-colorful"
	"github.com/muesli/termenv"
)

func TestResourceDetailShowsScaledTrendsAndKeepsProcessesScrollable(t *testing.T) {
	model := newTestModel()
	model.width, model.height = 120, 32
	model.resources.service = "sample-worker"
	model.resources.loaded = true
	end := time.Unix(1000, 0)
	sampledAt := end.Add(-2 * time.Second)
	cpu, rss := 12.5, uint64(10<<20)
	row := resource.Row{
		CPU:          &cpu,
		RSS:          &rss,
		State:        "running",
		LastSampleAt: &sampledAt,
		History:      []resource.Point{{Start: end.Add(-time.Second), End: end, CPU: &cpu, RSS: &rss}},
		Events: []resource.Event{
			{At: end.Add(-time.Minute - time.Second), Kind: "start"},
			{At: end.Add(-2 * time.Second), Kind: "stop"},
			{At: end.Add(-time.Second), Kind: "restart"},
		},
	}
	for i := 0; i < 40; i++ {
		row.Processes = append(row.Processes, resource.Process{PID: 7100 + i, CPU: &cpu, RSS: &rss})
	}
	row.Processes[0].Name, row.Processes[0].Root = "runner", true
	row.Processes[1].Name = "sample\x1bjob"
	model.resources.snapshot = resource.Snapshot{AsOf: end, Rows: []resource.Row{row}}
	layout := model.resourceLayout()
	view := func() string {
		return ansi.Strip(strings.Join(model.resourceDetail(layout.bodyHeight), "\n"))
	}
	first := view()
	for _, label := range []string{
		"CPU 12.5%   Memory 10.0 MiB    running",
		"Last 1 minute · Refresh every 1s\nCPU", "15% │", "10% │", "0% │", "⣿\n\nMemory", "12 MiB │", "8 MiB │", "0 MiB │",
		"× stop  ◆ restart",
		"\nPer-PID usage · 1–", "Name\n7100  12.5%  10.0 MiB  runner root", "7101  12.5%  10.0 MiB  sample job",
	} {
		if !strings.Contains(first, label) {
			t.Errorf("resource detail is missing %q", label)
		}
	}
	start, middle, now, events := strings.Index(first, "-60s"), strings.Index(first, "-30s"), strings.Index(first, "now"), strings.Index(first, "Events")
	if start < 0 || middle <= start || now <= middle || events <= now || strings.Contains(first[start:now], "\n") {
		t.Fatal("time ticks should share a row above the event track")
	}
	profile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(profile) })
	styled := strings.Join(model.resourceDetail(layout.bodyHeight), "\n")
	for _, marker := range []string{"×", "◆"} {
		span := StartingBadgeStyle.Render(marker)
		if !strings.Contains(styled, span+terminalStylePrefix(ContextBarStyle)+" ") {
			t.Errorf("legend marker %q should use the event track style", marker)
		}
	}
	if strings.Contains(first, "| start") || strings.Contains(first, "✚ multiple events") {
		t.Fatal("event legend should only describe visible event markers")
	}
	for _, label := range []string{"Service process group", "Current", "RSS", "ago", "Taller bars", sampledAt.Local().Format("15:04:05")} {
		if strings.Contains(first, label) {
			t.Errorf("resource detail contains redundant label %q", label)
		}
	}
	model.handleResourceKeys(keyMessage("end"))
	lastPID := fmt.Sprint(row.Processes[len(row.Processes)-1].PID)
	if got := view(); !strings.Contains(got, lastPID) || !strings.Contains(got, "–40 / 40") {
		t.Fatal("End should reveal the last process and update the visible PID range")
	}
	model.handleResourceMouse(tea.MouseMsg{X: layout.left, Y: layout.top + len(layout.header), Button: tea.MouseButtonWheelUp})
	if strings.Contains(view(), lastPID) {
		t.Fatal("scrolling up should return to earlier processes")
	}
}

func TestResourceDetailEventTrackKeepsLayoutStable(t *testing.T) {
	for _, size := range [][2]int{{120, 42}, {60, 24}, {38, 18}} {
		model := newTestModel()
		model.width, model.height = size[0], size[1]
		model.resources.service, model.resources.loaded = "worker", true
		end := time.Unix(1000, 0)
		model.resources.snapshot = resource.Snapshot{AsOf: end, Rows: []resource.Row{{Processes: []resource.Process{{PID: 7100}}}}}
		before := model.resourceLayout()
		for _, event := range []struct {
			kind       string
			secondsAgo time.Duration
		}{{"start", 55}, {"stop", 40}, {"restart", 25}, {"start", 10}, {"stop", 10}} {
			kind := event.kind
			at := end.Add(-event.secondsAgo * time.Second)
			row := &model.resources.snapshot.Rows[0]
			row.Events = append(row.Events, resource.Event{At: at, Kind: kind})
			after := model.resourceLayout()
			if before.height != after.height || before.top != after.top || len(before.detail) != len(after.detail) {
				t.Fatalf("event %s resized detail at %v", kind, size)
			}
			for n, line := range before.detail {
				if ansi.Strip(line) != "" && line != after.detail[n] {
					t.Fatalf("event %s moved detail row %d at %v", kind, n, size)
				}
			}
		}
	}
}

func TestResourceDetailKeepsRuntimeStartAsSamplesChange(t *testing.T) {
	model := newTestModel()
	end := time.Unix(1000, 0)
	startedAt := end.Add(-20 * time.Second)
	model.resources.snapshot = resource.Snapshot{AsOf: end, Sources: []resource.Source{{Runtime: "sample-runtime", RuntimeStartedAt: &startedAt}}}
	cpu := 12.5
	earlier := resource.Point{Start: end.Add(-40 * time.Second), End: end.Add(-30 * time.Second), CPU: &cpu}
	current := resource.Point{Start: end.Add(-10 * time.Second), End: end, CPU: &cpu}
	row := resource.Row{
		Runtime: "sample-runtime",
		History: []resource.Point{earlier, current},
		Events:  []resource.Event{{At: startedAt, Kind: "start"}},
	}
	style := lipgloss.NewStyle()
	chart := func() string {
		return ansi.Strip(strings.Join(model.resourceDetailTrends(row, 80, 12, style, style), "\n"))
	}
	for _, history := range [][]resource.Point{{earlier, current}, {current}, nil} {
		row.History = history
		if got := chart(); strings.Count(got, "┆") != 2 || !strings.Contains(got, "┆ runtime start") || strings.Contains(got, "| start") {
			t.Fatalf("expected the runtime boundary to take precedence on the track at every sample state, got %q", got)
		}
	}
	model.resources.snapshot.AsOf = startedAt.Add(time.Minute)
	if got := chart(); !strings.Contains(got, "│┆") {
		t.Fatalf("expected the runtime marker at the start of the visible window, got %q", got)
	}
	model.resources.snapshot.AsOf = startedAt.Add(time.Minute + time.Nanosecond)
	if got := chart(); strings.Contains(got, "┆") {
		t.Fatalf("expected the runtime marker to expire with the visible window, got %q", got)
	}
}

func TestResourceDetailPrioritizesCurrentMetricsOnShortTerminal(t *testing.T) {
	model := newTestModel()
	cpu, rss := 12.5, uint64(10<<20)
	row := resource.Row{CPU: &cpu, RSS: &rss}
	lines := model.resourceDetailHeader(row, 2, 24)
	if got := ansi.Strip(strings.Join(lines, "\n")); got != "CPU 12.5%\nMemory 10.0 MiB" {
		t.Fatalf("short detail should show both current metrics, got %q", got)
	}
	end := time.Unix(1000, 0)
	model.resources.snapshot.AsOf = end
	row.History = []resource.Point{{Start: end.Add(-time.Minute), End: end, CPU: &cpu, RSS: &rss}}
	lines = model.resourceDetailHeader(row, 8, 24)
	for _, line := range lines {
		if ansi.StringWidth(line) > 24 {
			t.Fatalf("narrow resource detail did not wrap %q", line)
		}
	}
	got := ansi.Strip(strings.Join(lines, "\n"))
	for _, label := range []string{"CPU 12.5%\nMemory 10.0 MiB", "0–20% │⣶", "0–10 MiB │⣿", "Last 1 minute · 1s", "now"} {
		if !strings.Contains(got, label) {
			t.Errorf("compact detail is missing %q", label)
		}
	}
}

func TestResourceDetailKeepsProcessMetricsOnNarrowTerminal(t *testing.T) {
	model := newTestModel()
	model.height = 14
	model.resources.snapshot.Rows = []resource.Row{{
		Processes: []resource.Process{{PID: 7100, Name: "sample-runner", Root: true, CPU: new(12.5), RSS: new(uint64(10 << 20))}},
	}}
	for _, layout := range []struct {
		width int
		line  string
	}{
		{24, "7100 12.5% 10.0 MiB root"},
		{23, "7100* 12.5% 10.0 MiB"},
	} {
		model.width = layout.width
		lines := model.resourceDetail(8)
		if pidLine := ansi.Strip(lines[len(lines)-1]); pidLine != layout.line || ansi.StringWidth(pidLine) > layout.width {
			t.Fatalf("narrow process table lost the root marker or metrics at %d columns: %q", layout.width, pidLine)
		}
	}
}

func TestResourceDetailMetricColorsFollowThemeAccent(t *testing.T) {
	model := newTestModel()
	profile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(profile) })
	restoreDefaultTheme(t)
	end := time.Unix(1000, 0)
	model.resources.snapshot.AsOf = end
	cpu, rss := 12.5, uint64(10<<20)
	row := resource.Row{
		CPU:       &cpu,
		RSS:       &rss,
		History:   []resource.Point{{Start: end.Add(-time.Minute), End: end, CPU: &cpu, RSS: &rss}},
		Processes: []resource.Process{{PID: 7100, CPU: &cpu, RSS: &rss, Name: "runner", Root: true}},
	}
	model.resources.snapshot.Rows = []resource.Row{row}
	var previous [2]string
	for _, theme := range []struct {
		accent  string
		dark    bool
		hueSpan float64
	}{
		{"#2AB630", false, 50}, {"#E55855", false, 50}, {"#36A4E5", false, 50},
		{"#2AB630", true, 30}, {"#E55855", true, 30}, {"#36A4E5", true, 30},
	} {
		accent := theme.accent
		if _, err := ApplyThemeForBackground(DefaultTheme, accent, theme.dark); err != nil {
			t.Fatal(err)
		}
		baseColor := ensureContrast(string(ColorAccentText), string(ColorSurfaceAlt), 4.5)
		base, err := colorful.Hex(baseColor)
		if err != nil {
			t.Fatal(err)
		}
		baseHue, _, _ := base.Hsl()
		model.width = 120
		lines := model.resourceDetail(24)
		heading, process := lines[len(lines)-2], lines[len(lines)-1]
		if !strings.HasPrefix(heading, " "+ContextBarStyle.Render("PID")+" ") || !strings.HasSuffix(heading, ContextBarStyle.Render("Name")) {
			t.Error("PID and Name headings should use the muted style")
		}
		root := lipgloss.NewStyle().Foreground(lipgloss.Color(baseColor)).Render("root")
		if !strings.HasSuffix(process, ContextBarStyle.Render("runner")+" "+root) {
			t.Error("expected a muted process name with an adjacent accented root marker")
		}
		cpuStyle, memoryStyle := resourceMetricStyles()
		styles := []lipgloss.Style{cpuStyle, memoryStyle}
		for index, metric := range []string{"CPU", "Memory"} {
			foreground, ok := styles[index].GetForeground().(lipgloss.Color)
			if !ok {
				t.Fatalf("%s style for accent %s has no color", metric, accent)
			}
			if ratio := contrastRatio(string(foreground), string(ColorSurfaceAlt)); ratio < 4.5 {
				t.Errorf("%s contrast for accent %s is %.2f:1, want at least 4.5:1", metric, accent, ratio)
			}
			shade, err := colorful.Hex(string(foreground))
			if err != nil {
				t.Fatal(err)
			}
			hue, _, _ := shade.Hsl()
			offset := math.Mod(hue-baseHue+540, 360) - 180
			wantOffset := []float64{-theme.hueSpan, theme.hueSpan}[index]
			if math.Abs(offset-wantOffset) > 3 {
				t.Errorf("%s hue offset for accent %s is %.1f°, want %.1f°", metric, accent, offset, wantOffset)
			}
			color := terminalStylePrefix(styles[index])
			if color == "" || color == previous[index] {
				t.Fatalf("%s color did not follow accent %s", metric, accent)
			}
			previous[index] = color
			value := []string{"12.5%", "10.0 MiB"}[index]
			if !strings.Contains(lines[len(lines)-2], color+metric) || !strings.Contains(lines[len(lines)-1], color+value) {
				t.Errorf("per-PID %s heading and value should match the chart color", metric)
			}
			if !strings.Contains(lines[0], color+metric+" ") {
				t.Errorf("%s summary does not use its accent shade", metric)
			}
			chartPrefix := color + fmt.Sprintf("%-6s", metric)
			chartFound := false
			for _, line := range lines {
				_, plot, _ := strings.Cut(ansi.Strip(line), "│")
				chartFound = chartFound || strings.HasPrefix(line, chartPrefix) && strings.TrimSpace(plot) != ""
			}
			if !chartFound {
				t.Errorf("%s chart does not use its accent shade", metric)
			}
		}
		if previous[0] == previous[1] {
			t.Fatal("the two metrics use the same accent shade")
		}
	}
}

func TestResourceDetailFitsShortProcessList(t *testing.T) {
	m := newTestModel()
	m.width, m.height = 120, 42
	m.resources.service, m.resources.loaded = "worker", true
	for _, count := range []int{0, 2, 80} {
		m.resources.snapshot.Rows = []resource.Row{{Processes: make([]resource.Process, count)}}
		layout := m.resourceLayout()
		if len(layout.detail) != layout.bodyHeight {
			t.Fatalf("%d processes leave unused body rows", count)
		}
		if (count == 80) != (layout.height == m.resourceViewport().height) {
			t.Fatalf("unexpected modal height for %d processes", count)
		}
	}
}
