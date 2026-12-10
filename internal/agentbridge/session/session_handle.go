package session

import (
	"context"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
	"github.com/teamswyg/riido-daemon/internal/agentbridge/executionproof"
	"github.com/teamswyg/riido-daemon/internal/process"
	"github.com/teamswyg/riido-daemon/pkg/lifecycle"
)

// Session is the public handle the caller uses to consume events and result.
type Session struct {
	events   chan agentbridge.Event
	result   chan agentbridge.Result
	cancel   chan cancelRequest
	terminal chan terminalRequest
	done     chan struct{}

	running process.RunningProcess
	stop    context.CancelCauseFunc

	// Only the runner writes this before publishing Result. Read only after
	// Result or Done; provider events cannot supply this local observation.
	childExitObserved bool
	// terminalResult keeps the reduced terminal status/error. Written only by the runner
	// before Done closes; read only after Done.
	terminalResult agentbridge.Result
	claimAttempt   *executionproof.Attempt
}

type cancelRequest struct {
	ctx   context.Context
	cause error
}

type terminalRequest struct {
	ctx    context.Context
	result agentbridge.Result
}

// Events returns the event stream. It is closed when the session terminates.
func (s *Session) Events() <-chan agentbridge.Event { return s.events }

// Result returns one terminal Result then closes.
func (s *Session) Result() <-chan agentbridge.Result { return s.result }

// TerminalResult returns the terminal status and error (without the timing,
// usage and workdir fields added on delivery). Call only after Done has
// closed; before that it returns the zero value.
func (s *Session) TerminalResult() agentbridge.Result {
	select {
	case <-s.done:
		return s.terminalResult
	default:
		return agentbridge.Result{}
	}
}

// Done closes when the session terminates without consuming Result.
func (s *Session) Done() <-chan struct{} { return s.done }

// Cancel signals the session to terminate as ResultCancelled.
func (s *Session) Cancel(cause error) {
	s.CancelWithContext(context.Background(), cause)
}

// CancelWithContext preserves lifecycle authority such as forced shutdown.
func (s *Session) CancelWithContext(ctx context.Context, cause error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if cause == nil {
		cause = context.Canceled
	}
	if s.stop != nil {
		s.stop(cause)
	}
	if lifecycle.FromContext(ctx).ShutdownLevel().IsForced() && s.running != nil {
		go func() { _ = s.running.Kill(ctx) }()
	}
	select {
	case s.cancel <- cancelRequest{ctx: ctx, cause: cause}:
	default:
	}
}

// runningForTest exposes the underlying process for whitebox tests.
func (s *Session) runningForTest() *process.FakeRunning {
	r, _ := s.running.(*process.FakeRunning)
	return r
}
