package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kranz-org/kranz/internal/config"
)

func TestStandaloneDockerSnapshotFromEngine(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/containers/shop-api/json" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{
			"Config":{"Image":"shop-api:2"},"RestartCount":3,
			"State":{"Status":"running","StartedAt":"2025-05-01T12:34:56.123456789Z","Health":{"Status":"healthy"}},
			"NetworkSettings":{"Ports":{
				"80/tcp":[{"HostIp":"0.0.0.0","HostPort":"8080"},{"HostIp":"::","HostPort":"8080"}],
				"53/udp":null
			}}
		}`))
	}))
	defer srv.Close()
	cfg, err := config.LoadBytes("kranz.yaml", []byte(`project: Shop
connections:
  lab:
    docker:
      host: tcp://`+strings.TrimPrefix(srv.URL, "http://")+`
services:
  api:
    connection: lab
    docker:
      container: shop-api
`))
	if err != nil {
		t.Fatal(err)
	}
	svc := cfg.Services["api"]
	svc.Lifecycle.Logs = nil
	cfg.Services["api"] = svc
	local := NewLocal(cfg, nil, Options{})
	defer local.Shutdown()
	result, err := local.Wait(context.Background(), WaitRequest{Selectors: []string{"api"}, Condition: "healthy", Timeout: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	snapshot := result.Services[0]
	d := snapshot.State.Docker
	if d == nil || d.Image != "shop-api:2" || d.RestartCount != 3 || d.Health != "healthy" || !snapshot.Health.Ready || snapshot.State.StartedAt.Format(time.RFC3339Nano) != "2025-05-01T12:34:56.123456789Z" {
		t.Fatalf("incorrect Docker observation: %+v", d)
	}
	if len(d.Ports) != 2 || d.Ports[0].String() != "53/udp" || d.Ports[1].String() != "8080 → 80/tcp" || len(snapshot.DetectedPorts) != 1 || snapshot.DetectedPorts[0] != 8080 {
		t.Fatalf("ports = %v, detected = %v", d.Ports, snapshot.DetectedPorts)
	}
	d.Ports[0].ContainerPort = 1
	next, _ := local.Service("api")
	if next.State.Docker.Ports[0].ContainerPort != 53 {
		t.Fatal("snapshot aliases live ports")
	}
}

func TestDockerWaitFollowsContainerHealth(t *testing.T) {
	s := &ServiceSnapshot{Config: config.Service{ContainerRuntime: &config.ContainerRuntimeSpec{Container: "shop-api"}}, State: config.ServiceState{Status: config.StatusRunning}}
	if serviceCondition(s, "healthy") {
		t.Fatal("start command alone should not confirm health")
	}
	s.State.Docker = &config.DockerState{Status: "running", Health: "starting"}
	s.Health.Observed = true
	if !serviceCondition(s, "running") || serviceCondition(s, "ready") || serviceCondition(s, "healthy") || serviceCondition(s, "unhealthy") {
		t.Fatal("unexpected health during startup")
	}
	s.State.Docker.Status = "restarting"
	s.State.Status = config.StatusUnhealthy
	if serviceCondition(s, "running") || serviceCondition(s, "healthy") {
		t.Fatal("restarting container counted as running")
	}
}
