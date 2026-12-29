package dockerengine

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kranz-org/kranz/internal/config"
)

func TestDockerCPURequiresContinuousCounters(t *testing.T) {
	var a Stats
	a.ID = "first"
	a.CPU.System = 1000
	a.CPU.Usage.Total = 200
	b := a
	b.CPU.System = 1800
	b.CPU.Usage.Total = 350
	if v := b.CPUPercent(a, 8); v == nil || *v != 150 {
		t.Fatalf("CPU calculation failed")
	}
	b.CPU.Online = 4
	if v := b.CPUPercent(a, 8); v == nil || *v != 75 {
		t.Fatal("online cores should override daemon count")
	}
	b.CPU.Usage.Total = 200
	if v := b.CPUPercent(a, 8); v == nil || *v != 0 {
		t.Fatal("idle CPU should read zero")
	}
	b.CPU.Usage.Total = 199
	if b.CPUPercent(a, 8) != nil || a.CPUPercent(a, 8) != nil || b.CPUPercent(Stats{}, 8) != nil {
		t.Fatal("invalid CPU interval")
	}
	b.CPU.Usage.Total = 400
	b.ID = "second"
	if b.CPUPercent(a, 8) != nil {
		t.Fatal("CPU crossed a container replacement")
	}
}

func TestDockerWorkingSet(t *testing.T) {
	var s Stats
	if s.WorkingSet() != nil {
		t.Fatal("invented memory reading")
	}
	s.Memory.Usage = new(uint64(100))
	for key, cache := range map[string]uint64{"total_inactive_file": 35, "inactive_file": 40} {
		s.Memory.Cache = map[string]uint64{key: cache}
		if got := *s.WorkingSet(); got != 100-cache {
			t.Fatalf("cache %s: got %d", key, got)
		}
	}
	s.Memory.Cache = map[string]uint64{"inactive_file": 101}
	if *s.WorkingSet() != 100 {
		t.Fatal("invalid cache should not underflow")
	}
}

func TestEngineEnvironments(t *testing.T) {
	ssh := Target{SSH: &config.SSHConnectionConfig{Host: "lab.invalid"}}
	for _, tc := range []struct {
		target                          Target
		endpoint, os, transport, engine string
	}{
		{Target{}, "unix:///workspace/shop/docker.sock", "", "local", "docker"},
		{Target{}, "unix:///workspace/shop/.orbstack/run/docker.sock", "", "local", "orbstack"},
		{Target{}, "unix:///workspace/shop/docker.sock", "OrbStack", "local", "orbstack"},
		{Target{}, "unix:///workspace/shop/podman/podman-machine-default-api.sock", "fedora", "local", "podman"},
		{Target{}, "unix:///workspace/shop/.colima/default/docker.sock", "", "local", "colima"},
		{Target{}, "unix:///workspace/shop/.lima/default/sock/docker.sock", "", "local", "lima"},
		{Target{}, "unix:///workspace/shop/.rd/docker.sock", "", "local", "rancher-desktop"},
		{Target{Docker: &config.DockerConnectionConfig{Engine: "podman"}}, "unix:///workspace/shop/api.sock", "fedora", "local", "podman"},
		{Target{}, "npipe:////./pipe/docker_engine", "Docker Desktop", "local", "docker-desktop"},
		{Target{}, "tcp://127.0.0.1:2375", "", "tcp", "docker"},
		{ssh, "", "", "ssh", "docker"},
		{Target{SSH: &config.SSHConnectionConfig{Host: "lab.invalid"}, Docker: &config.DockerConnectionConfig{Engine: "podman"}}, "", "fedora", "ssh", "podman"},
		{Target{WSL: &config.WSLConnectionConfig{}}, "", "", "wsl", "docker"},
		{Target{SSH: &config.SSHConnectionConfig{WSL: "demo"}}, "", "", "ssh-wsl", "docker"},
	} {
		transport, engine := engineEnvironment(tc.target, tc.endpoint, tc.os)
		if transport != tc.transport || engine != tc.engine {
			t.Fatalf("got %s / %s, want %s / %s", transport, engine, tc.transport, tc.engine)
		}
	}
	if transport, engine := engineEnvironmentWithHeaders(Target{}, "unix:///workspace/shop/api.sock", "fedora", true); transport != "local" || engine != "podman" {
		t.Fatalf("libpod header should detect podman, got %s / %s", transport, engine)
	}
}

func TestPodmanSystemUsage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/libpod/info" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"host":{"memTotal":1000,"memFree":250,"cpuUtilization":{"userPercent":12.5,"systemPercent":7.5,"idlePercent":80.0}}}`))
	}))
	defer srv.Close()

	endpoint := "tcp://" + strings.TrimPrefix(srv.URL, "http://")
	client := NewClient(Target{Docker: &config.DockerConnectionConfig{Engine: "podman", Host: endpoint}})
	defer client.Close()

	sys, err := client.PodmanSystemUsage(context.Background())
	if err != nil {
		t.Fatalf("PodmanSystemUsage failed: %v", err)
	}
	if sys == nil || sys.CPUPercent == nil || *sys.CPUPercent != 20.0 {
		t.Fatalf("unexpected CPU percent: %+v", sys)
	}
	if sys.UsedMemory == nil || *sys.UsedMemory != 750 || sys.MemoryPercent == nil || *sys.MemoryPercent != 75.0 {
		t.Fatalf("unexpected memory usage: %+v", sys)
	}
}
