package main

import (
	"strings"
	"testing"
	"time"

	"github.com/kranz-org/kranz/internal/resource"
)

func TestTopSupervisorSelection(t *testing.T) {
	query, err := parseTop([]string{"--supervisor", "--window", "2m"})
	if err != nil || !query.options.Supervisor || !query.options.Detail || query.options.Service != "" || query.options.Window != 2*time.Minute {
		t.Fatalf("supervisor options = %+v, %v", query.options, err)
	}
	for _, args := range [][]string{
		{"--supervisor", "Supervisor"},
		{"--supervisor", "--all"},
		{"--supervisor", "--group", "runtime"},
		{"--supervisor=true"},
	} {
		if _, err := parseTop(args); err == nil {
			t.Errorf("accepted conflicting or invalid top arguments %v", args)
		}
	}
	service, err := parseTop([]string{"Supervisor"})
	if err != nil || service.options.Supervisor || !service.options.Detail || service.options.Service != "Supervisor" {
		t.Fatalf("service options = %+v, %v", service.options, err)
	}

	var output strings.Builder
	snapshot := resource.Snapshot{Supervisor: &resource.Row{
		Runtime: "sample-runtime", Kind: "supervisor", Processes: []resource.Process{{PID: 6100}},
	}}
	if err := writeTop(&output, snapshot, query); err != nil {
		t.Fatal(err)
	}
	for _, content := range []string{"Current processes for sample-runtime / Supervisor", "6100"} {
		if !strings.Contains(output.String(), content) {
			t.Fatalf("top supervisor output is missing %q", content)
		}
	}
}

func TestTopHostBreakdown(t *testing.T) {
	var output strings.Builder
	snap := resource.Snapshot{Hosts: []resource.HostUsage{
		{Name: "local", Platform: "darwin/arm64", CPUs: 8, Memory: 8 << 30, System: &resource.SystemUsage{CPUPercent: new(32.0), MemoryPercent: new(50.0)}, CPUPercent: new(12.5), UsedMemory: new(uint64(1 << 30)), MemoryPercent: new(12.5)},
		{Name: "docker/lab", Partial: true},
	}}
	if err := writeTop(&output, snap, topQuery{}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"macOS ARM64", "8 CPUs", "8 GiB RAM", "System          CPU 32.0%  RAM 50.0%", "This project    CPU 12.5%  RAM 12.5% (1024.0 MiB)", "lab (Docker)", "System          unavailable", "~ This project"} {
		if !strings.Contains(output.String(), want) {
			t.Fatalf("missing %q in %s", want, output.String())
		}
	}
}
