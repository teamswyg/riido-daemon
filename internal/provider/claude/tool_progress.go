package claude

import (
	"math"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
)

// A progress heartbeat is liveness, not a new tool call or an output chunk.
// Bind it to this driver invocation's observed tool lifecycle; native history
// and a late heartbeat from a completed or different session cannot extend it.
func (d *protocolDriver) toolProgress(raw agentbridge.RawEvent) []agentbridge.Event {
	id := stringField(raw.Payload, "tool_use_id")
	last, active := d.activeTools[id]
	elapsed, numeric := raw.Payload["elapsed_time_seconds"].(float64)
	if !active || d.progressSession == "" || stringField(raw.Payload, "session_id") != d.progressSession ||
		!numeric || math.IsNaN(elapsed) || math.IsInf(elapsed, 0) || elapsed < 0 || elapsed <= last {
		return nil
	}
	d.activeTools[id] = elapsed
	return []agentbridge.Event{{Kind: agentbridge.EventSemanticActivity}}
}

func (d *protocolDriver) observeToolActivity(raw agentbridge.RawEvent, events []agentbridge.Event) {
	for _, e := range events {
		if e.Kind == agentbridge.EventSessionIdentified && d.progressSession == "" &&
			(d.req.ResumeSessionID == "" || e.SessionID == d.req.ResumeSessionID) {
			d.progressSession = e.SessionID
		}
	}
	if sid := stringField(raw.Payload, "session_id"); sid != "" && sid != d.progressSession {
		return
	}
	for _, e := range events {
		switch e.Kind {
		case agentbridge.EventToolCallStarted:
			d.observeSilentToolStart(raw, e.Tool)
			if e.Tool.ID == "" {
				continue
			}
			if d.activeTools == nil {
				d.activeTools = map[string]float64{}
			}
			if _, exists := d.activeTools[e.Tool.ID]; !exists {
				d.activeTools[e.Tool.ID] = -1
			}
		case agentbridge.EventToolCallCompleted, agentbridge.EventToolCallFailed:
			delete(d.activeTools, e.Tool.ID)
			d.finishSilentTool(e.Tool.ID)
		case agentbridge.EventResult:
			d.activeTools = nil
			d.silentTools = nil
		case agentbridge.EventLifecycle, agentbridge.EventSessionIdentified,
			agentbridge.EventTextDelta, agentbridge.EventThinkingDelta,
			agentbridge.EventToolCallDelta, agentbridge.EventToolApprovalNeeded,
			agentbridge.EventUsageDelta, agentbridge.EventProgress,
			agentbridge.EventLog, agentbridge.EventWarning, agentbridge.EventError,
			agentbridge.EventCancellation, agentbridge.EventTimeout,
			agentbridge.EventProcessExit, agentbridge.EventSemanticActivity:
			// Only tool lifecycle and final result events change the active set.
		}
	}
}
