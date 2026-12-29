package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/kranz-org/kranz/internal/resource"
)

func TestResourceSummarySpacing(t *testing.T) {
	m := newTestModel()
	m.width, m.height, m.ready = 120, 32, true
	m.openResources()
	defer m.closeResources()
	s := &m.resources
	s.runtime = "shop"
	snap := resource.Snapshot{
		Hosts: []resource.HostUsage{
			{Name: "local", Platform: "darwin/arm64", CPUs: 8, Memory: 8 << 30,
				System:     &resource.SystemUsage{CPUPercent: new(26.1), MemoryPercent: new(74.9), UsedMemory: new(uint64(6 << 30))},
				CPUPercent: new(0.7), MemoryPercent: new(1.9), UsedMemory: new(uint64(153 << 20))},
			{Name: "docker/lab", Transport: "ssh"},
		},
		Rows: []resource.Row{{Service: "editor"}, {Service: "server"}, {Service: "db", Host: "docker/lab", External: true}},
	}
	m.handleResourceResult(resourceResultMsg{generation: s.generation, session: m.sessionGeneration, snapshot: snap})
	for _, size := range [][2]int{{120, 32}, {80, 24}, {60, 20}, {44, 18}, {80, 16}} {
		m.width, m.height = size[0], size[1]
		layout := m.resourceLayout()
		top := ansi.Strip(strings.Join(layout.header, "\n"))
		if !strings.Contains(top, "Live") || !strings.Contains(top, "1 external hidden") || !strings.Contains(top, "[2] Environments") {
			t.Fatalf("missing status or navigation at %v: %s", size, top)
		}
		if layout.bodyHeight < 2 || !strings.Contains(ansi.Strip(strings.Join(m.resourceTable(layout.bodyHeight, layout.width), "\n")), "editor") {
			t.Fatalf("selected row lost at %v", size)
		}
		if m.width >= 80 && m.height >= 24 {
			first, _, _ := strings.Cut(top, "\n")
			if !strings.HasPrefix(first, "Resources / shop") || !strings.Contains(first, "Live") ||
				!strings.Contains(top, "[2] Environments\n\nLocal processes") || !strings.Contains(top, "\n\n[↑] Sort columns") || !strings.HasSuffix(top, "100% CPU = 1 core") {
				t.Fatalf("summary not separated from navigation and service hints at %v: %s", size, top)
			}
		}
		if m.height < 20 && strings.Contains(top, "100% CPU = 1 core") {
			t.Fatalf("extra hint crowds the short view at %v", size)
		}
		m.selectResourceRow(1)
		if next := m.resourceLayout(); len(next.header) != len(layout.header) || next.bodyHeight != layout.bodyHeight {
			t.Fatalf("table jumped with the cursor at %v", size)
		}
		m.selectResourceRow(0)
	}
}
