package runtime

import (
	"context"
	"errors"
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/kranz-org/kranz/internal/app"
	"github.com/kranz-org/kranz/internal/config"
	"github.com/kranz-org/kranz/internal/resource"
	"github.com/kranz-org/kranz/internal/service"
)

func TestResourceMonitorOwnsChildrenAndRejectsPIDReuse(t *testing.T) {
	process := func(pid, parent, group int, identity string, cpu, rss uint64) resourceProcess {
		return resourceProcess{pid: pid, parent: parent, group: group, identity: identity,
			cpuNS: cpu, rss: rss, cpuValid: true, rssValid: true}
	}
	targets := []service.ResourceTarget{{Name: "queue", Key: "queue", PID: 10, Fingerprint: "leader"}}
	processes := map[int]resourceProcess{
		5:  process(5, 1, 2, "supervisor", 0, 64),
		10: process(10, 5, 10, "leader", 0, 4),
		11: process(11, 10, 10, "first", 0, 7),
		12: process(12, 10, 12, "second", 0, 9),
		13: process(13, 1, 10, "same group", 0, 11),
		15: process(15, 5, 2, "unowned", 0, 400),
	}
	key := seriesKey("queue")
	owned, baseline := resourceOwnership(processes, nil, targets, 5)
	if len(owned[key]) != 4 || len(owned[supervisorSeries]) != 1 {
		t.Fatalf("got %d service processes and %d supervisor processes", len(owned[key]), len(owned[supervisorSeries]))
	}
	if warm := measuredResources(owned[key], nil, key, "leader", time.Second); warm.cpu != nil {
		t.Fatal("first observation must not fabricate a CPU baseline")
	}
	for pid, sample := range processes {
		sample.cpuNS = uint64(time.Second / 2)
		processes[pid] = sample
	}
	owned, _ = resourceOwnership(processes, baseline, targets, 5)
	now := measuredResources(owned[key], baseline, key, "leader", time.Second)
	if now.cpu == nil || *now.cpu != 200 || now.rss == nil || *now.rss != 31 {
		t.Fatalf("expected 200%% CPU and 31 bytes, got %+v", now)
	}
	for _, process := range now.processes {
		if process.Root != (process.PID == targets[0].PID) {
			t.Fatal("only the tracked service process should be marked as root")
		}
	}
	if self := measuredResources(owned[supervisorSeries], baseline, supervisorSeries, "", time.Second); !self.processes[0].Root {
		t.Fatal("the supervisor's own process should be marked as root")
	}
	processes[11] = process(11, 10, 10, "reused child", uint64(20*time.Second), 7)
	owned, _ = resourceOwnership(processes, baseline, targets, 5)
	if reused := measuredResources(owned[key], baseline, key, "leader", time.Second); reused.cpu != nil {
		t.Fatal("recycled child PID must acquire a new CPU baseline")
	}
	processes[10] = process(10, 5, 10, "reused leader", 0, 4)
	owned, _ = resourceOwnership(processes, baseline, targets, 5)
	if len(owned[key]) != 0 {
		t.Fatal("recycled leader PID must not claim another process group")
	}
}

func TestResourceSampleReportsServiceLifecycle(t *testing.T) {
	for _, tc := range []struct {
		name   string
		target service.ResourceTarget
		want   string
		zero   bool
	}{
		{"stopped", service.ResourceTarget{State: config.StatusStopped}, "stopped", true},
		{"queued", service.ResourceTarget{State: config.StatusStopped, DesiredRunning: true}, "queued", true},
		{"launching", service.ResourceTarget{State: config.StatusStarting}, "starting", false},
		{"waiting for readiness", service.ResourceTarget{State: config.StatusRunning, WaitingForReadiness: true}, "starting", false},
		{"running", service.ResourceTarget{State: config.StatusRunning}, "running", false},
		{"stopping", service.ResourceTarget{State: config.StatusStopping}, "stopping", false},
		{"detached start", service.ResourceTarget{State: config.StatusStarting, Detached: true}, "starting", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sample := serviceResourceCurrent(tc.target, resourceCurrent{}, false, nil)
			if sample.state != tc.want {
				t.Errorf("state = %q, want %q", sample.state, tc.want)
			}
			if tc.zero && (sample.cpu == nil || *sample.cpu != 0 || sample.rss == nil || *sample.rss != 0 || sample.partial) {
				t.Errorf("idle service should report known zero usage: %+v", sample)
			}
			if tc.target.Detached && (!sample.partial || sample.reason != "External service") {
				t.Errorf("detached service should have unavailable usage: %+v", sample)
			}
		})
	}
}

