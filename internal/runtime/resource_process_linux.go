//go:build linux

package runtime

import (
	"bufio"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"

	"github.com/kranz-org/kranz/internal/processid"
)

// /proc exposes times in USER_HZ, which is 100 on supported Linux architectures.
const linuxNanosecondsPerTick = 10_000_000

func readResourceProcesses() (map[int]resourceProcess, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, fmt.Errorf("read Linux process table: %w", err)
	}
	processes := make(map[int]resourceProcess, len(entries))
	pageSize := uint64(os.Getpagesize())
	uid := strconv.Itoa(os.Geteuid())
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid <= 0 || !entry.IsDir() {
			continue
		}
		if process, ok := readLinuxResourceProcess(pid, uid, pageSize); ok {
			processes[pid] = process
		}
	}
	return processes, nil
}

func readLinuxResourceProcess(pid int, uid string, pageSize uint64) (resourceProcess, bool) {
	// Hold the process directory so status and stat refer to the same PID
	// instance even if it exits and the kernel recycles its PID.
	dir, err := os.OpenRoot("/proc/" + strconv.Itoa(pid))
	if err != nil {
		return resourceProcess{}, false
	}
	defer func() { _ = dir.Close() }()
	if !linuxProcessMatchesUID(dir, uid) {
		return resourceProcess{}, false
	}
	data, err := dir.ReadFile("stat")
	if err != nil {
		return resourceProcess{}, false
	}
	name, fields, err := processid.ParseLinuxStat(pid, data)
	if err != nil {
		return resourceProcess{}, false
	}
	process, ok := resourceProcessFromLinuxFields(pid, fields, pageSize)
	process.name = name
	return process, ok
}

func linuxProcessMatchesUID(dir *os.Root, uid string) bool {
	status, err := dir.Open("status")
	if err != nil {
		return false
	}
	defer func() { _ = status.Close() }()
	lines := bufio.NewScanner(status)
	for lines.Scan() {
		line, ok := strings.CutPrefix(lines.Text(), "Uid:")
		if !ok {
			continue
		}
		ids := strings.Fields(line)
		return len(ids) >= 2 && ids[1] == uid // The effective UID follows the real UID.
	}
	return false
}

func resourceProcessFromLinuxFields(pid int, fields []string, pageSize uint64) (resourceProcess, bool) {
	// The parser removes the PID and command name. State is field 0.
	parent, parentErr := strconv.Atoi(fields[1])
	group, groupErr := strconv.Atoi(fields[2])
	start, startErr := strconv.ParseUint(fields[19], 10, 64)
	if parentErr != nil || groupErr != nil || startErr != nil {
		return resourceProcess{}, false
	}
	process := resourceProcess{
		pid:      pid,
		parent:   parent,
		group:    group,
		identity: fmt.Sprintf("linux-proc-start:%d", start),
	}
	user, userErr := strconv.ParseUint(fields[11], 10, 64)
	system, systemErr := strconv.ParseUint(fields[12], 10, 64)
	maxTicks := uint64(math.MaxUint64 / linuxNanosecondsPerTick)
	if userErr == nil && systemErr == nil && user <= maxTicks && system <= maxTicks-user {
		process.cpuNS = (user + system) * linuxNanosecondsPerTick
		process.cpuValid = true
	}
	if len(fields) > 21 {
		pages, err := strconv.ParseUint(fields[21], 10, 64)
		if err == nil && pages <= math.MaxUint64/pageSize {
			process.rss = pages * pageSize
			process.rssValid = true
		}
	}
	return process, true
}
