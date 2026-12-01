package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/kranz-org/kranz/internal/app"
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
	_, command := model.handleKeyMsg(keyMessage("esc"))
	if command != nil || model.shutdownProgress == nil {
		t.Fatal("Esc dismissed shutdown progress")
	}
	abort := clickRenderedText(t, model, shutdownAbortLabel)
	abortResult := abort()
	if stub.abortCalls != 1 || !strings.Contains(ansi.Strip(model.View()), "Cancelling after the current stop") {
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

func TestShutdownProgressFallsBackForAnOlderRuntime(t *testing.T) {
	model, stub := newShutdownProgressModel(t)
	stub.startErr = app.ErrShutdownProgressUnsupported
	_, start := model.handleKeyMsg(keyMessage("enter"))
	_, legacy := model.update(start())
	if legacy == nil {
		t.Fatal("expected legacy shutdown")
	}
	result, ok := legacy().(shutdownResultMsg)
	if !ok || result.err != nil || stub.legacyCalls != 1 {
		t.Fatalf("unexpected legacy shutdown result: %#v", result)
	}
}
