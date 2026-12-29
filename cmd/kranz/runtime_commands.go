package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/kranz-org/kranz/internal/app"
	kranzcli "github.com/kranz-org/kranz/internal/cli"
	"github.com/kranz-org/kranz/internal/config"
	kranzruntime "github.com/kranz-org/kranz/internal/runtime"
)

type runtimeHost struct {
	session       *kranzruntime.SessionHandle
	supervisor    *kranzruntime.Supervisor
	client        *kranzruntime.Client
	serveErr      chan error
	stopOwnership chan struct{}
	ownershipDone chan struct{}
	restoreDir    func() error
	closed        bool
}

// startRuntime changes the process working directory for the lifetime of an
// in-process runtime. Serialize owners so a replacement cannot capture the
// outgoing runtime's project directory as its restore point while Close is
// still unwinding. That race left the test process (and an embedded caller)
// inside a temp directory after it had been removed.
var runtimeDirectoryMu sync.Mutex

func startRuntime(options kranzcli.GlobalOptions) (*runtimeHost, *config.Config, error) {
	runtimeDirectoryMu.Lock()
	originalDirectory, err := os.Getwd()
	if err != nil {
		runtimeDirectoryMu.Unlock()
		return nil, nil, err
	}
	var restoreOnce sync.Once
	var restoreErr error
	restore := func() error {
		restoreOnce.Do(func() {
			restoreErr = os.Chdir(originalDirectory)
			runtimeDirectoryMu.Unlock()
		})
		return restoreErr
	}
	if err := os.Chdir(options.Directory); err != nil {
		_ = restore()
		return nil, nil, fmt.Errorf("change directory to %s: %w", options.Directory, err)
	}
	fail := func(err error) (*runtimeHost, *config.Config, error) { return nil, nil, errors.Join(err, restore()) }

	loadOptions := config.LoadOptions{Directory: ".", Sources: options.ConfigPaths, Overrides: options.OverridePaths, FollowSymlinks: options.FollowSymlinks, Cache: config.NewSourceCache()}
	cfg, err := config.Compose(loadOptions)
	if err != nil {
		return fail(fmt.Errorf("load configuration: %w", err))
	}
	cfgPaths := append([]string(nil), cfg.Paths...)
	name := cfg.RuntimeName()
	if options.Project != "" {
		if err := config.ValidateRuntimeName(options.Project); err != nil {
			return fail(err)
		}
		name = options.Project
	}
	directory, err := os.Getwd()
	if err != nil {
		return fail(err)
	}
	loadOptions.Directory = directory
	registry, err := kranzruntime.DefaultRegistry()
	if err != nil {
		return fail(err)
	}
	session, err := registry.Acquire(name)
	if err != nil {
		return fail(err)
	}
	metadata, err := session.Prepare(cfg.Project, version, "background", directory)
	if err != nil {
		_ = session.Close()
		return fail(err)
	}
	local := app.NewLocal(cfg, cfgPaths, app.Options{SessionID: metadata.ID, LoadOptions: &loadOptions})
	supervisor := kranzruntime.NewSupervisor(local, session)
	if err := supervisor.Listen(metadata.Socket); err != nil {
		_ = session.Close()
		return fail(err)
	}
	if err := session.Publish(); err != nil {
		_ = supervisor.Close()
		_ = session.Close()
		return fail(err)
	}
	serveErr := make(chan error, 1)
	go func() { serveErr <- supervisor.Serve() }()
	client, err := kranzruntime.DialWithIdentity(metadata.Socket, version,
		kranzruntime.ClientIdentity{Surface: "background", Label: "Kranz background"})
	if err != nil {
		_ = supervisor.Close()
		<-serveErr
		_ = session.Close()
		return fail(err)
	}
	host := &runtimeHost{session: session, supervisor: supervisor, client: client, serveErr: serveErr, stopOwnership: make(chan struct{}), ownershipDone: make(chan struct{}), restoreDir: restore}
	go host.watchOwnership()
	return host, cfg, nil
}

func (h *runtimeHost) watchOwnership() {
	defer close(h.ownershipDone)
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		_ = h.session.UpdateOwnership(h.client.Services())
		select {
		case <-ticker.C:
		case <-h.stopOwnership:
			return
		}
	}
}

func (h *runtimeHost) Close() error {
	if h == nil || h.closed {
		return nil
	}
	h.closed = true
	close(h.stopOwnership)
	<-h.ownershipDone
	clientErr := h.client.Close()
	// Remove the discoverable record and release its lock before attached
	// clients observe EOF. MCP clients commonly restart a configured server as
	// soon as its stdio bridge exits; leaving stale-but-locked evidence during
	// that restart makes the new bridge refuse owner fallback and turns an
	// orderly down into an initialize-handshake failure.
	sessionErr := h.session.Close()
	supervisorErr := h.supervisor.Close()
	serveErr := <-h.serveErr
	return errors.Join(clientErr, supervisorErr, serveErr, sessionErr, h.restoreDir())
}

