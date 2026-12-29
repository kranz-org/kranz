package service

import (
	"context"
	"fmt"

	"github.com/kranz-org/kranz/internal/config"
	"github.com/kranz-org/kranz/internal/dockerengine"
)

func (m *Manager) startDetachedLogs(svc *Service) {
	if svc == nil {
		return
	}
	if svc.Config.Lifecycle.Logs == nil || (svc.Status() != config.StatusRunning && svc.Status() != config.StatusUnhealthy) {
		return
	}
	m.logsMu.Lock()
	if _, exists := m.detachedLogs[svc.Name]; exists {
		m.logsMu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	follower := &detachedLogFollower{cancel: cancel, done: make(chan struct{})}
	m.detachedLogs[svc.Name] = follower
	m.logsMu.Unlock()
	go m.followDetachedLogs(ctx, svc, *svc.Config.Lifecycle.Logs, follower)
}

func (m *Manager) followDetachedLogs(ctx context.Context, svc *Service, action config.Action, follower *detachedLogFollower) {
	defer close(follower.done)
	defer func() {
		m.logsMu.Lock()
		if m.detachedLogs[svc.Name] == follower {
			delete(m.detachedLogs, svc.Name)
		}
		m.logsMu.Unlock()
	}()
	if spec := svc.Config.ContainerRuntime; spec != nil && spec.Container != "" {
		client := dockerengine.NewClient(dockerengine.Target{
			ConnectionName: spec.ConnectionName, SSH: spec.SSH, WSL: spec.WSL, Docker: spec.Docker,
		})
		defer client.Close()
		m.followContainerLogs(ctx, client, dockerLogTarget{svc: svc, id: spec.Container}, 100)
		return
	}
	id := lifecycleActionID(svc.Name, "logs")
	result, _ := m.actions.runDefinition(ctx, id, action, func(entry CapturedOutput) {
		svc.AppendLogAtSource(entry.CapturedAt, entry.Source, entry.Text)
	})
	if ctx.Err() == nil {
		svc.AppendLog(fmt.Sprintf("[Kranz] Detached log follower %s · exit %d", result.Status.String(), result.ExitCode))
	}
}

func (m *Manager) stopDetachedLogs(name string) {
	m.logsMu.Lock()
	follower := m.detachedLogs[name]
	delete(m.detachedLogs, name)
	m.logsMu.Unlock()
	if follower != nil {
		follower.cancel()
		<-follower.done
	}
}

func (m *Manager) stopAllDetachedLogs() {
	m.logsMu.Lock()
	followers := make([]*detachedLogFollower, 0, len(m.detachedLogs))
	for name, follower := range m.detachedLogs {
		followers = append(followers, follower)
		delete(m.detachedLogs, name)
	}
	m.logsMu.Unlock()
	for _, follower := range followers {
		follower.cancel()
	}
	for _, follower := range followers {
		<-follower.done
	}
}

func (m *Manager) reconcileDetachedLogs() {
	for _, svc := range m.Services() {
		m.startDetachedLogs(svc)
	}
}