func TestResourceMonitorWeightsStoppedTimeAndExcludesGaps(t *testing.T) {
	start := time.Unix(1_000, 0).UnixNano()
	minute := int64(time.Minute)
	running := resourceReading{Start: start, End: start + minute, CPU: 100, RSS: 30,
		Flags: resourceCPU | resourceRSS | resourceRSSObserved | resourceActivityKnown | resourceActive}
	stopped := readingFromCurrent(start+minute, start+5*minute,
		resourceCurrent{cpu: new(float64), rss: new(uint64)})
	stopped.Flags |= resourceActivityKnown
	series := resourceSeries{readings: []resourceReading{running, stopped}}
	row := summarizeResources("garden", series, start, start+5*minute, start, false, false)
	if row.AverageCPU == nil || *row.AverageCPU != 20 || row.CPUCoveredMS != (5*time.Minute).Milliseconds() ||
		row.ActiveMS == nil || *row.ActiveMS != time.Minute.Milliseconds() {
		t.Fatalf("unexpected stopped interval statistics: %+v", row)
	}
	series.readings = series.readings[:1]
	row = summarizeResources("garden", series, start, start+5*minute, start, false, false)
	if row.AverageCPU == nil || *row.AverageCPU != 100 || row.CPUCoveredMS != time.Minute.Milliseconds() || !row.Partial {
		t.Fatalf("unexpected statistics across a gap: %+v", row)
	}
	clipped := summarizeResources("garden", series, start+minute/2, start+minute, start+minute/2, false, false)
	if clipped.CPUCoveredMS != (30*time.Second).Milliseconds() || clipped.PeakCPUStart == nil || clipped.PeakCPUStart.UnixNano() != start {
		t.Fatalf("unexpected statistics for a clipped CPU interval: %+v", clipped)
	}
}

func TestResourceMonitorSumsSimultaneousRSS(t *testing.T) {
	start := time.Unix(2000, 0).UnixNano()
	var aggregate resourceSeries
	for tick, values := range [][3]uint64{{100, 30, 7}, {30, 100, 8}} {
		from := start + int64(tick)*int64(time.Second)
		to := from + int64(time.Second)
		currents := make(map[string]resourceCurrent)
		var updates []resourceUpdate
		for i, key := range []string{"first", "second", supervisorSeries} {
			current := resourceCurrent{cpu: new(float64), rss: new(values[i] * (1 << 20))}
			currents[key] = current
			updates = append(updates, resourceUpdate{resourceSeriesInfo: resourceSeriesInfo{Key: key},
				Readings: []resourceReading{readingFromCurrent(from, to, current)}})
		}
		_, points := totalResources(from, to, updates, currents)
		aggregate.readings = append(aggregate.readings, points...)
	}
	end := start + int64(2*time.Second)
	row := summarizeResources("garden", aggregate, start, end, start, false, false)
	if row.PeakRSS == nil || *row.PeakRSS != 138<<20 || row.PeakRSSAt == nil || row.PeakRSSAt.UnixNano() != end {
		t.Fatalf("expected a simultaneous peak of 138 MiB at the second observation: %+v", row)
	}
	if row.AverageRSS == nil || math.Abs(*row.AverageRSS/float64(1<<20)-137.5) > 1e-10 {
		t.Fatalf("expected 137.5 MiB average: %+v", row)
	}
}

func TestResourceHistorySurvivesReopenWithGap(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "history")
	writer := &resourceStorage{directory: dir}
	now := time.Now().Truncate(time.Second)
	key := seriesKey("worker")
	for _, offset := range []time.Duration{-4 * time.Second, -time.Second} {
		at := now.Add(offset)
		frame := resourceFrame{At: at.UnixNano(), Updates: []resourceUpdate{{
			resourceSeriesInfo: resourceSeriesInfo{Key: key, Name: "worker", Kind: "service"},
			Readings:           []resourceReading{{Start: at.Add(-time.Second).UnixNano(), End: at.UnixNano(), CPU: 25, Flags: resourceCPU}},
		}}}
		if problem := writer.append(frame); problem != "" {
			t.Fatal(problem)
		}
		writer.close()
	}
	reopened := newResourceMonitor(&resourceStorage{directory: dir})
	if problem := reopened.storage.load(reopened.addFrame); problem != "" {
		t.Fatal(problem)
	}
	start, end := now.Add(-5*time.Second).UnixNano(), now.UnixNano()
	row := summarizeResources("garden", *reopened.series[key], start, end, start, true, false)
	if row.CPUCoveredMS != 2000 || len(row.History) != 2 || row.History[1].Start.Sub(row.History[0].End) != 2*time.Second {
		t.Fatalf("restart gap was not preserved: %+v", row)
	}
}

