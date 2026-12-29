package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/kranz-org/kranz/internal/app"
	"github.com/kranz-org/kranz/internal/config"
	"github.com/kranz-org/kranz/internal/uptime"
)

func dockerTarget(svc *app.ServiceSnapshot) *config.ContainerRuntimeSpec {
	if spec := svc.Config.ComposeRuntime; spec != nil {
		return &config.ContainerRuntimeSpec{ConnectionName: spec.ConnectionName, SSH: spec.SSH, WSL: spec.WSL, Docker: spec.Docker}
	}
	return svc.Config.ContainerRuntime
}

// serviceTargetBadge returns a compact muted label for non-local services
// ("ssh", "orbstack", "docker", "tunnel") and "" for ordinary local processes.
func serviceTargetBadge(svc *app.ServiceSnapshot) string {
	if svc == nil {
		return ""
	}
	if spec := dockerTarget(svc); spec != nil {
		if spec.SSH != nil {
			if spec.ConnectionName != "" {
				return "ssh:" + spec.ConnectionName
			}
			return "ssh"
		}
		if spec.WSL != nil {
			if spec.ConnectionName != "" {
				return "wsl:" + spec.ConnectionName
			}
			if spec.WSL.Distro != "" {
				return "wsl:" + spec.WSL.Distro
			}
			return "wsl"
		}
		if spec.Docker != nil && spec.Docker.Context != "" {
			return spec.Docker.Context
		}
		if config.IsPodman(spec.Docker) {
			if spec.ConnectionName != "" {
				return "podman:" + spec.ConnectionName
			}
			return "podman"
		}
		if spec.Docker != nil && spec.Docker.Host != "" && spec.ConnectionName != "" {
			return "docker:" + spec.ConnectionName
		}
		return "docker"
	}
	if rem := svc.Config.RemoteRuntime; rem != nil {
		if rem.Container != "" {
			return "exec:" + rem.Container
		}
		if rem.SSH != nil {
			if rem.ConnectionName != "" {
				return "ssh:" + rem.ConnectionName
			}
			return "ssh"
		}
		if rem.WSL != nil {
			if rem.ConnectionName != "" {
				return "wsl:" + rem.ConnectionName
			}
			if rem.WSL.Distro != "" {
				return "wsl:" + rem.WSL.Distro
			}
			return "wsl"
		}
	}
	if fwd := svc.Config.ForwardRuntime; fwd != nil {
		if fwd.ConnectionName != "" {
			return "tunnel:" + fwd.ConnectionName
		}
		return "tunnel"
	}
	if strings.HasPrefix(svc.Config.Command, "ssh -N ") {
		return "tunnel"
	}
	return ""
}

