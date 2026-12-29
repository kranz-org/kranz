package service

import (
	"cmp"
	"context"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/kranz-org/kranz/internal/config"
	"github.com/kranz-org/kranz/internal/dockerengine"
)

type containerInspector interface {
	InspectContainer(context.Context, string) (dockerengine.ContainerDetails, error)
}

type cachedStart struct {
	restartCount int
	startedAt    time.Time
	expires      time.Time
}

// List already supplies health and ports. Only inspect active containers whose
// start time is unknown or expired. Events invalidate the cache immediately,
// and expiry covers missed events when the stream reconnects.
type composeStarts map[string]cachedStart

func (starts composeStarts) enrich(ctx context.Context, client containerInspector, containers []composePSContainer) {
	now := time.Now()
	var pending []*composePSContainer
	next := make(composeStarts)
	for i := range containers {
		c := &containers[i]
		if c.ID == "" || (c.State != "running" && c.State != "restarting") {
			continue
		}
		if known, ok := starts[c.ID]; ok && c.State == "running" && now.Before(known.expires) {
			c.RestartCount = known.restartCount
			c.StartedAt = known.startedAt
			next[c.ID] = known
		} else {
			pending = append(pending, c)
		}
	}
	// Keep the number of dial-stdio sessions bounded even for large stacks.
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var workers sync.WaitGroup
	for index := 0; index < min(2, len(pending)); index++ {
		workers.Go(func() {
			for i := index; i < len(pending) && ctx.Err() == nil; i += 2 {
				c := pending[i]
				d, err := client.InspectContainer(ctx, c.ID)
				if err != nil || d.Status != c.State {
					continue
				}
				c.RestartCount = d.RestartCount
				if d.Status != "running" {
					continue
				}
				c.StartedAt = d.StartedAt
				if d.Health != "" {
					c.Health = d.Health
				}
				if len(d.Ports) > 0 {
					c.Ports = d.Ports
				}
			}
		})
	}
	workers.Wait()
	clear(starts)
	for id, entry := range next {
		starts[id] = entry
	}
	for _, c := range pending {
		if !c.StartedAt.IsZero() {
			starts[c.ID] = cachedStart{startedAt: c.StartedAt, restartCount: c.RestartCount, expires: now.Add(time.Minute)}
		}
	}
}

// A replicated service has been up as a group since its newest running
// replica started. Only report healthy if all active replicas confirm it.
func dockerState(containers []composePSContainer) *config.DockerState {
	d := &config.DockerState{Status: "running", Health: "healthy"}
	active, unknownStart := false, false
	for _, c := range containers {
		state := strings.ToLower(c.State)
		if state != "running" && state != "restarting" {
			continue
		}
		if !active {
			d.Image = c.Image
		} else if c.Image != d.Image {
			d.Image = ""
		}
		active = true
		d.RestartCount += c.RestartCount
		if state == "restarting" {
			d.Status = "restarting"
			continue
		}
		if c.StartedAt.IsZero() {
			unknownStart = true
		}
		if c.StartedAt.After(d.StartedAt) {
			d.StartedAt = c.StartedAt
		}
		switch strings.ToLower(c.Health) {
		case "unhealthy":
			d.Health = "unhealthy"
		case "starting":
			if d.Health != "unhealthy" {
				d.Health = "starting"
			}
		case "healthy":
		default:
			if d.Health == "healthy" {
				d.Health = ""
			}
		}
		for _, p := range c.Ports {
			addDockerPort(d, p.PublicPort, p.PrivatePort, p.Type, p.IP)
		}
		for _, p := range c.Publishers {
			addDockerPort(d, p.PublishedPort, p.TargetPort, p.Protocol, p.URL)
		}
	}
	if !active {
		return nil
	}
	if d.Status == "restarting" {
		d.Health = ""
	}
	if unknownStart || d.Status == "restarting" {
		d.StartedAt = time.Time{}
	}
	slices.SortFunc(d.Ports, func(a, b config.DockerPort) int {
		return cmp.Or(cmp.Compare(a.ContainerPort, b.ContainerPort), cmp.Compare(a.Protocol, b.Protocol), cmp.Compare(a.HostPort, b.HostPort))
	})
	// IPv4 and IPv6 often report the same mapping. Only call it
	// loopback-only if every binding for that port is loopback.
	merged := d.Ports[:0]
	for _, p := range d.Ports {
		if len(merged) > 0 {
			last := &merged[len(merged)-1]
			if last.HostPort == p.HostPort && last.ContainerPort == p.ContainerPort && last.Protocol == p.Protocol {
				last.LoopbackOnly = last.LoopbackOnly && p.LoopbackOnly
				continue
			}
		}
		merged = append(merged, p)
	}
	d.Ports = merged
	return d
}

func addDockerPort(d *config.DockerState, host, container int, protocol, address string) {
	if container < 1 || container > 65535 || host < 0 || host > 65535 {
		return
	}
	switch protocol {
	case "":
		protocol = "tcp"
	case "tcp", "udp", "sctp":
	default:
		return
	}
	ip, _ := netip.ParseAddr(address)
	d.Ports = append(d.Ports, config.DockerPort{HostPort: host, ContainerPort: container, Protocol: protocol, LoopbackOnly: host != 0 && ip.IsLoopback()})
}

func (s *Service) setDockerContainers(containers []composePSContainer) {
	d := dockerState(containers)
	var ids []string
	for _, c := range containers {
		if c.ID != "" && strings.EqualFold(c.State, "running") {
			ids = append(ids, c.ID)
		}
	}
	slices.Sort(ids)
	s.setDockerState(d, slices.Compact(ids)...)
}

func (s *Service) setDockerState(d *config.DockerState, ids ...string) {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	if s.State.Status != config.StatusRunning && s.State.Status != config.StatusUnhealthy {
		return
	}
	s.State.Docker = d
	s.dockerIDs = ids
	var ports []int
	if d != nil {
		for _, p := range d.Ports {
			if p.HostPort != 0 {
				ports = append(ports, p.HostPort)
			}
		}
	}
	s.setExternalPortsLocked(ports)
}

// ensureDockerRunningState preserves previously inspected Docker metadata and
// container IDs during transient CLI status fallbacks, initializing a minimal
// state with fallbackID only when no Docker state has been recorded yet.
func (s *Service) ensureDockerRunningState(fallbackID string) {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	if s.State.Status != config.StatusRunning && s.State.Status != config.StatusUnhealthy {
		return
	}
	if s.State.Docker == nil {
		s.State.Docker = &config.DockerState{Status: "running"}
	}
	if len(s.dockerIDs) == 0 && fallbackID != "" {
		s.dockerIDs = []string{fallbackID}
	}
}