func runUp(options kranzcli.GlobalOptions, args []string, stdout io.Writer) error {
	startAll := false
	detached := false
	selectors := make([]string, 0, len(args))
	for _, arg := range args {
		switch arg {
		case "--start":
			startAll = true
		case "-d", "--detach":
			detached = true
		default:
			if strings.HasPrefix(arg, "-") {
				return &kranzcli.Error{Code: "unknown_option", Message: "unknown up option " + arg, ExitCode: kranzcli.ExitUsage}
			}
			selectors = append(selectors, arg)
		}
	}
	if !detached && options.Output != kranzcli.OutputText {
		return &kranzcli.Error{Code: "invalid_output", Message: "foreground up requires text output", Hint: "Use `kranz up -d --output json` for a machine-readable background start.", ExitCode: kranzcli.ExitUsage}
	}
	if startAll && len(selectors) > 0 {
		return &kranzcli.Error{Code: "invalid_arguments", Message: "--start cannot be combined with selectors", ExitCode: kranzcli.ExitUsage}
	}
	if detached {
		if os.Getenv("KRANZ_INTERNAL_BACKGROUND") == "1" {
			_ = os.Unsetenv("KRANZ_INTERNAL_BACKGROUND")
			return runBackgroundChild(options, selectors, startAll)
		}
		return spawnBackground(options, selectors, startAll, stdout)
	}
	signals := make(chan os.Signal, 2)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)
	child, err := launchBackground(options, selectors, startAll, io.Discard, false)
	if err != nil {
		return classifyRuntimeError(err)
	}
	childExit := make(chan error, 1)
	go func() { childExit <- child.Wait() }()
	childResult := func(err error) error {
		if exit, ok := err.(*exec.ExitError); ok {
			return requestedExitError{code: exit.ExitCode()}
		}
		return err
	}
	failedAttach := func(err error) error {
		select {
		case exitErr := <-childExit:
			return childResult(exitErr)
		case <-time.After(time.Second):
			return err
		}
	}
	record, err := resolveSession(options)
	if err != nil {
		return failedAttach(err)
	}
	client, err := kranzruntime.DialWithIdentity(record.Socket, version,
		kranzruntime.ClientIdentity{Surface: "cli", Label: "Kranz foreground"})
	if err != nil {
		return failedAttach(classifyRuntimeError(err))
	}
	defer func() { _ = client.Close() }()
	cfg := client.Config()
	if cfg == nil {
		_ = client.Shutdown()
		return errors.New("runtime returned no effective configuration")
	}
	effectiveName := cfg.RuntimeName()
	if options.Project != "" {
		effectiveName = options.Project
	}
	if _, err := fmt.Fprintf(stdout, "Kranz runtime %s is ready (%s). Press Ctrl+C to stop.\n", cfg.Project, effectiveName); err != nil {
		_ = client.Shutdown()
		return err
	}

	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	logOffsets := make(map[string]int)
	for {
		select {
		case sig := <-signals:
			return terminateForegroundWithSignal(client, record, signals, sig)
		case <-client.Done():
			select {
			case exitErr := <-childExit:
				return childResult(exitErr)
			case <-time.After(time.Second):
				return nil
			}
		case <-ticker.C:
			for _, service := range client.Services() {
				entries := client.Logs(service.Name)
				start := logOffsets[service.Name]
				if start > len(entries) {
					start = 0
				}
				for _, entry := range entries[start:] {
					line := strings.TrimRight(entry.Raw, "\r\n")
					if line == "" {
						line = strings.TrimRight(entry.Text, "\r\n")
					}
					_, _ = fmt.Fprintf(stdout, "[%s] %s\n", service.Name, line)
				}
				logOffsets[service.Name] = len(entries)
			}
			if requested, code := client.ProjectExitRequested(); requested {
				_ = client.Shutdown()
				if code != 0 {
					return requestedExitError{code: code}
				}
				return nil
			}
		}
	}
}

type backgroundReady struct {
	OK       bool   `json:"ok"`
	ID       string `json:"id,omitempty"`
	Name     string `json:"name,omitempty"`
	PID      int    `json:"pid,omitempty"`
	Error    string `json:"error,omitempty"`
	Code     string `json:"code,omitempty"`
	Hint     string `json:"hint,omitempty"`
	ExitCode int    `json:"exit_code,omitempty"`
}

type backgroundStartResult struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	PID  int    `json:"pid"`
	Mode string `json:"mode"`
}

var newBackgroundCommand = func(executable string, args ...string) *exec.Cmd { return exec.Command(executable, args...) }

func spawnBackground(options kranzcli.GlobalOptions, selectors []string, startAll bool, stdout io.Writer) error {
	_, err := launchBackground(options, selectors, startAll, stdout, true)
	return err
}

