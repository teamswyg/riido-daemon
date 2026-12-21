package session

import (
	"strings"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
)

func (r *sessionRunner) finalResult() agentbridge.Result {
	finalResult := r.state.Result
	finalResult.SessionID = r.state.SessionID
	if finalResult.SessionID == "" {
		finalResult.SessionID = strings.TrimSpace(r.cfg.Request.ResumeSessionID)
	}
	// A fresh session that stopped at provider login has no task history; do not
	// report it as the provider session a later follow-up should resume.
	if finalResult.ProviderAuthRequired && strings.TrimSpace(r.cfg.Request.ResumeSessionID) == "" {
		finalResult.SessionID = ""
	}
	finalResult.Usage = r.state.Usage
	if finalResult.Workdir == "" {
		finalResult.Workdir = r.cfg.Spawn.Dir
	}
	if finalResult.StartedAt.IsZero() {
		finalResult.StartedAt = r.startedAt
	}
	if finalResult.FinishedAt.IsZero() {
		finalResult.FinishedAt = r.cfg.Now()
	}
	return finalResult
}

// The single Result channel owns completion. Events mirrors the result for
// observers when space is available, without holding the completed run open.
func (r *sessionRunner) commitResult(ev agentbridge.Event) {
	if r.state.Terminal {
		return
	}
	if r.ctx.Err() != nil {
		r.interruptDelivery(r.ctx, contextTerminationEvent(r.ctx))
		return
	}
	select {
	case <-r.hardC:
		r.interruptDelivery(r.ctx, agentbridge.Event{Kind: agentbridge.EventTimeout, Err: "hard timeout"})
		return
	default:
	}
	if ev.At.IsZero() {
		ev.At = r.cfg.Now()
	}
	r.state, _ = agentbridge.Reduce(r.state, ev, nil)
	r.mirrorEvent(ev)
}
