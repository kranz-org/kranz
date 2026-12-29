//go:build darwin

package runtime

import (
	"fmt"
	"math/bits"
	"os"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"golang.org/x/sys/unix"
)

const darwinProcPIDTaskAllInfo = 2

// Layout of the proc_taskallinfo structure from <sys/proc_info.h>. The same
// layout applies to darwin/amd64 and darwin/arm64.
type darwinResourceTaskInfo struct {
	_            [3]uint32
	pid          uint32
	_            uint32 // parent PID
	effectiveUID uint32
	_            [96]byte
	startSeconds uint64
	startMicros  uint64
	_            uint64 // virtual size
	residentSize uint64
	userTicks    uint64
	systemTicks  uint64
	_            [64]byte
}

type darwinProcPIDInfo func(pid int32, flavor int32, arg uint64, buffer *darwinResourceTaskInfo, size int32) int32

var loadDarwinProcPIDInfo = sync.OnceValues(func() (darwinProcPIDInfo, error) {
	handle, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_LAZY|purego.RTLD_LOCAL)
	if err != nil {
		return nil, fmt.Errorf("open system process API: %w", err)
	}
	symbol, err := purego.Dlsym(handle, "proc_pidinfo")
	if err != nil {
		_ = purego.Dlclose(handle)
		return nil, fmt.Errorf("load system process API: %w", err)
	}
	var getInfo darwinProcPIDInfo
	purego.RegisterFunc(&getInfo, symbol)
	return getInfo, nil
})

// proc_pidinfo returns kernel Mach ticks. The hardware frequency describes
// those ticks even when an amd64 build runs under Rosetta.
var darwinTickFrequency = sync.OnceValue(func() uint64 {
	frequency, _ := unix.SysctlUint64("hw.tbfrequency")
	return frequency
})

func readResourceProcesses() (map[int]resourceProcess, error) {
	getInfo, err := loadDarwinProcPIDInfo()
	if err != nil {
		return nil, err
	}
	uid := os.Geteuid()
	entries, err := unix.SysctlKinfoProcSlice("kern.proc.uid", uid)
	if err != nil {
		return nil, fmt.Errorf("read macOS process table: %w", err)
	}
	frequency := darwinTickFrequency()
	processes := make(map[int]resourceProcess, len(entries))
	var task darwinResourceTaskInfo
	size := int32(unsafe.Sizeof(task))
	for _, entry := range entries {
		pid := entry.Proc.P_pid
		if pid <= 0 {
			continue
		}
		start := entry.Proc.P_starttime
		process := resourceProcess{
			pid:      int(pid),
			parent:   int(entry.Eproc.Ppid),
			group:    int(entry.Eproc.Pgid),
			name:     unix.ByteSliceToString(entry.Proc.P_comm[:]),
			identity: fmt.Sprintf("darwin-start:%d.%06d", start.Sec, start.Usec),
		}
		// The table retains ancestry even when task metrics are inaccessible.
		// Check the task start time before attributing metrics to a table entry.
		if getInfo(pid, darwinProcPIDTaskAllInfo, 0, &task, size) == size &&
			task.pid == uint32(pid) && task.effectiveUID == uint32(uid) &&
			task.startSeconds == uint64(start.Sec) && task.startMicros == uint64(start.Usec) {
			process.rss = task.residentSize
			process.rssValid = true
			ticks, carry := bits.Add64(task.userTicks, task.systemTicks, 0)
			hi, lo := bits.Mul64(ticks, uint64(time.Second))
			if carry == 0 && hi < frequency {
				process.cpuNS, _ = bits.Div64(hi, lo, frequency)
				process.cpuValid = true
			}
		}
		processes[process.pid] = process
	}
	return processes, nil
}

func resourcePhysicalMemory() uint64 {
	value, _ := unix.SysctlUint64("hw.memsize")
	return value
}

func localExecutionContext() string { return "" }

// The two Mach statistics flavors use 32-bit words. In vm_statistics64,
// compressor_page_count follows four words, nine uint64s, two words and four uint64s.
type darwinHostStats func(uint32, int32, *uint32, *uint32) int32

var darwinSystemSample = sync.OnceValue(func() func() systemCounters {
	var hostSelf func() uint32
	var stats, stats64 darwinHostStats
	for name, fn := range map[string]any{"mach_host_self": &hostSelf, "host_statistics": &stats, "host_statistics64": &stats64} {
		addr, err := purego.Dlsym(purego.RTLD_DEFAULT, name)
		if err != nil {
			return func() systemCounters { return systemCounters{} }
		}
		purego.RegisterFunc(fn, addr)
	}
	host := hostSelf()
	return func() systemCounters {
		var c systemCounters
		var cpu [4]uint32
		count := uint32(len(cpu))
		if stats(host, 3, &cpu[0], &count) == 0 && count == 4 {
			c.idle = uint64(cpu[2])
			for _, v := range cpu {
				c.total += uint64(v)
			}
		}
		var vm [64]uint32
		count = uint32(len(vm))
		if stats64(host, 4, &vm[0], &count) == 0 && count >= 33 {
			// Active, wired and compressed pages, excluding inactive cache.
			c.used = (uint64(vm[1]) + uint64(vm[3]) + uint64(vm[32])) * uint64(os.Getpagesize())
			c.memory = physicalMemory()
		}
		return c
	}
})

func readSystemCounters() systemCounters { return darwinSystemSample()() }
