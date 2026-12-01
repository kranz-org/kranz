package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/kranz-org/kranz/internal/app"
	"github.com/kranz-org/kranz/internal/resource"
	kranzruntime "github.com/kranz-org/kranz/internal/runtime"
)

type resourceUsageAPI struct {
	app.API
	query func(resource.Options) (resource.Snapshot, error)
}

func (api resourceUsageAPI) ResourceUsage(_ context.Context, options resource.Options) (resource.Snapshot, error) {
	return api.query(options)
}

func TestResourceUsageRanksAcrossSourcesBeforeApplyingLimit(t *testing.T) {
	incompatible := fakeRecord("opaque-gamma", "gamma")
	incompatible.State = kranzruntime.SessionIncompatible
	unavailable := fakeRecord("opaque-delta", "delta")
	unavailable.State = kranzruntime.SessionUnreachable
	timestamps := make(chan time.Time, 2)
	server := resolverServer(t, ResolverOptions{Dial: func(_ context.Context, record kranzruntime.SessionRecord) (app.API, func() error, error) {
		if record.Name == "delta" {
			return nil, nil, errors.New("dial failed at /workspace/private/supervisor.sock")
		}
		return resourceUsageAPI{query: func(options resource.Options) (resource.Snapshot, error) {
			timestamps <- options.AsOf
			average, supervisor := 4.0, 80.0
			if record.Name == "beta" {
				average = 12
			}
			return resource.Snapshot{
				Rows: []resource.Row{
					{Runtime: record.Name, Kind: "service", Service: "worker", AverageCPU: &average, Key: "opaque-resource-key"},
				},
				Supervisor: &resource.Row{Runtime: record.Name, Kind: "supervisor", AverageCPU: &supervisor},
				Sources:    []resource.Source{{Runtime: record.Name, State: "ok"}},
			}, nil
		}}, nil, nil
	}}, fakeRecord("opaque-alpha", "alpha"), fakeRecord("opaque-beta", "beta"), incompatible, unavailable)
	result := testTool(t, server, "resource_usage", `{"all":true,"window":"10m","limit":1}`)
	snapshot, ok := result.Data.(resource.Snapshot)
	if result.Error != nil || !ok || len(snapshot.Rows) != 1 || snapshot.Rows[0].Runtime != "beta" ||
		snapshot.Rows[0].Kind != "service" || snapshot.Supervisor != nil {
		t.Fatalf("resource ranking = %#v", result)
	}
	if len(snapshot.Sources) != 4 || snapshot.Sources[2].State != "unreachable" || snapshot.Sources[3].State != "incompatible" {
		t.Fatalf("sources = %#v", snapshot.Sources)
	}
	first, second := <-timestamps, <-timestamps
	if first.IsZero() || !first.Equal(second) || !first.Equal(snapshot.AsOf) || snapshot.WindowEnd.Sub(snapshot.WindowStart) != 10*time.Minute {
		t.Fatalf("window = %#v, source times %s %s", snapshot, first, second)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{"opaque-", "/workspace/private", "\"session\"", "\"directory\""} {
		if strings.Contains(string(encoded), private) {
			t.Fatalf("resource usage leaked %q", private)
		}
	}
}

func TestResourceUsageKeepsAllInsidePin(t *testing.T) {
	dials := []string{}
	server := resolverServer(t, ResolverOptions{Pin: "alpha", Dial: func(_ context.Context, record kranzruntime.SessionRecord) (app.API, func() error, error) {
		dials = append(dials, record.Name)
		return resourceUsageAPI{query: func(options resource.Options) (resource.Snapshot, error) {
			return resource.Snapshot{Sources: []resource.Source{{Runtime: record.Name, State: "ok"}}}, nil
		}}, nil, nil
	}}, fakeRecord("opaque-alpha", "alpha"), fakeRecord("opaque-beta", "beta"))
	result := testTool(t, server, "resource_usage", `{"all":true,"group_by":"runtime"}`)
	response, ok := result.Data.(resource.Snapshot)
	if result.Error != nil || !ok || len(response.Sources) != 1 || response.Sources[0].Runtime != "alpha" || len(dials) != 1 || dials[0] != "alpha" {
		t.Fatalf("pinned usage = %#v, dials %v", result, dials)
	}
	result = testTool(t, server, "resource_usage", `{"runtime":"beta"}`)
	if result.Error == nil || result.Error.Code != "runtime_pinned" || result.Error.Details != nil || len(dials) != 1 {
		t.Fatalf("pin escape = %#v, dials %v", result, dials)
	}
}

func TestResourceUsageServiceSelectionAcrossRuntimes(t *testing.T) {
	for _, duplicate := range []bool{false, true} {
		name := "unique"
		if duplicate {
			name = "ambiguous"
		}
		t.Run(name, func(t *testing.T) {
			server := resolverServer(t, ResolverOptions{Dial: func(_ context.Context, record kranzruntime.SessionRecord) (app.API, func() error, error) {
				return resourceUsageAPI{query: func(options resource.Options) (resource.Snapshot, error) {
					snapshot := resource.Snapshot{Sources: []resource.Source{{Runtime: record.Name, State: "available"}}}
					if record.Name == "beta" && !duplicate {
						return snapshot, &resource.SelectorError{Code: "selector_not_found", Message: "service not found"}
					}
					snapshot.Rows = []resource.Row{{Runtime: record.Name, Kind: "service", Service: options.Service}}
					return snapshot, nil
				}}, nil, nil
			}}, fakeRecord("opaque-alpha", "alpha"), fakeRecord("opaque-beta", "beta"))
			result := testTool(t, server, "resource_usage", `{"all":true,"service":"worker"}`)
			if duplicate {
				if result.Error == nil || result.Error.Code != "selector_ambiguous" {
					t.Fatalf("ambiguous selector result = %#v", result)
				}
				return
			}
			snapshot, ok := result.Data.(resource.Snapshot)
			if result.Error != nil || !ok || len(snapshot.Rows) != 1 || snapshot.Rows[0].Runtime != "alpha" ||
				len(snapshot.Sources) != 2 || snapshot.Sources[1].Runtime != "beta" {
				t.Fatalf("unique selector result = %#v", result)
			}
		})
	}
}

func TestResourceUsageReadsSupervisorAndRequestedServiceDetails(t *testing.T) {
	var options resource.Options
	server := resolverServer(t, ResolverOptions{Dial: func(_ context.Context, record kranzruntime.SessionRecord) (app.API, func() error, error) {
		return resourceUsageAPI{query: func(query resource.Options) (resource.Snapshot, error) {
			options = query
			row := resource.Row{Runtime: record.Name, Kind: "supervisor", Processes: []resource.Process{{PID: 6100}},
				History: []resource.Point{{End: query.AsOf}}}
			if query.Supervisor {
				return resource.Snapshot{Supervisor: &row}, nil
			}
			row.Kind, row.Service = "service", query.Service
			return resource.Snapshot{Rows: []resource.Row{row}}, nil
		}}, nil, nil
	}}, fakeRecord("opaque-alpha", "alpha"), fakeRecord("opaque-beta", "beta"))
	result := testTool(t, server, "resource_usage", `{"runtime":"beta","supervisor":true,"window":"2m"}`)
	snapshot, ok := result.Data.(resource.Snapshot)
	if result.Error != nil || !ok || !options.Supervisor || !options.Detail || options.Service != "" || options.Window != 2*time.Minute ||
		len(snapshot.Rows) != 0 || snapshot.Supervisor == nil || snapshot.Supervisor.Runtime != "beta" ||
		len(snapshot.Supervisor.History) != 1 || len(snapshot.Supervisor.Processes) != 1 {
		t.Fatalf("supervisor detail = %#v, query %+v", result, options)
	}
	result = testTool(t, server, "resource_usage", `{"runtime":"beta","service":"Supervisor","detail":true}`)
	snapshot, ok = result.Data.(resource.Snapshot)
	if result.Error != nil || !ok || options.Supervisor || !options.Detail || options.Service != "Supervisor" ||
		len(snapshot.Rows) != 1 || snapshot.Rows[0].Kind != "service" || snapshot.Supervisor != nil {
		t.Fatalf("service detail = %#v, query %+v", result, options)
	}
}
