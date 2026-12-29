//go:build !windows

package dockerengine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/kranz-org/kranz/internal/config"
)

func TestSSHLogStreamsAndControlRunConcurrently(t *testing.T) {
	dir := t.TempDir()
	// A local stand-in for ssh + dial-stdio. Each process handles one HTTP
	// request. Keep all log streams open until the client closes its pipe.
	script := `#!/bin/sh
case "$*" in
 *"docker system dial-stdio"*) ;;
 *) exit 2 ;;
esac
read -r method url protocol
cr=$(printf '\r')
while IFS= read -r header && [ "$header" != "$cr" ]; do :; done
case "$url" in
 /containers/*/logs*)
    case "$*" in *-logs-*) ;; *) exit 3 ;; esac
    printf 'HTTP/1.1 200 OK\r\nConnection: close\r\n\r\n'
    printf '2026-01-02T03:04:05Z %s\n' "$url"
    read -r until_closed
    ;;
 /_ping*)
    case "$*" in *-logs-*) exit 4 ;; esac
    printf 'HTTP/1.1 200 OK\r\nContent-Length: 2\r\nConnection: close\r\n\r\nOK'
    ;;
 *) exit 5 ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "ssh"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	client := NewClient(Target{SSH: &config.SSHConnectionConfig{Host: "lab.example"}})
	defer client.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	var wg sync.WaitGroup
	defer func() { cancel(); wg.Wait() }()
	const streams = 13
	ready := make(chan string, streams)
	for i := range streams {
		wg.Go(func() {
			err := client.FollowLogsWithOptions(ctx, fmt.Sprintf("worker%d", i), LogOptions{Tail: 50, Timestamps: true}, func(_ string, line string) { ready <- line })
			if ctx.Err() == nil {
				t.Errorf("stream exited early: %v", err)
			}
		})
	}
	lines := make(map[string]bool)
	for range streams {
		select {
		case line := <-ready:
			lines[line] = true
		case <-ctx.Done():
			t.Fatalf("only %d streams delivered data", len(lines))
		}
	}
	if len(lines) != streams {
		t.Fatalf("got %d distinct streams", len(lines))
	}
	if err := client.Ping(ctx); err != nil {
		t.Fatalf("control request failed: %v", err)
	}
}
