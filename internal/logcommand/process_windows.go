package logcommand

import (
	"os/exec"

	"github.com/kranz-org/kranz/internal/winproc"
)

type processGroup struct{ group *winproc.Group }

func startProcessGroup(command *exec.Cmd) (processGroup, error) {
	group, err := winproc.Start(command)
	return processGroup{group: group}, err
}

func (group processGroup) kill() {
	if group.group != nil {
		_ = group.group.Kill()
	}
}

func (group processGroup) close() {
	if group.group != nil {
		_ = group.group.Close()
	}
}
