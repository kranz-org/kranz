package service

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/kranz-org/kranz/internal/config"
)

// The project monitor owns this map. Its existing container snapshot supplies
// IDs, including replicas, without a second list request or a second event loop.
type composeProjectLogs map[dockerLogTarget]*detachedLogFollower

func (logs composeProjectLogs) stop() {
	for _, f := range logs {
		f.cancel()
	}
	for key, f := range logs {
		<-f.done
		delete(logs, key)
	}
}

// Resolve the target set for one stack. With name-only Compose output,
// use one CLI process for the entire stack instead of mixing two sources.
func (logs composeProjectLogs) stackTargets(members []*Service, byService map[string][]composePSContainer, hasEngine bool) []dockerLogTarget {
	var targets []dockerLogTarget
	for _, svc := range members {
		spec := svc.Config.ComposeRuntime
		names := []string{spec.ServiceName}
		if spec.IsStackRow {
			// Stacks can share a Compose project. A running member of a
			// different stack does not make this aggregate row active.
			if status := svc.Status(); status != config.StatusRunning && status != config.StatusUnhealthy {
				continue
			}
			names = spec.StackServices
			if len(names) == 0 {
				for name := range byService {
					names = append(names, name)
				}
			}
		}
		for _, name := range names {
			for _, c := range byService[name] {
				if !strings.EqualFold(c.State, "running") {
					continue
				}
				if !hasEngine || c.ID == "" {
					return []dockerLogTarget{{svc: members[0]}}
				}
				target := dockerLogTarget{svc: svc, id: c.ID}
				if spec.IsStackRow {
					target.prefix = name + " | "
				}
				if logs[target] == nil {
					for prev := range logs {
						if prev.svc == svc && sameContainerID(prev.id, c.ID) {
							target = prev
							break
						}
					}
				}
				targets = append(targets, target)
			}
		}
	}
	return targets
}

func (logs composeProjectLogs) reconcile(ctx context.Context, m *Manager, client dockerLogClient, services []*Service, byService map[string][]composePSContainer) {
	stacks := make(map[string][]*Service)
	for _, svc := range services {
		if spec := svc.Config.ComposeRuntime; spec != nil && spec.LogsEnabled {
			key := spec.StackKey()
			stacks[key] = append(stacks[key], svc)
		}
	}
	wanted := make(map[dockerLogTarget]bool)
	for _, members := range stacks {
		for _, target := range logs.stackTargets(members, byService, client != nil) {
			wanted[target] = true
		}
	}
	// A change between name-only and ID-based monitoring has no shared
	// log cursor. Follow live output instead of replaying the initial tail.
	switched := make(map[string]bool)
	for target, f := range logs {
		if !wanted[target] {
			key := target.svc.Config.ComposeRuntime.StackKey()
			if members := stacks[key]; len(members) > 0 && (target.id == "") != wanted[dockerLogTarget{svc: members[0]}] {
				switched[key] = true
			}
			f.cancel()
		}
	}
	for target, f := range logs {
		if !wanted[target] {
			<-f.done
			delete(logs, target)
		}
	}
	for target := range wanted {
		if logs[target] != nil || ctx.Err() != nil {
			continue
		}
		child, cancel := context.WithCancel(ctx)
		f := &detachedLogFollower{cancel: cancel, done: make(chan struct{})}
		logs[target] = f
		key := target.svc.Config.ComposeRuntime.StackKey()
		tail := 50
		if switched[key] {
			tail = 0
		}
		go func() {
			defer close(f.done)
			if target.id == "" {
				m.followLegacyComposeLogs(child, stacks[key], strconv.Itoa(tail))
			} else {
				m.followContainerLogs(child, client, target, tail)
			}
		}()
	}
}

func (m *Manager) followLegacyComposeLogs(ctx context.Context, services []*Service, tail string) {
	svc := services[0]
	spec := svc.Config.ComposeRuntime
	byName := make(map[string]*Service)
	for _, member := range services {
		byName[member.Config.ComposeRuntime.ServiceName] = member
	}
	id := lifecycleActionID(spec.StackName, "logs")
	allStopping := func() bool {
		for _, member := range services {
			st := member.Status()
			if st != config.StatusStopping && st != config.StatusStopped {
				return false
			}
		}
		return true
	}
	for ctx.Err() == nil {
		if allStopping() {
			select {
			case <-ctx.Done():
				return
			case <-time.After(500 * time.Millisecond):
			}
			continue
		}
		args := append([]string{"logs", "-f", "--tail", tail, "--no-color"}, spec.StackServices...)
		action := config.Action{Command: config.BuildComposeCommandFor(spec, args, true), Dir: svc.Config.Dir, Shell: svc.Config.Shell}
		_, _ = m.actions.runDefinition(ctx, id, action, func(entry CapturedOutput) {
			target, body := svc, entry.Text
			if !spec.IsStackRow {
				target, body = routeComposeLogLine(entry.Text, byName)
			}
			if target != nil {
				target.AppendLogAtSource(entry.CapturedAt, entry.Source, body)
				tail = "0"
			}
		})
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}
