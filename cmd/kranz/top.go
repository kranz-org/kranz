package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/charmbracelet/x/term"
	kranzcli "github.com/kranz-org/kranz/internal/cli"
	"github.com/kranz-org/kranz/internal/resource"
	kranzruntime "github.com/kranz-org/kranz/internal/runtime"
)

type topQuery struct {
	options resource.Options
	refresh time.Duration
	live    bool
}

func parseTop(args []string) (topQuery, error) {
	query := topQuery{refresh: time.Second}
	var once bool
	for i := 0; i < len(args); i++ {
		arg, value, hasValue := strings.Cut(args[i], "=")
		switch arg {
		case "--all", "--live", "--once", "--supervisor":
			if hasValue {
				return query, fmt.Errorf("%s does not take a value", arg)
			}
			switch arg {
			case "--all":
				query.options.All = true
			case "--live":
				query.live = true
			case "--once":
				once = true
			case "--supervisor":
				query.options.Supervisor = true
				query.options.Detail = true
			}
			continue
		case "--group", "--refresh", "--window", "--sort", "--order":
			if !hasValue {
				if i+1 >= len(args) || strings.HasPrefix(args[i+1], "-") {
					return query, fmt.Errorf("%s requires a value", arg)
				}
				i++
				value = args[i]
			}
			if strings.TrimSpace(value) == "" {
				return query, fmt.Errorf("%s requires a value", arg)
			}
		default:
			if strings.HasPrefix(arg, "-") {
				return query, fmt.Errorf("unknown top option %q", arg)
			}
			if query.options.Service != "" {
				return query, errors.New("top accepts one service selector")
			}
			query.options.Service = args[i]
			query.options.Detail = true
			continue
		}
		switch arg {
		case "--group":
			query.options.Group = value
		case "--refresh":
			switch value {
			case "1s", "2s", "5s", "10s":
				query.refresh, _ = time.ParseDuration(value)
			default:
				return query, errors.New("--refresh must be 1s, 2s, 5s, or 10s")
			}
		case "--window":
			window, err := resource.ParseWindow(value)
			if err != nil {
				return query, err
			}
			query.options.Window = window
		case "--sort":
			query.options.Sort = value
		case "--order":
			query.options.Order = value
		}
	}
	if once && query.live {
		return query, errors.New("--once and --live cannot be used together")
	}
	_, err := query.options.Normalize()
	return query, err
}

func topUsageError(err error) error {
	return &kranzcli.Error{Code: "invalid_arguments", Message: err.Error(),
		Hint: "Run `kranz top --help` for supported options.", ExitCode: kranzcli.ExitUsage}
}

func runTop(globals kranzcli.GlobalOptions, args []string, stdout io.Writer) error {
	query, err := parseTop(args)
	if err != nil {
		return topUsageError(err)
	}
	if query.options.All && globals.Project != "" {
		return topUsageError(errors.New("--all and -p cannot be used together"))
	}
	if globals.Output == kranzcli.OutputJSON && query.live {
		return topUsageError(errors.New("--live requires text output; omit --live for a JSON snapshot"))
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var ticks <-chan time.Time
	if query.live {
		ticker := time.NewTicker(query.refresh)
		defer ticker.Stop()
		ticks = ticker.C
	}
	file, isFile := stdout.(*os.File)
	terminal := isFile && os.Getenv("TERM") != "dumb" && term.IsTerminal(file.Fd())
	for first := true; ; first = false {
		options := query.options
		options.AsOf = time.Now()
		snapshot, err := readTop(ctx, globals, options)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			var selector *resource.SelectorError
			if errors.As(err, &selector) {
				exit := kranzcli.ExitNotFound
				if selector.Code == "selector_ambiguous" {
					exit = kranzcli.ExitConflict
				}
				return &kranzcli.Error{Code: selector.Code, Message: selector.Message, ExitCode: exit}
			}
			return classifyRuntimeError(err)
		}
		if globals.Output == kranzcli.OutputJSON {
			return kranzcli.WriteJSON(stdout, snapshot)
		}
		var frame strings.Builder
		if query.live && terminal {
			frame.WriteString("\x1b[H\x1b[2J")
		} else if !first {
			frame.WriteByte('\n')
		}
		if err := writeTop(&frame, snapshot, query); err != nil {
			return err
		}
		if _, err := io.WriteString(stdout, frame.String()); err != nil {
			return err
		}
		if !query.live {
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticks:
		}
	}
}

