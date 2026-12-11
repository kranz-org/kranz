package winproc

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Group owns a process tree. Its job handle is never inherited by a child.
type Group struct {
	mu   sync.Mutex
	job  windows.Handle
	root windows.Handle
	pid  int
}

// Start puts the root in its job before allowing its first thread to run.
// Without suspension even a shell can spawn a child before job assignment.
func Start(cmd *exec.Cmd) (*Group, error) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_SUSPENDED | windows.CREATE_NEW_PROCESS_GROUP
	if _, err := windows.GetConsoleCP(); err != nil {
		cmd.SysProcAttr.CreationFlags |= windows.CREATE_NO_WINDOW
	}
	g := &Group{}
	ready := make(chan struct{})
	if cmd.Cancel != nil {
		cmd.Cancel = func() error {
			<-ready
			return g.Kill()
		}
	}
	if err := cmd.Start(); err != nil {
		close(ready)
		return nil, err
	}
	g.pid = cmd.Process.Pid
	var duplicateErr error
	err := cmd.Process.WithHandle(func(raw uintptr) {
		self := windows.CurrentProcess()
		duplicateErr = windows.DuplicateHandle(self, windows.Handle(raw), self, &g.root, 0, false, windows.DUPLICATE_SAME_ACCESS)
		if duplicateErr == nil {
			g.job, _ = assignJob(g.root)
		}
	})
	if err == nil && g.root == 0 {
		err = duplicateErr
	}
	if err == nil {
		err = resumeProcess(uint32(g.pid))
	}
	if err != nil {
		_ = cmd.Process.Kill()
		_ = g.Close()
	}
	close(ready)
	if err != nil {
		_ = cmd.Wait()
		return nil, fmt.Errorf("initialize process group: %w", err)
	}
	return g, nil
}

func assignJob(process windows.Handle) (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, err
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{
		BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{
			LimitFlags: windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE,
		},
	}
	_, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)))
	if err == nil {
		err = windows.AssignProcessToJobObject(job, process)
	}
	if err != nil {
		_ = windows.CloseHandle(job)
		return 0, err
	}
	return job, nil
}

func resumeProcess(pid uint32) error {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(snapshot)
	var entry windows.ThreadEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	for err = windows.Thread32First(snapshot, &entry); err == nil; err = windows.Thread32Next(snapshot, &entry) {
		if entry.OwnerProcessID != pid {
			continue
		}
		thread, err := windows.OpenThread(windows.THREAD_SUSPEND_RESUME, false, entry.ThreadID)
		if err != nil {
			return err
		}
		defer windows.CloseHandle(thread)
		_, err = windows.ResumeThread(thread)
		return err
	}
	return err
}

// Break sends the Windows console break event when the group shares our console.
func (g *Group) Break() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.root != 0 && !exited(g.root) {
		return windows.GenerateConsoleCtrlEvent(windows.CTRL_BREAK_EVENT, uint32(g.pid)) == nil
	}
	return false
}

type jobAccounting struct {
	totalUser, totalKernel, periodUser, periodKernel int64
	pageFaults, total, active, terminated            uint32
}

func (g *Group) Alive() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.job != 0 {
		var info jobAccounting
		err := windows.QueryInformationJobObject(g.job, windows.JobObjectBasicAccountingInformation,
			uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)), nil)
		return err != nil || info.active != 0
	}
	return g.root != 0 && !exited(g.root)
}

func (g *Group) Kill() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.job != 0 {
		return windows.TerminateJobObject(g.job, 1)
	}
	if g.root != 0 {
		return TerminateTree(g.pid, g.root)
	}
	return os.ErrProcessDone
}

func (g *Group) Close() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	var err error
	if g.job != 0 {
		err = windows.CloseHandle(g.job)
		g.job = 0
	} else if g.root != 0 {
		err = TerminateTree(g.pid, g.root)
	}
	if g.root != 0 {
		err = errors.Join(err, windows.CloseHandle(g.root))
		g.root = 0
	}
	return err
}

func exited(process windows.Handle) bool {
	status, err := windows.WaitForSingleObject(process, 0)
	return err == nil && status == windows.WAIT_OBJECT_0
}
