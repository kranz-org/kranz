package runtime

import (
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/kranz-org/kranz/internal/app"
	"github.com/kranz-org/kranz/internal/config"
	"github.com/kranz-org/kranz/internal/resource"
	"github.com/kranz-org/kranz/internal/service"
)

const resourceInterval = time.Second
const resourceStaleAfter = 2500 * time.Millisecond

const (
	resourceCPU uint8 = 1 << iota
	resourceRSS
	resourceRSSObserved
	resourceActive
	resourceActivityKnown
	resourcePartial
)

// A reading attributes one half-open interval to one series. RSS is a gauge
// observed at the right edge. Only actual samples can set a peak.
type resourceReading struct {
	Start int64   `json:"s"`
	End   int64   `json:"e"`
	CPU   float64 `json:"c,omitempty"`
	RSS   uint64  `json:"r,omitempty"`
	Flags uint8   `json:"f,omitempty"`
}

type resourceSeriesInfo struct {
	Key  string `json:"k"`
	Name string `json:"n,omitempty"`
	Kind string `json:"t"`
}

type resourceUpdate struct {
	resourceSeriesInfo
	Readings []resourceReading `json:"o,omitempty"`
	Events   []resource.Event  `json:"v,omitempty"`
}

type resourceFrame struct {
	At      int64            `json:"a"`
	Updates []resourceUpdate `json:"u"`
}

type resourceCurrent struct {
	reused        bool
	host          string
	execution     string
	measuredAt    int64
	external      bool
	state, reason string
	cpu           *float64
	rss           *uint64
	processes     []resource.Process
	processCount  *int
	partial       bool
}

type resourceSeries struct {
	resourceSeriesInfo
	readings []resourceReading
	events   []resource.Event
	current  [4]resourceLiveSample
}

type resourceLiveSample struct {
	at int64
	resourceCurrent
}

type resourceSourceSample struct {
	hosts []resource.HostUsage
	at    int64
	ok    bool
	keys  map[string]bool
}

type resourceBaseline struct {
	process resourceProcess
	owner   string
	launch  string
}

type resourceMonitor struct {
	mu                 sync.RWMutex
	series             map[string]*resourceSeries
	currentKeys        map[string]bool
	last               int64
	sourceSamples      [4]resourceSourceSample
	nextSampleSlot     int
	scanOK             bool
	historyProblem     string
	historyReadProblem string
	resourceSize       int
	frames             []resourceFrameSize
	storage            *resourceStorage

	// Used only by the collector goroutine.
	lastSystem       systemCounters
	docker           map[string]*dockerSampler
	previous         map[int]resourceBaseline
	targets          map[string]service.ResourceTarget
	transitionCursor uint64
	lastStep         time.Time
	runs             map[string]bool
}

const supervisorSeries = "supervisor"
const totalSeries = "runtime_total"

func newResourceMonitor(storage *resourceStorage) *resourceMonitor {
	return &resourceMonitor{
		docker: make(map[string]*dockerSampler), series: make(map[string]*resourceSeries), runs: make(map[string]bool),
		storage: storage,
	}
}

func (m *resourceMonitor) run(local *app.Local, stop <-chan struct{}, done chan<- struct{}) {
	defer close(done)
	defer m.closeDockerSamplers()
	if m.storage != nil {
		problem := m.storage.load(func(frame resourceFrame) {
			m.mu.Lock()
			m.addFrame(frame)
			m.trim(time.Now().Add(-resource.Retention).UnixNano())
			m.mu.Unlock()
		})
		m.mu.Lock()
		m.historyReadProblem = problem
		m.mu.Unlock()
		defer m.storage.close()
	}
	ticker := time.NewTicker(resourceInterval)
	defer ticker.Stop()
	for {
		m.collect(local)
		select {
		case <-stop:
			return
		case <-ticker.C:
		}
	}
}

func seriesKey(key string) string { return "service:" + key }

