package runtime

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/kranz-org/kranz/internal/app"
	"github.com/kranz-org/kranz/internal/resource"
)

const methodResourceUsage = "resourceUsage"

var errResourceUnsupported = errors.New("supervisor does not support resource metrics")

type resourceResponse struct {
	Snapshot      resource.Snapshot       `json:"snapshot"`
	Keys          []string                `json:"keys,omitempty"`
	SelectorError *resource.SelectorError `json:"selector_error,omitempty"`
}

func (c *Client) ResourceUsage(ctx context.Context, options resource.Options) (resource.Snapshot, error) {
	if !c.resourceUsageSupported {
		return resource.Snapshot{}, errResourceUnsupported
	}
	response, err := call[resource.Options, resourceResponse](c, ctx, methodResourceUsage, options)
	if err != nil {
		return resource.Snapshot{}, err
	}
	if response.SelectorError != nil {
		return response.Snapshot, response.SelectorError
	}
	for i, key := range response.Keys {
		if i < len(response.Snapshot.Rows) {
			response.Snapshot.Rows[i].Key = key
		}
	}
	return response.Snapshot, nil
}

// ReadResources reads a normal runtime connection without establishing one or
// exposing transport failures that may contain local socket paths.
func ReadResources(ctx context.Context, current app.API, name string, options resource.Options) (resource.Snapshot, error) {
	opts, err := options.Normalize()
	if err != nil {
		return resource.Snapshot{}, err
	}
	reader, ok := current.(interface {
		ResourceUsage(context.Context, resource.Options) (resource.Snapshot, error)
	})
	if !ok {
		return unavailableResource(opts, name, "incompatible", "Supervisor does not support resource metrics"), nil
	}
	snapshot, err := reader.ResourceUsage(ctx, opts)
	var selector *resource.SelectorError
	switch {
	case err == nil:
		return snapshot, nil
	case errors.As(err, &selector):
		return snapshot, selector
	case errors.Is(err, errResourceUnsupported):
		return unavailableResource(opts, name, "incompatible", "Supervisor does not support resource metrics"), nil
	default:
		return unavailableResource(opts, name, "unreachable", "Could not read supervisor metrics"), nil
	}
}

func unavailableResource(opts resource.Options, name, state, reason string) resource.Snapshot {
	return resource.Combine(opts, []resource.Snapshot{{Sources: []resource.Source{{Runtime: name, State: state, Reason: reason}}}})
}

// QueryResources shares one clock boundary across the registry fan-out. A
// named runtime can be read with the same local peer checks as the current one.
func QueryResources(ctx context.Context, registry *Registry, current app.API, options resource.Options) (resource.Snapshot, error) {
	opts, err := options.Normalize()
	if err != nil {
		return resource.Snapshot{}, err
	}
	if !opts.All && opts.Runtime == "" {
		if current == nil {
			return resource.Snapshot{}, errors.New("no current runtime")
		}
		return ReadResources(ctx, current, "", opts)
	}
	if registry == nil {
		registry, err = DefaultRegistry()
		if err != nil {
			return resource.Snapshot{}, errors.New("could not open the runtime registry")
		}
	}
	listCtx, stopList := context.WithTimeout(ctx, time.Second)
	records, err := registry.List(listCtx, kranzVersion())
	stopList()
	if err != nil {
		return resource.Snapshot{}, errors.New("could not list local runtimes")
	}
	if !opts.All {
		record, err := resolveRecord(records, opts.Runtime)
		if err != nil {
			return resource.Snapshot{}, err
		}
		records = []SessionRecord{record}
	}
	snapshots := make([]resource.Snapshot, len(records))
	failures := make([]error, len(records))
	perSource := opts
	perSource.All, perSource.Runtime, perSource.Limit = false, "", 0
	var wg sync.WaitGroup
	for i, record := range records {
		wg.Go(func() {
			if record.State != SessionRunning {
				snapshots[i] = unavailableResource(opts, record.Name, string(record.State), "Supervisor unavailable")
				return
			}
			deadline, cancel := context.WithTimeout(ctx, time.Second)
			defer cancel()
			client, err := DialContextWithIdentity(deadline, record.Socket, kranzVersion(),
				ClientIdentity{Surface: registryProbeSurface, Label: "Kranz resource metrics"})
			if err != nil {
				state := "unreachable"
				var mismatch *VersionMismatchError
				if errors.As(err, &mismatch) {
					state = "incompatible"
				}
				snapshots[i] = unavailableResource(opts, record.Name, state, "Could not connect to supervisor")
				return
			}
			defer func() { _ = client.Close() }()
			snapshots[i], failures[i] = ReadResources(deadline, client, record.Name, perSource)
		})
	}
	wg.Wait()

	found := 0
	var noMatch error
	for i, failure := range failures {
		if failure != nil {
			var selector *resource.SelectorError
			if opts.All && errors.As(failure, &selector) && selector.Code == "selector_not_found" {
				noMatch = failure
				continue
			}
			return snapshots[i], failure
		}
		found += len(snapshots[i].Rows)
	}
	if opts.Service != "" && found > 1 {
		return resource.Snapshot{}, &resource.SelectorError{Code: "selector_ambiguous", Message: "service matches multiple runtimes; select a runtime"}
	}
	result := resource.Combine(opts, snapshots)
	if found == 0 && noMatch != nil {
		return result, noMatch
	}
	return result, nil
}

