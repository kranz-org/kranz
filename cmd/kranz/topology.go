package main

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/kranz-org/kranz/internal/app"
	kranzcli "github.com/kranz-org/kranz/internal/cli"
)

func runTopology(options kranzcli.GlobalOptions, args []string, stdout io.Writer) error {
	if len(args) != 0 {
		return &kranzcli.Error{
			Code:     "invalid_arguments",
			Message:  "topology accepts no arguments",
			Hint:     "Run `kranz topology` or `kranz topology --output json`.",
			ExitCode: kranzcli.ExitUsage,
		}
	}
	cfg, _, err := loadProject(options)
	if err != nil {
		return err
	}

	var topo app.Topology
	if live := runtimeSnapshots(options); len(live) > 0 {
		ordered := make([]*app.ServiceSnapshot, 0, len(cfg.Services))
		for _, name := range cfg.ServiceNames() {
			if snap, ok := live[name]; ok {
				ordered = append(ordered, snap)
			} else {
				ordered = append(ordered, &app.ServiceSnapshot{Name: name, Config: cfg.Services[name]})
			}
		}
		topo = app.BuildTopologyFromSnapshots(ordered)
	} else {
		topo = app.BuildTopologyFromConfig(cfg)
	}

	if options.Output == kranzcli.OutputJSON {
		return kranzcli.WriteJSON(stdout, topo)
	}

	if len(topo.Environments) == 0 {
		_, _ = fmt.Fprintln(stdout, "No services configured.")
		return nil
	}

	for i, env := range topo.Environments {
		if i > 0 {
			_, _ = fmt.Fprintln(stdout)
		}
		header := env.Label
		if env.Subtitle != "" {
			header += "  " + env.Subtitle
		}
		_, _ = fmt.Fprintln(stdout, header)

		for _, stack := range env.Stacks {
			line := fmt.Sprintf("  %s", stack.Name)
			if stack.Status != "" {
				line += fmt.Sprintf("  %s %d/%d", stack.Status, stack.Running, stack.Total)
			} else {
				line += fmt.Sprintf("  %d services", stack.Total)
			}
			_, _ = fmt.Fprintln(stdout, line)
			for _, member := range stack.Members {
				name := member.ShortName
				if name == "" {
					name = member.Name
				}
				mLine := "    " + name
				if member.Status != "" {
					mLine += "  " + member.Status
				}
				if len(member.Ports) > 0 {
					mLine += "  " + formatTopologyPorts(member.Ports)
				}
				_, _ = fmt.Fprintln(stdout, mLine)
				for _, link := range member.CrossEnvLinks {
					_, _ = fmt.Fprintf(stdout, "      -> %s  %s\n", link.Target, link.Environment)
				}
			}
		}

		for _, svc := range env.Services {
			line := "  " + svc.Name
			if svc.StackServices > 0 {
				line += fmt.Sprintf("  stack (%d services)", svc.StackServices)
			}
			if svc.Status != "" {
				line += "  " + svc.Status
			}
			if len(svc.Forwards) > 0 {
				line += "  " + strings.Join(svc.Forwards, " ")
			} else if len(svc.Ports) > 0 {
				line += "  " + formatTopologyPorts(svc.Ports)
			}
			_, _ = fmt.Fprintln(stdout, line)
			for _, link := range svc.CrossEnvLinks {
				target := link.Environment + " / " + link.Target
				if len(link.Members) > 0 {
					target += " (" + strings.Join(link.Members, ", ") + ")"
				}
				_, _ = fmt.Fprintf(stdout, "    -> %s\n", target)
			}
		}
	}
	return nil
}

func formatTopologyPorts(ports []int) string {
	parts := make([]string, 0, len(ports))
	for _, p := range ports {
		parts = append(parts, ":"+strconv.Itoa(p))
	}
	return strings.Join(parts, " ")
}