func (m *resourceMonitor) collect(local *app.Local) {
	processes, scanErr := readResourceProcesses()
	targets := local.ResourceTargets()
	transitions, latest, truncated := local.ResourceTransitions(m.transitionCursor)
	m.transitionCursor = latest
	now := time.Now()
	at := now.UnixNano()
	start := m.last
	elapsed := now.Sub(m.lastStep)
	if m.lastStep.IsZero() || elapsed > resourceStaleAfter || at <= start {
		start, elapsed = at, 0
		m.previous = nil
		m.lastSystem = systemCounters{}
	}
	m.lastStep = now
	slices.SortFunc(targets, func(a, b service.ResourceTarget) int { return strings.Compare(a.Key, b.Key) })
	supervisor := os.Getpid()
	owned, next := resourceOwnership(processes, m.previous, targets, supervisor)
	targetByName := make(map[string]string, len(targets))
	for _, target := range targets {
		targetByName[target.Name] = seriesKey(target.Key)
	}
	changes := make(map[string][]service.Transition)
	for _, transition := range transitions {
		key, ok := targetByName[transition.Service]
		if ok && transition.Kind == service.TransitionServiceState {
			changes[key] = append(changes[key], transition)
		}
	}

	frame := resourceFrame{At: at, Updates: make([]resourceUpdate, 0, len(targets)+2)}
	currents := make(map[string]resourceCurrent, len(targets)+2)
	nextTargets := make(map[string]service.ResourceTarget, len(targets))
	dockerRows, hosts := m.sampleDocker(targets, now)
	localUpdates := make([]resourceUpdate, 0, len(targets)+1)
	for _, target := range targets {
		key := seriesKey(target.Key)
		nextTargets[key] = target
		current := measuredResources(owned[key], m.previous, key, target.Fingerprint, elapsed)
		if target.Docker != nil {
			current = dockerRows[target.Key]
		} else {
			current = serviceResourceCurrent(target, current, len(owned[key]) != 0, scanErr)
			current.execution = target.Execution
		}
		previous, existed := m.targets[key]
		intervalStart := start
		if !existed || truncated {
			intervalStart = at
		}
		updates := targetReadings(intervalStart, at, previous, target, changes[key], current, m.scanOK)
		events := m.targetEvents(key, changes[key])
		currents[key] = current
		frame.Updates = append(frame.Updates, resourceUpdate{
			resourceSeriesInfo: resourceSeriesInfo{Key: key, Name: target.Name, Kind: "service"},
			Readings:           updates, Events: events,
		})
		if !target.Detached && target.Docker == nil {
			localUpdates = append(localUpdates, frame.Updates[len(frame.Updates)-1])
		}
	}
	self := measuredResources(owned[supervisorSeries], m.previous, supervisorSeries, "", elapsed)
	self.state = "running"
	if self.cpu == nil || self.rss == nil {
		self.reason = "Waiting for process sample"
		self.partial = true
	}
	currents[supervisorSeries] = self
	selfReading := readingFromCurrent(start, at, self)
	if !m.scanOK {
		selfReading.Start = at
	}
	frame.Updates = append(frame.Updates, resourceUpdate{
		resourceSeriesInfo: resourceSeriesInfo{Key: supervisorSeries, Kind: supervisorSeries},
		Readings:           []resourceReading{selfReading},
	})
	// A supervisor total has a single capacity denominator. Container
	// metrics are reported separately by engine, never added to local RSS.
	localUpdates = append(localUpdates, frame.Updates[len(frame.Updates)-1])
	total, readings := totalResources(start, at, localUpdates, currents)
	machine := readSystemCounters()
	localUsage := localHostUsage(total)
	localUsage.System = machine.usage(m.lastSystem)
	m.lastSystem = machine
	if localUsage.System != nil && localUsage.Memory > 0 {
		for i := range hosts {
			if hosts[i].System == nil && hosts[i].Transport == "local" && hosts[i].Memory == localUsage.Memory &&
				strings.HasPrefix(hosts[i].Platform, "linux/") && strings.HasPrefix(localUsage.Platform, "linux/") {
				hosts[i].System = localUsage.System
			}
		}
	}
	hosts = append([]resource.HostUsage{localUsage}, hosts...)
	currents[totalSeries] = total
	frame.Updates = append(frame.Updates, resourceUpdate{
		resourceSeriesInfo: resourceSeriesInfo{Key: totalSeries, Kind: totalSeries},
		Readings:           readings,
	})

	m.previous = next
	m.targets = nextTargets
	m.mu.Lock()
	m.addFrame(frame)
	m.currentKeys = make(map[string]bool, len(currents))
	for key, current := range currents {
		m.series[key].current[m.nextSampleSlot] = resourceLiveSample{at: at, resourceCurrent: current}
		m.currentKeys[key] = true
	}
	m.last = at
	m.scanOK = scanErr == nil
	m.sourceSamples[m.nextSampleSlot] = resourceSourceSample{at: at, ok: m.scanOK, keys: m.currentKeys, hosts: hosts}
	m.nextSampleSlot = (m.nextSampleSlot + 1) % len(m.sourceSamples)
	m.trim(now.Add(-resource.Retention).UnixNano())
	m.mu.Unlock()
	if m.storage != nil {
		problem := m.storage.append(frame)
		m.mu.Lock()
		if problem != "" {
			m.historyProblem = problem
		}
		m.mu.Unlock()
	}
}

