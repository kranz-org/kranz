package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/kranz-org/kranz/internal/app"
	kranzcli "github.com/kranz-org/kranz/internal/cli"
	"github.com/kranz-org/kranz/internal/config"
	"github.com/kranz-org/kranz/internal/port"
	kranzruntime "github.com/kranz-org/kranz/internal/runtime"
)

// The inspection commands answer questions about a project from its
// configuration alone. None of them needs a runtime, so they work before the
// first `up` and never disturb a running one.

// loadProject reads the effective configuration the command should describe,
// honoring -C, repeated -f, --override, and --follow-symlinks exactly like the
// runtime commands do.
func loadProject(options kranzcli.GlobalOptions) (*config.Config, []string, error) {
	cfg, err := config.Compose(config.LoadOptions{
		Directory:      options.Directory,
		Sources:        options.ConfigPaths,
		Overrides:      options.OverridePaths,
		FollowSymlinks: options.FollowSymlinks,
	})
	if err != nil {
		if errors.Is(err, config.ErrConfigNotFound) {
			return nil, nil, &kranzcli.Error{Code: "no_project", Message: "no Kranz configuration was found directly or through discovery", Hint: "Run from a project directory or pass -f PATH.", ExitCode: kranzcli.ExitUsage, Cause: err}
		}
		return nil, nil, &kranzcli.Error{Code: "invalid_config", Message: "configuration is not valid", ExitCode: kranzcli.ExitConfig, Cause: err}
	}
	return cfg, append([]string(nil), cfg.Paths...), nil
}

// selectServices resolves positional selectors, which name either a service or
// a tag. An empty selector means every configured service, which is safe here
// because no inspection command changes anything.
// selectServices resolves selectors for the commands that describe a project
// without a runtime. It is the same rule the runtime commands use, so `kranz
// plan api` and `kranz start api` can never disagree about what they cover; an
// empty selection means the whole project.
func selectServices(cfg *config.Config, selectors []string) ([]string, error) {
	if len(selectors) == 0 {
		return cfg.ServiceNames(), nil
	}
	return resolveServiceSelectors(cfg, selectors)
}

// resolveSingleService resolves a selector that must name exactly one service.
// It accepts every form the runtime commands accept — display name, stable ID,
// unique source name, or tag — so `config explain` and `services info` cannot
// disagree with `kranz start` about what a selector means. A tag or repeated
// source name that matches several services is reported with the qualified
// display names instead of a generic not-found hint.
func resolveSingleService(cfg *config.Config, selector string) (string, error) {
	names, err := resolveServiceSelectors(cfg, []string{selector})
	if err != nil {
		return "", singleServiceResolveError(err, selector)
	}
	if len(names) != 1 {
		return "", &kranzcli.Error{
			Code:     "selector_ambiguous",
			Message:  fmt.Sprintf("service selector %q matches %d services", selector, len(names)),
			Hint:     "Choose one of: " + strings.Join(names, ", "),
			ExitCode: kranzcli.ExitUsage,
		}
	}
	return names[0], nil
}

