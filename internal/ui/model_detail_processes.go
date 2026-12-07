package ui

import (
	"context"
	"slices"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/kranz-org/kranz/internal/app"
	"github.com/kranz-org/kranz/internal/resource"
	kranzruntime "github.com/kranz-org/kranz/internal/runtime"
)

type detailProcessKey struct {
	service string
	pid     int
	run     uint32
	session uint64
}

type detailProcessesMsg struct {
	key       detailProcessKey
	processes []resource.Process
}

type detailProcessRead struct {
	requested detailProcessKey
	checked   time.Time
	busy      bool
	result    detailProcessesMsg
}

func (m *Model) detailProcessKey(svc *app.ServiceSnapshot) detailProcessKey {
	return detailProcessKey{service: svc.Name, pid: svc.State.PID, run: svc.State.Run, session: m.sessionGeneration}
}

func (m *Model) refreshDetailProcesses() tea.Cmd {
	read := &m.detailProcesses
	if read.busy || m.mode != ModeNormal || m.exiting || m.shutdownProgress != nil ||
		m.listMode == listServices && (m.focusedAction != nil || m.focusedActionGroup != "") {
		return nil
	}
	svc := m.FocusedService()
	if m.listMode == listTags {
		svc = m.focusedTagService()
	}
	if svc == nil || svc.State.PID <= 0 || svc.Config.IsDetached() {
		return nil
	}
	if _, ok := m.app.(interface {
		ResourceUsage(context.Context, resource.Options) (resource.Snapshot, error)
	}); !ok {
		return nil
	}
	key := m.detailProcessKey(svc)
	if read.requested == key && time.Since(read.checked) < time.Second {
		return nil
	}
	read.requested, read.checked, read.busy = key, time.Now(), true
	startedAt := svc.State.StartedAt
	application := m.app
	release := retainRuntimeApplication(application)
	return func() tea.Msg {
		defer release()
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()

		msg := detailProcessesMsg{key: key}
		snapshot, err := kranzruntime.ReadResources(ctx, application, "", resource.Options{
			Service: key.service, Detail: true, ProcessIdentity: true,
		})
		if err != nil || len(snapshot.Rows) != 1 {
			return msg
		}
		row := snapshot.Rows[0]
		if row.State == "stale" || row.LastSampleAt == nil || row.LastSampleAt.Before(startedAt) {
			return msg
		}
		root := slices.IndexFunc(row.Processes, func(process resource.Process) bool {
			return process.Root && process.PID == key.pid
		})
		if root >= 0 {
			msg.processes = make([]resource.Process, 0, len(row.Processes))
			msg.processes = append(msg.processes, row.Processes[root])
			msg.processes = append(msg.processes, row.Processes[:root]...)
			msg.processes = append(msg.processes, row.Processes[root+1:]...)
		}
		return msg
	}
}
