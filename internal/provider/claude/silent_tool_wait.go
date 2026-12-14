package claude

import (
	"math"
	"strings"
	"time"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
)

const maxSilentToolWait = 10 * time.Minute

// Keep a declared foreground Bash wait alive without pretending it produced
// output. A zero deadline is a tombstone: duplicate starts cannot renew it.
func (d *protocolDriver) observeSilentToolStart(raw agentbridge.RawEvent, tool agentbridge.ToolRef) {
	if raw.Type != "assistant" || raw.Source != agentbridge.RawSourceStdout || tool.ID == "" {
		return
	}
	if d.silentTools == nil {
		d.silentTools = map[string]time.Time{}
	}
	if _, seen := d.silentTools[tool.ID]; seen {
		return
	}
	d.silentTools[tool.ID] = time.Time{}
	if d.progressSession == "" || stringField(raw.Payload, "session_id") != d.progressSession || tool.Name != "Bash" {
		return
	}
	var input map[string]any
	for _, block := range claudeMessageContent(raw) {
		if stringField(block, "id") == tool.ID {
			input = mapField(block, "input")
			break
		}
	}
	if strings.TrimSpace(stringField(input, "command")) == "" {
		return
	}
	if background, exists := input["run_in_background"]; exists && background != false {
		return
	}
	ms, ok := input["timeout"].(float64)
	if !ok || math.IsNaN(ms) || math.IsInf(ms, 0) || ms < 1 || math.Trunc(ms) != ms {
		return
	}
	ms = min(ms, float64(maxSilentToolWait/time.Millisecond))
	d.silentTools[tool.ID] = time.Now().Add(time.Duration(ms) * time.Millisecond)
}

func (d *protocolDriver) finishSilentTool(id string) {
	if id == "" {
		return
	}
	if d.silentTools == nil {
		d.silentTools = map[string]time.Time{}
	}
	d.silentTools[id] = time.Time{}
}

// The session actor still handles hard timeout, cancellation, approvals and
// process exit. Expiry never resubmits the prompt or repeats the external job.
func (d *protocolDriver) ConsumeIdleGrace() bool {
	now := time.Now()
	for id, deadline := range d.silentTools {
		if _, active := d.activeTools[id]; active && now.Before(deadline) {
			return true
		}
	}
	return false
}
