package ui

import (
	tea "github.com/charmbracelet/bubbletea"
	"github.com/kranz-org/kranz/internal/resource"
)

func isSSHCommand(row resource.Row) bool { return row.Execution == "ssh" }

func serviceEnvironment(row resource.Row) string {
	if isSSHCommand(row) {
		return "ssh"
	}
	if row.Host != "" {
		return row.Host
	}
	if isExternalResource(row) {
		return ""
	}
	return "local"
}

func (s *resourceView) singleRuntime() bool {
	return s.canFilterResources() && !s.all
}

func (s *resourceView) resourceTabs() []mouseKeyBinding {
	if s.showDetail() {
		return nil
	}
	if s.singleRuntime() {
		return modalTabs("Services", "Environments")
	}
	if s.all && len(s.parents) == 0 {
		return modalTabs("Supervisors", "All services")
	}
	return nil
}

func (s *resourceView) secondTab() bool { return s.hostsView || (s.all && s.group == "service") }

func (m *Model) selectResourceTab(second bool) tea.Cmd {
	s := &m.resources
	if len(s.resourceTabs()) == 0 {
		return nil
	}
	if second == s.secondTab() {
		return nil
	}
	if s.singleRuntime() {
		s.hostsView = second
		s.sortHeader = false
		m.clampResourceTableViewport()
		return nil
	}
	if s.paused {
		return nil
	}
	group := "runtime"
	if second {
		group = "service"
	}
	s.resetLocation(resourceLocation{group: group, all: true})
	return m.queryResources(true)
}

func (s *resourceView) hostIndex() int {
	for i, h := range s.snapshot.Hosts {
		if h.Name == s.host {
			return i
		}
	}
	return 0
}

func (s *resourceView) prepareHostRows() {
	s.hostRows = nil
	if !s.singleRuntime() {
		return
	}
	if s.host != "" && (len(s.snapshot.Hosts) == 0 || s.snapshot.Hosts[s.hostIndex()].Name != s.host) {
		s.host = ""
	}
	if s.host == "" || s.host == "local" {
		return
	}
	for _, row := range s.snapshot.Rows {
		if serviceEnvironment(row) == s.host {
			s.hostRows = append(s.hostRows, row)
		}
	}
}

func (m *Model) moveResourceHost(step int) {
	s := &m.resources
	if n := len(s.snapshot.Hosts); n > 0 {
		m.pickResourceHost((s.hostIndex() + step + n) % n)
	}
}

func (m *Model) pickResourceHost(index int) {
	s := &m.resources
	if index < 0 || index >= len(s.snapshot.Hosts) {
		return
	}
	s.host = s.snapshot.Hosts[index].Name
	s.showExternal = false
	s.sortHeader = false
	s.prepareHostRows()
	m.selectResourceRow(0)
}
