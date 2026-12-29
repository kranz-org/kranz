package service

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kranz-org/kranz/internal/config"
	"github.com/kranz-org/kranz/internal/dockerengine"
)

func TestParseComposePSJSONArrayAndNDJSON(t *testing.T) {
	arrayOut := `[{"Service":"api","State":"running","Health":"healthy"},{"Service":"web","State":"exited","Health":""}]`
	got, err := parseComposePSJSON(arrayOut)
	if err != nil {
		t.Fatalf("array parse failed: %v", err)
	}
	if len(got) != 2 || got[0].Service != "api" || got[1].State != "exited" {
		t.Fatalf("unexpected array result: %+v", got)
	}

	ndjsonOut := "{\"Service\":\"api\",\"State\":\"running\",\"Health\":\"unhealthy\"}\n{\"Service\":\"db\",\"State\":\"running\"}\n"
	got2, err := parseComposePSJSON(ndjsonOut)
	if err != nil {
		t.Fatalf("ndjson parse failed: %v", err)
	}
	if len(got2) != 2 || got2[0].Health != "unhealthy" || got2[1].Service != "db" {
		t.Fatalf("unexpected ndjson result: %+v", got2)
	}
}

func TestEvaluateComposeServiceStatus(t *testing.T) {
	byService := map[string][]composePSContainer{
		"api": {{Service: "api", State: "running", Health: "healthy"}},
		"web": {{Service: "web", State: "running", Health: "unhealthy"}},
		"db":  {{Service: "db", State: "exited"}},
	}

	if st := evaluateComposeServiceStatus(&config.ComposeRuntimeSpec{ServiceName: "api"}, byService); st != config.StatusRunning {
		t.Errorf("api status = %s, want running", st)
	}
	if st := evaluateComposeServiceStatus(&config.ComposeRuntimeSpec{ServiceName: "web"}, byService); st != config.StatusUnhealthy {
		t.Errorf("web status = %s, want unhealthy", st)
	}
	if st := evaluateComposeServiceStatus(&config.ComposeRuntimeSpec{ServiceName: "db"}, byService); st != config.StatusStopped {
		t.Errorf("db status = %s, want stopped", st)
	}
	if st := evaluateComposeServiceStatus(&config.ComposeRuntimeSpec{ServiceName: "missing"}, byService); st != config.StatusStopped {
		t.Errorf("missing status = %s, want stopped", st)
	}

	// Stack row: all running (one unhealthy) -> unhealthy; partial -> unknown; none -> stopped.
	if st := evaluateComposeServiceStatus(&config.ComposeRuntimeSpec{IsStackRow: true, StackServices: []string{"api", "web"}}, byService); st != config.StatusUnhealthy {
		t.Errorf("stack [api,web] = %s, want unhealthy", st)
	}
	if st := evaluateComposeServiceStatus(&config.ComposeRuntimeSpec{IsStackRow: true, StackServices: []string{"api", "db"}}, byService); st != config.StatusUnknown {
		t.Errorf("stack [api,db] = %s, want unknown", st)
	}
	if st := evaluateComposeServiceStatus(&config.ComposeRuntimeSpec{IsStackRow: true, StackServices: []string{"db"}}, byService); st != config.StatusStopped {
		t.Errorf("stack [db] = %s, want stopped", st)
	}
}

func TestRouteComposeLogLine(t *testing.T) {
	api := NewService("shop/api", config.Service{}, 100)
	web := NewService("shop/web", config.Service{}, 100)
	byName := map[string]*Service{"api": api, "web": web}

	svc, body := routeComposeLogLine("api  | listening on :8080", byName)
	if svc != api || body != "listening on :8080" {
		t.Fatalf("direct prefix match failed: svc=%v body=%q", svc, body)
	}

	svc, body = routeComposeLogLine("shop-web-1  | ready", byName)
	if svc != web || body != "ready" {
		t.Fatalf("container prefix match failed: svc=%v body=%q", svc, body)
	}
}

