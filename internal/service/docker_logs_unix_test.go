//go:build !windows

package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/kranz-org/kranz/internal/config"
	"github.com/kranz-org/kranz/internal/dockerengine"
)

func TestDockerLogFailureFallsBackToContainerCLI(t *testing.T) {
	dir := t.TempDir()
	cmd := `#!/bin/sh
[ "$*" = "logs --follow --timestamps --tail 50 worker" ] || exit 1
echo '2026-01-02T03:04:05.123456789Z fallback' >&2
`
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(cmd), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	m := NewManager(&config.Config{})
	defer m.stopBackground()
	svc := NewService("shop/worker", config.Service{ComposeRuntime: &config.ComposeRuntimeSpec{StackName: "shop"}}, 100)
	svc.SetStatus(config.StatusRunning)
	fake := &fakeComposeEngine{follow: func(context.Context, string, dockerengine.LogOptions, func(string, string)) error {
		return errors.New("logs unavailable")
	}}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		m.followContainerLogs(ctx, fake, dockerLogTarget{svc: svc, id: "worker"}, 50)
	}()
	defer func() { cancel(); <-done }()
	waitForCondition(t, func() bool { return slices.Contains(svc.LogLines(), "fallback") }, "docker logs CLI fallback")
	if entry := svc.LogEntries()[0]; entry.Source != "stderr" || entry.Timestamp.Nanosecond() != 123456789 {
		t.Errorf("lost log metadata: %+v", entry)
	}
}