func launchBackground(options kranzcli.GlobalOptions, selectors []string, startAll bool, stdout io.Writer, release bool) (*exec.Cmd, error) {
	executable, err := os.Executable()
	if err != nil {
		return nil, err
	}
	args := []string{"-C", options.Directory}
	for _, path := range options.ConfigPaths {
		args = append(args, "-f", path)
	}
	for _, path := range options.OverridePaths {
		args = append(args, "--override", path)
	}
	if options.FollowSymlinks {
		args = append(args, "--follow-symlinks")
	}
	if options.Project != "" {
		args = append(args, "-p", options.Project)
	}
	args = append(args, "up", "-d")
	if startAll {
		args = append(args, "--start")
	}
	args = append(args, selectors...)
	command := newBackgroundCommand(executable, args...)
	if command.Env == nil {
		command.Env = os.Environ()
	}
	command.Env = append(command.Env, "KRANZ_INTERNAL_BACKGROUND=1")
	reader, afterStart, err := prepareBackgroundReadiness(command)
	if err != nil {
		return nil, err
	}
	defer func() { _ = reader.Close() }()
	command.SysProcAttr = backgroundProcessAttributes()
	devNull, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		afterStart()
		return nil, err
	}
	defer func() { _ = devNull.Close() }()
	command.Stdin, command.Stdout, command.Stderr = devNull, devNull, devNull
	err = command.Start()
	afterStart()
	if err != nil {
		return nil, err
	}
	readyResult := make(chan struct {
		ready backgroundReady
		err   error
	}, 1)
	go func() {
		var ready backgroundReady
		decodeErr := json.NewDecoder(reader).Decode(&ready)
		readyResult <- struct {
			ready backgroundReady
			err   error
		}{ready, decodeErr}
	}()
	stopWatching := watchBackgroundReadiness(command.Process, reader)
	defer stopWatching()
	select {
	case result := <-readyResult:
		if result.err != nil {
			waitErr := command.Wait()
			return nil, fmt.Errorf("background runtime exited before readiness: %w", errors.Join(result.err, waitErr))
		}
		if !result.ready.OK {
			_ = command.Wait()
			exitCode := result.ready.ExitCode
			if exitCode == 0 {
				exitCode = kranzcli.ExitInternal
			}
			code := result.ready.Code
			if code == "" {
				code = "background_start"
			}
			return nil, &kranzcli.Error{Code: code, Message: result.ready.Error, Hint: result.ready.Hint, ExitCode: exitCode}
		}
		if release {
			if err := command.Process.Release(); err != nil {
				return nil, err
			}
		}
		if options.Output == kranzcli.OutputJSON {
			return command, kranzcli.WriteJSON(stdout, backgroundStartResult{
				ID: result.ready.ID, Name: result.ready.Name, PID: result.ready.PID, Mode: "background",
			})
		}
		_, err = fmt.Fprintf(stdout, "Started %s (%s), PID %d.\n", result.ready.Name, shortID(result.ready.ID), result.ready.PID)
		return command, err
	case <-time.After(60 * time.Second):
		_ = terminateBackgroundChild(command.Process)
		waitDone := make(chan error, 1)
		go func() { waitDone <- command.Wait() }()
		select {
		case <-waitDone:
		case <-time.After(10 * time.Second):
			_ = command.Process.Kill()
			<-waitDone
		}
		return nil, &kranzcli.Error{Code: "background_timeout", Message: "background runtime did not become ready within 1m", ExitCode: kranzcli.ExitUnavailable}
	}
}

