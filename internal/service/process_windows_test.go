package service

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kranz-org/kranz/internal/processid"
	"github.com/kranz-org/kranz/internal/testutil"
)

func TestWindowsStopTerminatesJobDescendants(t *testing.T) {
	pm := NewProcessManager(16)
	pid, err := pm.StartArgv(t.Context(), testutil.Argv(t, "tree"), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pm.Stop() })
	var child int
	waitForCondition(t, func() bool {
		text := strings.TrimSpace(strings.Join(pm.Stdout().Lines(), ""))
		child, _ = strconv.Atoi(text)
		return child > 0
	}, "the job child PID")
	if _, _, err := processid.Identity(child); err != nil {
		t.Fatalf("child should be running: %v", err)
	}
	if err := pm.StopWithOptions(StopOptions{Timeout: 100 * time.Millisecond}); err != nil {
		t.Fatal(err)
	}
	for _, stopped := range []int{pid, child} {
		waitForCondition(t, func() bool {
			_, _, err := processid.Identity(stopped)
			return errors.Is(err, os.ErrNotExist)
		}, "the job process to terminate")
	}
}
