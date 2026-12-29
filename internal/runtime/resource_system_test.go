package runtime

import (
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/kranz-org/kranz/internal/config"
	"github.com/kranz-org/kranz/internal/dockerengine"
)

func TestHostSystemCounters(t *testing.T) {
	first := parseProcCounters("cpu 10 2 3 80 5 0 0 0 4 1\nMemTotal: 1024 kB\nMemAvailable: 256 kB")
	if first.total != 100 || first.idle != 85 {
		t.Fatal(first)
	}
	u := first.usage(systemCounters{})
	if u.CPUPercent != nil || *u.UsedMemory != 768<<10 || *u.MemoryPercent != 75 {
		t.Fatal("bad initial sample")
	}
	next := parseProcCounters("cpu 20 2 8 160 10 0 0 0 9 2")
	u = next.usage(first)
	if u == nil || *u.CPUPercent != 15 || u.MemoryPercent != nil {
		t.Fatal("bad system delta")
	}
	if first.usage(next).CPUPercent != nil {
		t.Fatal("reported a CPU measurement after counter reset")
	}
	if parseProcCounters("cpu 1 2 invalid 3\nMemTotal: 12 kB").usage(first) != nil {
		t.Fatal("invented system load")
	}
}

func TestHostSystemLocal(t *testing.T) {
	switch runtime.GOOS {
	case "darwin", "linux", "windows":
	default:
		t.Skip("unsupported system sampler")
	}
	c := readSystemCounters()
	if c.total == 0 || c.idle > c.total || c.memory == 0 || c.used == 0 || c.used > c.memory {
		t.Fatalf("local cpu=%v idle=%v mem=%v used=%v over=%v", c.total > 0, c.idle > 0, c.memory > 0, c.used > 0, c.used > c.memory)
	}
}

func TestHostSystemProbe(t *testing.T) {
	target := dockerengine.Target{SSH: &config.SSHConnectionConfig{Host: "lab.invalid"}}
	cmd := systemProbeCommand(target)
	if !strings.Contains(cmd, "/proc/stat") || !strings.Contains(cmd, "/proc/meminfo") {
		t.Fatal("missing Linux probe")
	}
	target.Docker = &config.DockerConnectionConfig{Context: "elsewhere"}
	if systemProbeCommand(target) != "" {
		t.Fatal("named context is not necessarily on the SSH host")
	}
	now := time.Now()
	p := systemProbe{command: cmd, next: now.Add(time.Minute)}
	sample := func(c systemCounters) {
		p.pending = make(chan systemCounters, 1)
		p.pending <- c
		p.cancel = func() {}
	}
	sample(systemCounters{100, 40, 4096, 1024})
	if u := p.poll(now, 4096); u == nil || u.CPUPercent != nil || *u.MemoryPercent != 25 {
		t.Fatal("bad baseline")
	}
	sample(systemCounters{200, 90, 4096, 2048})
	if u := p.poll(now.Add(time.Second), 4096); u == nil || *u.CPUPercent != 50 || *u.MemoryPercent != 50 {
		t.Fatal("wrong host load")
	}
	if p.poll(now.Add(7*time.Second), 4096) != nil {
		t.Fatal("stale load retained")
	}
	sample(systemCounters{300, 100, 4096, 1024})
	if p.poll(now.Add(8*time.Second), 8192) != nil {
		t.Fatal("mixed VM and host metrics")
	}
}

func TestHostProbeCommandThroughShell(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a POSIX shell fixture")
	}
	// Feed the SSH command synthetic Linux counters, without a network connection.
	probe := systemProbe{command: `ssh() {
		for arg in "$@"; do remote="$arg"; done
		head() { echo 'cpu 10 0 10 80'; }
		grep() { printf 'MemTotal: 1024 kB\nMemAvailable: 256 kB\n'; }
		eval "$remote"
	}
	` + systemProbeCommand(dockerengine.Target{SSH: &config.SSHConnectionConfig{Host: "lab.invalid"}})}
	defer probe.close()
	now := time.Now()
	for time.Since(now) < 3*time.Second {
		if u := probe.poll(now, 1<<20); u != nil && u.MemoryPercent != nil && *u.MemoryPercent == 75 {
			return
		}
		if probe.pending == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("did not receive system load from the shell fixture")
}
