package runtime

import (
	"context"
	"maps"
	"reflect"
	"runtime"
	"slices"
	"sync"
	"time"

	"github.com/kranz-org/kranz/internal/config"
	"github.com/kranz-org/kranz/internal/dockerengine"
	"github.com/kranz-org/kranz/internal/resource"
	"github.com/kranz-org/kranz/internal/service"
)

type dockerSample struct {
	id     string
	cpu    *float64
	memory *uint64
	pids   *int
}

type dockerBatch struct {
	info       dockerengine.EngineInfo
	infoAt, at time.Time
	reused     bool
	system     *resource.SystemUsage
	stats      map[string]dockerengine.Stats
	samples    map[string]dockerSample
}

// Each connection runs at most one asynchronous batch. A slow remote engine
// must never block local sampling, another engine, or a resource query.
type dockerSampler struct {
	system  systemProbe
	target  dockerengine.Target
	client  *dockerengine.Client
	pending chan dockerBatch
	cancel  context.CancelFunc
	last    dockerBatch
}

func (s *dockerSampler) close() {
	s.system.close()
	if s.pending != nil {
		s.cancel()
		<-s.pending
		s.pending = nil
	}
	s.client.Close()
}

func (s *dockerSampler) poll(now time.Time, ids []string) dockerBatch {
	s.last.reused = true
	if s.pending != nil {
		select {
		case batch := <-s.pending:
			s.cancel()
			s.last = batch
			s.pending = nil
		default:
		}
	}
	if s.pending == nil && len(ids) == 0 && now.Sub(s.last.infoAt) < time.Minute {
		// Keep capacity for stopped stacks without polling an empty container list.
		s.last.stats, s.last.samples = nil, nil
		return s.last
	}
	if s.pending == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		s.cancel = cancel
		s.pending = make(chan dockerBatch, 1)
		prev, pending, probeSystem := s.last, s.pending, s.system.command == ""
		go func() { pending <- readDockerBatch(ctx, s.client, ids, prev, probeSystem) }()
	}
	b := s.last
	if now.Sub(b.at) > resourceStaleAfter {
		b.samples = nil
	}
	if now.Sub(b.at) > 5*time.Second {
		b.system = nil
	}
	return b
}