func TestPollComposeProjectBatchUpdatesAllServices(t *testing.T) {
	origFactory := composeEngineFactory
	origRunner := composeProbeRunner
	t.Cleanup(func() {
		composeEngineFactory = origFactory
		composeProbeRunner = origRunner
	})

	// Force CLI fallback path in this test.
	composeEngineFactory = func(*config.ComposeRuntimeSpec) composeEngineClient { return nil }

	var calls atomic.Int32
	composeProbeRunner = func(ctx context.Context, command, dir string, timeout time.Duration) (string, string, int, error) {
		calls.Add(1)
		return `[{"Service":"api","State":"running","Health":"healthy"},{"Service":"web","State":"exited"}]`, "", 0, nil
	}

	yamlCfg := `
project: Shop
compose:
  backend:
    dir: /workspace/shop
    services: [api, web]
    logs: false
`
	cfg, err := config.LoadBytes("kranz.yaml", []byte(yamlCfg))
	if err != nil {
		t.Fatalf("LoadBytes failed: %v", err)
	}
	m := NewManager(cfg)
	t.Cleanup(func() {
		m.stopAllStatusMonitors()
		m.stopAllDetachedLogs()
	})

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		apiSvc, _ := m.GetService("backend/api")
		webSvc, _ := m.GetService("backend/web")
		if apiSvc.Status() == config.StatusRunning && webSvc.Status() == config.StatusStopped {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	apiSvc, _ := m.GetService("backend/api")
	webSvc, _ := m.GetService("backend/web")
	if apiSvc.Status() != config.StatusRunning {
		t.Fatalf("backend/api status = %s, want running", apiSvc.Status())
	}
	if webSvc.Status() != config.StatusStopped {
		t.Fatalf("backend/web status = %s, want stopped", webSvc.Status())
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("expected 1 batched compose ps call for 2 services, got %d", got)
	}
}

type fakeComposeEngine struct {
	inspect    func(context.Context, string) (dockerengine.ContainerDetails, error)
	follow     func(context.Context, string, dockerengine.LogOptions, func(string, string)) error
	mu         sync.Mutex
	containers []dockerengine.ContainerSummary
	eventsCh   chan dockerengine.Event
}

func (f *fakeComposeEngine) InspectContainer(ctx context.Context, id string) (dockerengine.ContainerDetails, error) {
	if f.inspect != nil {
		return f.inspect(ctx, id)
	}
	return dockerengine.ContainerDetails{}, errors.New("inspect unavailable")
}

func (f *fakeComposeEngine) ListContainers(context.Context, map[string][]string) ([]dockerengine.ContainerSummary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]dockerengine.ContainerSummary(nil), f.containers...), nil
}

func (f *fakeComposeEngine) FollowLogsWithOptions(ctx context.Context, id string, opts dockerengine.LogOptions, onLine func(string, string)) error {
	return f.follow(ctx, id, opts, onLine)
}

func (f *fakeComposeEngine) Events(ctx context.Context, _ map[string][]string, onEvent func(dockerengine.Event)) error {
	for {
		select {
		case <-ctx.Done():
			return nil
		case ev, ok := <-f.eventsCh:
			if !ok {
				return errors.New("closed")
			}
			onEvent(ev)
		}
	}
}

func (f *fakeComposeEngine) Close() {}

