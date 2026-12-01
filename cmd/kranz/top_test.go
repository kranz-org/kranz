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