func (m *resourceMonitor) snapshot(local *app.Local, name string, opts resource.Options) (resource.Snapshot, error) {
	var wanted string
	if opts.Service != "" {
		names, err := app.ResolveServiceSelectors(local.Config(), []string{opts.Service})
		if err != nil {
			var selector *app.LogQueryError
			if !errors.As(err, &selector) || selector.Code != "selector_not_found" {
				return resource.Snapshot{}, &resource.SelectorError{Code: "selector_ambiguous", Message: "service selector is ambiguous or could not be resolved"}
			}
			// Historical rows can outlive removal from configuration.
			wanted = opts.Service
		} else if len(names) != 1 {
			return resource.Snapshot{}, &resource.SelectorError{Code: "selector_ambiguous", Message: "service selector matches multiple services"}
		} else {
			wanted = names[0]
		}
	}
	end := opts.AsOf.UnixNano()
	start := opts.AsOf.Add(-opts.Window).UnixNano()
	queryStart := start
	if opts.Window == 0 && opts.Detail {
		window := opts.DetailWindow
		if window == 0 {
			window = resource.DefaultDetailWindow
		}
		queryStart = opts.AsOf.Add(-window).UnixNano()
	}
	m.mu.RLock()
	selected := make([]resourceSeries, 0, len(m.series))
	source := resource.Source{Runtime: name, State: "available"}
	var sample resourceSourceSample
	for _, candidate := range m.sourceSamples {
		if candidate.at > sample.at && candidate.at <= end {
			sample = candidate
		}
	}
	currentKeys := sample.keys
	switch {
	case sample.at == 0:
		source.State, source.Reason = "warming_up", "Waiting for first process sample"
	case !sample.ok:
		source.State, source.Reason = "degraded", "Process sample unavailable"
	case end-sample.at > int64(resourceStaleAfter):
		source.State, source.Reason = "stale", "Latest process sample is delayed"
	}
	if m.historyProblem != "" || m.historyReadProblem != "" {
		source.HistoryState = "degraded"
		if source.Reason == "" {
			source.Reason = m.historyProblem
			if source.Reason == "" {
				source.Reason = m.historyReadProblem
			}
		}
	}
	if m.storage != nil && source.HistoryState == "" {
		source.HistoryState = "available"
	}
	for key, series := range m.series {
		switch {
		case opts.Supervisor && series.Kind != supervisorSeries:
			continue
		case opts.Group == "runtime" && key != totalSeries:
			continue
		case opts.Group != "runtime" && key == totalSeries:
			continue
		case wanted != "" && (series.Kind != "service" || series.Name != wanted):
			continue
		case len(series.readings) == 0 || series.readings[0].End > end:
			continue
		case opts.Window == 0 && !currentKeys[key]:
			continue
		case !currentKeys[key] && series.readings[len(series.readings)-1].End < start:
			continue
		}
		selected = append(selected, *series)
	}
	m.mu.RUnlock()

	if sample.at != 0 {
		source.LastSampleAt = timestamp(sample.at)
	}
	if wanted != "" && len(selected) == 0 {
		return resource.Combine(opts, []resource.Snapshot{{Sources: []resource.Source{source}}}),
			&resource.SelectorError{Code: "selector_not_found", Message: "service not found in this runtime"}
	}
	if wanted != "" && len(selected) > 1 {
		// Prefer the current configured identity if a new source reused the
		// display name of a removed service.
		active := slices.DeleteFunc(slices.Clone(selected), func(s resourceSeries) bool { return !currentKeys[s.Key] })
		if len(active) != 1 {
			return resource.Snapshot{}, &resource.SelectorError{Code: "selector_ambiguous", Message: "multiple historical services share this name"}
		}
		selected = active
	}
	result := resource.Snapshot{Sources: []resource.Source{source}, Rows: make([]resource.Row, 0, len(selected))}
	if opts.Window == 0 && end-sample.at <= int64(resourceStaleAfter) {
		result.Hosts = slices.Clone(sample.hosts)
		for i := range result.Hosts {
			result.Hosts[i].Runtime = name
		}
	}
	for _, series := range selected {
		row := summarizeResources(name, series, start, end, queryStart, opts.Detail && (wanted != "" || opts.Supervisor), currentKeys[series.Key])
		if !opts.ProcessIdentity && len(row.Processes) > 0 {
			row.Processes = slices.Clone(row.Processes)
			for i := range row.Processes {
				row.Processes[i].Name = ""
				row.Processes[i].Root = false
			}
		}
		if row.Kind == supervisorSeries {
			result.Supervisor = &row
		} else {
			result.Rows = append(result.Rows, row)
		}
	}
	return resource.Combine(opts, []resource.Snapshot{result}), nil
}