func runBackgroundChild(options kranzcli.GlobalOptions, selectors []string, startAll bool) error {
	readyFile, err := openBackgroundReadinessWriter()
	if err != nil {
		return err
	}
	defer func() { _ = readyFile.Close() }()
	sendReady := func(ready backgroundReady) error { return json.NewEncoder(readyFile).Encode(ready) }
	signals := make(chan os.Signal, 2)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)
	host, cfg, err := startRuntime(options)
	if err != nil {
		classified := kranzcli.AsError(classifyRuntimeError(err))
		_ = sendReady(backgroundReady{Error: classified.Error(), Code: classified.Code, Hint: classified.Hint, ExitCode: classified.ExitCode})
		return err
	}
	closed := false
	closeHost := func() error {
		if closed {
			return nil
		}
		closed = true
		return host.Close()
	}
	defer func() { _ = closeHost() }()
	if startAll || len(selectors) > 0 {
		if startAll {
			for _, name := range cfg.ServiceOrder {
				if !cfg.Services[name].Disabled {
					selectors = append(selectors, name)
				}
			}
		}
		for _, name := range selectors {
			if _, ok := cfg.Services[name]; !ok {
				_ = host.client.Shutdown()
				commandErr := &kranzcli.Error{Code: "service_not_found", Message: fmt.Sprintf("service %q was not found", name), ExitCode: kranzcli.ExitNotFound}
				_ = sendReady(backgroundReady{Error: commandErr.Error(), Code: commandErr.Code, ExitCode: commandErr.ExitCode})
				return commandErr
			}
		}
		startCtx, cancelStart := context.WithCancel(context.Background())
		startDone := make(chan error, 1)
		go func() { startDone <- host.client.StartServicesContext(startCtx, selectors) }()
		select {
		case err = <-startDone:
			cancelStart()
		case <-signals:
			cancelStart()
			<-startDone
			_ = host.client.Shutdown()
			return closeHost()
		}
		if err != nil {
			_ = host.client.Shutdown()
			commandErr := kranzcli.AsError(err)
			_ = sendReady(backgroundReady{Error: commandErr.Error(), Code: commandErr.Code, ExitCode: commandErr.ExitCode})
			return err
		}
		if err := host.session.UpdateOwnership(host.client.Services()); err != nil {
			_ = host.client.Shutdown()
			commandErr := kranzcli.AsError(fmt.Errorf("record runtime ownership: %w", err))
			_ = sendReady(backgroundReady{Error: commandErr.Error(), Code: commandErr.Code, ExitCode: commandErr.ExitCode})
			return err
		}
	}
	metadata := host.session.Metadata()
	select {
	case <-signals:
		_ = host.client.Shutdown()
		return closeHost()
	default:
	}
	if err := sendReady(backgroundReady{OK: true, ID: metadata.ID, Name: metadata.Name, PID: metadata.PID}); err != nil {
		_ = host.client.Shutdown()
		return err
	}
	_ = readyFile.Close()
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-host.supervisor.ShutdownRequested():
			return closeHost()
		case <-signals:
			_ = host.client.Shutdown()
			return closeHost()
		case <-ticker.C:
			if requested, code := host.client.ProjectExitRequested(); requested {
				_ = host.client.Shutdown()
				if err := closeHost(); err != nil {
					return err
				}
				if code != 0 {
					return requestedExitError{code: code}
				}
				return nil
			}
		}
	}
}

func shortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func terminateForegroundWithSignal(client *kranzruntime.Client, record kranzruntime.SessionRecord, signals chan os.Signal, sig os.Signal) error {
	if err := client.Shutdown(); err != nil {
		return err
	}
	registry, err := kranzruntime.DefaultRegistry()
	if err != nil {
		return err
	}
	if err := waitForRuntimeShutdown(registry, record, 5*time.Second); err != nil {
		return err
	}
	signal.Stop(signals)
	signal.Reset(sig)
	unixSignal, ok := sig.(syscall.Signal)
	if !ok {
		return fmt.Errorf("unsupported signal %v", sig)
	}
	if err := reraiseDefaultSignal(unixSignal); err != nil {
		return fmt.Errorf("re-raise %s with default disposition: %w", sig, err)
	}
	return fmt.Errorf("re-raising %s with default disposition did not terminate the process", sig)
}

