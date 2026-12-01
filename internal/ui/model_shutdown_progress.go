package ui

import (
	"errors"
	"fmt"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/kranz-org/kranz/internal/app"
	"github.com/kranz-org/kranz/internal/config"
)

const (
	shutdownProgressInterval = 150 * time.Millisecond
	shutdownBackgroundLabel  = "[q] Quit TUI · keep stopping"
	shutdownAbortLabel       = "[a] Cancel shutdown"
)

type shutdownProgressView struct {
	controller   app.ShutdownController
	background   string
	accepted     bool
	known        bool
	remaining    int
	intent       string
	abortPending bool
	terminal     *shutdownProgressMsg
}

type shutdownStartedMsg struct{ err error }

type shutdownProgressMsg struct {
	progress app.ShutdownProgress
	err      error
}

type shutdownAbortMsg struct {
	state *shutdownProgressView
	err   error
}

func (m *Model) beginShutdownProgress(controller app.ShutdownController) (tea.Model, tea.Cmd) {
	m.abortAllOperations()
	m.operationID++
	m.logSelection = nil
	state := &shutdownProgressView{controller: controller}
	if m.ready {
		state.background = m.renderMainView()
	}
	m.shutdownProgress = state
	m.exiting = true
	m.mode = ModeNormal
	stopped := m.stopLogCommands()
	return m, func() tea.Msg {
		waitStoppedLogCommands(stopped)
		return shutdownStartedMsg{err: controller.StartShutdown()}
	}
}

func (m *Model) handleShutdownStarted(msg shutdownStartedMsg) (tea.Model, tea.Cmd) {
	state := m.shutdownProgress
	if state == nil {
		return m, nil
	}
	if errors.Is(msg.err, app.ErrShutdownProgressUnsupported) {
		m.shutdownProgress = nil
		return m.beginLegacyShutdown()
	}
	if msg.err != nil {
		return m.endShutdownProgress(msg.err.Error(), config.LogError)
	}
	state.accepted = true
	// Cleanup after tea.Quit should only release this client's resources.
	m.detachOnExit = true
	switch state.intent {
	case "q":
		return m, tea.Quit
	case "a":
		return m, tea.Batch(state.requestAbort(), pollShutdownProgress(state.controller))
	default:
		return m, pollShutdownProgress(state.controller)
	}
}

func pollShutdownProgress(controller app.ShutdownController) tea.Cmd {
	return tea.Tick(shutdownProgressInterval, func(time.Time) tea.Msg {
		progress, err := controller.ShutdownProgress()
		return shutdownProgressMsg{progress: progress, err: err}
	})
}

func (state *shutdownProgressView) requestAbort() tea.Cmd {
	state.abortPending = true
	return func() tea.Msg { return shutdownAbortMsg{state: state, err: state.controller.AbortShutdown()} }
}

func (m *Model) handleShutdownProgress(msg shutdownProgressMsg) (tea.Model, tea.Cmd) {
	state := m.shutdownProgress
	if state == nil {
		return m, nil
	}
	if state.abortPending && (msg.err != nil || msg.progress.Done) {
		// Wait for the abort response before this connection can start another
		// shutdown. The abort request belongs to the operation shown here.
		state.terminal = &msg
		return m, nil
	}
	if msg.err != nil {
		return m.endShutdownProgress(msg.err.Error(), config.LogError)
	}
	if msg.progress.Done {
		switch {
		case msg.progress.Aborted && msg.progress.Error != "":
			return m.endShutdownProgress("Shutdown cancelled after a stop failed: "+readableLog(msg.progress.Error), config.LogWarn)
		case msg.progress.Aborted:
			return m.endShutdownProgress("Shutdown cancelled", config.LogInfo)
		case msg.progress.Error != "":
			return m.endShutdownProgress(msg.progress.Error, config.LogError)
		default:
			return m, tea.Quit
		}
	}
	state.known = true
	state.remaining = msg.progress.Remaining
	return m, pollShutdownProgress(state.controller)
}

func (m *Model) handleShutdownAbort(msg shutdownAbortMsg) (tea.Model, tea.Cmd) {
	state := m.shutdownProgress
	if state == nil || state != msg.state {
		return m, nil
	}
	state.abortPending = false
	if state.terminal != nil {
		return m.handleShutdownProgress(*state.terminal)
	}
	if msg.err != nil {
		state.intent = ""
		m.addNotification("system", "Cannot cancel shutdown: "+readableLog(msg.err.Error()), config.LogWarn)
	}
	return m, nil
}

func (m *Model) endShutdownProgress(message string, level config.LogLevel) (tea.Model, tea.Cmd) {
	m.shutdownProgress = nil
	m.exiting = false
	m.mode = ModeNormal
	if level == config.LogError {
		message = "Shutdown failed: " + readableLog(message)
	}
	m.addNotification("system", message, level)
	if m.rpcClient != nil {
		select {
		case <-m.rpcClient.Done():
			return m.handleCurrentRuntimeLostMsg(currentRuntimeLostMsg{sessionGen: m.sessionGeneration})
		default:
		}
	}
	m.refreshServices()
	return m, m.scanFocusedPorts(true)
}

func (m *Model) handleShutdownProgressKey(value string) (tea.Model, tea.Cmd) {
	state := m.shutdownProgress
	if state.intent != "" {
		return m, nil
	}
	switch value {
	case "q", "Q":
		state.intent = "q"
		if state.accepted {
			return m, tea.Quit
		}
	case "a", "A":
		if state.known && state.remaining == 0 {
			return m, nil
		}
		state.intent = "a"
		if state.accepted {
			return m, state.requestAbort()
		}
	}
	return m, nil
}

func (m *Model) handleShutdownProgressMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if msg.Action != tea.MouseActionPress || msg.Button != tea.MouseButtonLeft || m.shutdownProgress.intent != "" {
		return m, nil
	}
	rendered := m.View()
	switch {
	case renderedTextHit(rendered, msg.X, msg.Y, shutdownBackgroundLabel):
		return m.handleShutdownProgressKey("q")
	case renderedTextHit(rendered, msg.X, msg.Y, shutdownAbortLabel):
		return m.handleShutdownProgressKey("a")
	default:
		return m, nil
	}
}

func (m *Model) renderShutdownProgress() string {
	state := m.shutdownProgress
	detail := "Preparing to stop services…"
	if state.known {
		switch state.remaining {
		case 0:
			detail = "Finishing shutdown…"
		case 1:
			detail = "1 service left to stop"
		default:
			detail = fmt.Sprintf("%d services left to stop", state.remaining)
		}
	}
	body := []string{detail}
	var actions []string
	switch state.intent {
	case "a":
		body = append(body, "Cancelling after the current stop…")
	case "q":
		body = append(body, "Leaving once the runtime accepts shutdown…")
	default:
		actions = []string{shutdownBackgroundLabel}
		if !state.known || state.remaining > 0 {
			actions = append(actions, shutdownAbortLabel)
		}
	}
	content := m.renderConfirmationModal("Stopping services", body, actions...)
	return m.placeOverlayOver(content, state.background)
}