// singleServiceResolveError keeps the released service_not_found contract for
// commands that address one service: a selector that names nothing is a missing
// service, not the log query's selector_not_found. Ambiguity keeps its own code
// so a caller can tell "no such service" from "too many services match".
func singleServiceResolveError(err error, selector string) error {
	var commandErr *kranzcli.Error
	if errors.As(err, &commandErr) && commandErr.Code == "selector_not_found" {
		return &kranzcli.Error{
			Code:     "service_not_found",
			Message:  fmt.Sprintf("service %q was not found", selector),
			Hint:     "Run `kranz services` to see what this project defines.",
			ExitCode: kranzcli.ExitNotFound,
		}
	}
	return err
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func runConfigCheck(options kranzcli.GlobalOptions, stdout io.Writer) error {
	cfg, _, err := loadProject(options)
	if err != nil {
		return err
	}
	if options.Output == kranzcli.OutputJSON {
		return kranzcli.WriteJSON(stdout, struct {
			Project     string   `json:"project"`
			Runtime     string   `json:"runtime"`
			Layers      []string `json:"layers"`
			Services    int      `json:"services"`
			Actions     int      `json:"actions"`
			Diagnostics []string `json:"diagnostics"`
		}{cfg.Project, cfg.RuntimeName(), configDisplayPaths(cfg), len(cfg.Services), len(cfg.ActionIDs()), emptyIfNil(cfg.Diagnostics)})
	}
	_, _ = fmt.Fprintf(stdout, "Configuration is valid.\n\nProject:  %s\nRuntime:  %s\nServices: %d\nActions:  %d\n", cfg.Project, cfg.RuntimeName(), len(cfg.Services), len(cfg.ActionIDs()))
	_, _ = fmt.Fprintf(stdout, "\nLayers:\n")
	for _, path := range configDisplayPaths(cfg) {
		_, _ = fmt.Fprintf(stdout, "  %s\n", path)
	}
	if len(cfg.Diagnostics) > 0 {
		_, _ = fmt.Fprintf(stdout, "\nDiagnostics:\n")
		for _, diagnostic := range cfg.Diagnostics {
			_, _ = fmt.Fprintf(stdout, "  %s\n", diagnostic)
		}
	}
	return nil
}

func configDisplayPaths(cfg *config.Config) []string {
	paths := make([]string, 0, len(cfg.Sources))
	for _, source := range cfg.Sources {
		if source.IsVirtualRoot() {
			continue
		}
		paths = append(paths, source.DisplayPath)
	}
	return paths
}

func runServices(options kranzcli.GlobalOptions, args []string, stdout io.Writer) error {
	formatter, args, err := extractRowFormat("services", options.Output, args)
	if err != nil {
		return err
	}
	if len(args) != 0 {
		return &kranzcli.Error{Code: "invalid_arguments", Message: "services does not accept selectors", ExitCode: kranzcli.ExitUsage}
	}
	cfg, _, err := loadProject(options)
	if err != nil {
		return err
	}
	return listServices(cfg, options, stdout, formatter)
}

func runTags(options kranzcli.GlobalOptions, args []string, stdout io.Writer) error {
	formatter, args, err := extractRowFormat("tags", options.Output, args)
	if err != nil {
		return err
	}
	if len(args) != 0 {
		return &kranzcli.Error{Code: "invalid_arguments", Message: "tags does not accept selectors", ExitCode: kranzcli.ExitUsage}
	}
	cfg, _, err := loadProject(options)
	if err != nil {
		return err
	}
	return listTags(cfg, options, stdout, formatter)
}

func listServices(cfg *config.Config, options kranzcli.GlobalOptions, stdout io.Writer, formatter *rowTemplate) error {
	type entry struct {
		Name        string            `json:"name"`
		Description string            `json:"description"`
		Target      app.ServiceTarget `json:"target"`
		Tags        []string          `json:"tags"`
		DependsOn   []string          `json:"depends_on"`
		Ports       []int             `json:"ports"`
		Disabled    bool              `json:"disabled"`
	}
	entries := make([]entry, 0, len(cfg.Services))
	for _, name := range cfg.ServiceNames() {
		svc := cfg.Services[name]
		entries = append(entries, entry{name, svc.Description, app.DescribeServiceTarget(svc), emptyIfNil(svc.Tags), emptyIfNil(svc.DependsOn), emptyIntsIfNil(svc.Ports), svc.Disabled})
	}
	if options.Output == kranzcli.OutputJSON {
		return kranzcli.WriteJSON(stdout, entries)
	}
	if formatter != nil {
		rows := make([]map[string]any, 0, len(entries))
		for _, item := range entries {
			rows = append(rows, map[string]any{
				"Name": item.Name, "Description": item.Description, "Target": item.Target.Label,
				"Tags": strings.Join(item.Tags, ","), "DependsOn": strings.Join(item.DependsOn, ","),
				"Ports": joinPortsOrDash(item.Ports), "Disabled": item.Disabled,
			})
		}
		return formatter.write(stdout, map[string]any{
			"Name": "NAME", "Description": "DESCRIPTION", "Target": "TARGET",
			"Tags": "TAGS", "DependsOn": "DEPENDS ON", "Ports": "PORTS", "Disabled": "DISABLED",
		}, rows)
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(w, "NAME\tTAGS\tDEPENDS ON\tPORTS\tDESCRIPTION")
	for _, item := range entries {
		name := item.Name
		if item.Disabled {
			name += " (disabled)"
		}
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", name, joinOrDash(item.Tags), joinOrDash(item.DependsOn), joinPortsOrDash(item.Ports), orDash(item.Description))
	}
	return w.Flush()
}

func listTags(cfg *config.Config, options kranzcli.GlobalOptions, stdout io.Writer, formatter *rowTemplate) error {
	counts := make(map[string]int)
	for _, name := range cfg.ServiceNames() {
		for _, tag := range cfg.Services[name].Tags {
			counts[tag]++
		}
	}
	tags := make([]string, 0, len(counts))
	for tag := range counts {
		tags = append(tags, tag)
	}
	sort.Strings(tags)
	type entry struct {
		Tag      string `json:"tag"`
		Services int    `json:"services"`
	}
	entries := make([]entry, 0, len(tags))
	for _, tag := range tags {
		entries = append(entries, entry{tag, counts[tag]})
	}
	if options.Output == kranzcli.OutputJSON {
		return kranzcli.WriteJSON(stdout, entries)
	}
	if formatter != nil {
		rows := make([]map[string]any, 0, len(entries))
		for _, item := range entries {
			rows = append(rows, map[string]any{"Tag": item.Tag, "Services": item.Services})
		}
		return formatter.write(stdout, map[string]any{"Tag": "TAG", "Services": "SERVICES"}, rows)
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(w, "TAG\tSERVICES")
	for _, item := range entries {
		_, _ = fmt.Fprintf(w, "%s\t%d\n", item.Tag, item.Services)
	}
	return w.Flush()
}

func actionIDString(id config.ActionID) string {
	if id.Owner == "" {
		return id.Name
	}
	return id.Owner + "/" + id.Name
}

// joinProse separates a list the way a sentence does. Table columns stay
// compact with joinOrDash; a line the user reads left to right does not.
func joinProse(values []string) string {
	if len(values) == 0 {
		return "-"
	}
	return strings.Join(values, ", ")
}

func joinOrDash(values []string) string {
	if len(values) == 0 {
		return "-"
	}
	return strings.Join(values, ",")
}

func joinPortsOrDash(ports []int) string {
	if len(ports) == 0 {
		return "-"
	}
	texts := make([]string, 0, len(ports))
	for _, value := range ports {
		texts = append(texts, strconv.Itoa(value))
	}
	return strings.Join(texts, ",")
}

func orDash(value string) string {
	if value == "" {
		return "-"
	}
	return value
}

func runProject(options kranzcli.GlobalOptions, args []string, stdout io.Writer) error {
	if len(args) != 0 {
		return &kranzcli.Error{Code: "invalid_arguments", Message: "project accepts no arguments", ExitCode: kranzcli.ExitUsage}
	}
	cfg, paths, err := loadProject(options)
	if err != nil {
		return err
	}
	return projectInfo(cfg, paths, options, stdout)
}

func runServiceInfo(options kranzcli.GlobalOptions, args []string, stdout io.Writer) error {
	if len(args) != 1 {
		return &kranzcli.Error{Code: "invalid_arguments", Message: "services info takes exactly one service", Hint: "Run `kranz services info SERVICE`.", ExitCode: kranzcli.ExitUsage}
	}
	cfg, _, err := loadProject(options)
	if err != nil {
		return err
	}
	name, resolveErr := resolveSingleService(cfg, args[0])
	if resolveErr != nil {
		return resolveErr
	}
	svc := cfg.Services[name]
	return serviceInfo(cfg, name, svc, runtimeSnapshots(options)[name], options, stdout)
}

func projectInfo(cfg *config.Config, paths []string, options kranzcli.GlobalOptions, stdout io.Writer) error {
	if options.Output == kranzcli.OutputJSON {
		return kranzcli.WriteJSON(stdout, struct {
			Project  string   `json:"project"`
			Runtime  string   `json:"runtime"`
			Source   string   `json:"source"`
			Layers   []string `json:"layers"`
			Services []string `json:"services"`
			Tags     []string `json:"tags"`
			Actions  int      `json:"actions"`
		}{cfg.Project, cfg.RuntimeName(), string(cfg.Source), paths, cfg.ServiceNames(), projectTags(cfg), len(cfg.ActionIDs())})
	}
	_, _ = fmt.Fprintf(stdout, "Project:  %s\nRuntime:  %s\nSource:   %s\nServices: %s\nTags:     %s\nActions:  %d\n",
		cfg.Project, cfg.RuntimeName(), cfg.Source, joinProse(cfg.ServiceNames()), joinProse(projectTags(cfg)), len(cfg.ActionIDs()))
	_, _ = fmt.Fprintf(stdout, "\nLayers:\n")
	for _, path := range paths {
		_, _ = fmt.Fprintf(stdout, "  %s\n", path)
	}
	return nil
}

func projectTags(cfg *config.Config) []string {
	seen := make(map[string]bool)
	var tags []string
	for _, name := range cfg.ServiceNames() {
		for _, tag := range cfg.Services[name].Tags {
			if !seen[tag] {
				seen[tag] = true
				tags = append(tags, tag)
			}
		}
	}
	sort.Strings(tags)
	return tags
}

func serviceInfo(cfg *config.Config, name string, svc config.Service, live *app.ServiceSnapshot, options kranzcli.GlobalOptions, stdout io.Writer) error {
	dependents := directDependents(cfg, name)
	actions := make([]string, 0, len(svc.ActionOrder))
	actions = append(actions, svc.ActionOrder...)

	var docker *config.DockerState
	state, pid, detected := "-", 0, []int(nil)
	if live != nil {
		state = live.State.Status.String()
		pid = live.State.PID
		detected = live.DetectedPorts
		docker = live.State.Docker
	}

	if options.Output == kranzcli.OutputJSON {
		return kranzcli.WriteJSON(stdout, struct {
			Name          string              `json:"name"`
			Description   string              `json:"description"`
			Target        app.ServiceTarget   `json:"target"`
			Command       string              `json:"command"`
			Dir           string              `json:"dir"`
			Shell         string              `json:"shell"`
			Supervision   string              `json:"supervision"`
			Tags          []string            `json:"tags"`
			DependsOn     []string            `json:"depends_on"`
			Dependents    []string            `json:"dependents"`
			Ports         []int               `json:"ports"`
			DetectedPorts []int               `json:"detected_ports"`
			Actions       []string            `json:"actions"`
			Disabled      bool                `json:"disabled"`
			Healthcheck   bool                `json:"healthcheck"`
			State         string              `json:"state"`
			PID           int                 `json:"pid"`
			Docker        *config.DockerState `json:"docker,omitempty"`
		}{name, svc.Description, app.DescribeServiceTarget(svc), svc.Command, svc.Dir, svc.Shell, string(svc.Supervision),
			emptyIfNil(svc.Tags), emptyIfNil(svc.DependsOn), emptyIfNil(dependents),
			emptyIntsIfNil(svc.Ports), emptyIntsIfNil(detected), emptyIfNil(actions),
			svc.Disabled, svc.HealthCheck != nil, state, pid, docker})
	}

	_, _ = fmt.Fprintf(stdout, "Service:     %s\n", name)
	if svc.Description != "" {
		_, _ = fmt.Fprintf(stdout, "Description: %s\n", svc.Description)
	}
	if target := app.DescribeServiceTarget(svc); target.Kind != "local" {
		line := target.Label
		if target.Subtitle != "" {
			line += " (" + target.Subtitle + ")"
		}
		_, _ = fmt.Fprintf(stdout, "Target:      %s\n", line)
	}
	_, _ = fmt.Fprintf(stdout, "Command:     %s\n", orDash(svc.Command))
	_, _ = fmt.Fprintf(stdout, "Directory:   %s\n", orDash(svc.Dir))
	_, _ = fmt.Fprintf(stdout, "Supervision: %s\n", orDash(string(svc.Supervision)))
	_, _ = fmt.Fprintf(stdout, "Tags:        %s\n", joinOrDash(svc.Tags))
	_, _ = fmt.Fprintf(stdout, "Depends on:  %s\n", joinOrDash(svc.DependsOn))
	_, _ = fmt.Fprintf(stdout, "Dependents:  %s\n", joinOrDash(dependents))
	_, _ = fmt.Fprintf(stdout, "Ports:       %s\n", joinPortsOrDash(svc.Ports))
	_, _ = fmt.Fprintf(stdout, "Actions:     %s\n", joinOrDash(actions))
	_, _ = fmt.Fprintf(stdout, "Healthcheck: %t\n", svc.HealthCheck != nil)
	// What the file says is half the question. When a runtime is up, the other
	// half is what this service is actually doing right now.
	if live != nil {
		_, _ = fmt.Fprintf(stdout, "\nRight now:\n")
		_, _ = fmt.Fprintf(stdout, "  State:     %s\n", serviceStateLabel(live))
		_, _ = fmt.Fprintf(stdout, "  PID:       %s\n", pidLabel(pid))
		_, _ = fmt.Fprintf(stdout, "  Health:    %s\n", healthLabel(live))
		_, _ = fmt.Fprintf(stdout, "  Uptime:    %s\n", serviceUptime(live))
		_, _ = fmt.Fprintf(stdout, "  Ports:     %s\n", servicePortsLabel(live))
		if live.State.ExitError != "" {
			_, _ = fmt.Fprintf(stdout, "  Last exit: %s\n", live.State.ExitError)
		}
	}
	if svc.Disabled {
		_, _ = fmt.Fprintf(stdout, "Disabled:    true\n")
	}
	if len(svc.BeforeStart) > 0 {
		_, _ = fmt.Fprintf(stdout, "\nPrerequisites:\n")
		for _, prerequisite := range svc.BeforeStart {
			_, _ = fmt.Fprintf(stdout, "  %s\n", actionIDString(prerequisite.ActionID(name)))
		}
	}
	return nil
}

func directDependents(cfg *config.Config, name string) []string {
	var dependents []string
	for _, candidate := range cfg.ServiceNames() {
		if containsString(cfg.Services[candidate].DependsOn, name) {
			dependents = append(dependents, candidate)
		}
	}
	return dependents
}

// runPlan shows the exact service set a lifecycle operation would affect.
// Starts can be planned from configuration; stops and restarts consult the
// live runtime because stopped dependents are not affected by those operations.
func runPlan(options kranzcli.GlobalOptions, args []string, stdout io.Writer) error {
	operation, selectors, err := parsePlanOptions(args)
	if err != nil {
		return err
	}
	var planner app.API
	var cfg *config.Config
	if operation == "start" {
		loaded, _, loadErr := loadProject(options)
		if loadErr != nil {
			return loadErr
		}
		cfg = loaded
		local := app.NewLocal(cfg, nil, app.Options{})
		defer func() { _ = local.Shutdown() }()
		planner = local
	} else {
		client, closeClient, dialErr := dialProjectRuntime(options)
		if dialErr != nil {
			return dialErr
		}
		defer closeClient()
		planner = client
	}
	plan, err := planner.Plan(app.PlanRequest{Operation: operation, Selectors: selectors, IncludeDependencies: operation == "start"})
	if err != nil {
		return classifyLogQueryError(err)
	}

	if options.Output == kranzcli.OutputJSON {
		type wave struct {
			Wave     int      `json:"wave"`
			Services []string `json:"services"`
		}
		entries := make([]wave, 0, len(plan.Waves))
		for _, plannedWave := range plan.Waves {
			entries = append(entries, wave{plannedWave.Wave, plannedWave.Services})
		}
		if operation != "start" && len(plan.Targets) > 0 {
			entries = append(entries, wave{Wave: 1, Services: plan.Targets})
		}
		return kranzcli.WriteJSON(stdout, entries)
	}
	if operation != "start" {
		_, _ = fmt.Fprintf(stdout, "%s targets:\n", strings.ToUpper(operation[:1])+operation[1:])
		for _, name := range plan.Targets {
			_, _ = fmt.Fprintf(stdout, "  %s\n", name)
		}
		if plan.RequiresConfirmation {
			_, _ = fmt.Fprintln(stdout, "\nRequires confirmation.")
		}
		return nil
	}
	for _, plannedWave := range plan.Waves {
		names := plannedWave.Services
		if len(names) == 0 {
			continue
		}
		_, _ = fmt.Fprintf(stdout, "Wave %d:\n", plannedWave.Wave)
		for _, name := range names {
			svc := cfg.Services[name]
			gate := ""
			if len(svc.DependsOn) > 0 {
				gate = "  (after " + strings.Join(svc.DependsOn, ", ") + ")"
			}
			_, _ = fmt.Fprintf(stdout, "  %s%s\n", name, gate)
		}
	}
	return nil
}

func parsePlanOptions(args []string) (string, []string, error) {
	operation := "start"
	operationSet := false
	selectors := make([]string, 0, len(args))
	for index := 0; index < len(args); index++ {
		switch {
		case args[index] == "--operation":
			if operationSet {
				return "", nil, &kranzcli.Error{Code: "invalid_arguments", Message: "--operation may be specified only once", ExitCode: kranzcli.ExitUsage}
			}
			if index+1 >= len(args) {
				return "", nil, &kranzcli.Error{Code: "missing_option_value", Message: "--operation requires start, stop, or restart", ExitCode: kranzcli.ExitUsage}
			}
			index++
			operation, operationSet = args[index], true
		case strings.HasPrefix(args[index], "--operation="):
			if operationSet {
				return "", nil, &kranzcli.Error{Code: "invalid_arguments", Message: "--operation may be specified only once", ExitCode: kranzcli.ExitUsage}
			}
			operation, operationSet = strings.TrimPrefix(args[index], "--operation="), true
		case strings.HasPrefix(args[index], "-"):
			return "", nil, &kranzcli.Error{Code: "unknown_option", Message: fmt.Sprintf("unknown plan option %q", args[index]), Hint: "Use --operation start, stop, or restart.", ExitCode: kranzcli.ExitUsage}
		default:
			selectors = append(selectors, args[index])
		}
	}
	if operation != "start" && operation != "stop" && operation != "restart" {
		return "", nil, &kranzcli.Error{Code: "invalid_arguments", Message: fmt.Sprintf("unknown plan operation %q", operation), Hint: "Use start, stop, or restart.", ExitCode: kranzcli.ExitUsage}
	}
	return operation, selectors, nil
}

func runGraph(options kranzcli.GlobalOptions, args []string, stdout io.Writer) error {
	format := "text"
	formatSet := false
	for index := 0; index < len(args); index++ {
		switch {
		case args[index] == "--format":
			if formatSet {
				return graphFormatError("--format may be specified only once")
			}
			if index+1 >= len(args) {
				return graphFormatError("--format requires text, json, or dot")
			}
			format = args[index+1]
			formatSet = true
			index++
		case strings.HasPrefix(args[index], "--format="):
			if formatSet {
				return graphFormatError("--format may be specified only once")
			}
			format = strings.TrimPrefix(args[index], "--format=")
			formatSet = true
		default:
			return graphFormatError(fmt.Sprintf("unknown graph argument %q", args[index]))
		}
	}
	if options.Output == kranzcli.OutputJSON {
		if formatSet && format != "json" {
			return graphFormatError(fmt.Sprintf("--format=%s conflicts with --output=json", format))
		}
		format = "json"
	}
	cfg, _, err := loadProject(options)
	if err != nil {
		return err
	}
	switch format {
	case "text":
		writeDependencyTree(stdout, cfg)
		return nil
	case "dot":
		_, _ = fmt.Fprintln(stdout, "digraph kranz {")
		for _, name := range cfg.ServiceNames() {
			_, _ = fmt.Fprintf(stdout, "  %q;\n", name)
			for _, dependency := range cfg.Services[name].DependsOn {
				_, _ = fmt.Fprintf(stdout, "  %q -> %q;\n", dependency, name)
			}
		}
		_, _ = fmt.Fprintln(stdout, "}")
		return nil
	case "json":
		type node struct {
			Name      string   `json:"name"`
			DependsOn []string `json:"depends_on"`
		}
		nodes := make([]node, 0, len(cfg.Services))
		for _, name := range cfg.ServiceNames() {
			nodes = append(nodes, node{name, emptyIfNil(cfg.Services[name].DependsOn)})
		}
		return kranzcli.WriteJSON(stdout, nodes)
	default:
		return graphFormatError(fmt.Sprintf("unknown graph format %q", format))
	}
}

func graphFormatError(message string) error {
	return &kranzcli.Error{Code: "invalid_graph_format", Message: message, Hint: "Use `kranz graph --format text|json|dot`; --output=json is compatible only with --format=json.", ExitCode: kranzcli.ExitUsage}
}

func runPorts(options kranzcli.GlobalOptions, args []string, stdout io.Writer) error {
	formatter, args, err := extractRowFormat("ports", options.Output, args)
	if err != nil {
		return err
	}
	cfg, _, err := loadProject(options)
	if err != nil {
		return err
	}
	selected, err := selectServices(cfg, args)
	if err != nil {
		return err
	}

	// A port a service picked at runtime is the one the user actually needs,
	// and it exists only in the running runtime. Reading the configuration
	// alone would answer a question nobody asked: what the file says, rather
	// than what is listening.
	snapshots := runtimeSnapshots(options)

	type entry struct {
		Service string             `json:"service"`
		Port    int                `json:"port"`
		Origin  string             `json:"origin"`
		State   string             `json:"state"`
		PID     int                `json:"pid"`
		Process string             `json:"process"`
		Docker  *config.DockerPort `json:"docker,omitempty"`
	}
	entries := make([]entry, 0)
	var numbers []int
	for _, name := range selected {
		seen := make(map[int]bool)
		live := snapshots[name]
		if live != nil && live.State.Docker != nil {
			for _, p := range live.State.Docker.Ports {
				number, state := p.HostPort, "published"
				if number == 0 {
					number, state = p.ContainerPort, "exposed"
				} else {
					seen[number] = true
				}
				entries = append(entries, entry{Service: name, Port: number, Origin: "docker", State: state, Docker: &p})
			}
			continue
		}
		add := func(number int, origin string) {
			if seen[number] {
				return
			}
			seen[number] = true
			entries = append(entries, entry{Service: name, Port: number, Origin: origin, State: "free"})
			numbers = append(numbers, number)
		}
		for _, number := range cfg.Services[name].Ports {
			add(number, "declared")
		}
		if live != nil {
			for _, number := range live.DetectedPorts {
				add(number, "detected")
			}
		}
	}
	if len(numbers) > 0 {
		listeners, err := port.NewChecker().CheckPorts(numbers)
		if err != nil {
			return err
		}
		for i := range entries {
			row := &entries[i]
			if row.Docker != nil {
				continue
			}
			if info := listeners[row.Port]; info != nil {
				row.State = "listening"
				row.PID = info.PID
				row.Process = info.Process
			}
		}
	}

	if options.Output == kranzcli.OutputJSON {
		return kranzcli.WriteJSON(stdout, entries)
	}
	if formatter != nil {
		rows := make([]map[string]any, 0, len(entries))
		for _, item := range entries {
			var portVal any = item.Port
			if item.Docker != nil {
				portVal = item.Docker.String()
			}
			rows = append(rows, map[string]any{
				"Service": item.Service, "Port": portVal, "Origin": item.Origin,
				"State": item.State, "PID": pidLabel(item.PID), "Process": item.Process,
			})
		}
		return formatter.write(stdout, map[string]any{
			"Service": "SERVICE", "Port": "PORT", "Origin": "ORIGIN",
			"State": "STATE", "PID": "PID", "Process": "PROCESS",
		}, rows)
	}
	if len(entries) == 0 {
		_, _ = fmt.Fprintln(stdout, "No ports to report.")
		_, _ = fmt.Fprintln(stdout, "No selected service declares a port, and no running runtime has detected one.")
		if snapshots == nil {
			_, _ = fmt.Fprintln(stdout, "Start the project with `kranz up -d` to see ports detected at runtime.")
		}
		return nil
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(w, "SERVICE\tPORT\tORIGIN\tSTATE\tPID\tPROCESS")
	for _, item := range entries {
		pid := "-"
		if item.PID != 0 {
			pid = strconv.Itoa(item.PID)
		}
		value := strconv.Itoa(item.Port)
		if item.Docker != nil {
			value = item.Docker.String()
		}
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", item.Service, value, item.Origin, item.State, pid, orDash(item.Process))
	}
	return w.Flush()
}

// Tests can supply snapshots without opening a runtime.
var runtimeSnapshots = liveServiceSnapshots

// liveServiceSnapshots returns what the running runtime knows about each
// service, or nil when there is no runtime. A project that is not running is
// the ordinary case, so every way of not reaching one returns nil.
func liveServiceSnapshots(options kranzcli.GlobalOptions) map[string]*app.ServiceSnapshot {
	record, err := resolveSession(options)
	if err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	client, err := kranzruntime.DialContext(ctx, record.Socket, version)
	if err != nil {
		return nil
	}
	defer func() { _ = client.Close() }()
	snapshots := make(map[string]*app.ServiceSnapshot)
	for _, snapshot := range client.Services() {
		snapshots[snapshot.Name] = snapshot
	}
	return snapshots
}

func runPortInspect(options kranzcli.GlobalOptions, args []string, stdout io.Writer) error {
	if len(args) != 1 {
		return &kranzcli.Error{Code: "invalid_arguments", Message: "ports inspect takes exactly one port", Hint: "Run `kranz ports inspect 8080`.", ExitCode: kranzcli.ExitUsage}
	}
	number, err := strconv.Atoi(args[0])
	if err != nil || number < 1 || number > 65535 {
		return &kranzcli.Error{Code: "invalid_arguments", Message: fmt.Sprintf("%q is not a port number", args[0]), ExitCode: kranzcli.ExitUsage}
	}
	info, err := port.NewChecker().CheckPort(number)
	if err != nil {
		return err
	}
	if options.Output == kranzcli.OutputJSON {
		return kranzcli.WriteJSON(stdout, struct {
			Port      int    `json:"port"`
			Listening bool   `json:"listening"`
			PID       int    `json:"pid"`
			Process   string `json:"process"`
			Address   string `json:"address"`
			Protocol  string `json:"protocol"`
		}{number, info != nil, pidOf(info), processOf(info), addressOf(info), protocolOf(info)})
	}
	if info == nil {
		_, _ = fmt.Fprintf(stdout, "Port %d is free.\n", number)
		return nil
	}
	_, _ = fmt.Fprintf(stdout, "Port %d is held by %s (PID %d) on %s/%s.\n", number, orDash(info.Process), info.PID, orDash(info.Address), orDash(info.Protocol))
	return nil
}

func pidOf(info *config.PortInfo) int {
	if info == nil {
		return 0
	}
	return info.PID
}

func processOf(info *config.PortInfo) string {
	if info == nil {
		return ""
	}
	return info.Process
}

func addressOf(info *config.PortInfo) string {
	if info == nil {
		return ""
	}
	return info.Address
}

func protocolOf(info *config.PortInfo) string {
	if info == nil {
		return ""
	}
	return info.Protocol
}

// runDoctor runs preflight checks that do not start anything. It reports every
// finding rather than stopping at the first, because a preflight that hides
// the second problem behind the first costs another run to discover it.
func runDoctor(options kranzcli.GlobalOptions, args []string, stdout io.Writer) error {
	formatter, err := parseRowFormat("doctor", options.Output, args)
	if err != nil {
		return err
	}
	cfg, paths, err := loadProject(options)
	if err != nil {
		return err
	}
	// The checks themselves live in the application layer, so `kranz doctor`
	// and the MCP preflight tool cannot disagree about what is wrong.
	result := app.Preflight(cfg, paths, options.Directory, port.NewChecker())

	if options.Output == kranzcli.OutputJSON {
		if err := kranzcli.WriteJSON(stdout, result); err != nil {
			return err
		}
	} else if formatter != nil {
		rows := make([]map[string]any, 0, len(result.Findings))
		for _, item := range result.Findings {
			rows = append(rows, map[string]any{
				"Check": item.Check, "Subject": item.Subject, "Status": item.Status, "Detail": item.Detail,
			})
		}
		if err := formatter.write(stdout, map[string]any{
			"Check": "CHECK", "Subject": "SUBJECT", "Status": "STATUS", "Detail": "DETAIL",
		}, rows); err != nil {
			return err
		}
	} else {
		w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
		_, _ = fmt.Fprintln(w, "CHECK\tSUBJECT\tSTATUS\tDETAIL")
		for _, item := range result.Findings {
			_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", item.Check, item.Subject, item.Status, orDash(item.Detail))
		}
		if err := w.Flush(); err != nil {
			return err
		}
		// A clean project produced two rows and never mentioned the services it
		// examined, so a passing preflight was indistinguishable from one that
		// had not looked. The summary states the scope either way.
		_, _ = fmt.Fprintf(stdout, "\nChecked %d service(s): commands, directories, env files, and declared ports.\n", result.ServicesChecked)
		switch {
		case result.Problems > 0:
			_, _ = fmt.Fprintf(stdout, "%d problem(s) and %d warning(s).\n", result.Problems, result.Warnings)
		case result.Warnings > 0:
			_, _ = fmt.Fprintf(stdout, "No problems. %d warning(s) worth a look.\n", result.Warnings)
		default:
			_, _ = fmt.Fprintln(stdout, "No problems found.")
		}
	}
	if result.Problems > 0 {
		if options.Output == kranzcli.OutputJSON {
			return requestedExitError{code: kranzcli.ExitConfig}
		}
		return &kranzcli.Error{Code: "preflight_failed", Message: fmt.Sprintf("%d preflight check(s) failed", result.Problems), ExitCode: kranzcli.ExitConfig}
	}
	return nil
}

// writeDependencyTree draws the graph as a tree rooted at the services nothing
// depends on, so the shape of the project is visible at a glance. The previous
// rendering was a flat list of every service with its dependencies indented
// underneath, which showed the same edges without ever showing the structure.
func writeDependencyTree(stdout io.Writer, cfg *config.Config) {
	dependents := make(map[string][]string, len(cfg.Services))
	for _, name := range cfg.ServiceNames() {
		for _, dependency := range cfg.Services[name].DependsOn {
			dependents[dependency] = append(dependents[dependency], name)
		}
	}

	// A root is a service that depends on nothing: it starts first, and
	// everything else hangs below it.
	var roots []string
	for _, name := range cfg.ServiceNames() {
		if len(cfg.Services[name].DependsOn) == 0 {
			roots = append(roots, name)
		}
	}
	if len(roots) == 0 {
		// Every service depends on something, which means a cycle. Fall back to
		// listing edges rather than recursing forever.
		_, _ = fmt.Fprintln(stdout, "Every service has a dependency, so the graph has a cycle:")
		for _, name := range cfg.ServiceNames() {
			_, _ = fmt.Fprintf(stdout, "  %s -> %s\n", joinOrDash(cfg.Services[name].DependsOn), name)
		}
		return
	}

	// A service with several dependencies appears under each of them. Printing
	// its subtree every time would multiply the output, so it is expanded once
	// and marked afterwards.
	expanded := make(map[string]bool)
	var walk func(name, parent, prefix string, last bool, depth int)
	walk = func(name, parent, prefix string, last bool, depth int) {
		branch, continuation := "├─ ", "│  "
		if last {
			branch, continuation = "└─ ", "   "
		}
		if depth == 0 {
			branch, continuation = "", ""
		}
		label := name
		// A service shown under one dependency may be waiting on others too,
		// which the tree cannot show without drawing the same node twice.
		if others := without(cfg.Services[name].DependsOn, parent); depth > 0 && len(others) > 0 {
			label += "  (also waits for " + strings.Join(others, ", ") + ")"
		}
		if expanded[name] && len(dependents[name]) > 0 {
			label += "  (see above)"
			_, _ = fmt.Fprintf(stdout, "%s%s%s\n", prefix, branch, label)
			return
		}
		expanded[name] = true
		_, _ = fmt.Fprintf(stdout, "%s%s%s\n", prefix, branch, label)
		children := dependents[name]
		for index, child := range children {
			walk(child, name, prefix+continuation, index == len(children)-1, depth+1)
		}
	}
	for _, root := range roots {
		walk(root, "", "", true, 0)
	}

	orphans := make([]string, 0)
	for _, name := range cfg.ServiceNames() {
		if !expanded[name] {
			orphans = append(orphans, name)
		}
	}
	if len(orphans) > 0 {
		_, _ = fmt.Fprintf(stdout, "\nNot reachable from any root: %s\n", strings.Join(orphans, ", "))
	}
}

func without(values []string, exclude string) []string {
	kept := make([]string, 0, len(values))
	for _, value := range values {
		if value != exclude {
			kept = append(kept, value)
		}
	}
	return kept
}

// emptyIfNil and emptyIntsIfNil keep JSON arrays as arrays. A consumer that
// iterates a list should not have to special-case null for "nothing here".
func emptyIfNil[T any](values []T) []T {
	if values == nil {
		return []T{}
	}
	return values
}

func emptyIntsIfNil(values []int) []int {
	if values == nil {
		return []int{}
	}
	return values
}
