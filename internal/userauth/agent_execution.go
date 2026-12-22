package userauth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"
)

type AgentExecution struct {
	ViaComment   bool   `json:"-"`
	AgentName    string `json:"-"`
	WorkspaceID  string `json:"workspace_id"`
	TeamID       string `json:"team_id"`
	TaskID       string `json:"task_id"`
	AgentID      string `json:"agent_id"`
	ThreadID     string `json:"thread_id,omitempty"`
	AssignmentID string `json:"assignment_id,omitempty"`
	RunID        string `json:"run_id,omitempty"`
	Action       string `json:"action"`
	Key          string `json:"idempotency_key"`
	Message      string `json:"message,omitempty"`
}

type AgentResult struct {
	TaskID       string `json:"task_id"`
	AgentID      string `json:"agent_id"`
	ThreadID     string `json:"thread_id"`
	AssignmentID string `json:"assignment_id"`
	RunID        string `json:"run_id"`
	State        string `json:"assignment_state"`
	Status       string `json:"work_status"`
}

var (
	cliExecutionID  = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9_.:-]{0,255}$`)
	cliExecutionKey = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)
)

func (in AgentExecution) Valid() bool {
	if in.AgentName != "" && !in.ViaComment || in.ViaComment && (in.Action != "agent-start" || len(in.AgentName) > 256 || len(in.AgentID) > 128 || strings.ContainsAny(in.AgentName, "\r\n\x00") || !utf8.ValidString(in.AgentName)) {
		return false
	}
	for _, id := range []string{in.WorkspaceID, in.TeamID, in.TaskID, in.AgentID} {
		if !cliExecutionID.MatchString(id) {
			return false
		}
	}
	if !utf8.ValidString(in.Message) || strings.ContainsRune(in.Message, 0) {
		return false
	}
	if in.ViaComment {
		if !in.validMention() {
			return false
		}
	} else if !cliExecutionKey.MatchString(in.Key) || len(in.Message) > 16000 {
		return false
	}
	message := strings.TrimSpace(in.Message)
	if in.Action == "agent-start" {
		return in.ThreadID == "" && in.AssignmentID == "" && in.RunID == "" && message != ""
	}
	if !validExecutionTarget(in.ThreadID, in.AssignmentID, in.RunID) {
		return false
	}
	return (in.Action == "agent-send" && message != "") || (in.Action == "agent-stop" && in.Message == "")
}

// A receipt must be usable as the exact target of a subsequent thread read,
// message or stop. Only the thread ID is also used in the read URL.
func validExecutionTarget(thread, assignment, run string) bool {
	return threadReadID(thread) && cliExecutionID.MatchString(thread) &&
		cliExecutionID.MatchString(assignment) && cliExecutionID.MatchString(run)
}

func (c *Client) ExecuteAgent(ctx context.Context, grant Credential, in AgentExecution, actor, parent string) (AgentResult, error) {
	var empty AgentResult
	if !in.Valid() || in.ViaComment {
		return empty, failure("UNSAFE_REQUEST")
	}
	thread := in.ThreadID
	if in.Action == "agent-start" {
		thread = in.AgentID
	}
	content, err := json.Marshal([]string{in.TeamID, in.AgentID, in.ThreadID, in.AssignmentID, in.RunID, in.Message})
	if err != nil {
		return empty, err
	}
	hash := sha256.Sum256(content)
	t := SessionWrite{WorkspaceID: in.WorkspaceID, TaskID: in.TaskID, ThreadID: thread, Action: in.Action, Key: in.Key, ContentDigest: hex.EncodeToString(hash[:])}
	ticket, err := c.exchangeSessionTicket(ctx, grant, t, actor, parent)
	if err != nil {
		return empty, err
	}
	body, err := json.Marshal(in)
	if err != nil {
		return empty, err
	}
	raw, status, err := c.postSessionWrite(ctx, taskControlPlaneOrigin(c.config.Resource)+"/v1/cli/agent-execution", ticket, body)
	if err != nil {
		return empty, err
	}
	switch status {
	case http.StatusConflict:
		return empty, failure("SESSION_CONFLICT")
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound:
		return empty, failure("SESSION_NOT_AUTHORIZED")
	case http.StatusAccepted:
		var result AgentResult
		fields, parseErr := deviceLinkObject(raw, "task_id", "agent_id", "thread_id", "assignment_id", "run_id", "assignment_state", "work_status")
		if parseErr != nil || decodeDeviceLink(fields, &result) != nil ||
			result.TaskID != in.TaskID || result.AgentID != in.AgentID ||
			!validExecutionTarget(result.ThreadID, result.AssignmentID, result.RunID) ||
			!cliExecutionKey.MatchString(result.State) || !cliExecutionKey.MatchString(result.Status) {
			return empty, failure("INVALID_RESPONSE")
		}
		if in.Action == "agent-stop" && (result.AssignmentID != in.AssignmentID || result.RunID != in.RunID || result.ThreadID != in.ThreadID) {
			return empty, failure("INVALID_RESPONSE")
		}
		return result, nil
	default:
		return empty, failure("RUN_UNAVAILABLE")
	}
}

func (c *Client) RequestAgentMention(ctx context.Context, g Credential, in AgentExecution, actor, parent string) (string, error) {
	if !in.Valid() || !in.ViaComment || parent == "" || actor == "" {
		return "", failure("UNSAFE_REQUEST")
	}
	input := map[string]string{"teamId": in.TeamID, "workspaceId": in.WorkspaceID, "taskId": in.TaskID, "agentId": in.AgentID, "agentName": in.AgentName, "instruction": in.Message, "requestId": in.Key, "expectedUserId": actor, "parentGrantId": parent}
	return c.submitPlanningOrWorkChange(ctx, g, AgentExecuteScope, "mutation RequestCLIAgentWork($input:CLIAgentMentionInput!){requestCLIAgentWork(input:$input)}", "requestCLIAgentWork", input, nil)
}
