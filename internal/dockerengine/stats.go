package dockerengine

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"time"
)

// EngineInfo describes the capacity visible to the daemon (possibly a VM).
// ID is used only in memory to coalesce connection aliases.
type EngineInfo struct {
	ID                   string
	OperatingSystem      string
	Transport            string `json:"-"`
	Engine               string `json:"-"`
	NCPU                 int
	MemTotal             uint64
	OSType, Architecture string
}

func (c *Client) readMetrics(ctx context.Context, path string, out any) (http.Header, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://docker"+path, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 512))
		return resp.Header, fmt.Errorf("docker metrics HTTP %d", resp.StatusCode)
	}
	return resp.Header, json.NewDecoder(resp.Body).Decode(out)
}

func (c *Client) Info(ctx context.Context) (EngineInfo, error) {
	var info EngineInfo
	headers, err := c.readMetrics(ctx, "/info", &info)
	c.mu.Lock()
	endpoint := c.resolvedEndpoint
	c.mu.Unlock()
	isLibpod := headers != nil && headers.Get("Libpod-Api-Version") != ""
	info.Transport, info.Engine = engineEnvironmentWithHeaders(c.target, endpoint, info.OperatingSystem, isLibpod)
	return info, err
}

// PodmanSystemInfo holds whole-VM / host CPU and memory usage from Podman's
// native /libpod/info endpoint.
type PodmanSystemInfo struct {
	CPUPercent    *float64
	UsedMemory    *uint64
	MemoryPercent *float64
}

// PodmanSystemUsage reads host/VM load from /libpod/info when talking to Podman.
func (c *Client) PodmanSystemUsage(ctx context.Context) (*PodmanSystemInfo, error) {
	var raw struct {
		Host struct {
			MemTotal       uint64 `json:"memTotal"`
			MemFree        uint64 `json:"memFree"`
			CPUUtilization *struct {
				UserPercent   float64 `json:"userPercent"`
				SystemPercent float64 `json:"systemPercent"`
				IdlePercent   float64 `json:"idlePercent"`
			} `json:"cpuUtilization"`
		} `json:"host"`
	}
	if _, err := c.readMetrics(ctx, "/libpod/info", &raw); err != nil {
		return nil, err
	}
	out := &PodmanSystemInfo{}
	if u := raw.Host.CPUUtilization; u != nil {
		total := u.UserPercent + u.SystemPercent + u.IdlePercent
		if total > 0 {
			busy := u.UserPercent + u.SystemPercent
			if busy < 0 {
				busy = 0
			}
			if busy > 100 {
				busy = 100
			}
			out.CPUPercent = &busy
		}
	}
	if raw.Host.MemTotal > 0 && raw.Host.MemFree <= raw.Host.MemTotal {
		used := raw.Host.MemTotal - raw.Host.MemFree
		pct := float64(used) * 100 / float64(raw.Host.MemTotal)
		out.UsedMemory = &used
		out.MemoryPercent = &pct
	}
	if out.CPUPercent == nil && out.UsedMemory == nil {
		return nil, nil
	}
	return out, nil
}

type Stats struct {
	ID   string
	Read time.Time
	CPU  struct {
		Usage struct {
			Total uint64 `json:"total_usage"`
		} `json:"cpu_usage"`
		System uint64 `json:"system_cpu_usage"`
		Online int    `json:"online_cpus"`
	} `json:"cpu_stats"`
	Memory struct {
		Usage             *uint64           `json:"usage"`
		Cache             map[string]uint64 `json:"stats"`
		PrivateWorkingSet *uint64           `json:"privateworkingset"`
	} `json:"memory_stats"`
	PIDs struct{ Current *int } `json:"pids_stats"`
}

// Stats requests a single reading and reuses the transport across containers.
func (c *Client) Stats(ctx context.Context, id string) (Stats, error) {
	var sample Stats
	_, err := c.readMetrics(ctx, "/containers/"+url.PathEscape(id)+"/stats?stream=false&one-shot=true", &sample)
	return sample, err
}

