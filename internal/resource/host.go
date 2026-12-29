package resource

import (
	"fmt"
	"strings"
)

// SystemUsage includes all workloads on the machine. A missing observation
// is distinct from a machine at zero load.
type SystemUsage struct {
	CPUPercent    *float64 `json:"cpu_pct"`
	UsedMemory    *uint64  `json:"used_bytes"`
	MemoryPercent *float64 `json:"memory_pct"`
}

// HostUsage reports project usage and, when available, whole-machine usage.
type HostUsage struct {
	Transport     string       `json:"transport,omitempty"`
	Engine        string       `json:"engine,omitempty"`
	System        *SystemUsage `json:"system,omitempty"`
	Runtime       string       `json:"runtime"`
	Name          string       `json:"name"`
	Platform      string       `json:"platform,omitempty"`
	CPUs          int          `json:"cpus,omitempty"`
	Memory        uint64       `json:"memory_bytes,omitempty"`
	CPUPercent    *float64     `json:"cpu_pct"`
	UsedMemory    *uint64      `json:"used_bytes"`
	MemoryPercent *float64     `json:"memory_pct"`
	Partial       bool         `json:"partial,omitempty"`
}

// CapacityLabels keeps each value and its unit together for adaptive layouts.
func (h HostUsage) CapacityLabels() (platform, cpu, memory string) {
	if h.Platform != "" {
		osName, arch, _ := strings.Cut(h.Platform, "/")
		switch osName {
		case "darwin":
			osName = "macOS"
		case "linux":
			osName = "Linux"
		case "windows":
			osName = "Windows"
		}
		switch arch {
		case "aarch64", "arm64":
			arch = "ARM64"
		case "amd64", "x86_64":
			arch = "x86-64"
		}
		platform = strings.TrimSpace(osName + " " + arch)
	}
	if h.CPUs > 0 {
		cpu = fmt.Sprintf("%d CPUs", h.CPUs)
	}
	if h.Memory > 0 {
		memory = strings.TrimSuffix(fmt.Sprintf("%.1f", float64(h.Memory)/(1<<30)), ".0") + " GiB RAM"
	}
	return platform, cpu, memory
}

func (h HostUsage) Capacity() string {
	platform, cpu, memory := h.CapacityLabels()
	var fields []string
	for _, field := range []string{platform, cpu, memory} {
		if field != "" {
			fields = append(fields, field)
		}
	}
	return strings.Join(fields, "    ")
}

// Environment keeps connection aliases stable for lookups while describing
// the process or container engine separately from a Kranz runtime.
func (h HostUsage) Environment() string {
	if h.Name == "ssh" {
		return "SSH commands"
	}
	if h.Name == "local" {
		switch h.Engine {
		case "wsl":
			return "Local processes (WSL)"
		case "container":
			return "Local processes (Container)"
		}
		return "Local processes"
	}
	engine := "Docker"
	switch h.Engine {
	case "orbstack":
		engine = "OrbStack"
	case "docker-desktop":
		engine = "Docker Desktop"
	case "podman":
		engine = "Podman"
	case "colima":
		engine = "Colima"
	case "lima":
		engine = "Lima"
	case "rancher-desktop":
		engine = "Rancher Desktop"
	}
	switch h.Transport {
	case "local":
		engine = "Local " + engine
	case "ssh":
		engine += " via SSH"
	case "ssh-wsl":
		engine += " via SSH/WSL"
	case "wsl":
		engine += " in WSL"
	case "tcp":
		engine += " via TCP"
	}
	if alias := strings.TrimPrefix(h.Name, "docker/"); alias != "" && h.Name != "docker" && !strings.EqualFold(alias, h.Engine) {
		return alias + " (" + engine + ")"
	}
	return engine
}

func (s *Snapshot) Environment(row Row) string {
	switch row.Execution {
	case "ssh-forward":
		return "SSH tunnel"
	case "ssh":
		if row.External {
			return "SSH command"
		}
		return "SSH client"
	case "wsl":
		return "WSL command"
	case "docker-exec":
		return "Container exec"
	}
	if row.Host != "" {
		if s != nil {
			for _, h := range s.Hosts {
				if h.Runtime == row.Runtime && h.Name == row.Host {
					return h.Environment()
				}
			}
		}
		return HostUsage{Name: row.Host}.Environment()
	}
	if row.External || row.Reason == "External service" {
		return "External"
	}
	return "Local processes"
}
