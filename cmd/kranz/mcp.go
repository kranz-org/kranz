package main

import (
	"context"
	"errors"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"github.com/kranz-org/kranz/internal/app"
	kranzcli "github.com/kranz-org/kranz/internal/cli"
	kranzmcp "github.com/kranz-org/kranz/internal/mcp"
	kranzruntime "github.com/kranz-org/kranz/internal/runtime"
)

var mcpStdin io.Reader = os.Stdin

// runMCP starts the stdio adapter. It needs no project: a Kranz configuration
// in the working directory becomes the default address for calls that name no
// runtime, and its absence is not an error.
func runMCP(options kranzcli.GlobalOptions, stdout, stderr io.Writer) error {
	if options.Output != kranzcli.OutputText {
		return errors.New("--output is not valid for MCP stdio; stdout is reserved for JSON-RPC framing")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return runMCPContext(ctx, options, mcpStdin, stdout, stderr)
}

func runMCPContext(ctx context.Context, options kranzcli.GlobalOptions, stdin io.Reader, stdout, stderr io.Writer) error {
	// runMCPContext serves MCP over stdio without owning anything. The
	// process writes no registry entry and supervises no project: it is a client
	// of runtimes, and which runtime answers is decided per call.
	resolver, err := newMCPResolver(options)
	if err != nil {
		return err
	}
	defer func() { _ = resolver.Close() }()
	server := kranzmcp.NewServer(resolver, version, stdin, stdout, stderr)
	serveErr := server.Serve(ctx)
	if errors.Is(serveErr, context.Canceled) {
		serveErr = nil
	}
	return serveErr
}

// newMCPResolver builds the addressing rules for this process: the -C/-p pin
// when there is one, the working directory as a lookup when there is not, and
// a launcher that starts detached runtimes rather than hosting them.
func newMCPResolver(options kranzcli.GlobalOptions) (*kranzmcp.Resolver, error) {
	registry, err := kranzruntime.DefaultRegistry()
	if err != nil {
		return nil, err
	}
	pin := options.Project
	if len(options.ConfigPaths) > 0 || len(options.OverridePaths) > 0 {
		name, nameErr := runtimeNameFromDirectory(options)
		if nameErr != nil {
			return nil, nameErr
		}
		if pin == "" {
			pin = name
		}
	} else if pin == "" && options.DirectoryExplicit {
		// -C names a project explicitly, so it pins even though the reference
		// has to be discovered from that directory's configuration. A -C that
		// holds no configuration is not an error: starting outside a project
		// is the normal case, and the server simply stays unbound.
		if name, nameErr := runtimeNameFromDirectory(options); nameErr == nil {
			pin = name
		}
	}
	directory := options.Directory
	if absolute, absErr := filepath.Abs(directory); absErr == nil {
		directory = absolute
	}
	pinDirectory := ""
	if pin != "" && options.Project == "" && optionsPinDirectory(options) {
		pinDirectory = directory
	}
	return kranzmcp.NewResolver(kranzmcp.ResolverOptions{
		Version:          version,
		Registry:         registry,
		Pin:              pin,
		PinDirectory:     pinDirectory,
		ProjectDirectory: directory,
		Directory: func() (string, error) {
			return runtimeNameFromDirectory(options)
		},
		Dial: func(ctx context.Context, record kranzruntime.SessionRecord) (app.API, func() error, error) {
			client, dialErr := kranzruntime.DialContextWithIdentity(ctx, record.Socket, version,
				kranzruntime.ClientIdentity{Surface: "mcp", Label: mcpClientLabel()})
			if dialErr != nil {
				return nil, nil, dialErr
			}
			return client, client.Close, nil
		},
		Launch: func(ctx context.Context, directory string) (kranzruntime.SessionRecord, bool, error) {
			return launchDetachedRuntime(ctx, options, directory)
		},
	}), nil
}

// optionsPinDirectory reports whether -C, -f, or --override was given explicitly. Without
// either, the working directory is a default rather than a statement about
// which project this server speaks for, and it must not pin.
func optionsPinDirectory(options kranzcli.GlobalOptions) bool {
	return options.DirectoryExplicit || len(options.ConfigPaths) > 0 || len(options.OverridePaths) > 0
}

// mcpClientLabel names this process in `kranz clients`. The launcher that
// spawned it is the useful identity, and it is the one thing the MCP process
// knows about its caller before any call arrives.
func mcpClientLabel() string {
	if client := os.Getenv("KRANZ_MCP_CLIENT"); client != "" {
		return "MCP: " + client
	}
	return "Kranz MCP"
}

// launchDetachedRuntime starts a runtime the same way `kranz up -d`
// does, in its own process. The MCP process must not host a supervisor: it
// serves many projects, a hosted runtime would tie it to one directory, and an
// agent disconnecting would take the project down with it. The bool distinguishes
// a process spawned here from an already-running runtime returned by discovery.
func launchDetachedRuntime(ctx context.Context, options kranzcli.GlobalOptions, directory string) (kranzruntime.SessionRecord, bool, error) {
	registry, err := kranzruntime.DefaultRegistry()
	if err != nil {
		return kranzruntime.SessionRecord{}, false, err
	}
	target := launchOptionsForDirectory(options, directory)
	name := target.Project
	if name == "" {
		name, err = runtimeNameFromDirectory(target)
		if err != nil {
			return kranzruntime.SessionRecord{}, false, err
		}
	}
	if record, resolveErr := registry.Resolve(ctx, name, version); resolveErr == nil && record.State == kranzruntime.SessionRunning {
		if !sameLaunchDirectory(record.Directory, directory) {
			return kranzruntime.SessionRecord{}, false, &kranzruntime.SessionConflictError{Name: name}
		}
		return record, false, nil
	}
	if err := spawnBackground(target, nil, false, io.Discard); err != nil {
		return kranzruntime.SessionRecord{}, false, err
	}
	record, err := registry.Resolve(ctx, name, version)
	if err == nil && !sameLaunchDirectory(record.Directory, directory) {
		return kranzruntime.SessionRecord{}, false, &kranzruntime.SessionConflictError{Name: name}
	}
	return record, err == nil, err
}

func launchOptionsForDirectory(options kranzcli.GlobalOptions, directory string) kranzcli.GlobalOptions {
	target := options
	target.Directory = directory
	if !sameLaunchDirectory(options.Directory, directory) {
		target.ConfigPaths = nil
		target.OverridePaths = nil
		target.Project = ""
	}
	return target
}

func sameLaunchDirectory(left, right string) bool {
	leftAbs, leftErr := filepath.Abs(left)
	rightAbs, rightErr := filepath.Abs(right)
	if leftErr != nil || rightErr != nil {
		return false
	}
	if resolved, err := filepath.EvalSymlinks(leftAbs); err == nil {
		leftAbs = resolved
	}
	if resolved, err := filepath.EvalSymlinks(rightAbs); err == nil {
		rightAbs = resolved
	}
	return sameCanonicalDirectory(leftAbs, rightAbs)
}

func sameCanonicalDirectory(left, right string) bool {
	if left == right {
		return true
	}
	if runtime.GOOS != "windows" || !strings.EqualFold(left, right) {
		return false
	}
	a, aErr := os.Stat(left)
	b, bErr := os.Stat(right)
	return aErr != nil || bErr != nil || os.SameFile(a, b)
}