func resourceOwnership(processes map[int]resourceProcess, previous map[int]resourceBaseline, targets []service.ResourceTarget, supervisor int) (map[string][]resourceProcess, map[int]resourceBaseline) {
	groups := make(map[int][]int)
	children := make(map[int][]int)
	for pid, process := range processes {
		groups[process.group] = append(groups[process.group], pid)
		children[process.parent] = append(children[process.parent], pid)
	}
	owned := make(map[string][]resourceProcess, len(targets)+1)
	next := make(map[int]resourceBaseline)
	claim := func(pid int, key, launch string, root bool) bool {
		process, ok := processes[pid]
		if !ok || process.identity == "" {
			return false
		}
		if _, assigned := next[pid]; assigned {
			return false
		}
		process.root = root
		next[pid] = resourceBaseline{process: process, owner: key, launch: launch}
		owned[key] = append(owned[key], process)
		return true
	}
	claim(supervisor, supervisorSeries, "", true)
	valid := make([]service.ResourceTarget, 0, len(targets))
	for _, target := range targets {
		if target.Detached || target.PID <= 0 || target.Fingerprint == "" {
			continue
		}
		key := seriesKey(target.Key)
		root, found := processes[target.PID]
		if !found {
			// A group can outlive its leader. A surviving member must
			// prove that it is still the group of this launch.
			if slices.ContainsFunc(groups[target.PID], func(pid int) bool {
				old := previous[pid]
				return old.owner == key && old.launch == target.Fingerprint &&
					old.process.group == target.PID && old.process.identity == processes[pid].identity
			}) {
				valid = append(valid, target)
			}
			continue
		}
		if root.identity == target.Fingerprint && claim(target.PID, key, target.Fingerprint, true) {
			valid = append(valid, target)
		}
	}
	for _, target := range valid {
		key := seriesKey(target.Key)
		// ProcessManager sets the initial group to the child PID. That group
		// may outlive the leader or coexist with descendants that change group.
		for _, pid := range groups[target.PID] {
			claim(pid, key, target.Fingerprint, false)
		}
	}
	for _, target := range valid {
		key := seriesKey(target.Key)
		for i := 0; i < len(owned[key]); i++ {
			parent := owned[key][i]
			for _, pid := range children[parent.pid] {
				claim(pid, key, target.Fingerprint, false)
			}
		}
	}
	return owned, next
}