// serviceTargetDescription returns a human-readable environment description for
// Details and Topology views.
func serviceTargetDescription(svc *app.ServiceSnapshot) string {
	if svc == nil {
		return ""
	}
	if spec := dockerTarget(svc); spec != nil {
		if spec.SSH != nil {
			host := spec.SSH.Host
			if spec.SSH.User != "" && !strings.Contains(host, "@") {
				host = spec.SSH.User + "@" + host
			}
			if spec.SSH.Port > 0 {
				host = fmt.Sprintf("%s:%d", host, spec.SSH.Port)
			}
			parts := []string{}
			if spec.ConnectionName != "" {
				parts = append(parts, spec.ConnectionName)
			}
			parts = append(parts, host)
			if spec.SSH.WSL != "" {
				parts = append(parts, "WSL "+spec.SSH.WSL)
			}
			return "SSH (" + strings.Join(parts, ", ") + ")"
		}
		if spec.WSL != nil {
			parts := []string{}
			if spec.ConnectionName != "" {
				parts = append(parts, spec.ConnectionName)
			}
			if spec.WSL.Distro != "" && spec.WSL.Distro != spec.ConnectionName {
				parts = append(parts, spec.WSL.Distro)
			}
			if spec.WSL.User != "" {
				parts = append(parts, "user "+spec.WSL.User)
			}
			if len(parts) == 0 {
				return "Local WSL"
			}
			return "WSL (" + strings.Join(parts, ", ") + ")"
		}
		if spec.Docker != nil && spec.Docker.Context != "" {
			if config.IsPodman(spec.Docker) {
				return "Podman (" + spec.Docker.Context + ")"
			}
			return "Docker (" + spec.Docker.Context + ")"
		}
		if config.IsPodman(spec.Docker) {
			if spec.ConnectionName != "" {
				return "Podman (" + spec.ConnectionName + ")"
			}
			return "Local Podman"
		}
		if spec.Docker != nil && spec.Docker.Host != "" {
			return "Docker (" + spec.ConnectionName + ")"
		}
		return "Local Docker"
	}
	if rem := svc.Config.RemoteRuntime; rem != nil {
		target := ""
		if rem.SSH != nil {
			host := rem.SSH.Host
			if rem.SSH.User != "" && !strings.Contains(host, "@") {
				host = rem.SSH.User + "@" + host
			}
			if rem.SSH.Port > 0 {
				host = fmt.Sprintf("%s:%d", host, rem.SSH.Port)
			}
			parts := []string{}
			if rem.ConnectionName != "" {
				parts = append(parts, rem.ConnectionName)
			}
			parts = append(parts, host)
			if rem.SSH.WSL != "" {
				parts = append(parts, "WSL "+rem.SSH.WSL)
			}
			target = "SSH (" + strings.Join(parts, ", ") + ")"
		} else if rem.WSL != nil {
			parts := []string{}
			if rem.ConnectionName != "" {
				parts = append(parts, rem.ConnectionName)
			}
			if rem.WSL.Distro != "" && rem.WSL.Distro != rem.ConnectionName {
				parts = append(parts, rem.WSL.Distro)
			}
			if rem.WSL.User != "" {
				parts = append(parts, "user "+rem.WSL.User)
			}
			if len(parts) == 0 {
				target = "Local WSL"
			} else {
				target = "WSL (" + strings.Join(parts, ", ") + ")"
			}
		}
		if rem.Container != "" {
			if target != "" {
				return "Exec in " + rem.Container + " · " + target
			}
			if config.IsPodman(rem.Docker) {
				return "Exec in " + rem.Container + " (Local Podman)"
			}
			return "Exec in " + rem.Container + " (Local Docker)"
		}
		if target != "" {
			return target
		}
	}
	if fwd := svc.Config.ForwardRuntime; fwd != nil {
		parts := []string{}
		if fwd.ConnectionName != "" {
			parts = append(parts, fwd.ConnectionName)
		}
		if fwd.SSH != nil {
			host := fwd.SSH.Host
			if fwd.SSH.Port > 0 {
				host = fmt.Sprintf("%s:%d", host, fwd.SSH.Port)
			}
			parts = append(parts, host)
		}
		if len(parts) > 0 {
			return "SSH tunnel (" + strings.Join(parts, ", ") + ")"
		}
		return "SSH port forward"
	}
	if strings.HasPrefix(svc.Config.Command, "ssh -N ") {
		return "SSH port forward"
	}
	return ""
}

func visualStatusTextStyle(visual serviceVisualState) lipgloss.Style {
	switch visual {
	case visualRunning:
		return RunningBadgeStyle
	case visualUnhealthy:
		return FailedBadgeStyle
	case visualStarting, visualQueued:
		return StartingBadgeStyle
	default:
		return ContextBarStyle
	}
}

func (m *Model) renderComposeStackDetails(stack string, width, height int) string {
	contentWidth := max(1, width-2)
	contentHeight := max(1, height-2)
	members := m.composeStackServices(stack)
	if len(members) == 0 {
		return renderTitledPanel(m.panelStyle(panelDetails), m.panelTitleStyle(panelDetails), contentWidth, contentHeight, "[2] DETAILS", []string{"", "No stack selected"})
	}
	lines := m.composeStackDetailLines(stack, members, contentWidth)
	return renderDetailViewport(m, "[2] DETAILS", lines, contentWidth, contentHeight)
}