func TestResourceRPCDoesNotCollectOnRequest(t *testing.T) {
	cfg := &config.Config{Project: "Garden", ServiceOrder: []string{"queue"},
		Services: map[string]config.Service{"queue": {}}}
	local := app.NewLocal(cfg, nil, app.Options{})
	host := NewSupervisor(local)
	// The monitor has deliberately not started. It can serve both clients
	// the same published reading without an OS sample.
	at := time.Now().Add(-time.Second).UnixNano()
	key := seriesKey("queue")
	host.resources.addFrame(resourceFrame{At: at, Updates: []resourceUpdate{{
		resourceSeriesInfo: resourceSeriesInfo{Key: key, Name: "queue", Kind: "service"},
		Readings:           []resourceReading{{Start: at, End: at, Flags: resourceRSSObserved | resourceRSS}},
	}}})
	host.resources.currentKeys = map[string]bool{key: true}
	host.resources.series[key].current[0] = resourceLiveSample{at: at,
		resourceCurrent: resourceCurrent{state: "stopped", rss: new(uint64)}}
	host.resources.sourceSamples[0] = resourceSourceSample{at: at, ok: true, keys: host.resources.currentKeys}

	snapshot, err := host.resourceResponse(resource.Options{})
	if err != nil || len(snapshot.Snapshot.Rows) != 1 || snapshot.Snapshot.Rows[0].LastSampleAt.UnixNano() != at {
		t.Fatalf("unexpected published reading: %+v, %v", snapshot, err)
	}
	if sources := snapshot.Snapshot.Sources; len(sources) != 1 || sources[0].RuntimeStartedAt == nil || !sources[0].RuntimeStartedAt.Equal(host.resourceStartedAt) {
		t.Fatal("resource source should report the current runtime's start time")
	}
	missing, err := host.resourceResponse(resource.Options{Service: "absent"})
	if err != nil || missing.SelectorError == nil || missing.SelectorError.Code != "selector_not_found" || len(missing.Snapshot.Sources) != 1 {
		t.Fatalf("missing selector should preserve source status: %+v, %v", missing, err)
	}
	_, err = (&Client{}).ResourceUsage(context.Background(), resource.Options{})
	if !errors.Is(err, errResourceUnsupported) {
		t.Fatalf("expected feature detection for older supervisor, got %v", err)
	}
}

func TestResourceRPCDetailWindowKeepsCurrentMetrics(t *testing.T) {
	cfg := &config.Config{Project: "Garden", ServiceOrder: []string{"queue"},
		Services: map[string]config.Service{"queue": {}}}
	host := NewSupervisor(app.NewLocal(cfg, nil, app.Options{}))
	asOf := time.Unix(1000, 0).UTC()
	old := asOf.Add(-90 * time.Second)
	recent := asOf.Add(-time.Second)
	key := seriesKey("queue")
	reading := func(at time.Time, cpu float64) resourceReading {
		return resourceReading{Start: at.Add(-time.Second).UnixNano(), End: at.UnixNano(), CPU: cpu, Flags: resourceCPU}
	}
	host.resources.series[key] = &resourceSeries{
		resourceSeriesInfo: resourceSeriesInfo{Key: key, Name: "queue", Kind: "service"},
		readings:           []resourceReading{reading(old, 80), reading(recent, 10)},
		events:             []resource.Event{{At: old, Kind: "restart"}},
		current: [4]resourceLiveSample{{at: recent.UnixNano(), resourceCurrent: resourceCurrent{
			state: "running", cpu: new(10.0), processes: []resource.Process{{PID: 7100}}, processCount: new(1),
		}}},
	}
	host.resources.sourceSamples[0] = resourceSourceSample{at: recent.UnixNano(), ok: true, keys: map[string]bool{key: true}}
	for _, test := range []struct {
		window   time.Duration
		readings int
		events   int
	}{{0, 1, 0}, {2 * time.Minute, 2, 1}} {
		response, err := host.resourceResponse(resource.Options{Service: "queue", AsOf: asOf,
			Detail: true, DetailWindow: test.window, Sort: "processes"})
		snapshot := response.Snapshot
		if err != nil || len(snapshot.Rows) != 1 || !snapshot.WindowStart.Equal(asOf) || snapshot.Sort != "processes" {
			t.Fatalf("expected a live query for detail window %v, got %+v (%v)", test.window, snapshot, err)
		}
		row := snapshot.Rows[0]
		if row.CPU == nil || *row.CPU != 10 || row.State != "running" || row.Partial || len(row.Processes) != 1 {
			t.Fatalf("detail window %v changed current metrics: %+v", test.window, row)
		}
		if len(row.History) != test.readings || len(row.Events) != test.events {
			t.Fatalf("detail window %v returned %d readings and %d events", test.window, len(row.History), len(row.Events))
		}
	}
}

