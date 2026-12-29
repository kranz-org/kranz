package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/kranz-org/kranz/internal/resource"
)

func TestResourceEnvironments(t *testing.T) {
	m := newTestModel()
	m.width, m.height, m.ready = 120, 28, true
	m.openResources()
	defer m.closeResources()
	s := &m.resources
	hosts := []resource.HostUsage{{Name: "local", Platform: "darwin/arm64"}, {Name: "docker", Engine: "orbstack", Transport: "local", Platform: "linux/arm64"}, {Name: "docker/lab", Engine: "docker", Transport: "ssh", Platform: "linux/x86_64"}}
	for i := range hosts {
		h := &hosts[i]
		h.CPUs = 8
		h.Memory = 16 << 30
		h.CPUPercent = new(12.5)
		h.MemoryPercent = new(6.25)
		h.UsedMemory = new(uint64(1 << 30))
		if i != 1 {
			h.System = &resource.SystemUsage{CPUPercent: new(26.5), MemoryPercent: new(50.0), UsedMemory: new(uint64(8 << 30))}
		}
	}
	rows := []resource.Row{{Service: "builder"}, {Host: "docker", Service: "queue", External: true}, {Host: "docker/lab", Service: "billing-api", External: true}, {Service: "collector", Execution: "ssh"}}
	for i := range rows {
		rows[i].State = "running"
		rows[i].CPU = new(100.0)
		rows[i].RSS = new(uint64(1 << 30))
		rows[i].ProcessCount = new(2)
	}
	m.handleResourceResult(resourceResultMsg{generation: s.generation, session: m.sessionGeneration, snapshot: resource.Snapshot{Hosts: hosts, Rows: rows}})

	key := func(k string) { m.handleKeyMsg(keyMessage(k)) }
	render := func() string {
		layout := m.resourceLayout()
		var view strings.Builder
		for _, line := range strings.Split(ansi.Strip(m.renderResources()), "\n")[layout.top : layout.top+layout.height] {
			view.WriteString(ansi.Cut(line, layout.left, layout.left+layout.width))
			view.WriteByte('\n')
		}
		if strings.Contains(view.String(), "·") {
			t.Fatal("unexpected dot separator")
		}
		return view.String()
	}
	if len(s.resourceRows()) != 1 || len(hosts) != 3 {
		t.Fatal("expected just the local service")
	}
	key("2")
	for _, item := range []string{"Local processes", "Local OrbStack", "lab (Docker via SSH)", "SSH commands", "This project", "100% = all CPUs"} {
		if !strings.Contains(render(), item) {
			t.Fatalf("missing %q", item)
		}
	}
	key("[")
	if !strings.Contains(render(), "Remote process usage is unavailable") {
		t.Fatal("missing SSH measurement scope")
	}
	key("enter")
	if r := s.resourceRows(); len(r) != 1 || r[0].Service != "collector" {
		t.Fatal("SSH group did not select the SSH client")
	}
	key("e")
	for _, w := range []int{120, 80, 44} {
		m.width = w
		view := render()
		for _, label := range []string{"Environment", "builder", "OrbStack", "lab (", "SSH client", "Memory"} {
			if !strings.Contains(view, label) {
				t.Fatalf("missing %q at width %d", label, w)
			}
		}
	}
	m.width = 120
	if m.sortResourceColumn("environment") == nil || s.querySortField() != "service" {
		t.Fatal("environment must be sorted locally")
	}
	m.handleResourceResult(resourceResultMsg{generation: s.generation, session: m.sessionGeneration, snapshot: resource.Snapshot{Hosts: hosts, Rows: rows}})
	for i := 1; i < len(s.resourceRows()); i++ {
		if s.snapshot.Environment(s.resourceRows()[i-1]) > s.snapshot.Environment(s.resourceRows()[i]) {
			t.Fatal("wrong environment order")
		}
	}
}
