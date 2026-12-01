package service

import "github.com/kranz-org/kranz/internal/config"

// ResourceTarget carries only the lifecycle and ownership evidence required
// by the supervisor sampler.
type ResourceTarget struct {
	Key, Name, Fingerprint string
	PID                    int
	State                  config.ServiceStatus
	Detached               bool
	DesiredRunning         bool
	WaitingForReadiness    bool
	Run                    uint32
}

func (m *Manager) ResourceTargets() []ResourceTarget {
	m.mu.RLock()
	defer m.mu.RUnlock()

	targets := make([]ResourceTarget, 0, len(m.services))
	for name, svc := range m.services {
		identity := serviceIdentity(m.cfg, name)
		state := svc.GetState()
		target := ResourceTarget{Key: identity.ID, Name: name, State: state.Status,
			Detached: svc.Config.IsDetached(), DesiredRunning: svc.DesiredRunning(), Run: state.Run}
		if state.Status == config.StatusRunning && m.healthChecker != nil &&
			svc.Config.HealthCheck != nil && svc.Config.HealthCheck.Readiness != nil {
			status := m.healthChecker.GetHealth(name)
			target.WaitingForReadiness = status == nil || !status.IsReady()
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
