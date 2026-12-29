package ui

import (
	"fmt"
	"sort"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/kranz-org/kranz/internal/app"
)

const topologyShortcut = "[g] topology"

func (m *Model) openTopology() {
	m.infoModalOffset = 0
	m.mode = ModeTopology
}

type topologyEnvironment struct {
	label, subtitle string
	order           int
}

type topologyTarget struct {
	group *topologyGroup
	name  string
}

type topologyGroup struct {
	topologyEnvironment
	stacks  []string
	members map[string][]*app.ServiceSnapshot
	singles []*app.ServiceSnapshot
}

func serviceTopologyEnv(svc *app.ServiceSnapshot) topologyEnvironment {
	target := app.DescribeServiceTarget(svc.Config)
	order := 4
	switch target.Kind {
	case "local":
		order = 0
	case "docker", "podman", "wsl":
		order = 1
	case "ssh":
		order = 2
	case "ssh_tunnel":
		order = 3
	}
	return topologyEnvironment{label: target.Label, subtitle: target.Subtitle, order: order}
}

// Build the project map from the current snapshots, including services outside
// the visible list. Index both ends of each cross-environment link once.
func (m *Model) topologyBodyLines() []string {
	width := m.infoModalWidth()
	if len(m.allServices) == 0 {
		return modalTextRows("No services configured.", width)
	}
	byEnv := make(map[topologyEnvironment]*topologyGroup)
	byName := make(map[string]topologyTarget, len(m.allServices))
	var groups []*topologyGroup
	for _, svc := range m.allServices {
		env := serviceTopologyEnv(svc)
		group := byEnv[env]
		if group == nil {
			group = &topologyGroup{topologyEnvironment: env, members: make(map[string][]*app.ServiceSnapshot)}
			byEnv[env] = group
			groups = append(groups, group)
		}
		if stack := composeStackName(svc); stack != "" {
			byName[svc.Name] = topologyTarget{group, stack}
			if _, seen := group.members[stack]; !seen {
				group.stacks = append(group.stacks, stack)
			}
			group.members[stack] = append(group.members[stack], svc)
		} else {
			byName[svc.Name] = topologyTarget{group, svc.Name}
			group.singles = append(group.singles, svc)
		}
	}
	sort.SliceStable(groups, func(i, j int) bool {
		a, b := groups[i], groups[j]
		if a.order != b.order {
			return a.order < b.order
		}
		return a.label < b.label
	})

	var lines []string
	for _, group := range groups {
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		header := DetailLabelStyle.Render(group.label)
		if group.subtitle != "" {
			header += "  " + ContextBarStyle.Render(group.subtitle)
		}
		lines = append(lines, modalTextRows(header, width)...)
		nameWidth := 0
		for _, stack := range group.stacks {
			nameWidth = max(nameWidth, lipgloss.Width(stack))
		}
		for _, svc := range group.singles {
			nameWidth = max(nameWidth, lipgloss.Width(svc.Name))
		}
		nameWidth = min(nameWidth, max(1, (width-8)/2))
		for _, stack := range group.stacks {
			members := group.members[stack]
			visual, label, running := m.stackStatus(members)
			status := fmt.Sprintf("%s %d/%d", label, running, len(members))
			row := topologyItem{name: stack, visual: visual, status: status}
			lines = append(lines, row.lines(nameWidth, width, false)...)
			lines = append(lines, m.topologyMembers(members, width)...)
			var stackDeps []string
			for _, member := range members {
				stackDeps = append(stackDeps, member.Config.DependsOn...)
			}
			lines = append(lines, group.linkRows(stackDeps, byName, width)...)
		}
		for _, svc := range group.singles {
			row := m.topologyService(svc)
			lines = append(lines, row.lines(nameWidth, width, false)...)
			lines = append(lines, group.linkRows(svc.Config.DependsOn, byName, width)...)
		}
	}
	return lines
}

