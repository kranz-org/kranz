package resource

import "testing"

func TestHostUsageEnvironments(t *testing.T) {
	cases := []struct {
		host HostUsage
		want string
	}{
		{HostUsage{Name: "local"}, "Local processes"},
		{HostUsage{Name: "local", Engine: "wsl"}, "Local processes (WSL)"},
		{HostUsage{Name: "local", Engine: "container"}, "Local processes (Container)"},
		{HostUsage{Name: "docker", Engine: "podman", Transport: "local"}, "Local Podman"},
		{HostUsage{Name: "docker/pm", Engine: "podman", Transport: "ssh"}, "pm (Podman via SSH)"},
		{HostUsage{Name: "docker", Engine: "orbstack", Transport: "local"}, "Local OrbStack"},
		{HostUsage{Name: "docker", Engine: "colima", Transport: "local"}, "Local Colima"},
		{HostUsage{Name: "docker", Engine: "lima", Transport: "local"}, "Local Lima"},
		{HostUsage{Name: "docker", Engine: "rancher-desktop", Transport: "local"}, "Local Rancher Desktop"},
		{HostUsage{Name: "docker/wsl", Engine: "docker", Transport: "wsl"}, "wsl (Docker in WSL)"},
		{HostUsage{Name: "docker/lab", Engine: "docker", Transport: "ssh-wsl"}, "lab (Docker via SSH/WSL)"},
	}
	for _, tc := range cases {
		if got := tc.host.Environment(); got != tc.want {
			t.Errorf("HostUsage%+v.Environment() = %q, want %q", tc.host, got, tc.want)
		}
	}

	snap := Snapshot{}
	if got := snap.Environment(Row{Execution: "wsl"}); got != "WSL command" {
		t.Errorf("wsl execution = %q, want WSL command", got)
	}
	if got := snap.Environment(Row{Execution: "docker-exec"}); got != "Container exec" {
		t.Errorf("docker-exec execution = %q, want Container exec", got)
	}
}
