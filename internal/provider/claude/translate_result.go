package claude

import (
	"strings"

	"github.com/teamswyg/riido-daemon/internal/agentbridge"
)

func translateResult(raw agentbridge.RawEvent) []agentbridge.Event {
	// A resumed CLI can finish a recovered background notification before
	// starting the user frame already queued on stdin. This result belongs to
	// that internal notification; keep reading the same process for the user.
	if stringField(mapField(raw.Payload, "origin"), "kind") == "task-notification" {
		return nil
	}
	result := claudeResult(raw)
	var out []agentbridge.Event
	// A login failure ran no model turn: its session holds no task history and
	// must not be pinned as resumable for a later follow-up.
	if id := stringField(raw.Payload, "session_id"); id != "" && !result.ProviderAuthRequired {
		out = append(out, agentbridge.Event{Kind: agentbridge.EventSessionIdentified, SessionID: id})
	}
	if usage, ok := raw.Payload["usage"].(map[string]any); ok {
		out = append(out, agentbridge.Event{Kind: agentbridge.EventUsageDelta, Usage: parseUsage(usage)})
	}
	out = append(out, agentbridge.Event{Kind: agentbridge.EventResult, Result: result})
	return out
}

func claudeResult(raw agentbridge.RawEvent) agentbridge.Result {
	isError := boolField(raw.Payload, "is_error")
	rawOutput := stringField(raw.Payload, "result")
	output := normalizeClaudeErrorMessage(rawOutput)
	errText := stringField(raw.Payload, "error")
	status := claudeResultStatus(wireResultSubtype(stringField(raw.Payload, "subtype")), isError)
	if status != agentbridge.ResultCompleted && errText == "" {
		if messages, ok := raw.Payload["errors"].([]any); ok {
			var parts []string
			for _, value := range messages {
				if message, ok := value.(string); ok && message != "" {
					parts = append(parts, message)
				}
			}
			errText = strings.Join(parts, "\n")
		}
	}
	if status != agentbridge.ResultCompleted && errText == "" {
		errText = output
	}
	if status != agentbridge.ResultCompleted && errText == "" {
		errText = "claude result: " + stringField(raw.Payload, "subtype")
	}
	// A login failure stops before any model turn, so its session is unusable.
	authRequired := status != agentbridge.ResultCompleted &&
		(isClaudeAuthError(rawOutput) || isClaudeAuthError(errText))
	// Preserve the native result detail; runtime summaries are separately bounded.
	return agentbridge.Result{
		Status:               status,
		Output:               output,
		Error:                errText,
		ProviderAuthRequired: authRequired,
	}
}

func claudeResultStatus(subtype wireResultSubtype, isError bool) agentbridge.ResultStatus {
	if subtype == "error_max_turns" || subtype == "error_max_budget_usd" {
		return agentbridge.ResultBlocked
	}
	if isError || strings.HasPrefix(string(subtype), "error") {
		return agentbridge.ResultFailed
	}
	switch subtype {
	case wireResultSubtypeError, wireResultSubtypeExecutionError:
		return agentbridge.ResultFailed
	case wireResultSubtypeCancelled:
		return agentbridge.ResultCancelled
	case wireResultSubtypeMaxTurns:
		return agentbridge.ResultBlocked
	default:
		return agentbridge.ResultCompleted
	}
}
