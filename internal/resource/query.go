// Package resource defines resource snapshots and the shared query ordering.
package resource

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

const Retention = 24 * time.Hour
const DefaultDetailWindow = time.Minute

type Options struct {
	All                                  bool
	Runtime, Service, Group, Sort, Order string
	Supervisor                           bool `json:"Supervisor,omitempty"`
	Window                               time.Duration
	Limit                                int
	AsOf                                 time.Time
	Detail                               bool
	// DetailWindow controls chart history when Window is zero.
	DetailWindow time.Duration `json:"DetailWindow,omitempty"`
	// ProcessIdentity includes short process names and root markers in detail.
	ProcessIdentity bool `json:"ProcessIdentity,omitempty"`
}

func ParseWindow(value string) (time.Duration, error) {
	if value == "" || value == "now" {
		return 0, nil
	}
	window, err := time.ParseDuration(value)
	if err != nil || window < time.Second || window > Retention {
		return 0, errors.New("window must be now or a duration from 1s to 24h")
	}
	return window, nil
}

func (o Options) Normalize() (Options, error) {
	if o.Window < 0 || o.Window > Retention || (o.Window > 0 && o.Window < time.Second) {
		return o, errors.New("window must be now or a duration from 1s to 24h")
	}
	if o.DetailWindow < 0 || o.DetailWindow > Retention || (o.DetailWindow > 0 && o.DetailWindow < time.Second) {
		return o, errors.New("detail window must be a duration from 1s to 24h")
	}
	if o.All && o.Runtime != "" {
		return o, errors.New("choose either a runtime or all runtimes")
	}
	if o.Limit < 0 {
		return o, errors.New("limit must be nonnegative")
	}
	if o.Group == "" {
		o.Group = "service"
	}
	if o.Group != "service" && o.Group != "runtime" {
		return o, errors.New("group must be service or runtime")
	}
	if o.Group == "runtime" && o.Service != "" {
		return o, errors.New("service selection requires grouping by service")
	}
	if o.Supervisor {
		if o.All || o.Service != "" || o.Group == "runtime" {
			return o, errors.New("supervisor selection requires a single runtime and service grouping without a service selector")
		}
		o.Detail = true
	}
	if o.Order == "" {
		o.Order = "desc"
	}
	if o.Order != "asc" && o.Order != "desc" {
		return o, errors.New("order must be asc or desc")
	}
	switch o.Sort {
	case "avg-cpu", "average-cpu":
		o.Sort = "cpu-avg"
	case "avg-rss", "average-rss":
		o.Sort = "rss-avg"
	case "peak-cpu":
		o.Sort = "cpu-peak"
	case "peak-rss":
		o.Sort = "rss-peak"
	case "process-count":
		o.Sort = "processes"
	}
	if o.Sort == "" {
		o.Sort = "cpu"
	}
	if o.Window > 0 && (o.Sort == "cpu" || o.Sort == "rss") {
		o.Sort += "-avg"
	}
	switch o.Sort {
	case "cpu", "rss", "runtime", "service", "state":
	case "processes":
		if o.Window != 0 {
			return o, errors.New("processes sorting requires the current window")
		}
	case "cpu-avg", "rss-avg", "cpu-peak", "rss-peak", "cpu-coverage", "rss-coverage", "active":
		if o.Window == 0 {
			return o, fmt.Errorf("%s sorting requires a historical window", o.Sort)
		}
	default:
		return o, fmt.Errorf("unknown resource sort field %q", o.Sort)
	}
	if o.AsOf.IsZero() {
		o.AsOf = time.Now()
	}
	o.AsOf = o.AsOf.UTC()
	return o, nil
}

type Snapshot struct {
	Hosts       []HostUsage `json:"hosts,omitempty"`
	AsOf        time.Time   `json:"as_of"`
	WindowStart time.Time   `json:"window_start"`
	WindowEnd   time.Time   `json:"window_end"`
	Group       string      `json:"group_by"`
	Sort        string      `json:"sort"`
	Order       string      `json:"order"`
	Sources     []Source    `json:"sources"`
	Rows        []Row       `json:"rows"`
	Supervisor  *Row        `json:"supervisor,omitempty"`
}

type Source struct {
	Runtime          string     `json:"runtime"`
	RuntimeStartedAt *time.Time `json:"runtime_started_at,omitempty"`
	State            string     `json:"state"`
	Reason           string     `json:"reason,omitempty"`
	LastSampleAt     *time.Time `json:"last_sample_at"`
	HistoryState     string     `json:"history_state,omitempty"`
}