func TestComposeMonitorUsesDockerEngineAPIAndPublishesPorts(t *testing.T) {
	origFactory := composeEngineFactory
	t.Cleanup(func() { composeEngineFactory = origFactory })

	fake := &fakeComposeEngine{
		eventsCh: make(chan dockerengine.Event, 4),
		containers: []dockerengine.ContainerSummary{
			{
				ID:     "cid-api-1",
				Names:  []string{"/shop-api-1"},
				State:  "running",
				Status: "Up 10 seconds (healthy)",
				Labels: map[string]string{
					"com.docker.compose.project.working_dir": "/workspace/shop",
					"com.docker.compose.service":             "api",
				},
				Ports: []dockerengine.ContainerPort{{PrivatePort: 8080, PublicPort: 18080}},
			},
		},
	}
	composeEngineFactory = func(*config.ComposeRuntimeSpec) composeEngineClient { return fake }

	yamlCfg := `
project: Shop
compose:
  backend:
    dir: /workspace/shop
    services: [api, db]
    logs: false
`
	cfg, err := config.LoadBytes("kranz.yaml", []byte(yamlCfg))
	if err != nil {
		t.Fatalf("LoadBytes failed: %v", err)
	}
	m := NewManager(cfg)
	t.Cleanup(func() {
		m.stopAllStatusMonitors()
		m.stopAllDetachedLogs()
	})

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		apiSvc, _ := m.GetService("backend/api")
		if apiSvc.Status() == config.StatusRunning && len(apiSvc.DetectedPorts()) == 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	apiSvc, _ := m.GetService("backend/api")
	dbSvc, _ := m.GetService("backend/db")
	if apiSvc.Status() != config.StatusRunning {
		t.Fatalf("backend/api status = %s, want running", apiSvc.Status())
	}
	if ports := apiSvc.DetectedPorts(); len(ports) != 1 || ports[0] != 18080 {
		t.Fatalf("backend/api published ports = %v, want [18080]", ports)
	}
	if dbSvc.Status() != config.StatusStopped {
		t.Fatalf("backend/db status = %s, want stopped", dbSvc.Status())
	}

	// Simulate an instant Docker event for db starting — monitor should wake immediately.
	fake.mu.Lock()
	fake.containers = append(fake.containers, dockerengine.ContainerSummary{
		ID:     "cid-db-1",
		Names:  []string{"/shop-db-1"},
		State:  "running",
		Status: "Up 1 second",
		Labels: map[string]string{
			"com.docker.compose.project.working_dir": "/workspace/shop",
			"com.docker.compose.service":             "db",
		},
		Ports: []dockerengine.ContainerPort{{PrivatePort: 5432, PublicPort: 15432}},
	})
	fake.mu.Unlock()
	var ev dockerengine.Event
	ev.Type = "container"
	ev.Action = "start"
	ev.Actor.Attributes = map[string]string{
		"com.docker.compose.project.working_dir": "/workspace/shop",
		"com.docker.compose.service":             "db",
	}
	fake.eventsCh <- ev

	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if dbSvc.Status() == config.StatusRunning && len(dbSvc.DetectedPorts()) == 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if dbSvc.Status() != config.StatusRunning {
		t.Fatalf("backend/db did not react to Docker start event; status = %s", dbSvc.Status())
	}
	if ports := dbSvc.DetectedPorts(); len(ports) != 1 || ports[0] != 15432 {
		t.Fatalf("backend/db published ports = %v, want [15432]", ports)
	}
}

