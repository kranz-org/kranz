package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/kranz-org/kranz/internal/resource"
	"github.com/muesli/termenv"
)

func TestResourceHostTableMetricColors(t *testing.T) {
	previous := lipgloss.ColorProfile()
	defer lipgloss.SetColorProfile(previous)
	lipgloss.SetColorProfile(termenv.TrueColor)
	restoreDefaultTheme(t)
	m := newTestModel()
	m.resources.host = "local"
	m.resources.snapshot.Hosts = []resource.HostUsage{
		{Name: "local", System: &resource.SystemUsage{CPUPercent: new(12.5), MemoryPercent: new(60.0)},
			CPUPercent: new(1.0), MemoryPercent: new(2.0)},
		{Name: "docker/lab", CPUPercent: new(0.0), MemoryPercent: new(3.0)},
	}
	for _, dark := range []bool{true, false} {
		if _, err := ApplyThemeForBackground(DefaultTheme, "#36A4E5", dark); err != nil {
			t.Fatal(err)
		}
		cpu, ram := resourceMetricStyles()
		lines, _, _ := m.resourceHostsTable(88, 14)
		for _, heading := range []string{cpu.Bold(true).Render("CPU"), ram.Bold(true).Render("RAM")} {
			if strings.Count(lines[1], heading) != 2 {
				t.Errorf("expected both metric groups to use colored headings: %q", lines[1])
			}
		}
		for _, tc := range []struct {
			style           lipgloss.Style
			system, project string
		}{{cpu, "12.5%", "1.0%"}, {ram, "60.0%", "2.0%"}} {
			style := selectedHostMetricStyle(tc.style)
			color := style.GetForeground().(lipgloss.Color)
			if contrastRatio(string(color), string(ColorSelection)) < 4.5 ||
				!strings.Contains(lines[2], style.Render(tc.system)) || !strings.Contains(lines[2], style.Render(tc.project)) {
				t.Errorf("selected metric missing or low contrast: %q", lines[2])
			}
		}
		if strings.Count(lines[3], ContextBarStyle.Render("—")) != 2 ||
			!strings.Contains(lines[3], cpu.Render("0.0%")) || !strings.Contains(lines[3], ram.Render("3.0%")) {
			t.Errorf("unknown and measured usage must be distinct: %q", lines[3])
		}
	}
}

func TestHostIdentitySeparatesTitleAndCapacity(t *testing.T) {
	h := resource.HostUsage{Name: "docker/lab", Transport: "ssh", Engine: "docker-desktop",
		Platform: "linux/x86_64", CPUs: 24, Memory: 15974 << 20}
	for _, tc := range []struct {
		width int
		want  string
	}{
		{100, "lab (Docker Desktop via SSH)\nLinux x86-64  │  24 CPUs  │  15.6 GiB RAM"},
		{32, "lab (Docker Desktop via SSH)\nLinux x86-64  │  24 CPUs\n15.6 GiB RAM"},
		{24, "lab\n(Docker Desktop via SSH)\nLinux x86-64  │  24 CPUs\n15.6 GiB RAM"},
	} {
		got := ansi.Strip(strings.Join(hostIdentity(h, tc.width), "\n"))
		if got != tc.want {
			t.Errorf("width %d: got %q, want %q", tc.width, got, tc.want)
		}
	}
	for width := 1; width <= 100; width++ {
		for _, line := range hostIdentity(h, width) {
			plain := strings.TrimSpace(ansi.Strip(line))
			if ansi.StringWidth(line) > width || strings.HasPrefix(plain, "│") || strings.HasSuffix(plain, "│") {
				t.Fatalf("invalid line at width %d: %q", width, plain)
			}
		}
	}
	h = resource.HostUsage{Name: "local", Memory: 8 << 30}
	if got := ansi.Strip(strings.Join(hostIdentity(h, 60), "\n")); got != "Local processes\n8 GiB RAM" {
		t.Fatalf("missing platform and CPU: %q", got)
	}
	h = resource.HostUsage{Name: "ssh"}
	if got := ansi.Strip(strings.Join(hostIdentity(h, 60), "\n")); got != "SSH commands" {
		t.Fatalf("empty capacity: %q", got)
	}
}