// WorkingSet follows Docker's convention of subtracting inactive file cache.
func (s Stats) WorkingSet() *uint64 {
	if s.Memory.Usage == nil {
		return s.Memory.PrivateWorkingSet
	}
	usage := *s.Memory.Usage
	cache, ok := s.Memory.Cache["total_inactive_file"]
	if !ok {
		cache = s.Memory.Cache["inactive_file"]
	}
	if cache <= usage {
		usage -= cache
	}
	return &usage
}

// CPUPercent uses the same scale as a local process (100% is one busy core).
func (s Stats) CPUPercent(previous Stats, cpus int) *float64 {
	if s.CPU.Online > 0 {
		cpus = s.CPU.Online
	}
	if !s.Read.IsZero() && !s.Read.After(previous.Read) {
		return nil
	}
	if cpus <= 0 || previous.CPU.System == 0 || s.CPU.System <= previous.CPU.System ||
		s.CPU.Usage.Total < previous.CPU.Usage.Total || previous.ID != s.ID {
		return nil
	}
	used := float64(s.CPU.Usage.Total - previous.CPU.Usage.Total)
	return new(used / float64(s.CPU.System-previous.CPU.System) * float64(cpus) * 100)
}

// Classify only the route we actually dialed. A configured alias alone
// cannot tell a local engine from a remote daemon or a forwarded socket.
func engineEnvironment(t Target, endpoint, system string) (string, string) {
	return engineEnvironmentWithHeaders(t, endpoint, system, false)
}

func engineEnvironmentWithHeaders(t Target, endpoint, system string, isLibpod bool) (string, string) {
	route, engine := "", "docker"
	if t.Docker != nil && strings.EqualFold(strings.TrimSpace(t.Docker.Engine), "podman") {
		engine = "podman"
	}
	switch {
	case t.SSH != nil:
		route = "ssh"
		if t.SSH.WSL != "" {
			route = "ssh-wsl"
		}
	case t.WSL != nil:
		route = "wsl"
	case strings.HasPrefix(endpoint, "tcp://"):
		route = "tcp"
	case strings.HasPrefix(endpoint, "npipe://") || strings.HasPrefix(endpoint, `\\.\pipe\`):
		route = "local"
		lowerPipe := strings.ToLower(endpoint)
		if strings.Contains(lowerPipe, "podman") {
			engine = "podman"
		}
	case strings.HasPrefix(endpoint, "unix://") || strings.HasPrefix(endpoint, "/"):
		route = "local"
		socket := strings.TrimPrefix(endpoint, "unix://")
		if resolved, err := filepath.EvalSymlinks(socket); err == nil {
			socket = resolved
		}
		lowerSock := strings.ToLower(socket)
		switch {
		case strings.Contains(lowerSock, "/.orbstack/"):
			engine = "orbstack"
		case strings.Contains(lowerSock, "/podman/") || strings.HasSuffix(lowerSock, "podman.sock") || strings.Contains(lowerSock, "podman-machine"):
			engine = "podman"
		case strings.Contains(lowerSock, "/.colima/") || strings.Contains(lowerSock, "/colima/"):
			engine = "colima"
		case strings.Contains(lowerSock, "/.lima/"):
			engine = "lima"
		case strings.Contains(lowerSock, "/.rd/"):
			engine = "rancher-desktop"
		}
	}
	if isLibpod {
		engine = "podman"
	}
	lowerSys := strings.ToLower(strings.TrimSpace(system))
	switch {
	case lowerSys == "orbstack":
		engine = "orbstack"
	case lowerSys == "docker desktop":
		engine = "docker-desktop"
	case strings.Contains(lowerSys, "rancher"):
		engine = "rancher-desktop"
	case strings.Contains(lowerSys, "colima"):
		engine = "colima"
	}
	return route, engine
}