func measuredResources(processes []resourceProcess, previous map[int]resourceBaseline, key, launch string, elapsed time.Duration) resourceCurrent {
	current := resourceCurrent{}
	if len(processes) == 0 {
		return current
	}
	count := len(processes)
	current.processCount = &count
	var cpu float64
	var rss uint64
	cpuValid, rssValid := elapsed > 0, true
	for _, observed := range processes {
		process := resource.Process{PID: observed.pid, Name: observed.name, Root: observed.root}
		old, ok := previous[observed.pid]
		if elapsed > 0 && observed.cpuValid && ok && old.process.cpuValid &&
			old.owner == key && old.launch == launch && old.process.identity == observed.identity && observed.cpuNS >= old.process.cpuNS {
			value := 100 * float64(observed.cpuNS-old.process.cpuNS) / float64(elapsed)
			process.CPU = &value
			cpu += value
		} else {
			cpuValid = false
		}
		if observed.rssValid {
			process.RSS = &observed.rss
			rss += observed.rss
		} else {
			rssValid = false
		}
		current.processes = append(current.processes, process)
	}
	if cpuValid {
		current.cpu = &cpu
	}
	if rssValid {
		current.rss = &rss
	}
	slices.SortFunc(current.processes, func(a, b resource.Process) int { return a.PID - b.PID })
	return current
}

func readingFromCurrent(start, end int64, current resourceCurrent) resourceReading {
	reading := resourceReading{Start: start, End: end}
	if current.cpu != nil {
		reading.CPU = *current.cpu
		reading.Flags |= resourceCPU
	}
	if current.rss != nil {
		reading.RSS = *current.rss
		reading.Flags |= resourceRSS | resourceRSSObserved
	}
	if current.partial {
		reading.Flags |= resourcePartial
	}
	return reading
}

func serviceResourceCurrent(target service.ResourceTarget, current resourceCurrent, hasProcesses bool, scanErr error) resourceCurrent {
	current.state = target.State.String()
	switch {
	case target.State == config.StatusStopped && target.DesiredRunning:
		current.state = "queued"
	case target.WaitingForReadiness:
		current.state = "starting"
	}
	switch {
	case target.Detached:
		return resourceCurrent{state: current.state, reason: "External service", external: true, partial: true}
	case target.State == config.StatusStopped && target.PID == 0:
		cpu, rss, count := float64(0), uint64(0), 0
		return resourceCurrent{state: current.state, cpu: &cpu, rss: &rss, processCount: &count}
	case scanErr != nil:
		current.reason = "Process sample unavailable"
	case !hasProcesses:
		current.reason = "Owned processes unavailable"
	case current.rss == nil:
		current.reason = "Process memory unavailable"
	case current.cpu == nil:
		current.reason = "Waiting for CPU baseline"
	}
	current.partial = current.cpu == nil || current.rss == nil
	return current
}

func activity(status string) uint8 {
	switch status {
	case "stopped":
		return resourceActivityKnown
	case "starting", "running", "unhealthy", "restarting", "stopping":
		return resourceActivityKnown | resourceActive
	default:
		return 0
	}
}