func timestamp(ns int64) *time.Time {
	value := time.Unix(0, ns).UTC()
	return &value
}

func summarizeResources(runtime string, series resourceSeries, start, end, queryStart int64, detail, current bool) resource.Row {
	row := resource.Row{Runtime: runtime, Service: series.Name, Kind: series.Kind, Key: runtime + "/" + series.Key}
	var observed resourceLiveSample
	if current {
		for _, candidate := range series.current {
			if candidate.at > observed.at && candidate.at <= end {
				observed = candidate
			}
		}
	}
	if observed.at != 0 {
		row.State, row.Reason, row.Partial = observed.state, observed.reason, observed.partial
		row.External = observed.external
		row.Host = observed.host
		row.Execution = observed.execution
		row.CPU, row.RSS, row.ProcessCount = observed.cpu, observed.rss, observed.processCount
		row.LastSampleAt = timestamp(observed.at)
		if observed.measuredAt != 0 {
			row.LastSampleAt = timestamp(observed.measuredAt)
		}
		if row.CPU != nil {
			row.CPUAt = row.LastSampleAt
		}
		if row.RSS != nil {
			row.RSSAt = row.LastSampleAt
		}
		if detail {
			row.Processes = observed.processes
		}
		if end-observed.at > int64(resourceStaleAfter) {
			row.State, row.Reason, row.Partial = "stale", "Latest process sample is delayed", true
		}
	} else {
		row.State = "historical"
	}
	// CPU and RSS can become unavailable independently. Preserve the timestamp
	// of the fallback observation, so the caller can display its age.
	switch {
	case row.State == "stale", row.State == "historical", row.Reason == "Process sample unavailable":
		restoreLastResources(&row, series.readings, end)
	case row.Reason == "Process memory unavailable":
		cpu, cpuAt := row.CPU, row.CPUAt
		restoreLastResources(&row, series.readings, end)
		row.CPU, row.CPUAt = cpu, cpuAt
	}
	if start == end && !detail {
		return row
	}
	var cpuTime, rssTime, active, activityKnown int64
	var cpuSum, rssSum float64
	first := sort.Search(len(series.readings), func(i int) bool { return series.readings[i].End >= queryStart })
	var chart resourceChart
	if detail {
		chart = newResourceChart(queryStart, end)
	}
	for _, reading := range series.readings[first:] {
		if reading.End > end {
			break
		}
		if detail {
			chart.add(reading)
		}
		covered := reading.End - max(reading.Start, start)
		if covered < 0 {
			continue
		}
		if reading.Flags&resourceCPU != 0 && covered > 0 {
			cpuTime += covered
			cpuSum += reading.CPU * float64(covered)
			if row.PeakCPU == nil || reading.CPU > *row.PeakCPU {
				row.PeakCPU = new(reading.CPU)
				row.PeakCPUStart, row.PeakCPUAt = timestamp(reading.Start), timestamp(reading.End)
			}
		}
		if reading.Flags&resourceRSS != 0 && covered > 0 {
			rssTime += covered
			rssSum += float64(reading.RSS) * float64(covered)
		}
		if start != end && reading.Flags&resourceRSSObserved != 0 && (row.PeakRSS == nil || reading.RSS > *row.PeakRSS) {
			row.PeakRSS, row.PeakRSSAt = new(reading.RSS), timestamp(reading.End)
		}
		if reading.Flags&resourceActivityKnown != 0 {
			activityKnown += covered
			if reading.Flags&resourceActive != 0 {
				active += covered
			}
		}
		if covered > 0 && reading.Flags&resourcePartial != 0 {
			row.Partial = true
		}
	}
	if cpuTime > 0 {
		row.AverageCPU = new(cpuSum / float64(cpuTime))
	}
	if rssTime > 0 {
		row.AverageRSS = new(rssSum / float64(rssTime))
	}
	row.CPUCoveredMS = time.Duration(cpuTime).Milliseconds()
	row.RSSCoveredMS = time.Duration(rssTime).Milliseconds()
	if activityKnown > 0 {
		row.ActiveMS = new(time.Duration(active).Milliseconds())
	}
	// A live one-second series usually stops just short of the requested
	// right edge. That pending interval and missing historical data both
	// remain visible in the explicit coverage counts.
	if start != end && (cpuTime < end-start || rssTime < end-start) {
		row.Partial = true
		if row.Reason == "" {
			row.Reason = "Incomplete window coverage"
		}
	}
	if detail {
		row.History, row.GraphResolutionMS = chart.points, chart.resolution.Milliseconds()
		for _, event := range series.events {
			if at := event.At.UnixNano(); at >= queryStart && at <= end {
				row.Events = append(row.Events, event)
			}
		}
	}
	return row
}