type Row struct {
	Host      string `json:"host,omitempty"`
	Execution string `json:"execution,omitempty"`
	// External services have no supervisor-owned process. Docker supplies its own metrics.
	External          bool       `json:"external,omitempty"`
	Runtime           string     `json:"runtime"`
	Service           string     `json:"service,omitempty"`
	Kind              string     `json:"kind"`
	Key               string     `json:"-"`
	State             string     `json:"state"`
	Reason            string     `json:"reason,omitempty"`
	Partial           bool       `json:"partial"`
	LastSampleAt      *time.Time `json:"last_sample_at"`
	CPUAt             *time.Time `json:"cpu_at"`
	RSSAt             *time.Time `json:"rss_at"`
	CPU               *float64   `json:"cpu_pct"`
	RSS               *uint64    `json:"rss_bytes"`
	AverageCPU        *float64   `json:"average_cpu_pct"`
	PeakCPU           *float64   `json:"peak_cpu_pct"`
	AverageRSS        *float64   `json:"average_rss_bytes"`
	PeakRSS           *uint64    `json:"peak_rss_bytes"`
	PeakCPUAt         *time.Time `json:"peak_cpu_at"`
	PeakRSSAt         *time.Time `json:"peak_rss_at"`
	PeakCPUStart      *time.Time `json:"peak_cpu_start_at"`
	CPUCoveredMS      int64      `json:"cpu_covered_ms"`
	RSSCoveredMS      int64      `json:"rss_covered_ms"`
	ActiveMS          *int64     `json:"active_ms"`
	ProcessCount      *int       `json:"process_count"`
	Processes         []Process  `json:"processes,omitempty"`
	History           []Point    `json:"history,omitempty"`
	Events            []Event    `json:"events,omitempty"`
	GraphResolutionMS int64      `json:"graph_resolution_ms,omitempty"`
}

type Process struct {
	PID  int      `json:"pid"`
	Name string   `json:"name,omitempty"`
	Root bool     `json:"root,omitempty"`
	CPU  *float64 `json:"cpu_pct"`
	RSS  *uint64  `json:"rss_bytes"`
}

type Point struct {
	Start time.Time `json:"start_at"`
	End   time.Time `json:"end_at"`
	CPU   *float64  `json:"cpu_pct"`
	RSS   *uint64   `json:"rss_bytes"`
}

type Event struct {
	At   time.Time `json:"at"`
	Kind string    `json:"kind"`
}

func Combine(opts Options, snapshots []Snapshot) Snapshot {
	result := Snapshot{AsOf: opts.AsOf, WindowStart: opts.AsOf.Add(-opts.Window), WindowEnd: opts.AsOf,
		Group: opts.Group, Sort: opts.Sort, Order: opts.Order, Rows: []Row{}, Sources: []Source{}}
	for _, snapshot := range snapshots {
		result.Rows = append(result.Rows, snapshot.Rows...)
		result.Hosts = append(result.Hosts, snapshot.Hosts...)
		if !opts.All && len(snapshots) == 1 {
			result.Supervisor = snapshot.Supervisor
		}
		result.Sources = append(result.Sources, snapshot.Sources...)
	}
	slices.SortFunc(result.Sources, func(a, b Source) int { return strings.Compare(a.Runtime, b.Runtime) })
	slices.SortStableFunc(result.Hosts, func(a, b HostUsage) int { return strings.Compare(a.Runtime, b.Runtime) })
	SortRows(result.Rows, opts.Sort, opts.Order)
	if opts.Limit > 0 && len(result.Rows) > opts.Limit {
		result.Rows = result.Rows[:opts.Limit]
	}
	return result
}

// SortRows orders measurements with the same tie breakers as a resource query.
func SortRows(rows []Row, field, orderDirection string) {
	slices.SortFunc(rows, func(a, b Row) int {
		var order int
		switch field {
		case "runtime":
			order = strings.Compare(a.Runtime, b.Runtime)
		case "service":
			order = strings.Compare(a.Service, b.Service)
		case "state":
			order = strings.Compare(a.State, b.State)
		default:
			av, aok := sortValue(a, field)
			bv, bok := sortValue(b, field)
			switch {
			case aok && !bok:
				return -1
			case bok && !aok:
				return 1
			case av < bv:
				order = -1
			case av > bv:
				order = 1
			}
		}
		if order != 0 {
			if orderDirection == "desc" {
				return -order
			}
			return order
		}
		if order = strings.Compare(a.Runtime, b.Runtime); order != 0 {
			return order
		}
		if order = strings.Compare(a.Service, b.Service); order != 0 {
			return order
		}
		return strings.Compare(a.Kind, b.Kind)
	})
}

func sortValue(row Row, field string) (float64, bool) {
	switch field {
	case "cpu":
		return number(row.CPU)
	case "rss":
		return number(row.RSS)
	case "cpu-avg":
		return number(row.AverageCPU)
	case "rss-avg":
		return number(row.AverageRSS)
	case "cpu-peak":
		return number(row.PeakCPU)
	case "rss-peak":
		return number(row.PeakRSS)
	case "processes":
		return number(row.ProcessCount)
	case "cpu-coverage":
		return float64(row.CPUCoveredMS), true
	case "rss-coverage":
		return float64(row.RSSCoveredMS), true
	case "active":
		return number(row.ActiveMS)
	default:
		return 0, false
	}
}

func number[T ~int | ~int64 | ~uint64 | ~float64](value *T) (float64, bool) {
	if value == nil {
		return 0, false
	}
	return float64(*value), true
}

type SelectorError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *SelectorError) Error() string { return e.Message }
