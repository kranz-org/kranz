package service

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/kranz-org/kranz/internal/config"
	"github.com/kranz-org/kranz/internal/dockerengine"
)

func TestComposeLogsResumeAndFollowReplacement(t *testing.T) {
	const stamp = "2026-01-02T03:04:05.123456789Z"
	at, _ := time.Parse(time.RFC3339Nano, stamp)
	var calls, active atomic.Int32
	engine := &fakeComposeEngine{eventsCh: make(chan dockerengine.Event, 1)}
	labels := map[string]string{"com.docker.compose.project": "shop", "com.docker.compose.service": "api"}
	engine.containers = []dockerengine.ContainerSummary{{ID: "first", State: "running", Labels: labels}}
	engine.follow = func(ctx context.Context, id string, opts dockerengine.LogOptions, emit func(string, string)) error {
		active.Add(1)
		defer active.Add(-1)
		call := calls.Add(1)
		if !opts.Timestamps || opts.Tail != 50 {
			t.Errorf("unexpected log options: %+v", opts)
		}
		switch id {
		case "first":
			if call == 2 && !opts.Since.Equal(at) {
				t.Errorf("resume timestamp = %v", opts.Since)
			}
			emit("stdout", stamp+" same")
			emit("stderr", stamp+" warning")
			if call == 1 {
				return nil
			}
			// A third record at the exact same timestamp is new.
			emit("stdout", stamp+" same")
		case "second":
			if !opts.Since.IsZero() || active.Load() != 1 {
				t.Error("replacement inherited old stream or cursor")
			}
			emit("stdout", stamp+" replacement")
		default:
			t.Errorf("unexpected container %q", id)
		}
		<-ctx.Done()
		return ctx.Err()
	}
	orig := composeEngineFactory
	composeEngineFactory = func(*config.ComposeRuntimeSpec) composeEngineClient { return engine }
	t.Cleanup(func() { composeEngineFactory = orig })
	cfg, err := config.LoadBytes("kranz.yaml", []byte(`
project: Shop
compose:
  backend:
    dir: /workspace/shop
    project: shop
    services: [api]
`))
	if err != nil {
		t.Fatal(err)
	}
	m := NewManager(cfg)
	t.Cleanup(m.stopBackground)
	api, _ := m.GetService("backend/api")
	waitForCondition(t, func() bool {
		return slices.Contains(api.LogLines(), "same") && calls.Load() >= 2 && len(api.LogEntries()) >= 4
	}, "resumed logs")
	var output []string
	for _, e := range api.LogEntries() {
		if e.Source != "kranz" {
			output = append(output, e.Source+":"+e.Raw)
		}
	}
	if !slices.Equal(output, []string{"stdout:same", "stderr:warning", "stdout:same"}) {
		t.Fatalf("resumed logs = %q", output)
	}
	engine.mu.Lock()
	engine.containers[0].ID = "second"
	engine.mu.Unlock()
	event := dockerengine.Event{Action: "start"}
	event.Actor.Attributes = labels
	engine.eventsCh <- event
	waitForCondition(t, func() bool { return slices.Contains(api.LogLines(), "replacement") }, "replacement logs")
	m.stopBackground()
	if active.Load() != 0 || calls.Load() != 3 {
		t.Fatalf("active=%d calls=%d", active.Load(), calls.Load())
	}
}

func TestComposeLogsRouteReplicasAndFilterStack(t *testing.T) {
	logs := make(composeProjectLogs)
	defer logs.stop()
	stack := NewService("shop", config.Service{ComposeRuntime: &config.ComposeRuntimeSpec{StackName: "shop", StackServices: []string{"worker"}, IsStackRow: true, LogsEnabled: true}}, 100)
	stack.SetStatus(config.StatusRunning)
	disabled := NewService("disabled", config.Service{ComposeRuntime: &config.ComposeRuntimeSpec{StackName: "other", ServiceName: "api"}}, 100)
	var calls atomic.Int32
	engine := &fakeComposeEngine{follow: func(ctx context.Context, id string, _ dockerengine.LogOptions, emit func(string, string)) error {
		calls.Add(1)
		emit("stderr", "2026-01-02T03:04:05Z "+id)
		<-ctx.Done()
		return ctx.Err()
	}}
	snapshot := map[string][]composePSContainer{
		"worker": {{ID: "one", State: "running"}, {ID: "two", State: "running"}, {ID: "old", State: "exited"}},
		"api":    {{ID: "unrelated", State: "running"}},
	}
	for range 2 {
		logs.reconcile(t.Context(), &Manager{}, engine, []*Service{stack, disabled}, snapshot)
	}
	waitForCondition(t, func() bool { return len(stack.LogLines()) == 2 }, "replica logs")
	logs.reconcile(t.Context(), &Manager{}, engine, []*Service{stack, disabled}, nil)
	got := stack.LogLines()
	slices.Sort(got)
	if !slices.Equal(got, []string{"worker | one", "worker | two"}) || len(logs) != 0 || calls.Load() != 2 || len(disabled.LogLines()) != 0 {
		t.Fatalf("stack logs = %q, calls = %d, remaining = %d", got, calls.Load(), len(logs))
	}
}