func TestComposeRestartKeepsPollingAndRefreshesStartTime(t *testing.T) {
	original := composeEngineFactory
	defer func() { composeEngineFactory = original }()
	start := time.Date(2025, 1, 1, 10, 0, 0, 0, time.UTC)
	labels := map[string]string{"com.docker.compose.project.working_dir": "/workspace/shop", "com.docker.compose.service": "api"}
	fake := &fakeComposeEngine{eventsCh: make(chan dockerengine.Event, 4), containers: []dockerengine.ContainerSummary{
		{ID: "api-1", State: "running", Labels: labels},
	}}
	var epoch atomic.Int64
	fake.inspect = func(context.Context, string) (dockerengine.ContainerDetails, error) {
		return dockerengine.ContainerDetails{Status: "running", Health: "healthy", StartedAt: start.Add(time.Duration(epoch.Load()) * time.Minute),
			Ports: []dockerengine.ContainerPort{{PrivatePort: 80, PublicPort: 8080, Type: "tcp"}}}, nil
	}
	composeEngineFactory = func(*config.ComposeRuntimeSpec) composeEngineClient { return fake }
	cfg, err := config.LoadBytes("kranz.yaml", []byte(`project: Shop
compose:
  shop:
    dir: /workspace/shop
    services: [api]
    logs: false
`))
	if err != nil {
		t.Fatal(err)
	}
	m := NewManager(cfg)
	defer m.stopAllStatusMonitors()
	svc, _ := m.GetService("shop/api")
	wait := func(status string, want time.Time) {
		t.Helper()
		for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); {
			d := svc.GetState().Docker
			if d != nil && d.Status == status && d.StartedAt.Equal(want) {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("wanted %s at %v, got %+v", status, want, svc.GetState().Docker)
	}
	send := func(state, action string) {
		fake.mu.Lock()
		fake.containers[0].State = state
		fake.mu.Unlock()
		ev := dockerengine.Event{Type: "container", Action: action}
		ev.Actor.Attributes = labels
		fake.eventsCh <- ev
	}
	wait("running", start)
	epoch.Store(1)
	send("running", "start")
	wait("running", start.Add(time.Minute))
	send("restarting", "restart")
	wait("restarting", time.Time{})
	if !svc.CanStop() || len(svc.DetectedPorts()) != 0 {
		t.Fatal("restart should allow stop and clear published ports")
	}
	epoch.Store(2)
	send("running", "start")
	wait("running", start.Add(2*time.Minute))
	if svc.GetState().Docker.Health != "healthy" {
		t.Fatal("missing health after restart")
	}
	svc.SetStatus(config.StatusStopping)
	if svc.GetState().Docker != nil || len(svc.DetectedPorts()) != 0 {
		t.Fatal("stale bindings while stopping")
	}
}

func TestDockerStateFallbackAndReplicas(t *testing.T) {
	list, err := parseComposePSJSON(`[{"State":"running","Health":"starting","Publishers":[{"PublishedPort":8080,"TargetPort":80,"Protocol":"tcp"}]}]`)
	if err != nil {
		t.Fatal(err)
	}
	d := dockerState(list)
	if d.Health != "starting" || !d.StartedAt.IsZero() || len(d.Ports) != 1 || d.Ports[0].String() != "8080 → 80/tcp" {
		t.Fatalf("fallback %+v", d)
	}
	now := time.Now()
	list[0].StartedAt = now
	list = append(list, composePSContainer{State: "running", Health: "unhealthy", StartedAt: now.Add(time.Minute)})
	d = dockerState(list)
	if d.Health != "unhealthy" || !d.StartedAt.Equal(now.Add(time.Minute)) {
		t.Fatalf("replicas %+v", d)
	}
}

func TestDockerPortScopeAndRestartMetadata(t *testing.T) {
	containers := []composePSContainer{{ID: "api", Image: "shop-api:2", State: "running", Ports: []dockerengine.ContainerPort{
		{PrivatePort: 80, PublicPort: 8080, Type: "tcp", IP: "127.0.0.1"},
		{PrivatePort: 80, PublicPort: 8080, Type: "tcp", IP: "::1"},
		{PrivatePort: 443, PublicPort: 8443, Type: "tcp", IP: "::1"},
		{PrivatePort: 443, PublicPort: 8443, Type: "tcp", IP: "0.0.0.0"},
	}}}
	cache := make(composeStarts)
	calls := 0
	fake := &fakeComposeEngine{inspect: func(context.Context, string) (dockerengine.ContainerDetails, error) {
		calls++
		return dockerengine.ContainerDetails{Status: "running", StartedAt: time.Now(), RestartCount: 4}, nil
	}}
	for range 2 {
		snapshot := append([]composePSContainer(nil), containers...)
		cache.enrich(context.Background(), fake, snapshot)
		d := dockerState(snapshot)
		if d.Image != "shop-api:2" || d.RestartCount != 4 || len(d.Ports) != 2 || !d.Ports[0].LoopbackOnly || d.Ports[1].LoopbackOnly {
			t.Fatalf("unexpected metadata: %+v", d)
		}
	}
	if calls != 1 {
		t.Fatalf("inspect calls %d, want one", calls)
	}
}

func TestMatchesComposeLabelsAvoidsCrossProjectFallback(t *testing.T) {
	spec := &config.ComposeRuntimeSpec{Dir: "/workspace/repo-a/docker"}
	otherLabels := map[string]string{
		"com.docker.compose.project.working_dir": "/workspace/repo-b/docker",
		"com.docker.compose.project":             "docker",
		"com.docker.compose.service":             "api",
	}
	if matchesComposeLabels(spec, otherLabels) {
		t.Fatal("expected absolute working_dir mismatch not to fall back to basename")
	}
}

func TestRouteComposeLogLinePrefersLongestServiceMatch(t *testing.T) {
	apiSvc := &Service{Name: "stack/api"}
	workerSvc := &Service{Name: "stack/api-worker"}
	byName := map[string]*Service{
		"api":        apiSvc,
		"api-worker": workerSvc,
	}
	for range 20 {
		svc, body := routeComposeLogLine("shop-api-worker-1 | job done", byName)
		if svc != workerSvc || body != "job done" {
			t.Fatalf("got (%v, %q), want (api-worker, %q)", svc, body, "job done")
		}
	}
}