func targetReadings(start, end int64, previous, target service.ResourceTarget, changes []service.Transition, current resourceCurrent, lastScanOK bool) []resourceReading {
	if target.Docker != nil {
		// Reuse the last value briefly in the live view, but record a gap in
		// history when the daemon has not produced a new measurement.
		if current.reused {
			return []resourceReading{{Start: start, End: end, Flags: resourcePartial | activity(current.state)}}
		}
		reading := readingFromCurrent(start, end, current)
		reading.Flags |= activity(current.state)
		return []resourceReading{reading}
	}
	if target.Detached {
		return []resourceReading{{Start: start, End: end, Flags: resourcePartial}}
	}
	status := previous.State.String()
	activeSince := start
	result := make([]resourceReading, 0, 1)
	for _, change := range changes {
		at := change.At.UnixNano()
		if at <= start || at > end || activity(status) == activity(change.To) {
			continue
		}
		flags := activity(status)
		if flags == resourceActivityKnown {
			flags |= resourceCPU | resourceRSS
		}
		result = append(result, resourceReading{Start: activeSince, End: at, Flags: flags})
		activeSince = at
		status = change.To
	}
	flags := activity(target.State.String())
	if activity(status) != flags && activeSince < end {
		// The service state changed without a corresponding transition in the
		// retained journal. Keep the instantaneous reading and leave a gap.
		activeSince = end
	}
	last := readingFromCurrent(activeSince, end, current)
	last.Flags |= flags
	if flags&resourceActive != 0 {
		if !lastScanOK {
			last.Flags &^= resourceCPU | resourceRSS
		}
		if start != activeSince || previous.Run != target.Run || previous.Fingerprint != target.Fingerprint {
			last.Flags &^= resourceCPU
		}
		if last.Flags&resourceRSSObserved != 0 && last.Flags&resourceRSS == 0 {
			observedRSS := last.RSS
			last.Flags &^= resourceRSSObserved
			last.RSS = 0
			result = append(result, last)
			last = resourceReading{Start: end, End: end, RSS: observedRSS, Flags: resourceRSS | resourceRSSObserved}
		}
	}
	if last.Start < last.End || last.Flags&(resourceRSSObserved|resourcePartial) != 0 {
		result = append(result, last)
	}
	return result
}

func (m *resourceMonitor) targetEvents(key string, changes []service.Transition) []resource.Event {
	var result []resource.Event
	for _, change := range changes {
		switch change.To {
		case config.StatusStarting.String():
			kind := "start"
			if m.runs[key] || change.Run > 1 {
				kind = "restart"
			}
			m.runs[key] = true
			result = append(result, resource.Event{At: change.At.UTC(), Kind: kind})
		case config.StatusStopped.String():
			result = append(result, resource.Event{At: change.At.UTC(), Kind: "stop"})
		}
	}
	return result
}

// Integrate sums on shared interval boundaries. Incomplete segments keep
// their measured subtotal and carry a partial flag. Peaks use the actual
// same-tick samples, never a sum of per-service peaks.
func totalResources(start, end int64, updates []resourceUpdate, currents map[string]resourceCurrent) (resourceCurrent, []resourceReading) {
	current := resourceCurrent{state: "measured"}
	var cpu float64
	var rss uint64
	var count int
	var hasCPU, hasRSS, hasCount bool
	bounds := []int64{start, end}
	for _, update := range updates {
		row := currents[update.Key]
		if row.cpu != nil {
			cpu += *row.cpu
			hasCPU = true
		}
		if row.rss != nil {
			rss += *row.rss
			hasRSS = true
		}
		if row.processCount != nil {
			count += *row.processCount
			hasCount = true
		}
		current.partial = current.partial || row.partial
		for _, reading := range update.Readings {
			bounds = append(bounds, reading.Start, reading.End)
		}
	}
	if hasCPU {
		current.cpu = &cpu
	}
	if hasRSS {
		current.rss = &rss
	}
	if hasCount {
		current.processCount = &count
	}
	if current.partial {
		current.reason = "Some participants have incomplete metrics"
	}
	slices.Sort(bounds)
	bounds = slices.Compact(bounds)
	result := make([]resourceReading, 0, len(bounds))
	for i := 1; i < len(bounds); i++ {
		segment := resourceReading{Start: bounds[i-1], End: bounds[i]}
		for _, update := range updates {
			var covered uint8
			for _, reading := range update.Readings {
				if reading.Start <= segment.Start && reading.End >= segment.End {
					covered = reading.Flags & (resourceCPU | resourceRSS)
					if covered&resourceCPU != 0 {
						segment.CPU += reading.CPU
					}
					if covered&resourceRSS != 0 {
						segment.RSS += reading.RSS
					}
					break
				}
			}
			segment.Flags |= covered
			if covered != resourceCPU|resourceRSS {
				segment.Flags |= resourcePartial
			}
		}
		result = append(result, segment)
	}
	if current.rss != nil {
		result = append(result, resourceReading{Start: end, End: end, RSS: *current.rss, Flags: resourceRSS | resourceRSSObserved})
	}
	return current, result
}