// A dependency on a stack expands to one edge per member. Collapse complete
// sets back to the stack and retain explicit member names for partial sets.
func (group *topologyGroup) linkRows(deps []string, byName map[string]topologyTarget, width int) []string {
	var targets []topologyTarget
	links := make(map[topologyTarget][]string)
	for _, dep := range deps {
		target, ok := byName[dep]
		if !ok || target.group == group {
			continue
		}
		if _, exists := links[target]; !exists {
			targets = append(targets, target)
		}
		links[target] = append(links[target], dep)
	}
	var rows []string
	for _, target := range targets {
		name := target.name
		if len(links[target]) < len(target.group.members[name]) {
			name = strings.Join(links[target], ", ")
		}
		rows = append(rows, topologyIndented("→ "+name+"  "+target.group.label, 6, width)...)
	}
	return rows
}

func topologyIndented(text string, indent, width int) []string {
	return topologyIndentedStyled(text, indent, width, ContextBarStyle)
}

func topologyIndentedStyled(text string, indent, width int, style lipgloss.Style) []string {
	pad := max(0, min(indent, width-2))
	prefix := strings.Repeat(" ", pad)
	available := max(1, width-pad)
	rows := strings.Split(ansi.Hardwrap(ansi.Wordwrap(text, available, ""), available, true), "\n")
	for i, row := range rows {
		rows[i] = prefix + style.Render(row)
	}
	return rows
}

type topologyItem struct {
	name, status string
	visual       serviceVisualState
	ports        []string
}

func (m *Model) topologyService(svc *app.ServiceSnapshot) topologyItem {
	visual := m.serviceVisualState(svc)
	row := topologyItem{name: svc.Name, visual: visual, status: serviceDisplayStatus(svc, visual)}
	if spec := svc.Config.ComposeRuntime; spec != nil && spec.IsStackRow {
		row.status += " · stack"
		if n := len(spec.StackServices); n > 0 {
			row.status += fmt.Sprintf(" (%d)", n)
		}
	}
	if fwd := svc.Config.ForwardRuntime; fwd != nil && len(fwd.Forwards) > 0 {
		for _, f := range fwd.Forwards {
			row.ports = append(row.ports, f.Display())
		}
		return row
	}
	for _, entry := range mergePortDetailEntries(svc.Config.Ports, svc.DetectedPorts) {
		row.ports = append(row.ports, fmt.Sprintf(":%d", entry.port))
	}
	return row
}

// Reserve room for the longest service status so ports stay aligned as
// snapshots change. Longer stack summaries can use the rest of the line.
const topologyStatusWidth = len("Unhealthy")

func (item topologyItem) lines(nameWidth, width int, member bool) []string {
	indent, style := 4, ServiceNameStyle
	if member {
		indent, style = 6, ContextBarStyle
	}
	indent = min(indent, max(0, width-2-topologyStatusWidth))
	nameStart := indent + 2
	prefix := strings.Repeat(" ", indent) + serviceStatusIndicator(item.visual) + " "
	names := strings.Split(ansi.Hardwrap(item.name, width-nameStart, true), "\n")
	rows := make([]string, 0, len(names)+1)
	for _, part := range names {
		rows = append(rows, prefix+style.Render(part))
		prefix = strings.Repeat(" ", nameStart)
	}

	status := visualStatusTextStyle(item.visual).Render(item.status)
	end := len(rows) - 1
	lineWidth := lipgloss.Width(rows[end])
	statusWidth := lipgloss.Width(status)
	gap := max(2, nameStart+nameWidth+2-lineWidth)
	if lineWidth+gap+statusWidth > width {
		gap = 2
	}
	if len(rows) == 1 && lineWidth+gap+statusWidth <= width {
		rows[end] += strings.Repeat(" ", gap) + status
	} else {
		rows = append(rows, topologyIndentedStyled(item.status, min(nameStart, max(0, width-topologyStatusWidth)), width, visualStatusTextStyle(item.visual))...)
	}
	if len(item.ports) == 0 {
		return rows
	}

	end = len(rows) - 1
	portGap := 2 + max(0, topologyStatusWidth-statusWidth)
	portStart := lipgloss.Width(rows[end]) + portGap
	ports := strings.Join(item.ports, " ")
	// When a narrow port column would force one port per line, give the
	// whole list a continuation row under the service instead.
	const maxPortWidth = len(":65535")
	available := width - portStart
	if lipgloss.Width(ports) > available && available < 3*maxPortWidth+2 {
		indent := max(0, min(nameStart, width-maxPortWidth))
		avail := max(1, width-indent)
		for _, part := range strings.Split(ansi.Hardwrap(ansi.Wordwrap(ports, avail, ""), avail, true), "\n") {
			rows = append(rows, strings.Repeat(" ", indent)+PortStyle.Render(part))
		}
		return rows
	}
	avail := max(1, available)
	portRows := strings.Split(ansi.Hardwrap(ansi.Wordwrap(ports, avail, ""), avail, true), "\n")
	rows[end] += strings.Repeat(" ", portGap) + PortStyle.Render(portRows[0])
	for _, part := range portRows[1:] {
		rows = append(rows, strings.Repeat(" ", portStart)+PortStyle.Render(part))
	}
	return rows
}

