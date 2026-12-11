//go:build unix

package logcommand

import (
	"os"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestCancelStopsThePipelineChildren(t *testing.T) {
	p := Start(Options{Command: `sleep 60 & child=$!; printf '%s\n' "$child"; wait`, Environment: os.Environ()})
	defer p.Cancel()
	deadline := time.After(2 * time.Second)
	for len(p.Snapshot().Lines) == 0 {
		select {
		case <-p.Changed:
		case <-deadline:
			t.Fatal("child did not start")
		}
	}
	pid, err := strconv.Atoi(p.Snapshot().Lines[0])
	if err != nil {
		t.Fatal("child did not report its process identity")
	}
	p.Cancel()
	select {
	case <-p.Done:
	case <-time.After(2 * time.Second):
		t.Fatal("pipeline cancellation blocked")
	}
	// A killed child may briefly remain a zombie until its parent is reaped.
	for range 50 {
		if syscall.Kill(pid, 0) != nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("pipeline child survived cancellation")
}

func TestPipelineSupportsExpansionFilteringAndEOFBuffers(t *testing.T) {
	got := completed(t, `sort | awk '!/skip/ { print toupper($0); print "detail" }'`, "zebra\nskip\napple\n")
	if got.Err != nil || strings.Join(got.Lines, "|") != "APPLE|detail|ZEBRA|detail" || !got.Finished {
		t.Fatalf("unexpected pipeline output: %#v", got)
	}
}