// resolveSession finds the runtime a command applies to. An explicit -p always
// wins, including from a directory that has a Kranz project of its own, so any
// command can be aimed at another project without leaving the current one.
// Without -p the runtime is the one named by the configuration in the working
// directory, so every command agrees about "the project I am standing in"
// instead of some commands knowing it and others demanding it be spelled out.
func resolveSession(options kranzcli.GlobalOptions) (kranzruntime.SessionRecord, error) {
	reference := options.Project
	if reference == "" {
		name, err := runtimeNameFromDirectory(options)
		if err != nil {
			return kranzruntime.SessionRecord{}, err
		}
		reference = name
	}
	registry, err := kranzruntime.DefaultRegistry()
	if err != nil {
		return kranzruntime.SessionRecord{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	record, err := registry.Resolve(ctx, reference, version)
	if err != nil {
		return kranzruntime.SessionRecord{}, classifyMissingRuntime(err, options, reference)
	}
	if options.Project == "" && !sameLaunchDirectory(record.Directory, options.Directory) {
		return kranzruntime.SessionRecord{}, wrongProjectRuntime(reference)
	}
	return record, nil
}

func wrongProjectRuntime(name string) error {
	return &kranzcli.Error{Code: "runtime_conflict", Message: fmt.Sprintf("runtime %q belongs to another project directory", name),
		Hint: "Use -p to select that runtime explicitly, or choose a distinct runtime name for this project.", ExitCode: kranzcli.ExitConflict}
}

// classifyMissingRuntime turns "not found" into advice. A project that has not
// been started is the most common reason any of these commands fails, and
// naming the runtime the user never mentioned explains nothing: what they need
// is the command that would make it exist.
func classifyMissingRuntime(err error, options kranzcli.GlobalOptions, reference string) error {
	classified := classifyRuntimeError(err)
	var commandError *kranzcli.Error
	if !errors.As(classified, &commandError) || commandError.Code != "runtime_not_found" {
		return classified
	}
	if options.Project == "" {
		return &kranzcli.Error{
			Code:     "runtime_not_found",
			Message:  fmt.Sprintf("this project has no runtime running (it would be called %q)", reference),
			Hint:     "Start it with `kranz up -d`, or run `kranz ps` to see what is running.",
			ExitCode: kranzcli.ExitNotFound,
		}
	}
	return &kranzcli.Error{
		Code:     "runtime_not_found",
		Message:  commandError.Message,
		Hint:     "Run `kranz ps` to see the runtimes that are active.",
		ExitCode: kranzcli.ExitNotFound,
	}
}

// runtimeNameFromDirectory reads the runtime name the working directory
// declares. A directory with no configuration is a usage problem rather than a
// missing runtime, so it says how to aim the command instead of reporting that
// some unnamed runtime could not be found.
func runtimeNameFromDirectory(options kranzcli.GlobalOptions) (string, error) {
	directory, err := filepath.Abs(options.Directory)
	if err != nil {
		return "", fmt.Errorf("resolve project directory: %w", err)
	}
	cfg, err := config.Compose(config.LoadOptions{Directory: directory, Sources: options.ConfigPaths, Overrides: options.OverridePaths, FollowSymlinks: options.FollowSymlinks})
	if err != nil {
		return "", &kranzcli.Error{Code: "no_project", Message: "no Kranz configuration was found in this directory", Hint: "Run from a project directory, pass -f PATH, or name a runtime with -p NAME_OR_ID.", ExitCode: kranzcli.ExitUsage, Cause: err}
	}
	return cfg.RuntimeName(), nil
}

func runStatus(options kranzcli.GlobalOptions, args []string, stdout io.Writer) error {
	query, err := parseWatchQuery("status", options.Output, args, "name", "state", "health")
	if err != nil {
		return err
	}
	return runWatch(query, stdout, func() error {
		return refreshStatus(options, query, stdout)
	})
}

func refreshStatus(options kranzcli.GlobalOptions, query watchQuery, stdout io.Writer) error {
	record, err := resolveSession(options)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	client, err := kranzruntime.DialContext(ctx, record.Socket, version)
	if err != nil {
		return classifyRuntimeError(err)
	}
	defer func() { _ = client.Close() }()
	services := client.Services()
	if len(query.args) > 0 {
		// status answers questions about the same words the lifecycle commands
		// act on. Resolving them differently would make `kranz status web` and
		// `kranz restart web` disagree about what "web" means.
		names, err := resolveServiceSelectors(client.Config(), query.args)
		if err != nil {
			return err
		}
		selected := make([]*app.ServiceSnapshot, 0, len(names))
		for _, name := range names {
			service, ok := client.Service(name)
			if !ok {
				return &kranzcli.Error{Code: "service_not_found", Message: fmt.Sprintf("service %q was not found", name), ExitCode: kranzcli.ExitNotFound}
			}
			selected = append(selected, service)
		}
		services = selected
	}
	filtered := services[:0]
	for _, service := range services {
		if matchesWatchFilters(query.filters, map[string][]string{
			"name": {service.Name}, "state": {serviceStateLabel(service)}, "health": {healthLabel(service)},
		}) {
			filtered = append(filtered, service)
		}
	}
	return writeStatus(options.Output, query.formatter, record, filtered, stdout)
}

type statusService struct {
	Docker        *config.DockerState `json:"docker,omitempty"`
	Name          string              `json:"name"`
	State         string              `json:"state"`
	PID           int                 `json:"pid"`
	Ready         *bool               `json:"ready"`
	Alive         *bool               `json:"alive"`
	DetectedPorts []int               `json:"detected_ports"`
}

func writeStatus(output kranzcli.OutputFormat, formatter *rowTemplate, record kranzruntime.SessionRecord, services []*app.ServiceSnapshot, stdout io.Writer) error {
	if output == kranzcli.OutputJSON {
		safe := make([]statusService, 0, len(services))
		for _, service := range services {
			var ready, alive *bool
			if service.Health.Observed && hasReadinessProbe(service) {
				readyValue := service.Health.Ready
				ready = &readyValue
			}
			if service.Health.Observed && hasLivenessProbe(service) {
				aliveValue := service.Health.Alive
				alive = &aliveValue
			}
			safe = append(safe, statusService{Docker: service.State.Docker, Name: service.Name, State: service.State.Status.String(), PID: service.State.PID, Ready: ready, Alive: alive, DetectedPorts: emptyIntsIfNil(service.DetectedPorts)})
		}
		return kranzcli.WriteJSON(stdout, struct {
			Session  kranzruntime.SessionMetadata `json:"session"`
			Services []statusService              `json:"services"`
		}{record.SessionMetadata, safe})
	}
	if formatter != nil {
		rows := make([]map[string]any, 0, len(services))
		for _, service := range services {
			rows = append(rows, map[string]any{
				"Name": service.Name, "State": serviceStateLabel(service), "Health": healthLabel(service),
				"Uptime": serviceUptime(service), "PID": pidLabel(service.State.PID),
				"Ports": servicePortsLabel(service), "Error": service.State.ExitError,
			})
		}
		return formatter.write(stdout, map[string]any{
			"Name": "NAME", "State": "STATE", "Health": "HEALTH", "Uptime": "UPTIME",
			"PID": "PID", "Ports": "PORTS", "Error": "ERROR",
		}, rows)
	}
	w := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(w, "NAME\tSTATE\tHEALTH\tUPTIME\tPID\tPORTS")
	for _, service := range services {
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n",
			service.Name,
			serviceStateLabel(service),
			healthLabel(service),
			serviceUptime(service),
			pidLabel(service.State.PID),
			servicePortsLabel(service),
		)
	}
	if err := w.Flush(); err != nil {
		return err
	}
	// The exit code of a stopped service is the first thing anyone asks about,
	// and it does not fit a column that is empty for every healthy service.
	for _, service := range services {
		if service.State.ExitError != "" {
			_, _ = fmt.Fprintf(stdout, "\n%s: %s\n", service.Name, service.State.ExitError)
		}
	}
	return nil
}

func serviceStateLabel(service *app.ServiceSnapshot) string {
	if d := service.State.Docker; d != nil && d.Status == "restarting" {
		return d.Status
	}
	return service.State.Status.String()
}

func servicePortsLabel(service *app.ServiceSnapshot) string {
	if d := service.State.Docker; d != nil && len(d.Ports) > 0 {
		parts := make([]string, len(d.Ports))
		for i, p := range d.Ports {
			parts[i] = p.String()
		}
		return strings.Join(parts, ", ")
	}
	return joinPortsOrDash(service.DetectedPorts)
}

// healthLabel reports configured probe state in words. Internally, missing
// probes count as successful so they do not gate startup; presenting that
// assumption as an observed "ready" result would give users a false green.
func healthLabel(service *app.ServiceSnapshot) string {
	hasReadiness, hasLiveness := hasReadinessProbe(service), hasLivenessProbe(service)
	if d := service.State.Docker; d != nil {
		if d.Status == "restarting" {
			return "-"
		}
		if d.Health != "" && (d.Health != "healthy" || (!hasReadiness && !hasLiveness)) {
			return d.Health
		}
	}
	if !hasReadiness && !hasLiveness {
		return "-"
	}
	if !service.Health.Observed {
		return "checking"
	}
	if hasLiveness && !service.Health.Alive {
		return "unhealthy"
	}
	if hasReadiness {
		if service.Health.Ready {
			return "ready"
		}
		return "not ready"
	}
	return "alive"
}

func hasReadinessProbe(service *app.ServiceSnapshot) bool {
	return service.Config.HealthCheck != nil && service.Config.HealthCheck.Readiness != nil
}

func hasLivenessProbe(service *app.ServiceSnapshot) bool {
	return service.Config.HealthCheck != nil && service.Config.HealthCheck.Liveness != nil
}

// pidLabel hides the zero a detached or stopped service reports. Printing 0 as
// a process id says something untrue about a service that is running fine.
func pidLabel(pid int) string {
	if pid <= 0 {
		return "-"
	}
	return strconv.Itoa(pid)
}

func serviceUptime(service *app.ServiceSnapshot) string {
	if (service.State.Status != config.StatusRunning && service.State.Status != config.StatusUnhealthy) || service.State.StartedAt.IsZero() {
		return "-"
	}
	return shortAge(service.State.StartedAt)
}

func runLifecycle(options kranzcli.GlobalOptions, command string, args []string, stdout io.Writer) error {
	if command == "reload" {
		if len(args) != 0 {
			return &kranzcli.Error{Code: "invalid_arguments", Message: "reload does not accept selectors", ExitCode: kranzcli.ExitUsage}
		}
	} else if len(args) == 0 {
		return &kranzcli.Error{Code: "missing_selector", Message: command + " requires at least one service or tag selector", ExitCode: kranzcli.ExitUsage}
	}
	record, err := resolveSession(options)
	if err != nil {
		return err
	}
	client, err := kranzruntime.DialContext(context.Background(), record.Socket, version)
	if err != nil {
		return classifyRuntimeError(err)
	}
	defer func() { _ = client.Close() }()
	if command == "reload" {
		result, reloadErr := client.Reload(true)
		if reloadErr != nil {
			return reloadErr
		}
		return reportReload(stdout, options, record.Name, result)
	}
	request := app.PlanRequest{Operation: command, Selectors: args, IncludeDependencies: command == "start"}
	result, err := executePlanWithApproval(client, request, true)
	if err != nil {
		return err
	}
	// A command that changes something says what it changed. Silence is
	// indistinguishable from a no-op, and a selector that expands to dependents
	// changes more than the user named.
	return reportLifecycle(stdout, options, command, result.Plan.Targets)
}

var lifecyclePastTense = map[string]string{"start": "Started", "stop": "Stopped", "restart": "Restarted"}

type lifecycleCommandResult struct {
	Command  string   `json:"command"`
	Services []string `json:"services"`
}

func reportLifecycle(stdout io.Writer, options kranzcli.GlobalOptions, command string, names []string) error {
	if options.Output == kranzcli.OutputJSON {
		return kranzcli.WriteJSON(stdout, lifecycleCommandResult{Command: command, Services: emptyIfNil(names)})
	}
	_, err := fmt.Fprintf(stdout, "%s %s.\n", lifecyclePastTense[command], strings.Join(names, ", "))
	return err
}

type reloadCommandResult struct {
	Command string              `json:"command"`
	Runtime string              `json:"runtime"`
	Changed bool                `json:"changed"`
	Added   []string            `json:"added"`
	Removed []string            `json:"removed"`
	Updated []string            `json:"updated"`
	Pending []app.PendingChange `json:"pending"`
}

func reportReload(stdout io.Writer, options kranzcli.GlobalOptions, name string, result app.ReloadResult) error {
	changed := len(result.Added) + len(result.Removed) + len(result.Updated) + len(result.Pending)
	if options.Output == kranzcli.OutputJSON {
		return kranzcli.WriteJSON(stdout, reloadCommandResult{
			Command: "reload", Runtime: name, Changed: changed > 0,
			Added: emptyIfNil(result.Added), Removed: emptyIfNil(result.Removed),
			Updated: emptyIfNil(result.Updated),
			Pending: emptyPendingIfNil(result.Pending),
		})
	}
	if changed == 0 {
		_, err := fmt.Fprintf(stdout, "Reloaded %s. Nothing changed.\n", name)
		return err
	}
	if _, err := fmt.Fprintf(stdout, "Reloaded %s.\n", name); err != nil {
		return err
	}
	// Ordered explicitly: a map would print the same reload differently on
	// consecutive runs.
	for _, group := range []struct {
		label    string
		services []string
	}{
		{"added", result.Added},
		{"removed", result.Removed},
		{"updated", result.Updated},
	} {
		if len(group.services) > 0 {
			if _, err := fmt.Fprintf(stdout, "  %s: %s\n", group.label, strings.Join(group.services, ", ")); err != nil {
				return err
			}
		}
	}
	for _, pending := range result.Pending {
		if _, err := fmt.Fprintf(stdout, "  pending: %s (%s)\n", pending.Name, pending.Reason); err != nil {
			return err
		}
	}
	return nil
}

func emptyPendingIfNil(changes []app.PendingChange) []app.PendingChange {
	if changes == nil {
		return []app.PendingChange{}
	}
	return changes
}

// resolveServiceSelectors is the one meaning a selector has anywhere in the
// CLI. A name addresses that service; a name no service answers to is tried as
// a tag. Name wins deliberately: `kranz stop api` must stop the service called
// api, not everything that happens to carry api as a tag.
func resolveServiceSelectors(cfg *config.Config, selectors []string) ([]string, error) {
	names, err := app.ResolveServiceSelectors(cfg, selectors)
	if err != nil {
		return nil, classifyLogQueryError(err)
	}
	return names, nil
}

func runDown(options kranzcli.GlobalOptions, args []string, stdout io.Writer) error {
	force := false
	for _, arg := range args {
		if arg == "--force" {
			force = true
			continue
		}
		if strings.HasPrefix(arg, "-") {
			return &kranzcli.Error{Code: "unknown_option", Message: fmt.Sprintf("unknown down option %q", arg), ExitCode: kranzcli.ExitUsage}
		}
		// down is deliberately project-wide. A service name here is a
		// misdirected stop, not a malformed flag, so it is answered as one.
		return &kranzcli.Error{
			Code:     "invalid_arguments",
			Message:  "down stops the whole runtime and does not take service selectors",
			Hint:     fmt.Sprintf("Stop one service with `kranz stop %s`, or stop everything with `kranz down`.", arg),
			ExitCode: kranzcli.ExitUsage,
		}
	}
	record, err := resolveSession(options)
	if err != nil {
		return err
	}
	dialCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	client, dialErr := kranzruntime.DialContextForShutdown(dialCtx, record.Socket, version)
	cancel()
	if dialErr == nil {
		if err := client.Shutdown(); err != nil {
			return err
		}
		registry, err := kranzruntime.DefaultRegistry()
		if err != nil {
			return err
		}
		if err := waitForRuntimeShutdown(registry, record, 5*time.Second); err != nil {
			return err
		}
		return reportDown(stdout, options, record.Name, record.ID, false)
	}
	if !force {
		return classifyRuntimeError(dialErr)
	}
	registry, err := kranzruntime.DefaultRegistry()
	if err != nil {
		return err
	}
	forceCtx, forceCancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer forceCancel()
	if err := registry.ForceDown(forceCtx, record); err != nil {
		return classifyRuntimeError(err)
	}
	return reportDown(stdout, options, record.Name, record.ID, true)
}

func waitForRuntimeShutdown(registry *kranzruntime.Registry, record kranzruntime.SessionRecord, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		resolveCtx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
		_, err := registry.Resolve(resolveCtx, record.ID, version)
		cancel()
		var missing *kranzruntime.SessionNotFoundError
		if errors.As(err, &missing) {
			return nil
		}
		if time.Now().After(deadline) {
			return &kranzcli.Error{
				Code:     "runtime_shutdown_timeout",
				Message:  fmt.Sprintf("runtime %q acknowledged shutdown but remained registered", record.Name),
				Hint:     "Run `kranz ps` to inspect it. Use `kranz down --force` only if the owner no longer responds.",
				ExitCode: kranzcli.ExitUnavailable,
				Cause:    err,
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// reportDown names the runtime that stopped. A bare prompt after `down` leaves
// the user checking `ps` to find out whether anything happened, and a forced
// stop is worth distinguishing from an orderly one.
type downCommandResult struct {
	Command string `json:"command"`
	Runtime string `json:"runtime"`
	ID      string `json:"id"`
	Forced  bool   `json:"forced"`
}

func reportDown(stdout io.Writer, options kranzcli.GlobalOptions, name, id string, forced bool) error {
	if options.Output == kranzcli.OutputJSON {
		return kranzcli.WriteJSON(stdout, downCommandResult{Command: "down", Runtime: name, ID: id, Forced: forced})
	}
	if forced {
		_, err := fmt.Fprintf(stdout, "Force-stopped %s (%s). Services it owned may have survived; check with `kranz ps`.\n", name, shortID(id))
		return err
	}
	_, err := fmt.Fprintf(stdout, "Stopped %s (%s).\n", name, shortID(id))
	return err
}

func classifyRuntimeError(err error) error {
	var confirmation *app.ConfirmationRequiredError
	if errors.As(err, &confirmation) {
		plan := confirmation.Plan
		plan.ConfirmationToken = ""
		resolved := plan.Operation + " " + strings.Join(plan.Targets, ", ")
		if plan.Operation == "action" {
			resolved = "action " + plan.Action
			// What is being confirmed is one exact invocation, so the command
			// it resolved to is part of the question, not a detail to look up.
			if plan.CommandPreview != "" {
				resolved += ", command " + plan.CommandPreview
			}
		}
		return &kranzcli.Error{
			Code:     "confirmation_required",
			Message:  "operation requires explicit confirmation",
			Hint:     "Resolved plan: " + resolved + ". Review it, then repeat the same command with --confirm.",
			Details:  map[string]any{"plan": plan},
			ExitCode: kranzcli.ExitUsage,
		}
	}
	var conflict *kranzruntime.SessionConflictError
	if errors.As(err, &conflict) {
		return &kranzcli.Error{Code: "runtime_conflict", Message: conflict.Error(), Hint: "Inspect it with `kranz status`, stop it with `kranz down`, or start a second one with `kranz -p " + conflict.Name + "-2 up -d`.", ExitCode: kranzcli.ExitConflict}
	}
	var missing *kranzruntime.SessionNotFoundError
	if errors.As(err, &missing) {
		return &kranzcli.Error{Code: "runtime_not_found", Message: missing.Error(), ExitCode: kranzcli.ExitNotFound}
	}
	var ambiguous *kranzruntime.AmbiguousSessionError
	if errors.As(err, &ambiguous) {
		return &kranzcli.Error{Code: "ambiguous_runtime", Message: ambiguous.Error(), ExitCode: kranzcli.ExitConflict}
	}
	var mismatch *kranzruntime.VersionMismatchError
	if errors.As(err, &mismatch) {
		return &kranzcli.Error{Code: "protocol_mismatch", Message: strings.TrimPrefix(mismatch.Error(), "Kranz: "), Hint: "Stop the session with the Kranz version that started it.", ExitCode: kranzcli.ExitUnavailable}
	}
	var refused *kranzruntime.ForceDownError
	if errors.As(err, &refused) {
		return &kranzcli.Error{Code: "force_down_refused", Message: refused.Error(), ExitCode: kranzcli.ExitUnavailable}
	}
	var networkError net.Error
	if errors.As(err, &networkError) {
		return &kranzcli.Error{Code: "runtime_unavailable", Message: "runtime is unavailable", ExitCode: kranzcli.ExitUnavailable, Cause: err}
	}
	return err
}