func TestResourceRPCSelectsSupervisorSeparatelyFromServiceName(t *testing.T) {
	cfg := &config.Config{Project: "Garden", ServiceOrder: []string{"Supervisor"},
		Services: map[string]config.Service{"Supervisor": {}}}
	host := NewSupervisor(app.NewLocal(cfg, nil, app.Options{}))
	asOf := time.Unix(1000, 0).UTC()
	at := asOf.Add(-time.Second).UnixNano()
	keys := map[string]bool{}
	for _, item := range []struct {
		key, kind, name string
		pid             int
	}{
		{supervisorSeries, supervisorSeries, "", 6100},
		{seriesKey("Supervisor"), "service", "Supervisor", 7100},
	} {
		keys[item.key] = true
		host.resources.series[item.key] = &resourceSeries{
			resourceSeriesInfo: resourceSeriesInfo{Key: item.key, Kind: item.kind, Name: item.name},
			readings:           []resourceReading{{Start: at - int64(time.Second), End: at, Flags: resourceCPU | resourceRSS, CPU: 10, RSS: 4096}},
			current: [4]resourceLiveSample{{at: at, resourceCurrent: resourceCurrent{
				state: "running", processes: []resource.Process{{PID: item.pid, Name: "runner", Root: true}},
			}}},
		}
	}
	host.resources.sourceSamples[0] = resourceSourceSample{at: at, ok: true, keys: keys}

	selected, err := host.resourceResponse(resource.Options{AsOf: asOf, Supervisor: true, Window: time.Minute})
	row := selected.Snapshot.Supervisor
	if err != nil || selected.SelectorError != nil || len(selected.Snapshot.Rows) != 0 || row == nil || row.Kind != supervisorSeries ||
		len(row.Processes) != 1 || row.Processes[0].PID != 6100 || row.Processes[0].Name != "" || row.Processes[0].Root ||
		len(row.History) != 1 || row.AverageCPU == nil || *row.AverageCPU != 10 {
		t.Fatalf("supervisor detail = %+v, %v", selected, err)
	}

	service, err := host.resourceResponse(resource.Options{AsOf: asOf, Service: "Supervisor", Detail: true, ProcessIdentity: true})
	rows := service.Snapshot.Rows
	if err != nil || service.SelectorError != nil || service.Snapshot.Supervisor != nil || len(rows) != 1 ||
		rows[0].Kind != "service" || len(rows[0].Processes) != 1 || rows[0].Processes[0].PID != 7100 ||
		rows[0].Processes[0].Name != "runner" || !rows[0].Processes[0].Root {
		t.Fatalf("service detail = %+v, %v", service, err)
	}

	list, err := host.resourceResponse(resource.Options{AsOf: asOf})
	row = list.Snapshot.Supervisor
	if err != nil || len(list.Snapshot.Rows) != 1 || row == nil || len(row.Processes) != 0 || len(row.History) != 0 {
		t.Fatalf("resource list = %+v, %v", list, err)
	}
}

func TestResourceExternalFlagSurvivesStaleSample(t *testing.T) {
	current := serviceResourceCurrent(service.ResourceTarget{Detached: true, State: config.StatusRunning}, resourceCurrent{}, false, nil)
	series := resourceSeries{current: [4]resourceLiveSample{{at: 1, resourceCurrent: current}}}
	end := int64(resourceStaleAfter) + 2
	row := summarizeResources("shop", series, end, end, end, false, true)
	if !row.External || row.State != "stale" || row.CPU != nil || row.RSS != nil {
		t.Fatalf("wrong source for stale sample: %+v", row)
	}
}