func (m *Model) topologyMembers(members []*app.ServiceSnapshot, width int) []string {
	const indent = 6
	const gutter = 2
	cellWidth := (width - indent - gutter) / 2
	items := make([]topologyItem, len(members))
	nameWidth := 0
	for i, svc := range members {
		items[i] = m.topologyService(svc)
		items[i].name = composeShortName(svc)
		nameWidth = max(nameWidth, lipgloss.Width(items[i].name))
	}
	nameWidth = min(nameWidth, max(1, (width-indent)/2))
	// Keep short members in pairs. An unusually long name or a list of
	// ports can use a full row without changing the rest of the grid.
	compactName := min(nameWidth, cellWidth-4-topologyStatusWidth)
	var rows []string
	left := false
	for _, item := range items {
		if cellWidth >= 4+5+topologyStatusWidth && lipgloss.Width(item.name) <= compactName {
			cell := item.lines(compactName, cellWidth+indent, true)
			if len(cell) == 1 {
				if left {
					i := len(rows) - 1
					rows[i] = padPlainLine(rows[i], indent+cellWidth+gutter) + strings.TrimLeft(cell[0], " ")
				} else {
					rows = append(rows, cell[0])
				}
				left = !left
				continue
			}
		}
		left = false
		rows = append(rows, item.lines(nameWidth, width, true)...)
	}
	return rows
}

// Leave at least five content rows before adding the two blank separators.
func (m *Model) topologyGaps() bool {
	return m.height-modalVerticalChrome-2 >= 7
}

func (m *Model) topologyCloseLabel() string {
	if m.infoModalWidth() < len("  [Esc] Close") {
		return "[Esc]"
	}
	return "[Esc] Close"
}

func (m *Model) topologyContent() string {
	body := m.topologyBodyLines()
	offset, end := m.infoModalBounds(len(body))
	width := m.infoModalWidth()
	title := "Project topology"
	if len(title)+2 > width {
		title = "Topology"
	}
	header := "  " + renderConfirmTitle(title)
	footer := "  " + m.topologyCloseLabel()
	if offset > 0 || end < len(body) {
		counter := fmt.Sprintf("%d–%d/%d", offset+1, end, len(body))
		if gap := width - lipgloss.Width(header) - lipgloss.Width(counter); gap >= 2 {
			header += strings.Repeat(" ", gap) + ContextBarStyle.Render(counter)
		}
		for _, hint := range []string{"[↑/↓ · j/k] Scroll", "[↑/↓] Scroll", "[↑/↓]"} {
			if lipgloss.Width(hint+footer)+2 <= width {
				footer = "  " + hint + footer
				break
			}
		}
	}
	lines := []string{padPlainLine(header, width)}
	if m.topologyGaps() {
		lines = append(lines, "")
	}
	lines = append(lines, body[offset:end]...)
	if m.topologyGaps() {
		lines = append(lines, "")
	}
	lines = append(lines, renderModalShortcuts(footer, ContextBarStyle))
	return m.renderFlushModal(strings.Join(lines, "\n"))
}
