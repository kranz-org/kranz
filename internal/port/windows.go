//go:build windows

package port

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"unsafe"

	"github.com/kranz-org/kranz/internal/config"
	"golang.org/x/sys/windows"
)

const (
	tcpTableOwnerPIDListener = 3
	udpTableOwnerPID         = 1
)

var (
	ipHelper            = windows.NewLazySystemDLL("iphlpapi.dll")
	getExtendedTCPTable = ipHelper.NewProc("GetExtendedTcpTable")
	getExtendedUDPTable = ipHelper.NewProc("GetExtendedUdpTable")
)

type windowsChecker struct{}

func newPlatformChecker() Checker { return windowsChecker{} }

func newPlatformListenerScanner() ListenerScanner { return windowsChecker{} }

func (windowsChecker) Snapshot(ctx context.Context) ([]Listener, error) {
	return readWindowsListeners(ctx, "tcp", getExtendedTCPTable, tcpTableOwnerPIDListener)
}

func (checker windowsChecker) CheckPort(port int) (*config.PortInfo, error) {
	found, err := checker.CheckPorts([]int{port})
	return found[port], err
}

func (checker windowsChecker) CheckPorts(ports []int) (map[int]*config.PortInfo, error) {
	found := make(map[int]*config.PortInfo)
	if len(ports) == 0 {
		return found, nil
	}
	wanted := make(map[int]bool, len(ports))
	for _, port := range ports {
		wanted[port] = true
	}
	ctx := context.Background()
	listeners, err := checker.Snapshot(ctx)
	if err != nil {
		return nil, err
	}
	matchWindowsPorts(found, wanted, listeners)
	if len(found) < len(wanted) {
		listeners, err = readWindowsListeners(ctx, "udp", getExtendedUDPTable, udpTableOwnerPID)
		if err != nil {
			return nil, err
		}
		matchWindowsPorts(found, wanted, listeners)
	}
	return found, nil
}

func matchWindowsPorts(found map[int]*config.PortInfo, wanted map[int]bool, listeners []Listener) {
	for _, listener := range listeners {
		if !wanted[listener.Port] || found[listener.Port] != nil {
			continue
		}
		name, path := windowsProcessImage(listener.PID)
		found[listener.Port] = &config.PortInfo{
			PID: listener.PID, Port: listener.Port, Protocol: listener.Protocol,
			Address: listener.Address, Process: name, Command: path,
		}
	}
}

func readWindowsListeners(ctx context.Context, protocol string, proc *windows.LazyProc, class uintptr) ([]Listener, error) {
	var listeners []Listener
	for _, family := range []uintptr{windows.AF_INET, windows.AF_INET6} {
		data, err := readWindowsPortTable(ctx, proc, family, class)
		if errors.Is(err, windows.ERROR_NOT_SUPPORTED) && family == windows.AF_INET6 {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("read Windows %s listener table: %w", protocol, err)
		}
		rows, err := parseWindowsPortTable(data, protocol, family == windows.AF_INET6)
		if err != nil {
			return nil, err
		}
		listeners = append(listeners, rows...)
	}
	return listeners, nil
}

func readWindowsPortTable(ctx context.Context, proc *windows.LazyProc, family, class uintptr) ([]byte, error) {
	var data []byte
	var size uint32
	for range 8 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var buffer *byte
		if len(data) > 0 {
			buffer = &data[0]
		}
		status, _, _ := proc.Call(uintptr(unsafe.Pointer(buffer)), uintptr(unsafe.Pointer(&size)), 1, family, class, 0)
		switch status {
		case 0:
			return data, nil
		case uintptr(windows.ERROR_INSUFFICIENT_BUFFER):
			data = make([]byte, size)
		default:
			return nil, windows.Errno(status)
		}
	}
	return nil, errors.New("Windows listener table kept growing")
}

func windowsProcessImage(pid int) (string, string) {
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return "", ""
	}
	defer windows.CloseHandle(handle)
	path := make([]uint16, windows.MAX_PATH)
	var size uint32
	for {
		size = uint32(len(path))
		err := windows.QueryFullProcessImageName(handle, 0, &path[0], &size)
		if err == nil {
			image := windows.UTF16ToString(path[:size])
			return filepath.Base(image), image
		}
		if !errors.Is(err, windows.ERROR_INSUFFICIENT_BUFFER) || len(path) >= 32768 {
			return "", ""
		}
		path = make([]uint16, min(len(path)*2, 32768))
	}
}
