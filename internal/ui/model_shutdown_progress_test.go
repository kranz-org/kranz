package ui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/kranz-org/kranz/internal/app"
	"github.com/kranz-org/kranz/internal/config"
)

type shutdownControllerStub struct {
	app.API
	startErr    error
	abortCalls  int
	legacyCalls int
}

func (s *shutdownControllerStub) StartShutdown() error { return s.startErr }

func (s *shutdownControllerStub) ShutdownProgress() (app.ShutdownProgress, error) {
	return app.ShutdownProgress{}, nil
}

func (s *shutdownControllerStub) AbortShutdown() error {
	s.abortCalls++
	return nil
}

func (s *shutdownControllerStub) Shutdown() error {
	s.legacyCalls++
	return s.API.Shutdown()
}

func newShutdownProgressModel(t *testing.T) (*Model, *shutdownControllerStub) {
	t.Helper()
	model := newTestModel()
	local := model.app
	t.Cleanup(func() { _ = local.Shutdown() })
	stub := &shutdownControllerStub{API: local}
	model.app = stub
	model.detachOnExit = true
	model.width, model.height, model.ready = 80, 27, true
	model.mode = ModeConfirmQuit
	return model, stub
}

func TestShutdownProgressCancelsAndReturnsToDashboard(t *testing.T) {
	model, stub := newShutdownProgressModel(t)
	_, start := model.handleKeyMsg(keyMessage("enter"))
	_, _ = model.update(start())
	for _, remaining := range []int{2, 1} {
		_, _ = model.update(shutdownProgressMsg{progress: app.ShutdownProgress{Remaining: remaining}})
		want := map[int]string{2: "2 services left to stop", 1: "1 service left to stop"}[remaining]
		if frame := ansi.Strip(model.View()); !strings.Contains(frame, want) {
			t.Fatalf("progress did not render %q", want)
		}
	}
	if strings.Contains(ansi.Strip(model.renderHeader()), "Shutting down…") {
		t.Fatal("shutdown status appeared while the modal was open")
	}
	_, command := model.handleKeyMsg(keyMessage("esc"))
	if command != nil || model.shutdownProgress == nil || !model.shutdownProgress.hidden {
		t.Fatal("Esc did not hide the shutdown modal while keeping the operation active")
	}
	if frame := ansi.Strip(model.View()); strings.Contains(frame, "Stopping services") || !strings.Contains(frame, "1 service left to stop") {
		t.Fatal("hidden progress did not move to the dashboard footer")
	}
	header, _, _ := strings.Cut(ansi.Strip(model.View()), "\n")
	if !strings.Contains(header, model.cfg.Project+"   Shutting down…") {
		t.Fatal("shutdown status did not appear next to the project name")
	}
	abort := clickRenderedText(t, model, shutdownAbortLabel)
	if strings.Contains(ansi.Strip(model.renderHeader()), "Shutting down…") {
		t.Fatal("the header still indicated shutdown after cancellation")
	}
	abortResult := abort()
	if stub.abortCalls != 1 || model.shutdownProgress.intent != "a" {
		t.Fatal("cancel did not wait for the runtime to finish its current stop")
	}
	_, _ = model.update(shutdownProgressMsg{progress: app.ShutdownProgress{Done: true, Aborted: true}})
	if !model.exiting {
		t.Fatal("TUI accepted new operations before the abort response")
	}
	_, follow := model.update(abortResult)
	if follow != nil {
		if _, quit := follow().(tea.QuitMsg); quit {
			t.Fatal("cancelled shutdown quit the TUI")
		}
	}
	if model.exiting || model.shutdownProgress != nil || model.mode != ModeNormal {
		t.Fatal("cancelled shutdown did not restore the dashboard")
	}
	_, _ = model.handleKeyMsg(keyMessage("q"))
	if model.mode != ModeConfirmQuit {
		t.Fatal("dashboard ignored the next quit")
	}
}

func TestShutdownProgressAbortImmediatelyHidesTheModal(t *testing.T) {
	model, stub := newShutdownProgressModel(t)
	model.width = 64
	_, start := model.handleKeyMsg(keyMessage("enter"))
	_, _ = model.update(start())
	_, _ = model.update(shutdownProgressMsg{progress: app.ShutdownProgress{Remaining: 1}})
	if frame := ansi.Strip(model.View()); !strings.Contains(frame, "[q] Quit TUI and keep stopping") {
		t.Fatal("shutdown modal is missing the background exit label")
	}

	abort := clickRenderedText(t, model, shutdownAbortLabel)
	if abort == nil || model.renderShutdownProgress() != model.renderMainView() {
		t.Fatal("abort did not immediately restore the dashboard without a progress message")
	}
	_, _ = model.update(abort())
	if stub.abortCalls != 1 {
		t.Fatal("abort did not cancel shutdown on the runtime")
	}
}

