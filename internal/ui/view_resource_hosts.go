package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/kranz-org/kranz/internal/resource"
)

func (m *Model) resourceHostDetail(row resource.Row, width int) []string {
	switch row.Execution {
	case "ssh":
		return wrapDetailValue("SSH client only. Remote process usage is unavailable.", width)
	case "ssh-forward":
		return wrapDetailValue("Local SSH tunnel", width)
	case "wsl":
		return wrapDetailValue("WSL client only. Distro process usage is unavailable.", width)
	case "docker-exec":
		return wrapDetailValue("Container exec client. Process runs inside the target container.", width)
	}
	host := row.Host
	if host == "" && !isExternalResource(row) {
		host = "local"
	}
	for _, h := range m.resources.snapshot.Hosts {
		if h.Runtime != row.Runtime || h.Name != host {
			continue
		}
		var usage []string
		if h.CPUs > 0 && row.CPU != nil {
			usage = append(usage, fmt.Sprintf("%.1f%% CPU", *row.CPU/float64(h.CPUs)))
		}
		if h.Memory > 0 && row.RSS != nil {
			usage = append(usage, fmt.Sprintf("%.1f%% RAM", float64(*row.RSS)*100/float64(h.Memory)))
		}
		lines := hostIdentity(h, width)
		if len(usage) > 0 {
			lines = append(lines, ContextBarStyle.Render("Host share  "+strings.Join(usage, "  ")))
		}
		return lines
	}
	if row.Host != "" {
		return []string{HelpSectionStyle.Render(resourceLabel(m.resources.snapshot.Environment(row)))}
	}
	return nil
}

func hostLoad(h resource.HostUsage) resource.SystemUsage {
	if h.System != nil {
		return *h.System
	}
	return resource.SystemUsage{}
}

func hostProjectLabel(h resource.HostUsage) string {
	if h.Partial {
		return "~ This project"
	}
	return "This project"
}

func hostUsageLine(label string, cpu, ram *float64, used *uint64, width int) string {
	cpuStyle, memStyle := resourceMetricStyles()
	prefix := padPlainLine(label, 16)
	line := prefix + cpuStyle.Render("CPU "+resourceRightAlign(resourceCPU(cpu), 6)) + "    " + memStyle.Render("RAM "+resourceRightAlign(resourceCPU(ram), 6))
	if lipgloss.Width(line) > width {
		short := strings.Replace(label, "This project", "Project", 1)
		line = padPlainLine(short, 10) + cpuStyle.Render("CPU "+resourceCPU(cpu)) + " " + memStyle.Render("RAM "+resourceCPU(ram))
	}
	if used != nil {
		bytes := resourceRSS(used)
		if *used >= 1<<30 {
			bytes = fmt.Sprintf("%.2f GiB", float64(*used)/(1<<30))
		}
		if lipgloss.Width(line)+len(bytes)+3 <= width {
			line += "   " + bytes
		}
	}
	return ansi.Truncate(line, width, "…")
}

func hostIdentity(h resource.HostUsage, width int) []string {
	width = max(1, width)
	title := HelpSectionStyle.Foreground(ColorAccentText)
	name := resourceLabel(h.Environment())
	alias := resourceLabel(strings.TrimPrefix(h.Name, "docker/"))
	var lines []string
	if suffix, ok := strings.CutPrefix(name, alias+" "); ok && strings.HasPrefix(suffix, "(") {
		description := HelpSectionStyle.Bold(false)
		header := title.Render(ansi.Truncate(alias, width, "…"))
		if lipgloss.Width(name) <= width {
			lines = append(lines, header+" "+description.Render(suffix))
		} else {
			lines = append(lines, header, description.Render(ansi.Truncate(suffix, width, "…")))
		}
	} else {
		lines = append(lines, title.Render(ansi.Truncate(name, width, "…")))
	}
	platform, cpu, memory := h.CapacityLabels()
	cpuStyle, memStyle := resourceMetricStyles()
	separator := ContextBarStyle.Render("  │  ")
	// Keep the name on its own row and wrap between complete specifications.
	var row string
	for _, field := range []string{resourceLabel(platform), cpuStyle.Render(cpu), memStyle.Render(memory)} {
		if lipgloss.Width(field) == 0 {
			continue
		}
		if row != "" && lipgloss.Width(row+separator+field) > width {
			lines = append(lines, row)
			row = ""
		}
		if row != "" {
			row += separator
		}
		row += ansi.Truncate(field, width, "…")
	}
	if row != "" {
		lines = append(lines, row)
	}
	return lines
}