func readTop(ctx context.Context, globals kranzcli.GlobalOptions, options resource.Options) (resource.Snapshot, error) {
	if options.All {
		return kranzruntime.QueryResources(ctx, nil, nil, options)
	}
	record, err := resolveSession(globals)
	if err != nil {
		return resource.Snapshot{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	options, err = options.Normalize()
	if err != nil {
		return resource.Snapshot{}, err
	}
	source := resource.Source{Runtime: record.Name, State: "unreachable", Reason: "runtime did not answer"}
	client, err := kranzruntime.DialContext(ctx, record.Socket, version)
	if err != nil {
		var mismatch *kranzruntime.VersionMismatchError
		if errors.As(err, &mismatch) {
			source.State, source.Reason = "incompatible", "runtime protocol does not support resource usage"
		}
		return resource.Combine(options, []resource.Snapshot{{Sources: []resource.Source{source}}}), nil
	}
	defer func() { _ = client.Close() }()
	result, err := kranzruntime.ReadResources(ctx, client, record.Name, options)
	if err != nil {
		return resource.Snapshot{}, err
	}
	return resource.Combine(options, []resource.Snapshot{result}), nil
}

func writeTop(w io.Writer, snapshot resource.Snapshot, query topQuery) error {
	historical := !snapshot.WindowStart.Equal(snapshot.WindowEnd)
	window := "now"
	if historical {
		window = snapshot.WindowEnd.Sub(snapshot.WindowStart).String() + " | " +
			snapshot.WindowStart.Format(time.RFC3339) + " to " + snapshot.WindowEnd.Format(time.RFC3339)
	}
	scope := "Current runtime"
	if query.options.All {
		scope = "All runtimes"
	} else if len(snapshot.Sources) == 1 {
		scope = snapshot.Sources[0].Runtime
	}
	heading := fmt.Sprintf("%s | %s | %s | %s %s", scope, snapshot.Group, window, snapshot.Sort, snapshot.Order)
	if query.live {
		heading += " | every " + query.refresh.String()
	}
	if _, err := fmt.Fprintln(w, heading); err != nil {
		return err
	}
	if len(snapshot.Hosts) > 0 {
		_, _ = fmt.Fprintln(w, "Environments")
		for _, host := range snapshot.Hosts {
			label := host.Environment()
			if query.options.All {
				label = host.Runtime + " / " + label
			}
			if cap := host.Capacity(); cap != "" {
				label += "  " + cap
			}
			if _, err := fmt.Fprintln(w, label); err != nil {
				return err
			}
			if err := writeHostUsage(w, host); err != nil {
				return err
			}
		}
	}
	rows := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	if historical {
		_, _ = fmt.Fprintln(rows, "RUNTIME\tSERVICE\tSTATE\tAVG CPU\tPEAK CPU (AT)\tAVG RSS\tPEAK RSS (AT)\tCOVERAGE CPU/RSS\tSAMPLE AGE")
	} else {
		_, _ = fmt.Fprintln(rows, "RUNTIME\tSERVICE\tSTATE\tCPU\tRSS\tPROCESSES\tSAMPLE AGE CPU/RSS")
	}
	displayRows := snapshot.Rows
	if snapshot.Supervisor != nil {
		displayRows = append(displayRows, *snapshot.Supervisor)
	}
	for _, row := range displayRows {
		name := row.Service
		switch row.Kind {
		case "supervisor":
			name = "Supervisor"
		case "runtime_total":
			name = "Total"
		}
		if row.Host != "" || row.Execution != "" {
			name += " [" + snapshot.Environment(row) + "]"
		}
		state := topState(row.State, row.Reason, row.Partial)
		if historical {
			_, _ = fmt.Fprintf(rows, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s / %s\t%s\n", row.Runtime, name, state,
				topNumber(row.AverageCPU, 1, "%"), topPeak(topNumber(row.PeakCPU, 1, "%"), row.PeakCPUAt),
				topNumber(row.AverageRSS, 1<<20, " MiB"), topPeak(topRSS(row.PeakRSS), row.PeakRSSAt),
				(time.Duration(row.CPUCoveredMS) * time.Millisecond).String(), (time.Duration(row.RSSCoveredMS) * time.Millisecond).String(),
				topAge(snapshot.AsOf, row.LastSampleAt))
		} else {
			processes := "-"
			if row.ProcessCount != nil {
				processes = fmt.Sprint(*row.ProcessCount)
			}
			_, _ = fmt.Fprintf(rows, "%s\t%s\t%s\t%s\t%s\t%s\t%s / %s\n", row.Runtime, name, state,
				topNumber(row.CPU, 1, "%"), topRSS(row.RSS), processes,
				topAge(snapshot.AsOf, row.CPUAt), topAge(snapshot.AsOf, row.RSSAt))
		}
	}
	if err := rows.Flush(); err != nil {
		return err
	}
	for _, source := range snapshot.Sources {
		history := ""
		if source.HistoryState == "degraded" {
			history = " | history degraded"
		}
		if _, err := fmt.Fprintf(w, "%s | %s | sample age %s%s\n", source.Runtime,
			topState(source.State, source.Reason, false), topAge(snapshot.AsOf, source.LastSampleAt), history); err != nil {
			return err
		}
	}
	if len(displayRows) > 0 {
		note := "RSS is summed across processes and can count shared pages more than once."
		for _, host := range snapshot.Hosts {
			if host.Name != "local" && host.Name != "ssh" {
				note += " Docker rows show working set and PID counts including threads."
				break
			}
		}
		if len(snapshot.Hosts) > 0 {
			note += " Service CPU uses 100% per core."
		}
		if _, err := fmt.Fprintln(w, note); err != nil {
			return err
		}
	}
	if query.options.Detail {
		return writeTopProcesses(w, displayRows, historical)
	}
	return nil
}

func writeHostUsage(w io.Writer, h resource.HostUsage) error {
	printLoad := func(label string, cpu, ram *float64, used *uint64) error {
		memory := topNumber(ram, 1, "%")
		if used != nil {
			memory += " (" + topRSS(used) + ")"
		}
		_, err := fmt.Fprintf(w, "  %-16sCPU %s  RAM %s\n", label, topNumber(cpu, 1, "%"), memory)
		return err
	}
	if u := h.System; u != nil {
		if err := printLoad("System", u.CPUPercent, u.MemoryPercent, u.UsedMemory); err != nil {
			return err
		}
	} else if _, err := fmt.Fprintln(w, "  System          unavailable"); err != nil {
		return err
	}
	label := "This project"
	if h.Partial {
		label = "~ This project"
	}
	return printLoad(label, h.CPUPercent, h.MemoryPercent, h.UsedMemory)
}

func writeTopProcesses(w io.Writer, rows []resource.Row, historical bool) error {
	table := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	for _, row := range rows {
		name := row.Service
		switch row.Kind {
		case "supervisor":
			name = "Supervisor"
		case "service":
		default:
			continue
		}
		if row.Host != "" {
			continue
		}
		_, _ = fmt.Fprintf(table, "\nCurrent processes for %s / %s\n", row.Runtime, name)
		if historical && row.ActiveMS != nil {
			_, _ = fmt.Fprintf(table, "Active in window %s\n", (time.Duration(*row.ActiveMS) * time.Millisecond).String())
		}
		if len(row.Processes) == 0 {
			_, _ = fmt.Fprintln(table, "No measured processes.")
			continue
		}
		_, _ = fmt.Fprintln(table, "PID\tCPU\tRSS")
		for _, process := range row.Processes {
			_, _ = fmt.Fprintf(table, "%d\t%s\t%s\n", process.PID, topNumber(process.CPU, 1, "%"), topRSS(process.RSS))
		}
	}
	return table.Flush()
}

func topState(state, reason string, partial bool) string {
	if state == "unsupported" {
		state = "Metrics unavailable"
	}
	if reason != "" {
		state += " (" + reason + ")"
	}
	if partial && state != "partial" {
		state += " [partial]"
	}
	return state
}

func topNumber(value *float64, divisor float64, unit string) string {
	if value == nil {
		return "-"
	}
	return fmt.Sprintf("%.1f%s", *value/divisor, unit)
}

func topRSS(value *uint64) string {
	if value == nil {
		return "-"
	}
	rss := float64(*value)
	return topNumber(&rss, 1<<20, " MiB")
}

func topPeak(value string, at *time.Time) string {
	if at == nil {
		return value
	}
	return value + " (" + at.Format(time.TimeOnly) + ")"
}

func topAge(asOf time.Time, at *time.Time) string {
	if at == nil {
		return "-"
	}
	return max(0, asOf.Sub(*at)).Truncate(time.Second).String()
}