func TestStandaloneContainerLogsWithoutCompose(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/containers/shop-cache/logs" || r.URL.Query().Get("tail") != "100" || r.URL.Query().Get("timestamps") != "1" {
			t.Errorf("unexpected log request %s", r.URL.RequestURI())
		}
		_, _ = fmt.Fprintln(w, "2026-01-02T03:04:05Z ready")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()
	cfg, err := config.LoadBytes("kranz.yaml", []byte(fmt.Sprintf(`
project: Shop
connections:
  engine:
    docker:
      host: tcp://%s
services:
  cache:
    connection: engine
    docker:
      container: shop-cache
`, strings.TrimPrefix(srv.URL, "http://"))))
	if err != nil {
		t.Fatal(err)
	}
	s := cfg.Services["cache"]
	s.Lifecycle.Status = nil
	cfg.Services["cache"] = s
	m := NewManager(cfg)
	defer m.stopBackground()
	cache, _ := m.GetService("cache")
	m.applyObservedStatus(cache, config.StatusRunning)
	waitForCondition(t, func() bool { return slices.Contains(cache.LogLines(), "ready") }, "standalone container logs")
	m.applyObservedStatus(cache, config.StatusStopped)
}

func TestComposeLogsIgnoreInactiveOverlappingStack(t *testing.T) {
	logs := make(composeProjectLogs)
	defer logs.stop()
	api := NewService("shop/api", config.Service{ComposeRuntime: &config.ComposeRuntimeSpec{
		StackName: "shop", ServiceName: "api", LogsEnabled: true,
	}}, 100)
	all := NewService("suite", config.Service{ComposeRuntime: &config.ComposeRuntimeSpec{
		StackName: "suite", StackServices: []string{"api", "worker"}, IsStackRow: true, LogsEnabled: true,
	}}, 100)
	members := []*Service{api, all}
	snapshot := map[string][]composePSContainer{
		"api":    {{ID: "api-one", State: "running"}},
		"worker": {{ID: "worker-one", State: "exited"}},
	}
	engine := &fakeComposeEngine{follow: func(ctx context.Context, id string, _ dockerengine.LogOptions, emit func(string, string)) error {
		emit("stdout", "2026-01-02T03:04:05Z "+id)
		<-ctx.Done()
		return ctx.Err()
	}}
	reconcile := func() {
		for _, svc := range members {
			svc.SetStatus(evaluateComposeServiceStatus(svc.Config.ComposeRuntime, snapshot))
		}
		logs.reconcile(t.Context(), &Manager{}, engine, members, snapshot)
	}
	reconcile()
	if len(logs) != 1 || logs[dockerLogTarget{svc: api, id: "api-one"}] == nil {
		t.Fatalf("partial stack opened extra subscriptions: %d", len(logs))
	}
	waitForCondition(t, func() bool { return len(api.LogLines()) == 1 }, "individual service logs")
	if len(all.LogLines()) != 0 {
		t.Fatalf("inactive stack got %q", all.LogLines())
	}
	snapshot["worker"][0].State = "running"
	reconcile()
	waitForCondition(t, func() bool { return len(all.LogLines()) == 2 }, "active stack logs")
	snapshot["worker"][0].State = "exited"
	reconcile()
	if len(logs) != 1 || len(api.LogLines()) != 1 {
		t.Fatal("partial stack retained followers or restarted shared service logs")
	}
}

func TestDockerLogRetriesPauseDuringComposeStop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		svc := NewService("shop/api", config.Service{ComposeRuntime: &config.ComposeRuntimeSpec{StackName: "shop"}}, 100)
		svc.SetStatus(config.StatusRunning)
		calls := 0
		fake := &fakeComposeEngine{follow: func(ctx context.Context, id string, opts dockerengine.LogOptions, emit func(string, string)) error {
			calls++
			if calls == 1 {
				svc.SetStatus(config.StatusStopping)
				emit("stderr", "2026-01-02T03:04:05Z draining requests")
				return nil
			}
			if opts.Since.IsZero() {
				t.Error("lost the log cursor")
			}
			<-ctx.Done()
			return ctx.Err()
		}}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go (&Manager{}).followContainerLogs(ctx, fake, dockerLogTarget{svc: svc, id: "worker"}, 50)
		synctest.Wait()
		time.Sleep(5 * time.Second)
		synctest.Wait()
		if calls != 1 {
			t.Fatalf("reconnected during stop: %d requests", calls)
		}
		if got := svc.LogLines(); !slices.Equal(got, []string{"draining requests"}) {
			t.Fatalf("lost final output: %q", got)
		}
		svc.SetStatus(config.StatusStopped)
		time.Sleep(5 * time.Second)
		synctest.Wait()
		if calls != 1 {
			t.Fatalf("reconnected while stopped: %d requests", calls)
		}
		// A failed stop or quick restart can leave the same container in
		// the next active snapshot. Its existing follower must resume.
		svc.SetStatus(config.StatusRunning)
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if calls != 2 {
			t.Fatalf("did not resume after stop: %d requests", calls)
		}
	})
}
