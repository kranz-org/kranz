package ui

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/kranz-org/kranz/internal/app"
	"github.com/kranz-org/kranz/internal/config"
)

// The list only shows ports on the host. A private container port would look
// like a usable endpoint here. Keep names, actions and log counters intact.
func withServicePorts(line string, svc *app.ServiceSnapshot, width int) string {
	remaining := width - lipgloss.Width(line) - 2
	if remaining < 2 {
		return line
	}
	ports := svc.DetectedPorts
	if len(ports) == 0 {
		return line
	}
	var labels []string
	for i, port := range ports {
		value := ":" + strconv.Itoa(port)
		size := len(value)
		if i > 0 {
			size++
		}
		if size > remaining || (i < len(ports)-1 && size+2 > remaining) {
			if len(labels) > 0 {
				labels = append(labels, ContextBarStyle.Render("…"))
			}
			break
		}
		labels = append(labels, PortStyle.Render(value))
		remaining -= size
	}
	if len(labels) == 0 {
		return line
	}
	right := strings.Join(labels, " ")
	return line + strings.Repeat(" ", width-lipgloss.Width(line)-lipgloss.Width(right)) + right
}

func dockerPortText(p config.DockerPort) string {
	target := PortStyle.Render(strconv.Itoa(p.ContainerPort)) + ContextBarStyle.Render("/"+p.Protocol)
	if p.HostPort == 0 {
		return target
	}
	value := PortStyle.Render(strconv.Itoa(p.HostPort)) + ContextBarStyle.Render(" → ") + target
	if p.LoopbackOnly {
		value += "  " + ContextBarStyle.Render("loopback")
	}
	return value
}

// One mapping per line keeps port numbers separate from uptime and from
// each other. Show published bindings first in both stack and service details.
func dockerPortLines(d *config.DockerState, width int, stack bool) []string {
	var lines []string
	for _, published := range []bool{true, false} {
		label := "EXPOSED"
		if published {
			label = "PUBLISHED"
		}
		first := true
		for _, p := range d.Ports {
			if (p.HostPort > 0) != published {
				continue
			}
			value := dockerPortText(p)
			if stack {
				if !published {
					value += "  " + ContextBarStyle.Render("exposed")
				}
				lines = append(lines, detailIndentedValueLines(value, "    ↳ ", width)...)
			} else {
				prefix := label
				if !first {
					prefix = strings.Repeat(" ", len(label))
				}
				lines = append(lines, wrappedLabeledDetailLines(prefix, value, width)...)
			}
			first = false
		}
		if first && published && !stack {
			lines = append(lines, detailFieldLines(label, "—", width)...)
		}
	}
	return lines
}
