//go:build darwin || linux || windows

package runtime

import (
	"os"
	"testing"
)

func TestResourceProcessSnapshotMatchesCurrentProcess(t *testing.T) {
	pid := os.Getpid()
	group, identity, err := processIdentity(pid)
	if err != nil {
		t.Fatalf("read current process identity: %v", err)
	}
	processes, err := readResourceProcesses()
	if err != nil {
		t.Fatalf("read process snapshot: %v", err)
	}
	process, ok := processes[pid]
	if !ok {
		t.Fatal("process snapshot is missing the current process")
	}
	if process.pid != pid || process.parent != os.Getppid() || process.group != group || process.identity != identity {
		t.Fatal("process snapshot did not match current process identity and ancestry")
	}
	if !process.cpuValid || !process.rssValid || process.rss == 0 {
		t.Fatal("process snapshot is missing current process CPU or RSS")
	}
	if process.name == "" {
		t.Fatal("process snapshot is missing the current short process name")
	}
}
