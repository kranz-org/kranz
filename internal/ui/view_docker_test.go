package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/kranz-org/kranz/internal/app"
	"github.com/kranz-org/kranz/internal/config"
	"github.com/muesli/termenv"
)

func TestDockerStackDetailsAndHealth(t *testing.T) {
	m := &Model{}
	start := time.Now().Add(-2*time.Hour - 5*time.Minute)
	d := &config.DockerState{Status: "running", StartedAt: start, Ports: []config.DockerPort{
		{ContainerPort: 80, HostPort: 8080, Protocol: "tcp"},
		{ContainerPort: 53, Protocol: "udp"},
	}}
	svc := &app.ServiceSnapshot{Name: "shop/api", Config: config.Service{ComposeRuntime: &config.ComposeRuntimeSpec{StackName: "shop", ServiceName: "api"}}, State: config.ServiceState{Status: config.StatusRunning, StartedAt: start, Docker: d}}
	for _, tc := range []struct{ status, health, label string }{
		{"running", "", "Running"}, {"running", "starting", "Starting"}, {"running", "healthy", "Healthy"}, {"running", "unhealthy", "Unhealthy"}, {"restarting", "", "Restarting"},
	} {
		d.Status, d.Health = tc.status, tc.health
		if got := serviceDisplayStatus(svc, m.serviceVisualState(svc)); got != tc.label {
			t.Fatalf("label %s, want %s", got, tc.label)
		}
	}
	d.Status, d.Health = "running", "healthy"
	lines := m.composeStackDetailLines("shop", []*app.ServiceSnapshot{svc}, 40)
	for _, line := range lines {
		if lipgloss.Width(line) > 40 {
			t.Errorf("line too wide: %q", line)
		}
	}
	stack := ansi.Strip(strings.Join(lines, "\n"))
	for _, want := range []string{"api", "Healthy", "2h5m", "8080 → 80/tcp", "53/udp"} {
		if !strings.Contains(stack, want) {
			t.Errorf("missing %s in %s", want, stack)
		}
	}
	ports := ansi.Strip(strings.Join(m.renderPortDetailLines(svc, 40), "\n"))
	if !strings.Contains(ports, "PUBLISHED 8080 → 80/tcp") || !strings.Contains(ports, "EXPOSED 53/udp") {
		t.Errorf("ports: %s", ports)
	}
}

func TestDockerPortListsUseThemeColorAndKeepBindingsTogether(t *testing.T) {
	profile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	defer lipgloss.SetColorProfile(profile)
	m := &Model{}
	d := &config.DockerState{Status: "running", Image: "shop-api:2", RestartCount: 3, Ports: []config.DockerPort{
		{ContainerPort: 53, Protocol: "udp"},
		{ContainerPort: 80, HostPort: 8080, Protocol: "tcp"},
		{ContainerPort: 443, HostPort: 8443, Protocol: "tcp", LoopbackOnly: true},
	}}
	svc := &app.ServiceSnapshot{Name: "shop/api", Config: config.Service{Supervision: config.SupervisionDetached, ComposeRuntime: &config.ComposeRuntimeSpec{StackName: "shop", ServiceName: "api"}}, State: config.ServiceState{Status: config.StatusRunning, Docker: d, NewLogCount: 12}, DetectedPorts: []int{8080, 8443}}
	for _, focused := range []bool{false, true} {
		for _, row := range []string{m.renderComposeChildLine(svc, 46, focused), m.renderServiceOwnerLine(svc, 46, focused)} {
			plain := ansi.Strip(row)
			if lipgloss.Width(row) != 46 || !strings.HasSuffix(plain, ":8080 :8443") || strings.Contains(plain, ":53") || !strings.Contains(row, PortStyle.Render(":8080")) || (!focused && !strings.Contains(plain, "+12")) {
				t.Fatalf("invalid port column %q", row)
			}
		}
	}
	for width := 18; width <= 65; width++ {
		row := m.renderComposeChildLine(svc, width, false)
		if lipgloss.Width(row) != width {
			t.Fatalf("row width %d: %q", width, row)
		}
		for _, stack := range []bool{true, false} {
			lines := dockerPortLines(d, width, stack)
			for _, line := range lines {
				if lipgloss.Width(line) > width {
					t.Fatalf("overflow %d: %q", width, line)
				}
			}
			text := strings.Join(lines, "\n")
			for _, number := range []string{"8080", "80", "8443", "443", "53"} {
				if !strings.Contains(text, PortStyle.Render(number)) {
					t.Fatalf("width %d lost color or number %s: %q", width, number, text)
				}
			}
			if width >= 40 {
				plain := ansi.Strip(text)
				if len(lines) != 3 || !strings.Contains(ansi.Strip(lines[0]), "8080 → 80/tcp") || !strings.Contains(ansi.Strip(lines[1]), "8443 → 443/tcp  loopback") || !strings.Contains(ansi.Strip(lines[2]), "53/udp") {
					t.Fatalf("expected a binding per row: %s", plain)
				}
			}
		}
	}
	details := ansi.Strip(strings.Join(m.serviceDetailLines(svc, 48), "\n"))
	if !strings.Contains(details, "IMAGE shop-api:2") || !strings.Contains(details, "RESTARTS 3") || strings.Contains(details, "PID 0") || strings.Count(details, "8080") != 1 {
		t.Fatalf("unexpected container details: %s", details)
	}
}
