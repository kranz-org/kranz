package runtime

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/kranz-org/kranz/internal/config"
	"github.com/kranz-org/kranz/internal/dockerengine"
	"github.com/kranz-org/kranz/internal/resource"
	"github.com/kranz-org/kranz/internal/shell"
)

// CPU ticks and memory are sampled independently of the project's workloads.
type systemCounters struct {
	total, idle  uint64
	memory, used uint64
}

func (s systemCounters) usage(prev systemCounters) *resource.SystemUsage {
	var u resource.SystemUsage
	if prev.total != 0 && s.total > prev.total && s.idle >= prev.idle {
		total, idle := s.total-prev.total, s.idle-prev.idle
		if idle <= total {
			u.CPUPercent = new(float64(total-idle) * 100 / float64(total))
		}
	}
	if s.memory > 0 && s.used <= s.memory {
		u.UsedMemory = new(s.used)
		u.MemoryPercent = new(float64(s.used) * 100 / float64(s.memory))
	}
	if u.UsedMemory == nil && u.CPUPercent == nil {
		return nil
	}
	return &u
}

func parseProcCounters(data string) systemCounters {
	var c systemCounters
	var total, available uint64
	var hasAvailable bool
	for line := range strings.Lines(data) {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		switch fields[0] {
		case "cpu":
			if len(fields) < 5 {
				continue
			}
			// Guest ticks already count towards user and nice time.
			for i, field := range fields[1:min(9, len(fields))] {
				value, err := strconv.ParseUint(field, 10, 64)
				if err != nil {
					c.total, c.idle = 0, 0
					break
				}
				c.total += value
				if i == 3 || i == 4 {
					c.idle += value
				}
			}
		case "MemTotal:", "MemAvailable:":
			value, err := strconv.ParseUint(fields[1], 10, 64)
			if err != nil || value > ^uint64(0)/1024 {
				continue
			}
			if fields[0] == "MemTotal:" {
				total = value * 1024
			} else {
				available = value * 1024
				hasAvailable = true
			}
		}
	}
	if hasAvailable && total >= available {
		c.memory, c.used = total, total-available
	}
	return c
}

// Only use the host's /proc when the engine is reached directly on that
// shell. A named context or a forwarded Docker endpoint may target another VM.
func systemProbeCommand(t dockerengine.Target) string {
	if t.Docker != nil && (t.Docker.Context != "" || t.Docker.Host != "") {
		return ""
	}
	const sample = "head -n 1 /proc/stat && grep -E '^(MemTotal|MemAvailable):' /proc/meminfo"
	if t.SSH != nil {
		return config.BuildSSHCommand(t.SSH, sample, true)
	}
	if t.WSL != nil {
		return config.BuildWSLCommand(t.WSL, sample)
	}
	return ""
}

type systemProbe struct {
	command    string
	previous   systemCounters
	load       *resource.SystemUsage
	next, last time.Time
	pending    chan systemCounters
	cancel     context.CancelFunc
}

func (p *systemProbe) close() {
	if p.pending != nil {
		p.cancel()
		<-p.pending
		p.pending = nil
	}
}

// The OS probe must not delay container metrics or the supervisor's local tick.
func (p *systemProbe) poll(now time.Time, capacity uint64) *resource.SystemUsage {
	if p.command == "" {
		return nil
	}
	if p.pending != nil {
		select {
		case counters := <-p.pending:
			p.cancel()
			p.pending = nil
			// Reject a different memory capacity (e.g. Docker Desktop's VM).
			if capacity != 0 && counters.memory != capacity {
				counters = systemCounters{}
			}
			if now.Sub(p.last) > 5*time.Second {
				p.previous = systemCounters{}
			}
			p.load = counters.usage(p.previous)
			p.previous = counters
			p.last = now
			if counters.total == 0 && counters.memory == 0 {
				p.next = now.Add(30 * time.Second)
			}
		default:
		}
	}
	if p.pending == nil && !now.Before(p.next) {
		p.next = now.Add(2 * time.Second)
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		results := make(chan systemCounters, 1)
		p.pending, p.cancel = results, cancel
		go func() {
			cmd := shell.CommandContext(ctx, shell.DefaultServiceShell(), p.command)
			cmd.WaitDelay = 500 * time.Millisecond
			var sample systemCounters
			if data, err := cmd.Output(); err == nil {
				sample = parseProcCounters(string(data))
			}
			results <- sample
		}()
	}
	if now.Sub(p.last) > 5*time.Second {
		return nil
	}
	return p.load
}