func readDockerBatch(ctx context.Context, client *dockerengine.Client, ids []string, prev dockerBatch, probePodmanSystem bool) dockerBatch {
	b := dockerBatch{info: prev.info, infoAt: prev.infoAt, stats: make(map[string]dockerengine.Stats), samples: make(map[string]dockerSample)}
	if time.Since(b.infoAt) > time.Minute {
		infoCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		if info, err := client.Info(infoCtx); err == nil {
			b.info = info
			b.infoAt = time.Now()
		}
		cancel()
	}
	// Bound the number of concurrent dial-stdio streams per SSH connection.
	var wg sync.WaitGroup
	var mu sync.Mutex
	for worker := 0; worker < min(len(ids), 2); worker++ {
		wg.Go(func() {
			for i := worker; i < len(ids) && ctx.Err() == nil; i += 2 {
				id := ids[i]
				stats, err := client.Stats(ctx, id)
				if err != nil {
					continue
				}
				sample := dockerSample{id: stats.ID, memory: stats.WorkingSet(), pids: stats.PIDs.Current}
				if sample.id == "" {
					sample.id = id
				}
				if old, ok := prev.stats[id]; ok && time.Since(prev.at) <= resourceStaleAfter {
					sample.cpu = stats.CPUPercent(old, b.info.NCPU)
				}
				mu.Lock()
				b.stats[id] = stats
				b.samples[id] = sample
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if b.info.NCPU == 0 {
		for _, st := range b.stats {
			b.info.NCPU = max(b.info.NCPU, st.CPU.Online)
		}
	}
	if probePodmanSystem && b.info.Engine == "podman" {
		podCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		if sys, err := client.PodmanSystemUsage(podCtx); err == nil && sys != nil {
			b.system = &resource.SystemUsage{
				CPUPercent:    sys.CPUPercent,
				UsedMemory:    sys.UsedMemory,
				MemoryPercent: sys.MemoryPercent,
			}
		}
		cancel()
	}
	b.at = time.Now()
	return b
}

type dockerSum struct {
	cpu     *float64
	memory  *uint64
	pids    *int
	partial bool
}

func addSample[T int | uint64 | float64](sum **T, value *T) {
	if value == nil {
		return
	}
	if *sum == nil {
		*sum = new(T)
	}
	**sum += *value
}

func (s *dockerSum) add(sample dockerSample) {
	addSample(&s.cpu, sample.cpu)
	addSample(&s.memory, sample.memory)
	addSample(&s.pids, sample.pids)
	s.partial = s.partial || sample.cpu == nil || sample.memory == nil
}

func hostUsage(name, platform string, cpus int, memory uint64, sum dockerSum) resource.HostUsage {
	h := resource.HostUsage{Name: name, Platform: platform, CPUs: cpus, Memory: memory, UsedMemory: sum.memory, Partial: sum.partial}
	if cpus > 0 && sum.cpu != nil {
		h.CPUPercent = new(*sum.cpu / float64(cpus))
	}
	if memory > 0 && sum.memory != nil {
		h.MemoryPercent = new(float64(*sum.memory) * 100 / float64(memory))
	}
	return h
}

var physicalMemory = sync.OnceValue(resourcePhysicalMemory)
var localExecContext = sync.OnceValue(localExecutionContext)

func localHostUsage(c resourceCurrent) resource.HostUsage {
	h := hostUsage("local", runtime.GOOS+"/"+runtime.GOARCH, runtime.NumCPU(), physicalMemory(), dockerSum{cpu: c.cpu, memory: c.rss, partial: c.partial})
	h.Engine = localExecContext()
	return h
}

type dockerGroup struct {
	target   dockerengine.Target
	ids      map[string]bool
	services []service.ResourceTarget
}

type dockerHost struct {
	system *resource.SystemUsage
	name   string
	info   dockerengine.EngineInfo
	seen   map[string]bool
	active bool
	total  dockerSum
}

func (h *dockerHost) measure(t service.ResourceTarget, b dockerBatch) resourceCurrent {
	c := resourceCurrent{external: true, host: h.name, state: t.State.String()}
	if t.WaitingForReadiness {
		c.state = "starting"
	}
	if t.Restarting {
		c.state = "restarting"
	}
	if len(t.Containers) > 0 || t.State != config.StatusStopped {
		h.active = true
	}
	if len(t.Containers) == 0 {
		if t.State == config.StatusStopped {
			c.cpu, c.rss, c.processCount = new(float64), new(uint64), new(int)
			if t.DesiredRunning {
				c.state = "queued"
			}
		} else {
			c.partial, c.reason = true, "Waiting for running containers"
			if t.State == config.StatusRunning || t.State == config.StatusUnhealthy {
				h.total.partial = true
			}
		}
		return c
	}
	var sum dockerSum
	for _, id := range t.Containers {
		sample, ok := b.samples[id]
		if !ok {
			sum.partial, h.total.partial = true, true
			continue
		}
		sum.add(sample)
		if !h.seen[sample.id] {
			h.seen[sample.id] = true
			h.total.add(sample)
		}
	}
	c.cpu, c.rss, c.processCount, c.partial = sum.cpu, sum.memory, sum.pids, sum.partial
	if c.cpu != nil || c.rss != nil {
		c.measuredAt = b.at.UnixNano()
		c.reused = b.reused
	}
	switch {
	case b.at.IsZero():
		c.reason = "Waiting for Docker stats"
	case sum.memory == nil && sum.cpu == nil:
		c.reason = "Docker stats unavailable"
	case sum.cpu == nil:
		c.reason = "Waiting for Docker CPU baseline"
	case b.reused:
		c.partial, h.total.partial = true, true
		c.reason = "Waiting for fresh Docker stats"
	case sum.partial:
		c.reason = "Incomplete Docker stats"
	}
	return c
}

func (m *resourceMonitor) closeDockerSamplers() {
	for _, s := range m.docker {
		s.close()
	}
}

func (m *resourceMonitor) sampleDocker(targets []service.ResourceTarget, now time.Time) (map[string]resourceCurrent, []resource.HostUsage) {
	groups := map[string]*dockerGroup{}
	for _, t := range targets {
		if t.Docker == nil {
			continue
		}
		name := t.Docker.ConnectionName
		g := groups[name]
		if g == nil {
			g = &dockerGroup{target: *t.Docker, ids: make(map[string]bool)}
			groups[name] = g
		}
		g.services = append(g.services, t)
		for _, id := range t.Containers {
			g.ids[id] = true
		}
	}
	for name, s := range m.docker {
		if g := groups[name]; g == nil || !reflect.DeepEqual(s.target, g.target) {
			s.close()
			delete(m.docker, name)
		}
	}
	rows := make(map[string]resourceCurrent)
	engines := make(map[string]*dockerHost)
	var ordered []*dockerHost
	for _, name := range slices.Sorted(maps.Keys(groups)) {
		g := groups[name]
		s := m.docker[name]
		if s == nil {
			s = &dockerSampler{target: g.target, client: dockerengine.NewClient(g.target), system: systemProbe{command: systemProbeCommand(g.target)}}
			m.docker[name] = s
		}
		batch := s.poll(now, slices.Sorted(maps.Keys(g.ids)))
		// Engine and container identifiers stay in this collector. Only the
		// configured connection label crosses the snapshot boundary.
		key := "connection:" + name
		if batch.info.ID != "" {
			key = "engine:" + batch.info.ID
		}
		host := engines[key]
		if host == nil {
			label := "docker"
			if name != "" {
				label += "/" + name
			}
			host = &dockerHost{name: label, info: batch.info, seen: map[string]bool{}}
			engines[key] = host
			ordered = append(ordered, host)
		}
		if host.system == nil && batch.info.MemTotal > 0 {
			host.system = s.system.poll(now, batch.info.MemTotal)
		}
		if host.system == nil && batch.system != nil {
			host.system = batch.system
		}
		for _, t := range g.services {
			rows[t.Key] = host.measure(t, batch)
		}
	}
	var hosts []resource.HostUsage
	for _, h := range ordered {
		info := h.info
		platform := info.OSType
		if info.Architecture != "" {
			platform += "/" + info.Architecture
		}
		if !h.active {
			h.total.cpu, h.total.memory = new(float64), new(uint64)
		}
		usage := hostUsage(h.name, platform, info.NCPU, info.MemTotal, h.total)
		usage.System = h.system
		usage.Transport, usage.Engine = info.Transport, info.Engine
		hosts = append(hosts, usage)
	}
	return rows, hosts
}