func hostCard(h resource.HostUsage, width int) []string {
	lines := hostIdentity(h, width)
	if h.Name == "ssh" {
		return append(lines, wrapDetailValue("Only local SSH clients can be measured. Remote process usage is unavailable.", width)...)
	}
	load := hostLoad(h)
	system := hostUsageLine("System", load.CPUPercent, load.MemoryPercent, load.UsedMemory, width)
	if h.System == nil {
		system = ContextBarStyle.Render(ansi.Truncate("System load unavailable", width, "…"))
	}
	return append(lines, system,
		hostUsageLine(hostProjectLabel(h), h.CPUPercent, h.MemoryPercent, h.UsedMemory, width))
}

func environmentHeaderRows(width, height int) int {
	if width >= 56 && height >= 4 {
		return 2
	}
	return 1
}

func selectedHostMetricStyle(style lipgloss.Style) lipgloss.Style {
	if color, ok := style.GetForeground().(lipgloss.Color); ok {
		return style.Foreground(lipgloss.Color(ensureContrast(string(color), string(ColorSelection), 4.5)))
	}
	return style
}

// The overview uses the full environment capacity for both groups of columns.
// Small terminals keep the system columns and show project usage below.
func (m *Model) resourceHostsTable(width, height int) ([]string, int, int) {
	s := &m.resources
	hosts := s.snapshot.Hosts
	if len(hosts) == 0 {
		return []string{"No environment measurements available."}, 0, 0
	}
	selected := s.hostIndex()
	host := hosts[selected]
	card := hostCard(host, width)
	if width >= 48 && host.Name != "ssh" {
		card = append(card, ContextBarStyle.Render("100% = all CPUs or all RAM in this environment"))
	}
	if width >= 56 {
		switch host.Name {
		case "local":
			card = append(card, ContextBarStyle.Render("Local usage includes the supervisor and any SSH clients."))
		case "ssh":
		default:
			card = append(card, ContextBarStyle.Render("This project counts each container once."))
		}
	}
	headerRows := environmentHeaderRows(width, height)
	compare := headerRows == 2
	space := min(len(card)+1, max(0, height-headerRows-1))
	n := min(len(hosts), max(1, height-space-headerRows))
	start := min(max(0, selected-n/2), len(hosts)-n)
	nameWidth := max(1, width-16)
	if compare {
		nameWidth -= 19
	}
	counts := map[string]int{}
	if width >= 70 {
		nameWidth -= 10
		for _, row := range s.snapshot.Rows {
			if row.Kind != "supervisor" {
				counts[serviceEnvironment(row)]++
			}
		}
	}
	label := "Environment"
	if n < len(hosts) {
		label += fmt.Sprintf(" %d/%d", selected+1, len(hosts))
	}
	header := padPlainLine(label, nameWidth)
	if width >= 70 {
		header += "  Services"
	}
	cpuStyle, ramStyle := resourceMetricStyles()
	metricHeader := "     " + cpuStyle.Bold(true).Render("CPU") + "     " + ramStyle.Bold(true).Render("RAM")
	header = DetailLabelStyle.Render(header) + metricHeader
	var lines []string
	if compare {
		lines = append(lines, HelpSectionStyle.Render(strings.Repeat(" ", width-35)+"     System           This project"))
		header += "   " + metricHeader
	}
	lines = append(lines, ansi.Truncate(header, width, "…"))
	for i := start; i < start+n; i++ {
		h := hosts[i]
		load := hostLoad(h)
		name := resourceLabel(h.Environment())
		if h.Partial {
			name = "~ " + name
		}
		prefix := "  "
		cpu, ram, missing := cpuStyle, ramStyle, ContextBarStyle
		if i == selected {
			prefix = "› "
			cpu = selectedHostMetricStyle(cpu)
			ram = selectedHostMetricStyle(ram)
			missing = selectedHostMetricStyle(missing)
		}
		row := padPlainLine(ansi.Truncate(prefix+name, nameWidth, "…"), nameWidth)
		if width >= 70 {
			row += resourceRightAlign(fmt.Sprint(counts[h.Name]), 10)
		}
		cell := func(value *float64, style lipgloss.Style) string {
			if value == nil {
				style = missing
			}
			return resourceRightAlign(style.Render(resourceCPU(value)), 8)
		}
		row += cell(load.CPUPercent, cpu) + cell(load.MemoryPercent, ram)
		if compare {
			row += "   " + cell(h.CPUPercent, cpu) + cell(h.MemoryPercent, ram)
		}
		row = ansi.Truncate(row, width, "…")
		if i == selected {
			row = renderSelectedLine(row)
		}
		lines = append(lines, row)
	}
	if height-len(lines) > len(card) {
		lines = append(lines, "")
	}
	lines = append(lines, card[:min(len(card), max(0, height-len(lines)))]...)
	return lines, start, n
}

func (m *Model) resourceHostLines() []string {
	s := &m.resources
	v := m.resourceViewport()
	if !s.singleRuntime() || s.hostsView || s.showExternal || len(s.snapshot.Hosts) == 0 || v.height < 12 {
		return nil
	}
	h := s.snapshot.Hosts[s.hostIndex()]
	return hostCard(h, v.width)
}
