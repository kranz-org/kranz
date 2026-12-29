package service

import (
	"testing"

	"github.com/kranz-org/kranz/internal/config"
)

func TestResourceExecution(t *testing.T) {
	for _, tc := range []struct {
		service config.Service
		want    string
	}{
		{config.Service{Command: "ssh lab date"}, "ssh"},
		{config.Service{Command: "echo ssh lab"}, ""},
		{config.Service{Lifecycle: config.LifecycleConfig{Start: &config.Action{Command: "exec ssh lab date"}}}, "ssh"},
		{config.Service{Command: "ssh lab", ForwardRuntime: &config.ForwardRuntimeSpec{}}, "ssh-forward"},
	} {
		if got := serviceExecution(tc.service); got != tc.want {
			t.Fatalf("got %q, want %q", got, tc.want)
		}
	}
}