func restoreLastResources(row *resource.Row, readings []resourceReading, end int64) {
	i := sort.Search(len(readings), func(i int) bool { return readings[i].End > end })
	for i > 0 && (row.CPU == nil || row.RSS == nil) {
		i--
		reading := readings[i]
		if row.CPU == nil && reading.Flags&resourceCPU != 0 {
			row.CPU, row.CPUAt = new(reading.CPU), timestamp(reading.End)
		}
		if row.RSS == nil && reading.Flags&resourceRSSObserved != 0 {
			row.RSS, row.RSSAt = new(reading.RSS), timestamp(reading.End)
		}
		if row.LastSampleAt == nil {
			row.LastSampleAt = timestamp(reading.End)
		}
	}
}

type resourceChart struct {
	start      int64
	resolution time.Duration
	points     []resource.Point
	bucket     int64
}

func newResourceChart(start, end int64) resourceChart {
	const maxPoints = 720
	resolution := max(resourceInterval, time.Duration(end-start+maxPoints-1)/maxPoints)
	return resourceChart{start: start, resolution: resolution, bucket: -1}
}

func (c *resourceChart) add(reading resourceReading) {
	if reading.End <= c.start {
		return
	}
	bucket := (reading.End - c.start - 1) / int64(c.resolution)
	point := resource.Point{Start: *timestamp(max(c.start, reading.Start)), End: *timestamp(reading.End)}
	if reading.Flags&resourceCPU != 0 {
		point.CPU = new(reading.CPU)
	}
	if reading.Flags&(resourceRSS|resourceRSSObserved) != 0 {
		point.RSS = new(reading.RSS)
	}
	if len(c.points) == 0 || c.bucket != bucket {
		c.bucket = bucket
		c.points = append(c.points, point)
		return
	}
	last := &c.points[len(c.points)-1]
	if c.resolution == resourceInterval && last.End.Before(point.Start) {
		c.points = append(c.points, point)
		return
	}
	last.End = point.End
	if point.CPU != nil && (last.CPU == nil || *point.CPU > *last.CPU) {
		last.CPU = point.CPU
	}
	if point.RSS != nil && (last.RSS == nil || *point.RSS > *last.RSS) {
		last.RSS = point.RSS
	}
}

func (s *Supervisor) resourceResponse(options resource.Options) (resourceResponse, error) {
	opts, err := options.Normalize()
	if err != nil {
		return resourceResponse{}, err
	}
	snapshot, err := s.resources.snapshot(s.local, s.resourceName, opts)
	if !s.resourceStartedAt.IsZero() {
		for i := range snapshot.Sources {
			snapshot.Sources[i].RuntimeStartedAt = &s.resourceStartedAt
		}
	}
	var selector *resource.SelectorError
	if errors.As(err, &selector) {
		return resourceResponse{Snapshot: snapshot, SelectorError: selector}, nil
	}
	if err != nil {
		return resourceResponse{}, fmt.Errorf("read resource snapshot: %w", err)
	}
	keys := make([]string, len(snapshot.Rows))
	for i, row := range snapshot.Rows {
		keys[i] = row.Key
	}
	return resourceResponse{Snapshot: snapshot, Keys: keys}, nil
}
