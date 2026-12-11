package ui

import (
	"os"
	"os/exec"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/kranz-org/kranz/internal/config"
)

// Command-shell handoff: Kranz hands the terminal to an interactive shell and
// resumes afterwards without disturbing managed services.

func (m *Model) openCommandShell() tea.Cmd {
	command, cleanup, err := commandShellInDirectory(m.workingDirectory)
	if err != nil {
		return func() tea.Msg { return shellFinishedMsg{err: err} }
	}
	m.addNotification("shell", commandShellNotification, config.LogInfo)
	return m.execTerminalProcess(command, func(err error) tea.Msg {
		cleanup()
		return shellFinishedMsg{err: err}
	})
}

func commandEnvironment(overrides ...string) []string {
	names := make(map[string]bool, len(overrides))
	for _, override := range overrides {
		if separator := strings.IndexByte(override, '='); separator >= 0 {
			names[commandEnvironmentKey(override[:separator])] = true
		}
	}
	environment := make([]string, 0, len(os.Environ())+len(overrides))
	for _, value := range os.Environ() {
		separator := strings.IndexByte(value, '=')
		if separator >= 0 && names[commandEnvironmentKey(value[:separator])] {
			continue
		}
		environment = append(environment, value)
	}
	return append(environment, overrides...)
}

// execTerminalProcess preserves the actual terminal descriptor. Passing the
// synchronized renderer writer directly to os/exec creates a pipe instead;
// pagers then see redirected stdout and print-and-exit rather than open a UI.
func (m *Model) execTerminalProcess(command *exec.Cmd, callback tea.ExecCallback) tea.Cmd {
	output := m.terminalOutput
	for {
		wrapped, ok := output.(*TerminalOutput)
		if !ok {
			break
		}
		output = wrapped.writer
	}
	if file, ok := output.(*os.File); ok && command.Stdout == nil {
		command.Stdout = file
	}
	return tea.ExecProcess(command, callback)
}