func TestShutdownProgressExplainsWhatCancellationDoes(t *testing.T) {
	profile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(profile) })
	model, _ := newShutdownProgressModel(t)
	_, start := model.handleKeyMsg(keyMessage("enter"))
	_, _ = model.update(start())

	_, _ = model.update(shutdownProgressMsg{progress: app.ShutdownProgress{Remaining: 2}})
	rendered := model.View()
	if !strings.Contains(rendered, shutdownValueStyle().Render("2")) {
		t.Fatal("remaining service count is missing its highlight")
	}
	frame := ansi.Strip(rendered)
	for _, expected := range []string{
		"2 services left to stop", "Stops already in progress will finish.", shutdownAbortLabel,
	} {
		if !strings.Contains(frame, expected) {
			t.Errorf("shutdown modal is missing %q", expected)
		}
	}

	_, _ = model.update(shutdownProgressMsg{progress: app.ShutdownProgress{}})
	frame = ansi.Strip(model.View())
	if strings.Contains(frame, shutdownAbortLabel) || strings.Contains(frame, "Stops already in progress will finish.") {
		t.Fatal("finishing shutdown still offered cancellation")
	}
}

func TestShutdownProgressCanQuitBeforeFirstPoll(t *testing.T) {
	model, stub := newShutdownProgressModel(t)
	_, start := model.handleKeyMsg(keyMessage("enter"))
	_, early := model.handleKeyMsg(keyMessage("q"))
	if early != nil {
		t.Fatal("quit happened before the supervisor accepted the request")
	}
	_, quit := model.update(start())
	if quit == nil {
		t.Fatal("supervisor accepted shutdown without releasing the TUI")
	}
	if _, ok := quit().(tea.QuitMsg); !ok {
		t.Fatal("q did not quit the TUI")
	}
	if err := model.Shutdown(); err != nil {
		t.Fatal(err)
	}
	if stub.legacyCalls != 0 {
		t.Fatal("TUI cleanup waited for the runtime to stop")
	}
}

func TestShutdownProgressKeepsDashboardAndLogsLive(t *testing.T) {
	model, _ := newShutdownProgressModel(t)
	defer model.Shutdown()
	model.width, model.height = 120, 32
	model.cfg.UI.Logs = &config.LogCommandConfig{Command: `while IFS= read -r line; do printf '%s\n' "$line" | tr '[:lower:]' '[:upper:]'; done`}
	model.app.SetServiceStatusForTest("api", config.StatusStarting)
	model.app.AppendLogForTest("api", "initial output")
	model.app.SetServiceStatusForTest("api", config.StatusRunning)
	model.refreshServices()
	waitForLogOutput(t, model, "INITIAL OUTPUT")
	processor := model.logCommands[logSlotMain]

	_, start := model.handleKeyMsg(keyMessage("enter"))
	_, _ = model.Update(start())
	before := model.View()
	model.app.SetServiceStatusForTest("api", config.StatusStopping)
	model.app.AppendLogForTest("api", "stopping output")
	_, _ = model.Update(tickMsg(time.Now()))
	if model.FocusedService().State.Status != config.StatusStopping || model.View() == before {
		t.Fatal("service updates did not reach the dashboard beneath the modal")
	}
	if model.logCommands[logSlotMain] != processor {
		t.Fatal("shutdown replaced the active log processor")
	}
	waitForLogOutput(t, model, "STOPPING OUTPUT")

	_, _ = model.handleKeyMsg(keyMessage("esc"))
	model.app.AppendLogForTest("api", "final output")
	model.app.SetServiceStatusForTest("api", config.StatusStopped)
	_, _ = model.Update(tickMsg(time.Now()))
	if model.FocusedService().State.Status != config.StatusStopped {
		t.Fatal("service details stayed stale after hiding the modal")
	}
	waitForLogOutput(t, model, "FINAL OUTPUT")
	frame := ansi.Strip(model.View())
	if strings.Contains(frame, "Stopping services") || !strings.Contains(frame, "FINAL OUTPUT") {
		t.Fatal("the dashboard did not render live logs after hiding the modal")
	}
}

func TestShutdownProgressFallsBackForAnOlderRuntime(t *testing.T) {
	model, stub := newShutdownProgressModel(t)
	stub.startErr = app.ErrShutdownProgressUnsupported
	_, start := model.handleKeyMsg(keyMessage("enter"))
	_, legacy := model.update(start())
	if legacy == nil {
		t.Fatal("expected legacy shutdown")
	}
	commands, ok := legacy().(tea.BatchMsg)
	if !ok || len(commands) != 2 || !model.shutdownProgress.legacy {
		t.Fatal("legacy shutdown did not retain the progress modal")
	}
	if _, command := model.handleKeyMsg(keyMessage("q")); command != nil {
		t.Fatal("legacy shutdown offered background exit")
	}
	result, ok := commands[0]().(shutdownResultMsg)
	if !ok || result.err != nil || stub.legacyCalls != 1 {
		t.Fatalf("unexpected legacy shutdown result: %#v", result)
	}
}
