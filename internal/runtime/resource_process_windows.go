package runtime

import (
	"fmt"
	"time"
	"unsafe"

	"github.com/kranz-org/kranz/internal/processid"
	"github.com/kranz-org/kranz/internal/winipc"
	"github.com/kranz-org/kranz/internal/winproc"
	"golang.org/x/sys/windows"
)

var getProcessMemoryInfo = windows.NewLazySystemDLL("kernel32.dll").NewProc("K32GetProcessMemoryInfo")

// PROCESS_MEMORY_COUNTERS uses SIZE_T for its eight memory counters.
type processMemoryCounters struct {
	size, pageFaultCount           uint32
	peakWorkingSet, workingSet     uintptr
	peakPagedPool, pagedPool       uintptr
	peakNonPagedPool, nonPagedPool uintptr
	pagefile, peakPagefile         uintptr
}

func readResourceProcesses() (map[int]resourceProcess, error) {
	sid, err := winipc.CurrentUserSID()
	if err != nil {
		return nil, fmt.Errorf("read process user SID: %w", err)
	}
	snapshotTime := time.Now()
	entries, err := winproc.ProcessSnapshot()
	if err != nil {
		return nil, fmt.Errorf("read Windows process table: %w", err)
	}
	processes := make(map[int]resourceProcess, len(entries))
	for _, entry := range entries {
		if entry.ProcessID == 0 {
			continue
		}
		if process, ok := readWindowsResourceProcess(entry, sid, snapshotTime); ok {
			processes[process.pid] = process
		}
	}
	return processes, nil
}

func readWindowsResourceProcess(entry windows.ProcessEntry32, sid *windows.SID, snapshotTime time.Time) (resourceProcess, bool) {
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, entry.ProcessID)
	if err != nil {
		return resourceProcess{}, false
	}
	defer windows.CloseHandle(handle)
	if !sameResourceProcessUser(handle, sid) {
		return resourceProcess{}, false
	}

	pid := int(entry.ProcessID)
	identity, started, err := processid.IdentityFromHandle(pid, handle)
	if err != nil || started.After(snapshotTime) {
		return resourceProcess{}, false
	}
	process := resourceProcess{
		pid: pid, group: pid, parent: int(entry.ParentProcessID),
		name: windows.UTF16ToString(entry.ExeFile[:]), identity: identity,
	}
	var creation, exit, kernel, user windows.Filetime
	if windows.GetProcessTimes(handle, &creation, &exit, &kernel, &user) == nil {
		// Filetime.Nanoseconds is for absolute dates and subtracts the epoch
		// offset. CPU counters are durations in 100-nanosecond increments.
		process.cpuNS = (filetimeTicks(kernel) + filetimeTicks(user)) * 100
		process.cpuValid = true
	}

	counters := processMemoryCounters{size: uint32(unsafe.Sizeof(processMemoryCounters{}))}
	ok, _, _ := getProcessMemoryInfo.Call(uintptr(handle), uintptr(unsafe.Pointer(&counters)), uintptr(counters.size))
	if ok != 0 {
		process.rss = uint64(counters.workingSet)
		process.rssValid = true
	}
	return process, true
}

func sameResourceProcessUser(handle windows.Handle, sid *windows.SID) bool {
	var token windows.Token
	if windows.OpenProcessToken(handle, windows.TOKEN_QUERY, &token) != nil {
		return false
	}
	defer token.Close()
	user, err := token.GetTokenUser()
	return err == nil && user.User.Sid.Equals(sid)
}

func filetimeTicks(t windows.Filetime) uint64 {
	return uint64(t.HighDateTime)<<32 | uint64(t.LowDateTime)
}

var getSystemTimes = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetSystemTimes")
var globalMemoryStatus = windows.NewLazySystemDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx")

func readSystemCounters() systemCounters {
	var c systemCounters
	var idle, kernel, user windows.Filetime
	if ok, _, _ := getSystemTimes.Call(uintptr(unsafe.Pointer(&idle)), uintptr(unsafe.Pointer(&kernel)), uintptr(unsafe.Pointer(&user))); ok != 0 {
		c.total = filetimeTicks(kernel) + filetimeTicks(user)
		c.idle = filetimeTicks(idle)
	}
	c.memory, c.used = systemMemory()
	return c
}

func resourcePhysicalMemory() uint64 { total, _ := systemMemory(); return total }

func localExecutionContext() string { return "" }

func systemMemory() (uint64, uint64) {
	var info struct {
		Length, Load uint32
		TotalPhys    uint64
		Available    uint64
		Remaining    [5]uint64
	}
	info.Length = uint32(unsafe.Sizeof(info))
	ok, _, _ := globalMemoryStatus.Call(uintptr(unsafe.Pointer(&info)))
	if ok == 0 {
		return 0, 0
	}
	return info.TotalPhys, info.TotalPhys - info.Available
}
