package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kranz-org/kranz/internal/app"
	"github.com/kranz-org/kranz/internal/config"
	"github.com/kranz-org/kranz/internal/dockerengine"
	"github.com/kranz-org/kranz/internal/resource"
	"github.com/kranz-org/kranz/internal/service"
)

func TestDockerResourcesAcrossComposeAndStandalone(t *testing.T) {
	var calls, infoCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Errorf("unexpected method %s", r.Method)
			w.WriteHeader(405)
			return
		}
		switch r.URL.Path {
		case "/events":
			<-r.Context().Done()
		case "/containers/json":
			_, _ = fmt.Fprint(w, `[{"Id":"container-1","State":"running","Labels":{"com.docker.compose.project.working_dir":"/workspace/shop","com.docker.compose.service":"api"}}]`)
		case "/containers/shop-api/json", "/containers/container-1/json":
			_, _ = fmt.Fprint(w, `{"Id":"container-1","State":{"Status":"running","StartedAt":"2025-01-01T00:00:00Z"}}`)
		case "/info":
			infoCalls.Add(1)
			_, _ = fmt.Fprint(w, `{"ID":"private-engine","NCPU":8,"MemTotal":8589934592,"OSType":"linux","Architecture":"aarch64","Name":"private-host"}`)
		case "/containers/container-1/stats":
			if r.URL.Query().Get("one-shot") != "true" || r.URL.Query().Get("stream") != "false" {
				t.Error("expected a single reading")
			}
			n := calls.Add(1)
			_, _ = fmt.Fprintf(w, `{"id":"container-1","cpu_stats":{"cpu_usage":{"total_usage":%d},"system_cpu_usage":%d,"online_cpus":8},"memory_stats":{"usage":1124073472,"stats":{"inactive_file":50331648}},"pids_stats":{"current":6}}`, n*100, n*800)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	cfg, err := config.LoadBytes("kranz.yaml", []byte(`project: Shop
connections:
  lab:
    docker:
      host: tcp://`+strings.TrimPrefix(server.URL, "http://")+`
compose:
  stack:
    connection: lab
    dir: /workspace/shop
    services: [api]
    logs: false
services:
  standalone:
    connection: lab
    docker:
      container: shop-api
`))
	if err != nil {
		t.Fatal(err)
	}
	spec := cfg.Services["standalone"]
	spec.Lifecycle.Logs = nil
	cfg.Services["standalone"] = spec
	local := app.NewLocal(cfg, nil, app.Options{})
	defer local.Shutdown()
	_, err = local.Wait(context.Background(), app.WaitRequest{Selectors: []string{"stack/api", "standalone"}, Condition: "running", Timeout: 3 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	m := newResourceMonitor(nil)
	defer m.closeDockerSamplers()
	for i := 0; i < 3; i++ {
		m.collect(local)
		s := m.docker["lab"]
		if s == nil {
			t.Fatal("missing Docker sampler")
		}
		for until := time.Now().Add(2 * time.Second); len(s.pending) == 0 && time.Now().Before(until); {
			time.Sleep(time.Millisecond)
		}
		if len(s.pending) == 0 {
			t.Fatal("stats timed out")
		}
		if i == 1 && s.last.samples["container-1"].cpu != nil {
			t.Fatal("invented initial CPU")
		}
	}
	if calls.Load() != 3 || infoCalls.Load() != 1 {
		t.Fatalf("duplicate queries: stats %d info %d", calls.Load(), infoCalls.Load())
	}
	opts := resource.Options{Group: "service", AsOf: time.Now(), Sort: "cpu", Order: "desc"}
	snapshot, err := m.snapshot(local, "shop", opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Rows) != 2 || len(snapshot.Hosts) != 2 {
		t.Fatalf("expected two service rows, local and Docker hosts: %+v", snapshot.Hosts)
	}
	for _, row := range snapshot.Rows {
		if row.Host != "docker/lab" || row.Partial || row.CPU == nil || *row.CPU != 100 || row.RSS == nil || *row.RSS != 1<<30 || row.ProcessCount == nil || *row.ProcessCount != 6 {
			t.Fatalf("unexpected container metrics %+v", row)
		}
	}
	h := snapshot.Hosts[1]
	if h.Transport != "tcp" || h.Engine != "docker" || h.System != nil || h.Partial || h.CPUs != 8 || h.Platform != "linux/aarch64" || h.CPUPercent == nil || *h.CPUPercent != 12.5 || h.MemoryPercent == nil || *h.MemoryPercent != 12.5 || *h.UsedMemory != 1<<30 {
		t.Fatalf("wrong engine totals: %+v", h)
	}
	encoded, _ := json.Marshal(snapshot)
	for _, secret := range []string{"private-host", "private-engine", "container-1", server.URL} {
		if strings.Contains(string(encoded), secret) {
			t.Fatal("leaked engine identity")
		}
	}
	opts.Detail, opts.Service = true, "stack/api"
	detail, err := m.snapshot(local, "shop", opts)
	if err != nil || len(detail.Rows) != 1 || len(detail.Rows[0].History) == 0 || detail.Rows[0].History[0].CPU == nil {
		t.Fatalf("missing Docker chart: %v", err)
	}
}

func TestDockerResourceAggregationAndMissingData(t *testing.T) {
	h := dockerHost{name: "docker/lab", seen: map[string]bool{}}
	b := dockerBatch{at: time.Now(), samples: map[string]dockerSample{
		"one": {id: "one", cpu: new(20.0), memory: new(uint64(10)), pids: new(3)},
		"two": {id: "two", cpu: new(30.0), memory: new(uint64(20)), pids: new(4)},
	}}
	target := service.ResourceTarget{State: config.StatusRunning, Containers: []string{"one", "two"}}
	row := h.measure(target, b)
	if row.partial || *row.cpu != 50 || *row.rss != 30 || *row.processCount != 7 {
		t.Fatal("replicas were not summed")
	}
	target.Containers = []string{"two", "missing"}
	row = h.measure(target, b)
	if !row.partial || *row.cpu != 30 || !h.total.partial || *h.total.cpu != 50 {
		t.Fatal("overlapping totals or missing partial flag")
	}
	target.Containers = []string{"missing"}
	row = h.measure(target, b)
	if !row.partial || row.cpu != nil || row.rss != nil {
		t.Fatal("failed sample presented as zero")
	}
}

func TestSlowDockerEngineDoesNotBlockLocalSampling(t *testing.T) {
	started := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
	}))
	defer srv.Close()
	target := service.ResourceTarget{Key: "api", State: config.StatusRunning, Containers: []string{"one"}, Docker: &dockerengine.Target{Docker: &config.DockerConnectionConfig{Host: "tcp://" + strings.TrimPrefix(srv.URL, "http://")}}}
	m := newResourceMonitor(nil)
	defer m.closeDockerSamplers()
	m.sampleDocker([]service.ResourceTarget{target}, time.Now())
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("no stats request")
	}
	before := time.Now()
	rows, _ := m.sampleDocker([]service.ResourceTarget{target}, before)
	if time.Since(before) > time.Second || !rows["api"].partial {
		t.Fatal("blocked on unavailable host")
	}
	m.sampleDocker(nil, time.Now())
	if len(m.docker) > 0 {
		t.Fatal("removed services kept the poller alive")
	}
}
