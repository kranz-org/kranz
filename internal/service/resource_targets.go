package service

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/kranz-org/kranz/internal/config"
	"github.com/kranz-org/kranz/internal/dockerengine"
)

// ResourceTarget carries only the lifecycle and ownership evidence required
// by the supervisor sampler.
type ResourceTarget struct {
	Docker                 *dockerengine.Target `json:"-"`
	Containers             []string             `json:"-"`
	Key, Name, Fingerprint string
	Execution              string
	PID                    int
	State                  config.ServiceStatus
	Detached               bool
	DesiredRunning         bool
	WaitingForReadiness    bool
	Restarting             bool
	Run                    uint32
}

func (m *Manager) ResourceTargets() []ResourceTarget {
	m.mu.RLock()
	defer m.mu.RUnlock()

	targets := make([]ResourceTarget, 0, len(m.services))
	for name, svc := range m.services {
		identity := serviceIdentity(m.cfg, name)
		svc.stateMu.RLock()
		state, ids := svc.State, svc.dockerIDs
		svc.stateMu.RUnlock()
		target := ResourceTarget{Key: identity.ID, Name: name, State: state.Status,
			Detached: svc.Config.IsDetached(), DesiredRunning: svc.DesiredRunning(), Run: state.Run}
		if spec := svc.Config.ComposeRuntime; spec != nil {
			target.Docker = &dockerengine.Target{ConnectionName: spec.ConnectionName, SSH: spec.SSH, WSL: spec.WSL, Docker: spec.Docker}
		} else if spec := svc.Config.ContainerRuntime; spec != nil {
			target.Docker = &dockerengine.Target{ConnectionName: spec.ConnectionName, SSH: spec.SSH, WSL: spec.WSL, Docker: spec.Docker}
		}
		if target.Docker == nil {
			target.Execution = serviceExecution(svc.Config)
		}
		target.Containers = slices.Clone(ids)
		if state.Status == config.StatusRunning && m.healthChecker != nil &&
			svc.Config.HealthCheck != nil && svc.Config.HealthCheck.Readiness != nil {
			status := m.healthChecker.GetHealth(name)
			target.WaitingForReadiness = status == nil || !status.IsReady()
		}
		if d := state.Docker; d != nil {
			target.Restarting = d.Status == "restarting"
			target.WaitingForReadiness = target.WaitingForReadiness || d.Health == "starting"
		}
		if target.Key == "" {
			target.Key = name
		}
		if process, _ := svc.runtime(); process != nil {
			process.mu.RLock()
			if process.cmd != nil && process.cmd.Process != nil {
				target.PID, target.Fingerprint = process.cmd.Process.Pid, process.birthFingerprint
			}
			process.mu.RUnlock()
		}
		targets = append(targets, target)
	}
	return targets
}

// The executable identifies a local SSH client. Never parse a destination
// from shell arguments or attribute client measurements to the remote command.
func serviceExecution(s config.Service) string {
	if s.ForwardRuntime != nil {
		return "ssh-forward"
	}
	if s.RemoteRuntime != nil {
		if s.RemoteRuntime.Container != "" {
			return "docker-exec"
		}
		if s.RemoteRuntime.SSH != nil {
			return "ssh"
		}
		if s.RemoteRuntime.WSL != nil {
			return "wsl"
		}
	}
	if start := s.StartAction(); start != nil {
		words := strings.Fields(start.Command)
		if len(words) == 0 && len(start.Argv) > 0 {
			words = start.Argv
		}
		if len(words) > 0 && words[0] == "exec" {
			words = words[1:]
		}
		if len(words) > 0 {
			switch filepath.Base(strings.Trim(words[0], "'\"")) {
			case "ssh", "ssh.exe":
				return "ssh"
			case "wsl", "wsl.exe":
				return "wsl"
			}
		}
	}
	return ""
}
