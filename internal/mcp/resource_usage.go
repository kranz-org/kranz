package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/kranz-org/kranz/internal/resource"
	kranzruntime "github.com/kranz-org/kranz/internal/runtime"
)

func resourceUsageDefinition() toolDefinition {
	return toolDefinition{
		Name:        "resource_usage",
		Description: "Read CPU and resident memory usage for services, a supervisor process, or runtime totals. Includes snapshot bounds, metric coverage and peak times for a historical window, and health of each source. Reads existing samples.",
		InputSchema: withRuntimeProperty(objectSchema(map[string]any{
			"all":        map[string]any{"type": "boolean", "description": "Read all visible runtimes, limited to the configured runtime when this MCP server is pinned."},
			"service":    map[string]any{"type": "string", "description": "One service name or unambiguous service tag."},
			"supervisor": map[string]any{"type": "boolean", "description": "Select the supervisor process of one runtime and include its history and per-process samples. Requires service grouping and excludes all and service."},
			"detail":     map[string]any{"type": "boolean", "description": "Include history and per-process samples for a selected service."},
			"group_by":   map[string]any{"type": "string", "enum": []string{"service", "runtime"}, "default": "service"},
			"window":     map[string]any{"type": "string", "description": "Use now for current metrics, or a duration from 1s to 24h, such as 10m."},
			"sort":       map[string]any{"type": "string", "description": "Sort field, such as cpu, rss, cpu-avg, or rss-peak. cpu and rss select their averages in a historical window."},
			"order":      map[string]any{"type": "string", "enum": []string{"asc", "desc"}, "default": "desc"},
			"limit":      map[string]any{"type": "integer", "minimum": 0, "description": "Keep at most this many rows after filtering and sorting. Zero returns all matching rows."},
		})),
		Annotations: map[string]any{"readOnlyHint": true, "openWorldHint": false},
		global:      (*Server).resourceUsageTool,
	}
}

func (s *Server) resourceUsageTool(ctx context.Context, raw json.RawMessage) ResultEnvelope {
	var args struct {
		All        bool   `json:"all"`
		Runtime    string `json:"runtime"`
		Service    string `json:"service"`
		Supervisor bool   `json:"supervisor"`
		Detail     bool   `json:"detail"`
		Group      string `json:"group_by"`
		Window     string `json:"window"`
		Sort       string `json:"sort"`
		Order      string `json:"order"`
		Limit      int    `json:"limit"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return s.globalArgError(err)
	}
	window, err := resource.ParseWindow(args.Window)
	if err != nil {
		return s.globalArgError(err)
	}
	options, err := (resource.Options{All: args.All, Runtime: strings.TrimSpace(args.Runtime), Service: strings.TrimSpace(args.Service),
		Supervisor: args.Supervisor, Detail: args.Detail, Group: args.Group, Window: window, Sort: args.Sort, Order: args.Order, Limit: args.Limit}).Normalize()
	if err != nil {
		return s.globalArgError(err)
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	r := s.resolver
	perRuntime := options
	perRuntime.All, perRuntime.Runtime, perRuntime.Limit = false, "", 0
	var snapshots []resource.Snapshot
	if options.All && !r.Pinned() {
		snapshots, err = r.allResourceUsage(ctx, perRuntime)
	} else {
		requested := options.Runtime
		if r.Pinned() && requested != "" {
			if failure := r.checkPin(ctx, requested); failure != nil {
				return s.globalError(resourceResolutionError(failure.Code))
			}
			// Resolve the pinned reference itself so an alias cannot be resolved
			// again as the name of a different runtime.
			requested = ""
		}
		resolved, failure := r.Resolve(ctx, requested)
		if failure != nil {
			if name, _ := failure.Details["runtime"].(string); name != "" &&
				(failure.Code == "runtime_version_mismatch" || failure.Code == "runtime_unavailable") {
				snapshots = []resource.Snapshot{resourceConnectionFailure(name, failure.Code)}
			} else {
				return s.globalError(resourceResolutionError(failure.Code))
			}
		} else {
			var snapshot resource.Snapshot
			snapshot, err = kranzruntime.ReadResources(ctx, resolved.api, resolved.session.Name, perRuntime)
			snapshots = []resource.Snapshot{snapshot}
		}
	}
	if err != nil {
		var selector *resource.SelectorError
		if errors.As(err, &selector) {
			return s.globalError(&CausalError{Code: selector.Code, Message: selector.Message})
		}
		return s.globalError(resourceResolutionError("runtime_unavailable"))
	}
	return s.globalEnvelope(resource.Combine(options, snapshots))
}

func (r *Resolver) allResourceUsage(ctx context.Context, options resource.Options) ([]resource.Snapshot, error) {
	records, err := r.records(ctx)
	if err != nil {
		return nil, err
	}
	snapshots := make([]resource.Snapshot, len(records))
	errs := make([]error, len(records))
	var queries sync.WaitGroup
	slots := make(chan struct{}, 8)
	for index, record := range records {
		queries.Go(func() {
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			case <-ctx.Done():
				snapshots[index] = resourceConnectionFailure(record.Name, "runtime_unavailable")
				return
			}
			queryCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			if record.State == kranzruntime.SessionIncompatible {
				snapshots[index] = resourceConnectionFailure(record.Name, "runtime_version_mismatch")
				return
			}
			resolved, failure := r.connectRecord(queryCtx, record)
			if failure != nil {
				snapshots[index] = resourceConnectionFailure(record.Name, failure.Code)
				return
			}
			snapshots[index], errs[index] = kranzruntime.ReadResources(queryCtx, resolved.api, resolved.session.Name, options)
		})
	}
	queries.Wait()
	if options.Service == "" {
		return snapshots, errors.Join(errs...)
	}
	return snapshots, checkResourceSelector(snapshots, errs)
}

func checkResourceSelector(snapshots []resource.Snapshot, errs []error) error {
	matches := 0
	var missing error
	for index, snapshot := range snapshots {
		matches += len(snapshot.Rows)
		if errs[index] != nil {
			var selector *resource.SelectorError
			if !errors.As(errs[index], &selector) || selector.Code != "selector_not_found" {
				return errs[index]
			}
			missing = errs[index]
		}
	}
	if matches > 1 {
		return &resource.SelectorError{Code: "selector_ambiguous", Message: "service matches multiple runtimes; choose one with the runtime argument"}
	}
	if matches == 0 {
		return missing
	}
	return nil
}

func resourceConnectionFailure(name, code string) resource.Snapshot {
	source := resource.Source{Runtime: name, State: "unreachable", Reason: "runtime did not answer"}
	if code == "runtime_version_mismatch" {
		source.State, source.Reason = "incompatible", "runtime protocol does not support resource usage"
	}
	return resource.Snapshot{Sources: []resource.Source{source}}
}

func resourceResolutionError(code string) *CausalError {
	// The generic resolver can include paths, registry candidates and runtime
	// IDs in its errors. Resource usage reports only the causal code and advice.
	message := "runtime resource usage is unavailable"
	switch code {
	case "runtime_required":
		message = "choose a runtime by name or set all to true"
	case "runtime_not_found":
		message = "no running runtime matches this request"
	case "ambiguous_runtime":
		message = "the runtime reference matches multiple runtimes"
	case "runtime_pinned":
		message = "the requested runtime is outside this MCP server's pinned scope"
	}
	return &CausalError{Code: code, Message: message}
}
