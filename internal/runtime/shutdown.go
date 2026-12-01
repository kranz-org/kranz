package runtime

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/kranz-org/kranz/internal/app"
)

const shutdownProgressGrace = 2 * time.Second

// shutdownSession keeps terminal progress available to its initiating
// connection even if a different client starts a new operation.
type shutdownSession struct {
	disconnected chan struct{}
	operation    *stagedShutdown
}

// A stagedShutdown is owned by the supervisor. Its state is guarded by
// shutdownMu until the worker closes done, at which point the result is final.
type stagedShutdown struct {
	progress       app.ShutdownProgress
	abortRequested bool
	committing     bool
	done           chan struct{}
	disconnected   <-chan struct{}
	reported       chan struct{}
	cleanupReady   chan struct{}
}

func decodeShutdownRequest(body json.RawMessage) error {
	var req emptyRequest
	if len(body) > 0 {
		if err := json.Unmarshal(body, &req); err != nil {
			return fmt.Errorf("decode request: %w", err)
		}
	}
	return nil
}

func (s *Supervisor) startShutdown(session *shutdownSession) error {
	s.shutdownMu.Lock()
	defer s.shutdownMu.Unlock()
	if s.legacyShutdownStarted || (s.stagedShutdown != nil &&
		(!s.stagedShutdown.progress.Done || s.stagedShutdown.committing)) {
		return errors.New("shutdown is already in progress")
	}
	op := &stagedShutdown{
		progress:     app.ShutdownProgress{Preparing: true, Remaining: s.local.ShutdownRemaining()},
		done:         make(chan struct{}),
		disconnected: session.disconnected,
		reported:     make(chan struct{}, 1),
		cleanupReady: make(chan struct{}),
	}
	s.stagedShutdown = op
	session.operation = op
	go s.runStagedShutdown(op)
	return nil
}

func (s *Supervisor) runStagedShutdown(op *stagedShutdown) {
	aborted, err := s.local.ShutdownInStages(func(remaining int, final bool) bool {
		s.shutdownMu.Lock()
		defer s.shutdownMu.Unlock()
		op.progress.Preparing = false
		op.progress.Remaining = remaining
		if op.abortRequested {
			return false
		}
		op.committing = final
		return true
	})
	s.shutdownMu.Lock()
	op.progress.Done = true
	op.progress.Aborted = aborted || op.abortRequested
	if err != nil {
		op.progress.Error = err.Error()
	}
	close(op.done)
	s.shutdownMu.Unlock()

	if aborted || err != nil {
		return
	}
	// Give an attached initiator a chance to receive terminal progress before
	// host cleanup closes the socket. A detached or idle initiator cannot hold
	// the runtime open indefinitely.
	timer := time.NewTimer(shutdownProgressGrace)
	defer timer.Stop()
	select {
	case <-op.disconnected:
	case <-op.reported:
	case <-timer.C:
	}
	s.shutdownMu.Lock()
	legacy := s.legacyShutdownStarted
	close(op.cleanupReady)
	s.shutdownMu.Unlock()
	if legacy {
		// An already waiting legacy caller also needs its response before
		// teardown. If it disconnected, the worker still completes cleanup.
		fallback := time.NewTimer(shutdownProgressGrace)
		defer fallback.Stop()
		select {
		case <-s.shutdownRequested:
			return
		case <-fallback.C:
		}
	}
	s.requestRuntimeShutdown()
}

func (s *Supervisor) shutdownProgress(session *shutdownSession) (app.ShutdownProgress, func(), error) {
	s.shutdownMu.Lock()
	defer s.shutdownMu.Unlock()
	op := session.operation
	if op == nil {
		return app.ShutdownProgress{}, nil, errors.New("no staged shutdown")
	}
	var afterResponse func()
	if op.progress.Done && op.committing {
		afterResponse = func() {
			select {
			case op.reported <- struct{}{}:
			default:
			}
		}
	}
	return op.progress, afterResponse, nil
}

func (s *Supervisor) abortShutdown(session *shutdownSession) error {
	s.shutdownMu.Lock()
	defer s.shutdownMu.Unlock()
	op := session.operation
	if op == nil || op.committing || (op.progress.Done && !op.progress.Aborted) {
		return errors.New("shutdown cannot be canceled")
	}
	if !op.progress.Done {
		op.abortRequested = true
	}
	return nil
}

func (s *Supervisor) shutdownApplication() error {
	// A down command or host signal must never race the staged worker. If the
	// staged request was canceled or failed, finish with the legacy semantics.
	s.shutdownMu.Lock()
	s.legacyShutdownStarted = true
	op := s.stagedShutdown
	s.shutdownMu.Unlock()
	if op != nil {
		<-op.done
		if op.committing {
			<-op.cleanupReady
			return nil
		}
	}
	s.applicationShutdownOnce.Do(func() {
		s.applicationShutdownErr = s.local.Shutdown()
	})
	return s.applicationShutdownErr
}

func (s *Supervisor) requestRuntimeShutdown() {
	s.shutdownOnce.Do(func() { close(s.shutdownRequested) })
}