func (m *Model) stackStatus(members []*app.ServiceSnapshot) (serviceVisualState, string, int) {
	running := 0
	var updating, unhealthy, unknown bool
	for _, svc := range members {
		if (svc.State.Status == config.StatusRunning || svc.State.Status == config.StatusUnhealthy) && (svc.State.Docker == nil || svc.State.Docker.Status != "restarting") {
			running++
		}
		switch m.serviceVisualState(svc) {
		case visualStarting, visualQueued:
			updating = true
		case visualUnhealthy:
			unhealthy = true
		case visualChecking, visualUnknown, visualExternal:
			unknown = true
		}
	}
	switch {
	case unhealthy:
		return visualUnhealthy, "Unhealthy", running
	case updating:
		return visualStarting, "Updating", running
	case unknown:
		return visualUnknown, "Unknown", running
	case running == 0:
		return visualStopped, "Stopped", running
	case running == len(members):
		return visualRunning, "Running", running
	default:
		return visualUnknown, "Partial", running
	}
}

func (m *Model) composeStackDetailLines(stack string, members []*app.ServiceSnapshot, contentWidth int) []string {
	aggVisual, label, running := m.stackStatus(members)
	aggLabel := fmt.Sprintf("%s %d/%d", strings.ToLower(label), running, len(members))

	lines := []string{
		serviceStatusIndicator(aggVisual) + " " + ServiceNameStyle.Render(stack) + "  " +
			visualStatusTextStyle(aggVisual).Render(aggLabel),
	}

	first := members[0]
	if spec := first.Config.ComposeRuntime; spec != nil {
		if target := serviceTargetDescription(first); target != "" {
			lines = append(lines, detailFieldLines("TARGET", target, contentWidth)...)
		}
		if spec.Dir != "" {
			lines = append(lines, detailFieldLines("DIRECTORY", spec.Dir, contentWidth)...)
		}
		stopPolicy := spec.StopMode
		if stopPolicy == "" {
			stopPolicy = "stop"
		}
		if first.Config.StopOnExitEnabled() {
			stopPolicy += ", stop on exit"
		} else {
			stopPolicy += ", keep on exit"
		}
		lines = append(lines, detailFieldLines("STOP MODE", stopPolicy, contentWidth)...)
	}

	lines = append(lines, "", DetailLabelStyle.Render(fmt.Sprintf("SERVICES (%d)", len(members))))

	now := time.Now()
	nameWidth, statusWidth := 0, 0
	for _, svc := range members {
		nameWidth = max(nameWidth, lipgloss.Width(composeShortName(svc)))
		statusWidth = max(statusWidth, lipgloss.Width(serviceDisplayStatus(svc, m.serviceVisualState(svc))))
	}
	nameWidth = min(nameWidth, max(1, contentWidth-6-statusWidth))
	for _, svc := range members {
		visual := m.serviceVisualState(svc)
		name := ansi.Truncate(composeShortName(svc), nameWidth, "…")
		status := serviceDisplayStatus(svc, visual)
		row := "  " + serviceStatusIndicator(visual) + " " + ServiceNameStyle.Render(name)
		gap := nameWidth - lipgloss.Width(name) + 2
		if lipgloss.Width(row)+gap+lipgloss.Width(status) > contentWidth {
			lines = append(lines, row)
			row = ""
			gap = min(4, max(0, contentWidth-statusWidth))
		}
		row += strings.Repeat(" ", gap) + visualStatusTextStyle(visual).Render(status)
		d := svc.State.Docker
		if d != nil && !d.StartedAt.IsZero() {
			age := uptime.Format(d.StartedAt, now, "")
			pad := statusWidth - lipgloss.Width(status) + 2
			if lipgloss.Width(row)+pad+lipgloss.Width(age) > contentWidth {
				lines = append(lines, row)
				row = ""
				pad = 4
			}
			row += strings.Repeat(" ", pad) + detailValue(age)
		}
		lines = append(lines, row)
		if d != nil {
			lines = append(lines, dockerPortLines(d, contentWidth, true)...)
		}
	}

	return lines
}

func composeShortName(svc *app.ServiceSnapshot) string {
	if svc == nil {
		return ""
	}
	if svc.Config.ComposeRuntime != nil && svc.Config.ComposeRuntime.ServiceName != "" {
		return svc.Config.ComposeRuntime.ServiceName
	}
	return svc.Name
}
